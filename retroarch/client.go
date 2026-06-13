// Package retroarch talks to RetroArch's UDP network command interface.
package retroarch

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Status is the parsed GET_STATUS reply.
type Status struct {
	State   string // "PLAYING", "PAUSED", or "CONTENTLESS"
	Content string // "system,name,crc32=xxxx" ("" when contentless)
}

// Client issues single-request commands to one RetroArch instance.
type Client struct {
	addr    string
	timeout time.Duration
}

// New returns a client for the RetroArch network command interface at addr (host:port), using timeout per request.
func New(addr string, timeout time.Duration) *Client {
	return &Client{addr: addr, timeout: timeout}
}

func (c *Client) request(cmd string) (string, error) {
	conn, err := net.Dial("udp", c.addr)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(c.timeout)); err != nil {
		return "", err
	}
	if _, err := conn.Write([]byte(cmd)); err != nil {
		return "", err
	}
	// Replies larger than this are truncated; fine for status lines and the small memory reads goosebucks does.
	buf := make([]byte, 4096)
	n, err := conn.Read(buf)
	if err != nil {
		return "", fmt.Errorf("no reply to %q: %w", cmd, err)
	}
	return strings.TrimSpace(string(buf[:n])), nil
}

func (c *Client) GetStatus() (Status, error) {
	reply, err := c.request("GET_STATUS")
	if err != nil {
		return Status{}, err
	}
	rest, ok := strings.CutPrefix(reply, "GET_STATUS")
	if !ok || (rest != "" && rest[0] != ' ') {
		return Status{}, fmt.Errorf("unexpected GET_STATUS reply: %q", reply)
	}
	state, content, _ := strings.Cut(strings.TrimPrefix(rest, " "), " ")
	if state == "" {
		return Status{}, fmt.Errorf("empty GET_STATUS reply: %q", reply)
	}
	return Status{State: state, Content: content}, nil
}

// ReadMemory reads n bytes of emulated memory at the system address addr
// (e.g. 0xC0A0 in Game Boy WRAM).
func (c *Client) ReadMemory(addr uint32, n int) ([]byte, error) {
	reply, err := c.request(fmt.Sprintf("READ_CORE_MEMORY %x %d", addr, n))
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(reply)
	if len(fields) < 3 || fields[0] != "READ_CORE_MEMORY" {
		return nil, fmt.Errorf("unexpected READ_CORE_MEMORY reply: %q", reply)
	}
	// "-1" is RetroArch's sentinel for a failed read (e.g. address not mapped).
	if fields[2] == "-1" {
		return nil, fmt.Errorf("read at %x failed: %s", addr, strings.Join(fields[3:], " "))
	}
	data := make([]byte, 0, n)
	for _, f := range fields[2:] {
		v, err := strconv.ParseUint(f, 16, 8)
		if err != nil {
			return nil, fmt.Errorf("bad byte %q in reply %q", f, reply)
		}
		data = append(data, byte(v))
	}
	if len(data) != n {
		return nil, fmt.Errorf("read at %x: expected %d bytes, got %d", addr, n, len(data))
	}
	return data, nil
}
