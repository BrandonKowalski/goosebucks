// Package dispenser delivers ticket payouts to the ticket-machine API.
package dispenser

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// permanentError marks an HTTP status that will never succeed on retry
// (e.g. a misconfigured URL). deliver() drops the payout instead of looping.
type permanentError struct{ status int }

func (e *permanentError) Error() string {
	return fmt.Sprintf("ticket machine returned status %d (not retryable)", e.status)
}

type Client struct {
	baseURL    string
	http       *http.Client
	queue      chan int
	retryDelay time.Duration
	maxDelay   time.Duration
	dryRun     bool
}

// Option configures a Client.
type Option func(*Client)

// WithDryRun makes the client log payouts instead of POSTing them — useful
// for local testing without a real ticket machine.
func WithDryRun() Option {
	return func(c *Client) { c.dryRun = true }
}

func New(baseURL string, opts ...Option) *Client {
	c := &Client{
		baseURL:    baseURL,
		http:       &http.Client{Timeout: 10 * time.Second},
		queue:      make(chan int, 100),
		retryDelay: time.Second,
		maxDelay:   30 * time.Second,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Enqueue adds a payout to the delivery queue. Non-positive counts are
// ignored. If the queue is somehow full (100 pending payouts), the payout
// is dropped with a loud log rather than blocking the watcher.
func (c *Client) Enqueue(tickets int) {
	if tickets <= 0 {
		return
	}
	select {
	case c.queue <- tickets:
	default:
		log.Printf("ERROR: payout queue full, dropping %d ticket(s)", tickets)
	}
}

// Run drains the queue until done is closed, delivering payouts in order.
func (c *Client) Run(done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case tickets := <-c.queue:
			c.deliver(done, tickets)
		}
	}
}

func (c *Client) deliver(done <-chan struct{}, tickets int) {
	if c.dryRun {
		log.Printf("DRY RUN: would dispense %d ticket(s)", tickets)
		return
	}
	delay := c.retryDelay
	for {
		err := c.post(tickets)
		if err == nil {
			log.Printf("dispensed %d ticket(s)", tickets)
			return
		}
		var perm *permanentError
		if errors.As(err, &perm) {
			log.Printf("ERROR: dropping %d ticket(s), permanent failure: %v", tickets, err)
			return
		}
		log.Printf("dispense of %d ticket(s) failed (%v), retrying in %s", tickets, err, delay)
		select {
		case <-done:
			log.Printf("shutting down, abandoning payout of %d ticket(s)", tickets)
			return
		case <-time.After(delay):
		}
		delay *= 2
		if delay > c.maxDelay {
			delay = c.maxDelay
		}
	}
}

func (c *Client) post(tickets int) error {
	resp, err := c.http.PostForm(c.baseURL+"/api/dispense", url.Values{
		"tickets": {strconv.Itoa(tickets)},
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body) // drain so the connection can be reused
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	// 409 (machine busy) and 5xx (transient) are worth retrying; other
	// 4xx (bad URL/request) will never succeed.
	if resp.StatusCode == http.StatusConflict || resp.StatusCode >= 500 {
		return fmt.Errorf("ticket machine returned status %d", resp.StatusCode)
	}
	return &permanentError{status: resp.StatusCode}
}
