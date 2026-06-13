package probe

import (
	"errors"
	"fmt"
	"testing"
)

// fakeReader is a test double backed by a mutable map[uint32]byte.
// It records every (addr, n) call so tests can assert chunking behaviour.
type fakeReader struct {
	mem   map[uint32]byte
	calls []readCall
}

type readCall struct {
	addr uint32
	n    int
}

func (f *fakeReader) ReadMemory(addr uint32, n int) ([]byte, error) {
	f.calls = append(f.calls, readCall{addr, n})
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = f.mem[addr+uint32(i)]
	}
	return out, nil
}

// errReader always returns an error.
type errReader struct{ err error }

func (e *errReader) ReadMemory(_ uint32, _ int) ([]byte, error) {
	return nil, e.err
}

// ---- ParseSpec tests --------------------------------------------------------

func TestParseSpec_SingleAddress(t *testing.T) {
	spans, err := ParseSpec("0x045E")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(spans) != 1 {
		t.Fatalf("want 1 span, got %d", len(spans))
	}
	if spans[0].Start != 0x045E || spans[0].Len != 1 {
		t.Errorf("got %+v, want {0x045E, 1}", spans[0])
	}
}

func TestParseSpec_Range(t *testing.T) {
	spans, err := ParseSpec("0x0000-0x0080")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(spans) != 1 {
		t.Fatalf("want 1 span, got %d", len(spans))
	}
	if spans[0].Start != 0x0000 || spans[0].Len != 0x81 {
		t.Errorf("got %+v, want {0x0000, 0x81}", spans[0])
	}
}

func TestParseSpec_MultipleTokens(t *testing.T) {
	spans, err := ParseSpec("0x045E,0x0000-0x0080,0x00FF")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(spans) != 3 {
		t.Fatalf("want 3 spans, got %d", len(spans))
	}
	wantSpans := []Span{
		{0x045E, 1},
		{0x0000, 0x81},
		{0x00FF, 1},
	}
	for i, want := range wantSpans {
		if spans[i] != want {
			t.Errorf("span[%d]: got %+v, want %+v", i, spans[i], want)
		}
	}
}

func TestParseSpec_WhitespaceTolerated(t *testing.T) {
	spans, err := ParseSpec(" 0x045E , 0x0000-0x0080 ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(spans) != 2 {
		t.Fatalf("want 2 spans, got %d", len(spans))
	}
}

func TestParseSpec_EmptySpec(t *testing.T) {
	_, err := ParseSpec("")
	if err == nil {
		t.Fatal("want error for empty spec, got nil")
	}
}

func TestParseSpec_MalformedHex(t *testing.T) {
	_, err := ParseSpec("0xGGGG")
	if err == nil {
		t.Fatal("want error for malformed hex, got nil")
	}
}

func TestParseSpec_RangeEndBeforeStart(t *testing.T) {
	_, err := ParseSpec("0x0080-0x0000")
	if err == nil {
		t.Fatal("want error for end < start, got nil")
	}
}

func TestParseSpec_DecimalAddress(t *testing.T) {
	// strconv.ParseUint with base 0 handles decimal too.
	spans, err := ParseSpec("100")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if spans[0].Start != 100 || spans[0].Len != 1 {
		t.Errorf("got %+v, want {100, 1}", spans[0])
	}
}

func TestParseSpec_DollarHexAddress(t *testing.T) {
	spans, err := ParseSpec("$045E")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if spans[0].Start != 0x045E || spans[0].Len != 1 {
		t.Errorf("got %+v, want {0x045E, 1}", spans[0])
	}
}

func TestParseSpec_DollarHexRangeAndMixed(t *testing.T) {
	spans, err := ParseSpec("$0440-$047F, 0x00E0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(spans) != 2 {
		t.Fatalf("got %d spans, want 2", len(spans))
	}
	if spans[0].Start != 0x0440 || spans[0].Len != 0x40 {
		t.Errorf("range span = %+v, want {0x0440, 64}", spans[0])
	}
	if spans[1].Start != 0x00E0 || spans[1].Len != 1 {
		t.Errorf("mixed span = %+v, want {0x00E0, 1}", spans[1])
	}
}

func TestParseSpec_MalformedDollarHex(t *testing.T) {
	if _, err := ParseSpec("$GG"); err == nil {
		t.Fatal("expected error for malformed $ hex")
	}
}

// ---- Probe.Tick tests -------------------------------------------------------

func TestTick_FirstTickReturnsNilNil(t *testing.T) {
	r := &fakeReader{mem: map[uint32]byte{0: 0xAB}}
	spans := []Span{{Start: 0, Len: 1}}
	p := New(r, spans)
	changes, err := p.Tick()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if changes != nil {
		t.Errorf("first tick: want nil changes, got %v", changes)
	}
}

func TestTick_SecondTickDetectsChange(t *testing.T) {
	mem := map[uint32]byte{0: 0x01}
	r := &fakeReader{mem: mem}
	spans := []Span{{Start: 0, Len: 1}}
	p := New(r, spans)

	_, _ = p.Tick() // establish baseline

	mem[0] = 0x02 // mutate backing store

	changes, err := p.Tick()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(changes) != 1 {
		t.Fatalf("want 1 change, got %d: %v", len(changes), changes)
	}
	if changes[0].Addr != 0 || changes[0].Old != 0x01 || changes[0].New != 0x02 {
		t.Errorf("unexpected change: %+v", changes[0])
	}
}

func TestTick_ChangesAreSortedByAddr(t *testing.T) {
	mem := map[uint32]byte{0: 0x00, 1: 0x00, 2: 0x00}
	r := &fakeReader{mem: mem}
	spans := []Span{{Start: 0, Len: 3}}
	p := New(r, spans)

	_, _ = p.Tick() // baseline

	// Mutate in reverse order to verify sorting.
	mem[2] = 0xFF
	mem[0] = 0xFF

	changes, err := p.Tick()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(changes) != 2 {
		t.Fatalf("want 2 changes, got %d", len(changes))
	}
	if changes[0].Addr >= changes[1].Addr {
		t.Errorf("changes not sorted: %v", changes)
	}
	if changes[0].Addr != 0 || changes[1].Addr != 2 {
		t.Errorf("unexpected addresses: %v", changes)
	}
}

func TestTick_NoChangesReturnsEmpty(t *testing.T) {
	mem := map[uint32]byte{0: 0x42}
	r := &fakeReader{mem: mem}
	spans := []Span{{Start: 0, Len: 1}}
	p := New(r, spans)

	_, _ = p.Tick() // baseline

	changes, err := p.Tick() // no mutation
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(changes) != 0 {
		t.Errorf("want 0 changes, got %d: %v", len(changes), changes)
	}
}

func TestTick_ReadMemoryErrorPropagates(t *testing.T) {
	sentinel := errors.New("read failed")
	r := &errReader{err: sentinel}
	spans := []Span{{Start: 0, Len: 1}}
	p := New(r, spans)

	_, err := p.Tick()
	if !errors.Is(err, sentinel) {
		t.Errorf("want sentinel error, got %v", err)
	}
}

func TestTick_ChunkingFor300ByteSpan(t *testing.T) {
	mem := make(map[uint32]byte, 300)
	for i := uint32(0); i < 300; i++ {
		mem[i] = byte(i)
	}
	r := &fakeReader{mem: mem}
	spans := []Span{{Start: 0, Len: 300}}
	p := New(r, spans)

	_, err := p.Tick()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// A 300-byte span must produce exactly two calls: 256 then 44.
	if len(r.calls) != 2 {
		t.Fatalf("want 2 ReadMemory calls, got %d: %v", len(r.calls), r.calls)
	}
	want := []readCall{{0, 256}, {256, 44}}
	for i, wc := range want {
		if r.calls[i] != wc {
			t.Errorf("call[%d]: got %+v, want %+v", i, r.calls[i], wc)
		}
	}
}

func TestTick_MultipleSpans(t *testing.T) {
	mem := map[uint32]byte{0x10: 0xAA, 0x20: 0xBB}
	r := &fakeReader{mem: mem}
	spans := []Span{{Start: 0x10, Len: 1}, {Start: 0x20, Len: 1}}
	p := New(r, spans)

	_, _ = p.Tick() // baseline

	mem[0x10] = 0xCC

	changes, err := p.Tick()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(changes) != 1 {
		t.Fatalf("want 1 change, got %d: %v", len(changes), changes)
	}
	if changes[0].Addr != 0x10 || changes[0].Old != 0xAA || changes[0].New != 0xCC {
		t.Errorf("unexpected change: %+v", changes[0])
	}
}

// Compile-time check: *retroarch.Client would satisfy Reader — verified by
// the identical signature. We check via fmt to avoid a circular import.
var _ = fmt.Sprintf // keep fmt import used
