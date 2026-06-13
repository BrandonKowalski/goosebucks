package integration

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"goosebucks/config"
	"goosebucks/dispenser"
	"goosebucks/retroarch"
	"goosebucks/watcher"
)

// fakeRAState holds the mutable memory state for the fake RetroArch server.
// Both the test goroutine and the UDP server goroutine access it.
type fakeRAState struct {
	mu        sync.Mutex
	stateAddr byte   // value at 0xFFE1: 0x00 = playing, 0x0D = game over
	score     []byte // 3 bytes at 0xC0A0, BCD little-endian
}

// startFakeRetroArch launches a UDP server that answers GET_STATUS and
// READ_CORE_MEMORY requests using the given shared state. Returns the
// "host:port" address string.
func startFakeRetroArch(t *testing.T, st *fakeRAState) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			req := strings.TrimSpace(string(buf[:n]))
			reply := fakeRAReply(req, st)
			if reply != "" {
				pc.WriteTo([]byte(reply), addr) //nolint:errcheck
			}
		}
	}()
	return pc.LocalAddr().String()
}

// fakeRAReply returns the UDP reply string for a given request, or "" to
// stay silent (simulates RetroArch silence on unknown commands).
func fakeRAReply(req string, st *fakeRAState) string {
	st.mu.Lock()
	stateVal := st.stateAddr
	score := make([]byte, len(st.score))
	copy(score, st.score)
	st.mu.Unlock()

	switch {
	case req == "GET_STATUS":
		return "GET_STATUS PLAYING game_boy,Tetris (World),crc32=46df91ad"
	case req == "READ_CORE_MEMORY c0a0 3":
		return fmt.Sprintf("READ_CORE_MEMORY c0a0 %02x %02x %02x", score[0], score[1], score[2])
	case req == "READ_CORE_MEMORY ffe1 1":
		return fmt.Sprintf("READ_CORE_MEMORY ffe1 %02x", stateVal)
	}
	return ""
}

// startFakeTicketMachine launches an httptest server that records POSTs to
// /api/dispense. Returns the server and a function that returns all captured
// "tickets" form values (in order).
func startFakeTicketMachine(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var captured []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/dispense" || r.Method != http.MethodPost {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		_ = r.ParseForm()
		v := r.FormValue("tickets")
		mu.Lock()
		captured = append(captured, v)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	getCaptured := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := make([]string, len(captured))
		copy(out, captured)
		return out
	}
	return srv, getCaptured
}

// waitFor polls cond every 5ms until it returns true or a 2-second deadline
// expires. It calls t.Fatal with msg on timeout.
func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(msg)
}

// tetrisGame returns a validated config.Game that matches the fake server's
// GET_STATUS content ("tetris" substring) and uses 0xFFE1 for state and
// 0xC0A0 for score.
func tetrisGame(t *testing.T) config.Game {
	t.Helper()
	g := config.Game{
		Name:  "Tetris",
		Match: "tetris",
		Score: config.Score{
			Address:  0xC0A0,
			Length:   3,
			Encoding: "bcd",
			Order:    "little",
		},
		PlayingWhen:  []config.Condition{{Address: 0xFFE1, Op: "==", Value: 0x00}},
		GameOverWhen: []config.Condition{{Address: 0xFFE1, Op: "==", Value: 0x0D}},
		Payout: config.Payout{Tiers: []config.Tier{
			{Min: 0, Max: 999, Tickets: 1},
			{Min: 1000, Max: 9999, Tickets: 5},
		}},
	}
	if err := g.Validate(); err != nil {
		t.Fatalf("tetrisGame Validate: %v", err)
	}
	return g
}

// TestEndToEndDispenses wires the real components and exercises the full
// play→game-over→dispense flow, asserting exactly one POST with tickets="5".
func TestEndToEndDispenses(t *testing.T) {
	// shared state: playing (0x00), score 1234 BCD little-endian
	st := &fakeRAState{
		stateAddr: 0x00,
		score:     []byte{0x34, 0x12, 0x00}, // BCD little-endian 1234
	}
	raAddr := startFakeRetroArch(t, st)
	ticketSrv, getCaptured := startFakeTicketMachine(t)

	raClient := retroarch.New(raAddr, 500*time.Millisecond)
	dispClient := dispenser.New(ticketSrv.URL)

	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go dispClient.Run(done)

	game := tetrisGame(t)
	w := watcher.New([]config.Game{game}, raClient, dispClient)

	// Tick 1: NoGame → Idle (game matched, watcher resets state to Idle)
	// Tick 2: Idle → Playing (PlayingWhen = 0x00 == 0x00 satisfied)
	w.Tick()
	w.Tick()
	if w.State() != watcher.StatePlaying {
		t.Fatalf("after 2 ticks: state = %v, want Playing", w.State())
	}

	// Simulate game over
	st.mu.Lock()
	st.stateAddr = 0x0D
	st.mu.Unlock()

	// Tick 3: Playing → PaidOut (GameOverWhen = 0xFFE1 == 0x0D satisfied)
	w.Tick()
	if w.State() != watcher.StatePaidOut {
		t.Fatalf("after game-over tick: state = %v, want PaidOut", w.State())
	}

	// Wait for the dispenser to deliver the POST
	waitFor(t, func() bool {
		return len(getCaptured()) >= 1
	}, "ticket POST never arrived within 2s")

	got := getCaptured()
	if len(got) != 1 {
		t.Fatalf("expected exactly 1 POST, got %d: %v", len(got), got)
	}
	if got[0] != "5" {
		t.Fatalf("POST tickets = %q, want \"5\" (score 1234 → tier {1000,9999,5})", got[0])
	}
}

// TestEndToEndTwoGames proves the re-arm path: after a payout, the watcher
// returns to Idle, plays a second game with a different score, and triggers
// a second POST with a different ticket count.
func TestEndToEndTwoGames(t *testing.T) {
	// shared state: playing (0x00), score 1234 BCD little-endian
	st := &fakeRAState{
		stateAddr: 0x00,
		score:     []byte{0x34, 0x12, 0x00}, // BCD little-endian 1234
	}
	raAddr := startFakeRetroArch(t, st)
	ticketSrv, getCaptured := startFakeTicketMachine(t)

	raClient := retroarch.New(raAddr, 500*time.Millisecond)
	dispClient := dispenser.New(ticketSrv.URL)

	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go dispClient.Run(done)

	game := tetrisGame(t)
	w := watcher.New([]config.Game{game}, raClient, dispClient)

	// --- First game ---
	w.Tick() // NoGame → Idle
	w.Tick() // Idle → Playing

	st.mu.Lock()
	st.stateAddr = 0x0D
	st.mu.Unlock()

	w.Tick() // Playing → PaidOut (score 1234 → 5 tickets)

	waitFor(t, func() bool { return len(getCaptured()) >= 1 }, "first ticket POST never arrived")
	if got := getCaptured(); got[0] != "5" {
		t.Fatalf("first POST tickets = %q, want \"5\"", got[0])
	}

	// --- Re-arm: clear game over → watcher goes Idle ---
	st.mu.Lock()
	st.stateAddr = 0x00
	st.score = []byte{0x50, 0x00, 0x00} // BCD little-endian 50
	st.mu.Unlock()

	w.Tick() // PaidOut → Idle

	if w.State() != watcher.StateIdle {
		t.Fatalf("after clearing game over: state = %v, want Idle", w.State())
	}

	// --- Second game ---
	w.Tick() // Idle → Playing (score 50)

	st.mu.Lock()
	st.stateAddr = 0x0D
	st.mu.Unlock()

	w.Tick() // Playing → PaidOut (score 50 → tier {0,999,1} → 1 ticket)

	waitFor(t, func() bool { return len(getCaptured()) >= 2 }, "second ticket POST never arrived")
	got := getCaptured()
	if len(got) != 2 {
		t.Fatalf("expected exactly 2 POSTs, got %d: %v", len(got), got)
	}
	if got[1] != "1" {
		t.Fatalf("second POST tickets = %q, want \"1\" (score 50 → tier {0,999,1})", got[1])
	}
}
