package watcher

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"

	"goosebucks/config"
	"goosebucks/retroarch"
)

type fakeEmu struct {
	status    retroarch.Status
	statusErr error
	mem       map[uint32][]byte
	memErr    error
}

func (f *fakeEmu) GetStatus() (retroarch.Status, error) {
	return f.status, f.statusErr
}

func (f *fakeEmu) ReadMemory(addr uint32, n int) ([]byte, error) {
	if f.memErr != nil {
		return nil, f.memErr
	}
	b, ok := f.mem[addr]
	if !ok || len(b) < n {
		return nil, fmt.Errorf("no data at %x", addr)
	}
	return b[:n], nil
}

type fakeDisp struct{ payouts []int }

func (f *fakeDisp) Enqueue(tickets int) { f.payouts = append(f.payouts, tickets) }

func testGame() config.Game {
	return config.Game{
		Name:         "Testris",
		Match:        "testris",
		Score:        config.Score{Address: 0xC0A0, Length: 3, Encoding: "bcd", Order: "little"},
		PlayingWhen:  []config.Condition{{Address: 0xFFE1, Op: "==", Value: 0x00}},
		GameOverWhen: []config.Condition{{Address: 0xFFE1, Op: "==", Value: 0x0D}},
		Payout: config.Payout{Tiers: []config.Tier{
			{Min: 0, Max: 999, Tickets: 1},
			{Min: 1000, Max: 9999, Tickets: 5},
		}},
	}
}

func playingEmu() *fakeEmu {
	return &fakeEmu{
		status: retroarch.Status{State: "PLAYING", Content: "game_boy,Testris (World),crc32=aa"},
		mem: map[uint32][]byte{
			0xFFE1: {0x00},
			0xC0A0: {0x34, 0x12, 0x00}, // BCD little-endian 1234
		},
	}
}

func TestFullCycle(t *testing.T) {
	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)

	w.Tick()
	w.Tick()
	if w.State() != StatePlaying {
		t.Fatalf("state = %v, want Playing", w.State())
	}

	emu.mem[0xFFE1] = []byte{0x0D} // game over, score 1234 -> tier 5 tickets
	w.Tick()
	if w.State() != StatePaidOut {
		t.Fatalf("state = %v, want PaidOut", w.State())
	}
	if len(disp.payouts) != 1 || disp.payouts[0] != 5 {
		t.Fatalf("payouts = %v, want [5]", disp.payouts)
	}
}

func TestNoDoubleDispense(t *testing.T) {
	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)
	w.Tick()
	w.Tick() // Playing

	emu.mem[0xFFE1] = []byte{0x0D}
	for i := 0; i < 10; i++ { // sit on the game over screen
		w.Tick()
	}
	if len(disp.payouts) != 1 {
		t.Fatalf("payouts = %v, want exactly 1", disp.payouts)
	}
}

func TestReArmAfterGameOverClears(t *testing.T) {
	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)
	w.Tick()
	w.Tick() // Playing

	emu.mem[0xFFE1] = []byte{0x0D}
	w.Tick() // PaidOut

	emu.mem[0xFFE1] = []byte{0x00} // new game starts
	w.Tick()                       // PaidOut -> Idle
	if w.State() != StateIdle {
		t.Fatalf("state = %v, want Idle", w.State())
	}
	w.Tick() // Idle -> Playing
	emu.mem[0xFFE1] = []byte{0x0D}
	w.Tick()
	if len(disp.payouts) != 2 {
		t.Fatalf("payouts = %v, want 2 payouts across 2 games", disp.payouts)
	}
}

func TestResetMidGameNoPayout(t *testing.T) {
	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)
	w.Tick()
	w.Tick() // Playing

	emu.mem[0xFFE1] = []byte{0x33} // back to menu, no game over
	w.Tick()
	if w.State() != StateIdle {
		t.Fatalf("state = %v, want Idle", w.State())
	}
	if len(disp.payouts) != 0 {
		t.Fatalf("payouts = %v, want none", disp.payouts)
	}
}

func TestUnknownRom(t *testing.T) {
	emu := playingEmu()
	emu.status.Content = "game_boy,Some Other Game,crc32=bb"
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)
	w.Tick()
	if w.State() != StateNoGame {
		t.Fatalf("state = %v, want NoGame", w.State())
	}
}

func TestContentlessResets(t *testing.T) {
	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)
	w.Tick()
	w.Tick() // Playing

	emu.status = retroarch.Status{State: "CONTENTLESS"}
	w.Tick()
	if w.State() != StateNoGame {
		t.Fatalf("state = %v, want NoGame", w.State())
	}
}

func TestStatusErrorResets(t *testing.T) {
	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)
	w.Tick()
	w.Tick() // Playing

	emu.statusErr = errors.New("connection refused")
	w.Tick()
	if w.State() != StateNoGame {
		t.Fatalf("state = %v, want NoGame", w.State())
	}
	if len(disp.payouts) != 0 {
		t.Fatalf("payouts = %v, want none", disp.payouts)
	}
}

func TestMemoryErrorResets(t *testing.T) {
	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)
	w.Tick()
	w.Tick() // Playing

	emu.memErr = errors.New("read failed")
	w.Tick()
	if w.State() != StateNoGame {
		t.Fatalf("state = %v, want NoGame", w.State())
	}
}

func TestScoreReadFailureSkipsPayout(t *testing.T) {
	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)
	w.Tick()
	w.Tick() // Playing

	delete(emu.mem, 0xC0A0) // score unreadable, condition reads still work
	emu.mem[0xFFE1] = []byte{0x0D}
	w.Tick()
	if w.State() != StatePaidOut {
		t.Fatalf("state = %v, want PaidOut (consumed the game over)", w.State())
	}
	if len(disp.payouts) != 0 {
		t.Fatalf("payouts = %v, want none (score unreadable)", disp.payouts)
	}
}

func TestScoreDecodeFailureSkipsPayout(t *testing.T) {
	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)
	w.Tick()
	w.Tick() // Playing

	emu.mem[0xC0A0] = []byte{0xFF, 0xFF, 0xFF} // invalid BCD
	emu.mem[0xFFE1] = []byte{0x0D}
	w.Tick()
	if w.State() != StatePaidOut {
		t.Fatalf("state = %v, want PaidOut (consumed the game over)", w.State())
	}
	if len(disp.payouts) != 0 {
		t.Fatalf("payouts = %v, want none (score undecodable)", disp.payouts)
	}
}

func TestPausedStillWatches(t *testing.T) {
	emu := playingEmu()
	emu.status.State = "PAUSED"
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)
	w.Tick()
	w.Tick()
	if w.State() != StatePlaying {
		t.Fatalf("state = %v, want Playing (PAUSED content still loaded)", w.State())
	}
}

func TestVerboseLogsSnapshotOnChange(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp, WithVerbose())

	w.Tick() // match -> Idle -> Playing, snapshot logged
	w.Tick()
	if strings.Count(buf.String(), "playing=") == 0 {
		t.Fatalf("verbose snapshot not logged: %q", buf.String())
	}
	base := strings.Count(buf.String(), "playing=true gameover=false")
	w.Tick() // unchanged -> must NOT log again
	if got := strings.Count(buf.String(), "playing=true gameover=false"); got != base {
		t.Fatalf("verbose logged on unchanged state (spam): was %d now %d", base, got)
	}

	emu.mem[0xC0A0] = []byte{0x99, 0x99, 0x00} // score 1234 -> 9999
	w.Tick()
	if !strings.Contains(buf.String(), "score=9999") {
		t.Fatalf("verbose did not log changed score: %q", buf.String())
	}
}

func TestNonVerboseLogsNoSnapshot(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	emu := playingEmu()
	w := New([]config.Game{testGame()}, emu, &fakeDisp{})
	w.Tick()
	w.Tick()
	if strings.Contains(buf.String(), "playing=") {
		t.Fatalf("non-verbose watcher logged a snapshot: %q", buf.String())
	}
}

func TestUnknownRomRelogsAfterKnownGame(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	emu := playingEmu()
	disp := &fakeDisp{}
	w := New([]config.Game{testGame()}, emu, disp)

	unknown := retroarch.Status{State: "PLAYING", Content: "game_boy,Mystery,crc32=ff"}
	known := emu.status

	emu.status = unknown
	w.Tick()
	emu.status = known
	w.Tick()
	emu.status = unknown
	w.Tick()

	if got := strings.Count(buf.String(), "no game definition matches"); got != 2 {
		t.Fatalf("unknown ROM logged %d times, want 2 (re-log after known game)\nlog:\n%s", got, buf.String())
	}
}
