// Package config loads the top-level goosebucks config and per-game
// TOML definitions.
package config

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"

	"github.com/BurntSushi/toml"
	"goosebucks/decode"
)

// Condition is one memory comparison; a condition group is satisfied
// when every condition in it is true (AND).
type Condition struct {
	Address uint32 `toml:"address"`
	Op      string `toml:"op"` // "==", "!=", "<", ">"
	Value   byte   `toml:"value"`
}

// Eval reports whether the byte read from Address satisfies the condition.
func (c Condition) Eval(b byte) bool {
	switch c.Op {
	case "==":
		return b == c.Value
	case "!=":
		return b != c.Value
	case "<":
		return b < c.Value
	case ">":
		return b > c.Value
	}
	return false
}

// Score describes where and how the score lives in memory.
type Score struct {
	Address    uint32 `toml:"address"`
	Length     int    `toml:"length"`
	Encoding   string `toml:"encoding"`   // "bcd" | "binary" | "digits"
	Order      string `toml:"order"`      // "little" | "big"
	Multiplier int    `toml:"multiplier"` // scale factor applied after decode (e.g. 10 when game stores score/10)
}

// Decode reads the score from raw memory bytes using this Score's encoding,
// byte order, and multiplier. A zero multiplier (unset) is treated as 1, so
// directly-constructed Scores that skip Validate still decode correctly.
func (s Score) Decode(raw []byte) (uint32, error) {
	v, err := decode.Score(raw, s.Encoding, s.Order)
	if err != nil {
		return 0, err
	}
	m := s.Multiplier
	if m <= 0 {
		m = 1
	}
	scaled := uint64(v) * uint64(m)
	if scaled > math.MaxUint32 {
		return 0, fmt.Errorf("score %d * multiplier %d overflows uint32", v, m)
	}
	return uint32(scaled), nil
}

// Tier maps a score bracket [Min, Max] to a ticket count.
type Tier struct {
	Min     uint32 `toml:"min"`
	Max     uint32 `toml:"max"`
	Tickets int    `toml:"tickets"`
}

// Payout holds the tier table mapping score brackets to ticket counts.
type Payout struct {
	Tiers []Tier `toml:"tiers"`
}

// Game is one game definition loaded from games/*.toml.
type Game struct {
	Name         string      `toml:"name"`
	Match        string      `toml:"match"`
	Score        Score       `toml:"score"`
	PlayingWhen  []Condition `toml:"playing_when"`
	GameOverWhen []Condition `toml:"game_over_when"`
	Payout       Payout      `toml:"payout"`
}

// LoadGames loads and validates every *.toml in dir.
func LoadGames(dir string) ([]Game, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.toml"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no game definitions (*.toml) found in %s", dir)
	}
	var games []Game
	for _, p := range paths {
		var g Game
		if _, err := toml.DecodeFile(p, &g); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if err := g.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		games = append(games, g)
	}
	return games, nil
}

// Validate checks the definition and normalizes it (sorts tiers).
// Tiers must be contiguous starting at 0; scores above the top tier's
// max pay the top tier.
func (g *Game) Validate() error {
	if g.Name == "" {
		return fmt.Errorf("name is required")
	}
	if g.Match == "" {
		return fmt.Errorf("match is required")
	}
	if g.Score.Encoding != "bcd" && g.Score.Encoding != "binary" && g.Score.Encoding != "digits" {
		return fmt.Errorf("score encoding must be \"bcd\", \"binary\", or \"digits\", got %q", g.Score.Encoding)
	}
	maxLen := 4
	if g.Score.Encoding == "digits" {
		maxLen = 9
	}
	if g.Score.Length < 1 || g.Score.Length > maxLen {
		return fmt.Errorf("score length must be 1-%d bytes for %q encoding, got %d", maxLen, g.Score.Encoding, g.Score.Length)
	}
	if g.Score.Order != "little" && g.Score.Order != "big" {
		return fmt.Errorf("score order must be \"little\" or \"big\", got %q", g.Score.Order)
	}
	if g.Score.Multiplier < 0 {
		return fmt.Errorf("score multiplier must be positive, got %d", g.Score.Multiplier)
	}
	if g.Score.Multiplier == 0 {
		g.Score.Multiplier = 1
	}
	maxRaw := maxRawScore(g.Score.Encoding, g.Score.Length)
	if maxRaw*uint64(g.Score.Multiplier) > math.MaxUint32 {
		return fmt.Errorf("score multiplier %d overflows uint32 for %q length %d (max raw value %d)",
			g.Score.Multiplier, g.Score.Encoding, g.Score.Length, maxRaw)
	}
	if len(g.PlayingWhen) == 0 || len(g.GameOverWhen) == 0 {
		return fmt.Errorf("playing_when and game_over_when must each have at least one condition")
	}
	for _, conds := range [][]Condition{g.PlayingWhen, g.GameOverWhen} {
		for _, c := range conds {
			switch c.Op {
			case "==", "!=", "<", ">":
			default:
				return fmt.Errorf("invalid condition op %q", c.Op)
			}
		}
	}
	tiers := g.Payout.Tiers
	if len(tiers) == 0 {
		return fmt.Errorf("at least one payout tier is required")
	}
	sorted := make([]Tier, len(tiers))
	copy(sorted, tiers)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Min < sorted[j].Min })
	if sorted[0].Min != 0 {
		return fmt.Errorf("payout tiers must start at min = 0")
	}
	for i, t := range sorted {
		if t.Max < t.Min {
			return fmt.Errorf("tier min=%d: max %d below min", t.Min, t.Max)
		}
		if t.Tickets < 0 {
			return fmt.Errorf("tier min=%d: negative tickets", t.Min)
		}
		if i > 0 {
			prev := sorted[i-1]
			if prev.Max == math.MaxUint32 {
				return fmt.Errorf("tier min=%d: previous tier already covers up to MaxUint32", t.Min)
			}
			if t.Min != prev.Max+1 {
				return fmt.Errorf("tiers must be contiguous: gap or overlap at min=%d", t.Min)
			}
		}
	}
	g.Payout.Tiers = sorted
	return nil
}

// maxRawScore returns the largest value the given encoding/length can decode
// to, before any multiplier. Length is assumed already validated (binary/bcd
// <= 4, digits <= 9), so the arithmetic stays within uint64.
func maxRawScore(encoding string, length int) uint64 {
	switch encoding {
	case "binary":
		return (uint64(1) << (8 * length)) - 1
	case "bcd":
		n := uint64(1)
		for i := 0; i < 2*length; i++ {
			n *= 10
		}
		return n - 1
	case "digits":
		n := uint64(1)
		for i := 0; i < length; i++ {
			n *= 10
		}
		return n - 1
	}
	return 0
}
