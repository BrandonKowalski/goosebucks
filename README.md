# Goosebucks

Watches RetroArch game memory and dispenses tickets from the
[ticket machine](../ticket-machine) when a game ends, based on the
final score.

## Setup

1. In `retroarch.cfg` on the gaming machine, set
   `network_cmd_enable = "true"` (UDP port 55355).
2. Use a core that supports memory reads. For Game Boy, **Gambatte** is
   confirmed working for Tetris (it exposes both WRAM and the HRAM game-state
   byte via `READ_CORE_MEMORY`); SameBoy also works.
3. Edit `goosebucks.toml` — point `ticket_machine_url` at the ticket
   machine Pi.
4. `go build && ./goosebucks`

## Testing locally

Three ways, from least to most realistic:

1. **Unit + integration tests** — `go test -race ./...`. Covers all logic plus
   an end-to-end test wiring the real UDP client, watcher, and dispenser
   through in-process fakes.

2. **Against real RetroArch, no ticket machine** — RetroArch runs on macOS and
   Linux. Set `network_cmd_enable = "true"` in `retroarch.cfg`, load Tetris
   with the Gambatte core, then:

       go build && ./goosebucks -dry-run -verbose

   `-dry-run` logs `DRY RUN: would dispense N ticket(s)` instead of POSTing, so
   no ticket machine is needed. `-verbose` logs the watched memory live
   (`[Game Name] playing=… gameover=… score=N raw=…`) whenever it changes — this is also
   how you confirm a game config's addresses are correct against the running
   game.

3. **Against the real ticket machine** — drop `-dry-run` and point
   `ticket_machine_url` at the machine.

Both toggles also have config equivalents (`dry_run`, `verbose` in
`goosebucks.toml`); the flags override the config when passed.

## Adding a game

Drop a TOML file in `games/`. See `games/tetris-gb.toml`: memory
conditions for "playing" and "game over", score location/encoding, and
a tier table mapping score brackets to tickets. Find addresses on
https://datacrystal.tcrf.net or via RetroAchievements memory notes.

Design doc: `docs/superpowers/specs/2026-06-12-goosebucks-design.md`
