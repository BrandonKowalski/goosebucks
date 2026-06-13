# Goosebucks

Watches RetroArch game memory and dispenses tickets from the
[ticket machine](../ticket-machine) when a game ends, based on the
final score.

## Setup

1. In `retroarch.cfg` on the gaming machine, set
   `network_cmd_enable = "true"` (UDP port 55355).
2. Use a core that supports memory reads (SameBoy or Gambatte for
   Game Boy).
3. Edit `goosebucks.toml` — point `ticket_machine_url` at the ticket
   machine Pi.
4. `go build && ./goosebucks`

## Adding a game

Drop a TOML file in `games/`. See `games/tetris-gb.toml`: memory
conditions for "playing" and "game over", score location/encoding, and
a tier table mapping score brackets to tickets. Find addresses on
https://datacrystal.tcrf.net or via RetroAchievements memory notes.

Design doc: `docs/superpowers/specs/2026-06-12-goosebucks-design.md`
