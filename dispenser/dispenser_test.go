package dispenser

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// safeBuf is a mutex-guarded buffer for capturing concurrent log output.
type safeBuf struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *safeBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *safeBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

// startClient runs c.Run in the background for the test's duration.
func startClient(t *testing.T, c *Client) {
	t.Helper()
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go c.Run(done)
}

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

func TestDispenseSuccess(t *testing.T) {
	var gotTickets atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/dispense" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		gotTickets.Store(r.FormValue("tickets"))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(srv.URL)
	c.retryDelay = time.Millisecond
	startClient(t, c)

	c.Enqueue(7)
	waitFor(t, func() bool { return gotTickets.Load() == "7" }, "dispense request never arrived")
}

func TestRetriesOn409(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			http.Error(w, "Already dispensing tickets", http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(srv.URL)
	c.retryDelay = time.Millisecond
	startClient(t, c)

	c.Enqueue(3)
	waitFor(t, func() bool { return calls.Load() >= 3 }, "never retried to success")
}

func TestQueueOrder(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.FormValue("tickets"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(srv.URL)
	c.retryDelay = time.Millisecond
	c.Enqueue(1)
	c.Enqueue(2)
	c.Enqueue(3)
	startClient(t, c)

	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(got) == 3
	}, "queue never drained")
	mu.Lock()
	defer mu.Unlock()
	if got[0] != "1" || got[1] != "2" || got[2] != "3" {
		t.Fatalf("payout order = %v, want [1 2 3]", got)
	}
}

func TestEnqueueIgnoresNonPositive(t *testing.T) {
	c := New("http://unused")
	c.Enqueue(0)
	c.Enqueue(-5)
	select {
	case v := <-c.queue:
		t.Fatalf("queue should be empty, got %d", v)
	default:
	}
}

func TestDropsOnPermanentError(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	c := New(srv.URL)
	c.retryDelay = time.Millisecond
	startClient(t, c)

	c.Enqueue(4)
	// Give it time to make its single attempt and any (wrong) retries.
	time.Sleep(50 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("permanent error caused %d attempts, want exactly 1 (no retry)", got)
	}
}

func TestRetriesOn500(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(srv.URL)
	c.retryDelay = time.Millisecond
	startClient(t, c)

	c.Enqueue(2)
	waitFor(t, func() bool { return calls.Load() >= 3 }, "never retried 5xx to success")
}

func TestDryRunLogsInsteadOfPosting(t *testing.T) {
	var buf safeBuf
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("dry run made an HTTP request: %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()

	c := New(srv.URL, WithDryRun())
	c.retryDelay = time.Millisecond
	startClient(t, c)

	c.Enqueue(5)
	waitFor(t, func() bool { return strings.Contains(buf.String(), "DRY RUN") }, "no dry-run log appeared")
	time.Sleep(20 * time.Millisecond) // give any erroneous HTTP request a chance to land
	if !strings.Contains(buf.String(), "would dispense 5 ticket(s)") {
		t.Fatalf("dry-run log missing expected text: %q", buf.String())
	}
}
