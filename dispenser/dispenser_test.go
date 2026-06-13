package dispenser

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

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
	var mu []string
	var seen atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu = append(mu, r.FormValue("tickets")) // serialized: Run drains one at a time
		seen.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(srv.URL)
	c.retryDelay = time.Millisecond
	c.Enqueue(1)
	c.Enqueue(2)
	c.Enqueue(3)
	startClient(t, c)

	waitFor(t, func() bool { return seen.Load() == 3 }, "queue never drained")
	if mu[0] != "1" || mu[1] != "2" || mu[2] != "3" {
		t.Fatalf("payout order = %v, want [1 2 3]", mu)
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
