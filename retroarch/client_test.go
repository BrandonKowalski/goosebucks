package retroarch

import (
	"bytes"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// fakeServer answers UDP requests from a canned request->reply map.
// Requests not in the map get no reply (simulates RetroArch silence).
func fakeServer(t *testing.T, replies map[string]string) string {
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
			if reply, ok := replies[req]; ok {
				pc.WriteTo([]byte(reply), addr)
			}
		}
	}()
	return pc.LocalAddr().String()
}

func newTestClient(t *testing.T, replies map[string]string) *Client {
	return New(fakeServer(t, replies), 200*time.Millisecond)
}

func TestGetStatusPlaying(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"GET_STATUS": "GET_STATUS PLAYING game_boy,Tetris (World),crc32=46df91ad",
	})
	st, err := c.GetStatus()
	if err != nil {
		t.Fatalf("GetStatus() error = %v", err)
	}
	if st.State != "PLAYING" {
		t.Errorf("State = %q", st.State)
	}
	if st.Content != "game_boy,Tetris (World),crc32=46df91ad" {
		t.Errorf("Content = %q", st.Content)
	}
}

func TestGetStatusContentless(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"GET_STATUS": "GET_STATUS CONTENTLESS",
	})
	st, err := c.GetStatus()
	if err != nil {
		t.Fatalf("GetStatus() error = %v", err)
	}
	if st.State != "CONTENTLESS" || st.Content != "" {
		t.Errorf("Status = %+v", st)
	}
}

func TestGetStatusBareReply(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"GET_STATUS": "GET_STATUS",
	})
	if _, err := c.GetStatus(); err == nil {
		t.Fatal("expected error for bare GET_STATUS reply")
	}
}

func TestGetStatusMalformedPrefix(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"GET_STATUS": "GET_STATUSPLAYING",
	})
	if _, err := c.GetStatus(); err == nil {
		t.Fatal("expected error for reply without space after GET_STATUS")
	}
}

func TestReadMemory(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"READ_CORE_MEMORY c0a0 3": "READ_CORE_MEMORY c0a0 34 12 00",
	})
	got, err := c.ReadMemory(0xC0A0, 3)
	if err != nil {
		t.Fatalf("ReadMemory() error = %v", err)
	}
	want := []byte{0x34, 0x12, 0x00}
	if !bytes.Equal(got, want) {
		t.Fatalf("ReadMemory() = %#v, want %#v", got, want)
	}
}

func TestReadMemoryFailureReply(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"READ_CORE_MEMORY ffe1 1": "READ_CORE_MEMORY ffe1 -1 no descriptor for address",
	})
	if _, err := c.ReadMemory(0xFFE1, 1); err == nil {
		t.Fatal("expected error for -1 reply")
	}
}

func TestReadMemoryShortReply(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"READ_CORE_MEMORY c0a0 3": "READ_CORE_MEMORY c0a0 34",
	})
	if _, err := c.ReadMemory(0xC0A0, 3); err == nil {
		t.Fatal("expected error for short reply")
	}
}

func TestTimeout(t *testing.T) {
	c := newTestClient(t, map[string]string{}) // never replies
	start := time.Now()
	_, err := c.GetStatus()
	if err == nil {
		t.Fatal("expected timeout error")
	}
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("error %v is not a deadline error", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("timeout took too long")
	}
}
