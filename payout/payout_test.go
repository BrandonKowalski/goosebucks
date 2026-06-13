package payout

import (
	"testing"

	"goosebucks/config"
)

func TestTickets(t *testing.T) {
	tiers := []config.Tier{
		{Min: 0, Max: 999, Tickets: 1},
		{Min: 1000, Max: 4999, Tickets: 5},
		{Min: 5000, Max: 19999, Tickets: 12},
	}
	tests := []struct {
		score uint32
		want  int
	}{
		{0, 1},
		{999, 1},      // upper boundary of tier 1
		{1000, 5},     // lower boundary of tier 2
		{4999, 5},
		{5000, 12},
		{19999, 12},
		{20000, 12},   // above top tier -> top tier acts as cap
		{4294967295, 12},
	}
	for _, tt := range tests {
		if got := Tickets(tiers, tt.score); got != tt.want {
			t.Errorf("Tickets(score=%d) = %d, want %d", tt.score, got, tt.want)
		}
	}
}
