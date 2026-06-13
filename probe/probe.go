// Package probe is a diagnostic that reports which memory bytes change
// between polls, used to discover unknown addresses (lives, game state).
package probe

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Reader reads emulated memory; *retroarch.Client satisfies it.
type Reader interface {
	ReadMemory(addr uint32, n int) ([]byte, error)
}

// Span is a contiguous range of addresses to watch.
type Span struct {
	Start uint32
	Len   int
}

// Change is a byte that differed from the previous tick.
type Change struct {
	Addr uint32
	Old  byte
	New  byte
}

const chunkSize = 256

func parseAddr(s string) (uint32, error) {
	s = strings.TrimSpace(s)
	var v uint64
	var err error
	if hex, ok := strings.CutPrefix(s, "$"); ok {
		// "$XXXX" is the common retro/assembly hex notation.
		v, err = strconv.ParseUint(hex, 16, 32)
	} else {
		// Handles "0x..." (hex) and bare decimal.
		v, err = strconv.ParseUint(s, 0, 32)
	}
	if err != nil {
		return 0, fmt.Errorf("invalid address %q: %w", s, err)
	}
	return uint32(v), nil
}

// ParseSpec parses a spec like "$045E,0x0000-$0080" into spans. Addresses may
// use "$XXXX" or "0x...." hex notation, or bare decimal.
func ParseSpec(spec string) ([]Span, error) {
	var spans []Span
	for _, tok := range strings.Split(spec, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if start, end, ok := strings.Cut(tok, "-"); ok {
			s, err := parseAddr(start)
			if err != nil {
				return nil, err
			}
			e, err := parseAddr(end)
			if err != nil {
				return nil, err
			}
			if e < s {
				return nil, fmt.Errorf("probe range %q: end before start", tok)
			}
			spans = append(spans, Span{Start: s, Len: int(e-s) + 1})
		} else {
			a, err := parseAddr(tok)
			if err != nil {
				return nil, err
			}
			spans = append(spans, Span{Start: a, Len: 1})
		}
	}
	if len(spans) == 0 {
		return nil, fmt.Errorf("empty probe spec")
	}
	return spans, nil
}

// Probe watches a set of memory spans and reports bytes that changed between
// consecutive Tick calls.
type Probe struct {
	reader Reader
	spans  []Span
	last   map[uint32]byte
}

// New returns a Probe that watches the given spans using r.
func New(r Reader, spans []Span) *Probe {
	return &Probe{reader: r, spans: spans}
}

// Tick reads all spans and returns the bytes that changed since the previous
// tick, sorted by address. The first call establishes the baseline and
// returns (nil, nil).
func (p *Probe) Tick() ([]Change, error) {
	cur := make(map[uint32]byte)
	for _, sp := range p.spans {
		for off := 0; off < sp.Len; off += chunkSize {
			n := chunkSize
			if rem := sp.Len - off; rem < n {
				n = rem
			}
			data, err := p.reader.ReadMemory(sp.Start+uint32(off), n)
			if err != nil {
				return nil, err
			}
			for i, b := range data {
				cur[sp.Start+uint32(off)+uint32(i)] = b
			}
		}
	}
	if p.last == nil {
		p.last = cur
		return nil, nil
	}
	var changes []Change
	for addr, nv := range cur {
		if ov, ok := p.last[addr]; !ok || ov != nv {
			changes = append(changes, Change{Addr: addr, Old: ov, New: nv})
		}
	}
	p.last = cur
	sort.Slice(changes, func(i, j int) bool { return changes[i].Addr < changes[j].Addr })
	return changes, nil
}
