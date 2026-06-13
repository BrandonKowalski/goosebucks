// Package watcher polls the emulator and drives the game-session state
// machine that triggers payouts.
package watcher

import (
	"fmt"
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
	games   []config.Game
	emu     Emulator
	disp    Dispenser
	state   State
	current *config.Game
	// loggedUnknown suppresses per-tick logging of the same unmatched ROM.
	loggedUnknown string
	verbose       bool
	lastVerbose   string
}

// Option configures a Watcher.
type Option func(*Watcher)

// WithVerbose logs a live snapshot of the watched memory (conditions and
// decoded score) whenever it changes. Useful for watching a game and for
// validating that a game config's addresses are correct.
func WithVerbose() Option {
	return func(w *Watcher) { w.verbose = true }
}

func New(games []config.Game, emu Emulator, disp Dispenser, opts ...Option) *Watcher {
	w := &Watcher{games: games, emu: emu, disp: disp, state: StateNoGame}
	for _, o := range opts {
		o(w)
	}
	return w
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
		w.lastVerbose = ""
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

	if w.verbose {
		w.logSnapshot(game, playing, gameOver)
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
	w.lastVerbose = ""
}

// logSnapshot logs the current condition state and decoded score, but only
// when the snapshot differs from the last one logged (avoids per-tick spam).
func (w *Watcher) logSnapshot(game *config.Game, playing, gameOver bool) {
	var scorePart string
	raw, err := w.emu.ReadMemory(game.Score.Address, game.Score.Length)
	switch {
	case err != nil:
		scorePart = fmt.Sprintf("score=? (read error: %v)", err)
	default:
		if score, derr := decode.Score(raw, game.Score.Encoding, game.Score.Order); derr != nil {
			scorePart = fmt.Sprintf("score=? raw=% x (decode error: %v)", raw, derr)
		} else {
			scorePart = fmt.Sprintf("score=%d raw=% x", score, raw)
		}
	}
	msg := fmt.Sprintf("[%s] playing=%v gameover=%v %s", game.Name, playing, gameOver, scorePart)
	if msg != w.lastVerbose {
		log.Print(msg)
		w.lastVerbose = msg
	}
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
