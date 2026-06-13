// Package watcher polls the emulator and drives the game-session state
// machine that triggers payouts.
package watcher

import (
	"log"
	"strings"

	"goosebucks/config"
	"goosebucks/decode"
	"goosebucks/payout"
	"goosebucks/retroarch"
)

type State int

const (
	StateNoGame State = iota
	StateIdle
	StatePlaying
	StatePaidOut
)

// scoreReadTries is how many immediate attempts to read the score on the
// game-over edge before giving up and skipping the payout.
const scoreReadTries = 3

func (s State) String() string {
	switch s {
	case StateNoGame:
		return "NoGame"
	case StateIdle:
		return "Idle"
	case StatePlaying:
		return "Playing"
	case StatePaidOut:
		return "PaidOut"
	}
	return "Unknown"
}

// Emulator is the slice of retroarch.Client the watcher needs.
type Emulator interface {
	GetStatus() (retroarch.Status, error)
	ReadMemory(addr uint32, n int) ([]byte, error)
}

// Dispenser receives ticket payouts.
type Dispenser interface {
	Enqueue(tickets int)
}

type Watcher struct {
	games []config.Game
	emu        Emulator
	disp       Dispenser
	state      State
	current    *config.Game
	// loggedUnknown suppresses per-tick logging of the same unmatched ROM.
	loggedUnknown string
}

func New(games []config.Game, emu Emulator, disp Dispenser) *Watcher {
	return &Watcher{games: games, emu: emu, disp: disp, state: StateNoGame}
}

func (w *Watcher) State() State { return w.state }

// Tick runs one poll cycle.
func (w *Watcher) Tick() {
	st, err := w.emu.GetStatus()
	if err != nil {
		w.reset("retroarch unreachable: " + err.Error())
		return
	}
	if st.State == "CONTENTLESS" {
		w.reset("no content loaded")
		return
	}
	game := w.matchGame(st.Content)
	if game == nil {
		if w.loggedUnknown != st.Content {
			log.Printf("no game definition matches loaded content: %s", st.Content)
			w.loggedUnknown = st.Content
		}
		w.reset("unmatched content")
		return
	}
	if w.current == nil || w.current.Name != game.Name {
		w.current = game
		w.state = StateIdle
		log.Printf("watching %s", game.Name)
		w.loggedUnknown = ""
	}

	playing, err := w.evalConditions(game.PlayingWhen)
	if err != nil {
		w.reset("memory read failed: " + err.Error())
		return
	}
	gameOver, err := w.evalConditions(game.GameOverWhen)
	if err != nil {
		w.reset("memory read failed: " + err.Error())
		return
	}

	switch w.state {
	case StateIdle:
		if playing && !gameOver {
			w.state = StatePlaying
			log.Printf("game started: %s", game.Name)
		}
	case StatePlaying:
		if gameOver {
			w.handleGameOver(game)
			w.state = StatePaidOut
		} else if !playing {
			log.Printf("game abandoned without game over: %s", game.Name)
			w.state = StateIdle
		}
	case StatePaidOut:
		if !gameOver {
			w.state = StateIdle
		}
	}
}

func (w *Watcher) reset(reason string) {
	if w.state != StateNoGame {
		log.Printf("resetting watcher: %s", reason)
	}
	w.state = StateNoGame
	w.current = nil
}

func (w *Watcher) matchGame(content string) *config.Game {
	lc := strings.ToLower(content)
	for i := range w.games {
		if strings.Contains(lc, strings.ToLower(w.games[i].Match)) {
			return &w.games[i]
		}
	}
	return nil
}

func (w *Watcher) evalConditions(conds []config.Condition) (bool, error) {
	if len(conds) == 0 {
		return false, nil
	}
	for _, c := range conds {
		b, err := w.emu.ReadMemory(c.Address, 1)
		if err != nil {
			return false, err
		}
		if !c.Eval(b[0]) {
			return false, nil
		}
	}
	return true, nil
}

func (w *Watcher) handleGameOver(game *config.Game) {
	var raw []byte
	var err error
	for i := 0; i < scoreReadTries; i++ {
		raw, err = w.emu.ReadMemory(game.Score.Address, game.Score.Length)
		if err == nil {
			break
		}
	}
	if err != nil {
		log.Printf("ERROR: could not read score for %s, skipping payout: %v", game.Name, err)
		return
	}
	score, err := decode.Score(raw, game.Score.Encoding, game.Score.Order)
	if err != nil {
		log.Printf("ERROR: could not decode score for %s, skipping payout: %v", game.Name, err)
		return
	}
	tickets := payout.Tickets(game.Payout.Tiers, score)
	log.Printf("game over: %s score=%d -> %d ticket(s)", game.Name, score, tickets)
	w.disp.Enqueue(tickets)
}
