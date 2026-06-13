// Package payout maps scores to ticket counts via tier tables.
package payout

import "goosebucks/config"

// Tickets returns the payout for score. Tiers must already be validated
// (sorted, contiguous from 0 — see config.Game.Validate). A score above
// the top tier's max pays the top tier.
func Tickets(tiers []config.Tier, score uint32) int {
	for _, t := range tiers {
		if score >= t.Min && score <= t.Max {
			return t.Tickets
		}
	}
	return tiers[len(tiers)-1].Tickets
}
