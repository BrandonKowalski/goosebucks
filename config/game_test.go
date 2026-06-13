package config

import (
	"os"
	"path/filepath"
	"testing"
)

const validGameTOML = `
name = "Testris"
match = "testris"

[score]
address = 0xC0A0
length = 3
encoding = "bcd"
order = "little"

[[playing_when]]
address = 0xFFE1
op = "=="
value = 0x00

[[game_over_when]]
address = 0xFFE1
op = "=="
value = 0x0D

[[payout.tiers]]
min = 0
max = 999
tickets = 1

[[payout.tiers]]
min = 1000
max = 9999
tickets = 5
`

func writeGame(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadGamesValid(t *testing.T) {
	dir := t.TempDir()
	writeGame(t, dir, "testris.toml", validGameTOML)

	games, err := LoadGames(dir)
	if err != nil {
		t.Fatalf("LoadGames() error = %v", err)
	}
	if len(games) != 1 {
		t.Fatalf("got %d games, want 1", len(games))
	}
	g := games[0]
	if g.Name != "Testris" || g.Match != "testris" {
		t.Errorf("name/match = %q/%q", g.Name, g.Match)
	}
	if g.Score.Address != 0xC0A0 || g.Score.Length != 3 {
		t.Errorf("score = %+v", g.Score)
	}
	if len(g.PlayingWhen) != 1 || g.PlayingWhen[0].Value != 0x00 {
		t.Errorf("playing_when = %+v", g.PlayingWhen)
	}
	if len(g.Payout.Tiers) != 2 || g.Payout.Tiers[1].Tickets != 5 {
		t.Errorf("tiers = %+v", g.Payout.Tiers)
	}
}

func TestLoadGamesEmptyDir(t *testing.T) {
	if _, err := LoadGames(t.TempDir()); err == nil {
		t.Fatal("expected error for empty games dir")
	}
}

func TestLoadGamesMalformedTOML(t *testing.T) {
	dir := t.TempDir()
	writeGame(t, dir, "broken.toml", "name = [unclosed")
	if _, err := LoadGames(dir); err == nil {
		t.Fatal("expected error for malformed TOML")
	}
}

func TestValidateRejects(t *testing.T) {
	base := func() Game {
		return Game{
			Name:         "G",
			Match:        "g",
			Score:        Score{Address: 0xC0A0, Length: 3, Encoding: "bcd", Order: "little"},
			PlayingWhen:  []Condition{{Address: 0xFFE1, Op: "==", Value: 0}},
			GameOverWhen: []Condition{{Address: 0xFFE1, Op: "==", Value: 13}},
			Payout:       Payout{Tiers: []Tier{{Min: 0, Max: 999, Tickets: 1}}},
		}
	}
	tests := []struct {
		name   string
		mutate func(*Game)
	}{
		{"missing name", func(g *Game) { g.Name = "" }},
		{"bad encoding", func(g *Game) { g.Score.Encoding = "hex" }},
		{"bad order", func(g *Game) { g.Score.Order = "middle" }},
		{"bad length", func(g *Game) { g.Score.Length = 5 }},
		{"bad op", func(g *Game) { g.PlayingWhen[0].Op = ">=" }},
		{"no game over conditions", func(g *Game) { g.GameOverWhen = nil }},
		{"no tiers", func(g *Game) { g.Payout.Tiers = nil }},
		{"tiers not starting at 0", func(g *Game) { g.Payout.Tiers = []Tier{{Min: 5, Max: 10, Tickets: 1}} }},
		{"tier gap", func(g *Game) {
			g.Payout.Tiers = []Tier{{Min: 0, Max: 99, Tickets: 1}, {Min: 200, Max: 300, Tickets: 2}}
		}},
		{"tier overlap", func(g *Game) {
			g.Payout.Tiers = []Tier{{Min: 0, Max: 99, Tickets: 1}, {Min: 50, Max: 300, Tickets: 2}}
		}},
		{"max below min", func(g *Game) { g.Payout.Tiers = []Tier{{Min: 0, Max: 0, Tickets: 1}, {Min: 1, Max: 0, Tickets: 2}} }},
		{"negative tickets", func(g *Game) { g.Payout.Tiers = []Tier{{Min: 0, Max: 9, Tickets: -1}} }},
		{"missing match", func(g *Game) { g.Match = "" }},
		{"zero length", func(g *Game) { g.Score.Length = 0 }},
		{"tier after max-uint32 tier", func(g *Game) {
			g.Payout.Tiers = []Tier{{Min: 0, Max: 4294967295, Tickets: 1}, {Min: 0, Max: 100, Tickets: 2}}
		}},
		{"binary too long", func(g *Game) { g.Score.Encoding = "binary"; g.Score.Length = 6 }},
		{"digits too long", func(g *Game) { g.Score.Encoding = "digits"; g.Score.Length = 10 }},
		{"negative multiplier", func(g *Game) { g.Score.Multiplier = -2 }},
		{"multiplier overflow binary", func(g *Game) { g.Score.Encoding = "binary"; g.Score.Length = 4; g.Score.Multiplier = 2 }},
		{"multiplier overflow digits", func(g *Game) { g.Score.Encoding = "digits"; g.Score.Length = 9; g.Score.Multiplier = 5 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := base()
			tt.mutate(&g)
			if err := g.Validate(); err == nil {
				t.Errorf("Validate() accepted invalid game")
			}
		})
	}
}

func TestValidateSortsTiers(t *testing.T) {
	g := Game{
		Name:         "G",
		Match:        "g",
		Score:        Score{Address: 0xC0A0, Length: 1, Encoding: "binary", Order: "little"},
		PlayingWhen:  []Condition{{Address: 0xFFE1, Op: "==", Value: 0}},
		GameOverWhen: []Condition{{Address: 0xFFE1, Op: "==", Value: 13}},
		Payout: Payout{Tiers: []Tier{
			{Min: 100, Max: 999, Tickets: 5},
			{Min: 0, Max: 99, Tickets: 1},
		}},
	}
	if err := g.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if g.Payout.Tiers[0].Min != 0 {
		t.Errorf("tiers not sorted: %+v", g.Payout.Tiers)
	}
}

func TestValidateAcceptsMaxUint32FinalTier(t *testing.T) {
	g := Game{
		Name:         "G",
		Match:        "g",
		Score:        Score{Address: 0xC0A0, Length: 1, Encoding: "binary", Order: "little"},
		PlayingWhen:  []Condition{{Address: 0xFFE1, Op: "==", Value: 0}},
		GameOverWhen: []Condition{{Address: 0xFFE1, Op: "==", Value: 13}},
		Payout: Payout{Tiers: []Tier{
			{Min: 0, Max: 99, Tickets: 1},
			{Min: 100, Max: 4294967295, Tickets: 5},
		}},
	}
	if err := g.Validate(); err != nil {
		t.Fatalf("Validate() rejected valid MaxUint32 final tier: %v", err)
	}
}

func TestValidateAcceptsDigits(t *testing.T) {
	g := Game{
		Name:         "G",
		Match:        "g",
		Score:        Score{Address: 0x0070, Length: 6, Encoding: "digits", Order: "little"},
		PlayingWhen:  []Condition{{Address: 0x0067, Op: "==", Value: 0}},
		GameOverWhen: []Condition{{Address: 0x0067, Op: "==", Value: 0}},
		Payout:       Payout{Tiers: []Tier{{Min: 0, Max: 999, Tickets: 1}}},
	}
	if err := g.Validate(); err != nil {
		t.Fatalf("Validate() rejected valid digits game: %v", err)
	}
	if g.Score.Multiplier != 1 {
		t.Errorf("multiplier default = %d, want 1", g.Score.Multiplier)
	}
}

func TestScoreDecodeMultiplier(t *testing.T) {
	s := Score{Encoding: "digits", Order: "little", Length: 6, Multiplier: 10}
	got, err := s.Decode([]byte{0x06, 0x05, 0x04, 0x02, 0x00, 0x00})
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	if got != 24560 { // 2456 * 10
		t.Errorf("Decode = %d, want 24560", got)
	}
	// zero multiplier (unset) behaves as 1
	s0 := Score{Encoding: "bcd", Order: "little", Length: 3}
	if got, _ := s0.Decode([]byte{0x34, 0x12, 0x00}); got != 1234 {
		t.Errorf("Decode with zero multiplier = %d, want 1234", got)
	}
}

func TestScoreDecodeGuards(t *testing.T) {
	// negative multiplier is treated as 1 (defensive; Validate rejects it for loaded configs)
	neg := Score{Encoding: "bcd", Order: "little", Length: 3, Multiplier: -5}
	if got, err := neg.Decode([]byte{0x34, 0x12, 0x00}); err != nil || got != 1234 {
		t.Fatalf("negative multiplier Decode = %d, err = %v; want 1234, nil", got, err)
	}
	// overflow returns an error rather than silently wrapping
	big := Score{Encoding: "digits", Order: "big", Length: 9, Multiplier: 100}
	if _, err := big.Decode([]byte{9, 9, 9, 9, 9, 9, 9, 9, 9}); err == nil {
		t.Fatal("expected overflow error for 999999999 * 100")
	}
}

func TestConditionEval(t *testing.T) {
	tests := []struct {
		op    string
		value byte
		b     byte
		want  bool
	}{
		{"==", 0x0D, 0x0D, true},
		{"==", 0x0D, 0x00, false},
		{"!=", 0x0D, 0x00, true},
		{"<", 0x10, 0x05, true},
		{"<", 0x10, 0x10, false},
		{">", 0x10, 0x20, true},
		{">", 0x10, 0x10, false},
	}
	for _, tt := range tests {
		c := Condition{Op: tt.op, Value: tt.value}
		if got := c.Eval(tt.b); got != tt.want {
			t.Errorf("(%q value=%#x).Eval(%#x) = %v, want %v", tt.op, tt.value, tt.b, got, tt.want)
		}
	}
}
