// Package dispenser delivers ticket payouts to the ticket-machine API.
package dispenser

import (
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

type Client struct {
	baseURL    string
	http       *http.Client
	queue      chan int
	retryDelay time.Duration
	maxDelay   time.Duration
}

func New(baseURL string) *Client {
	return &Client{
		baseURL:    baseURL,
		http:       &http.Client{Timeout: 10 * time.Second},
		queue:      make(chan int, 100),
		retryDelay: time.Second,
		maxDelay:   30 * time.Second,
	}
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
	delay := c.retryDelay
	for {
		err := c.post(tickets)
		if err == nil {
			log.Printf("dispensed %d ticket(s)", tickets)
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
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ticket machine returned status %d", resp.StatusCode)
	}
	return nil
}
