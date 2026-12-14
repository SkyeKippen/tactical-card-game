package engine

import (
	"errors"
	"fmt"
)

// ---- Pause-and-ask ---------------------------------------------------------
//
// Some effects need a decision from a player partway through resolving,
// like "deal 4 damage to a target of your choice". Instead of the caller
// guessing the answer up front, the engine stops and asks:
//
//  1. A trigger with a "choose" filter fires. Its effects are queued behind
//     an "ask" step.
//  2. When settle reaches the ask step it works out the legal options,
//     sets Game.Pending, and returns early with the events so far.
//  3. The caller shows Pending to the right player. That player answers
//     with a Choose action (the only action allowed while paused).
//  4. The answer is stored, settle carries on from exactly where it
//     stopped, and the trigger's effects use the answer as "chosen".
//
// The whole question lives inside the Game (no callbacks, no goroutines),
// so the later network server can send Pending to a client, wait as long as
// it likes, and feed the reply back in as a normal action.

// ChooseFilter says which targets a choice may pick from. It is written as
// "choose" on a trigger in the card file:
//
//	{"on": "Played", "choose": "enemy_ship", "effects": [... "target": "chosen" ...]}
type ChooseFilter string

const (
	ChooseAny          ChooseFilter = "any"           // any ship or either player
	ChooseShip         ChooseFilter = "ship"          // any deployed ship
	ChooseEnemy        ChooseFilter = "enemy"         // an enemy ship or the enemy player
	ChooseEnemyShip    ChooseFilter = "enemy_ship"    // an enemy ship
	ChooseFriendlyShip ChooseFilter = "friendly_ship" // one of your own ships
	ChooseFriendly     ChooseFilter = "friendly"      // one of your own ships or yourself
)

var chooseFilters = map[ChooseFilter]bool{
	ChooseAny: true, ChooseShip: true, ChooseEnemy: true,
	ChooseEnemyShip: true, ChooseFriendlyShip: true, ChooseFriendly: true,
}

// Choice is a question the engine is waiting on.
type Choice struct {
	Player  PlayerID     `json:"player"`  // who has to answer (not always the active player)
	Source  InstanceID   `json:"source"`  // the card that's asking
	Filter  ChooseFilter `json:"filter"`  // what kind of thing is being picked
	Options []Target     `json:"options"` // the legal answers; Choose picks one by index
}

var (
	ErrChoicePending   = errors.New("a choice has to be made first")
	ErrNoChoicePending = errors.New("there's nothing to choose right now")
	ErrNotYourChoice   = errors.New("that choice belongs to the other player")
	ErrBadChoice       = errors.New("that isn't one of the options")
	ErrNoTargets       = errors.New("this card has nothing it can target right now")
)

// Choose answers Game.Pending by picking Options[Option].
type Choose struct {
	Player PlayerID
	Option int
}

func (a Choose) validate(g *Game) error {
	if g.Pending == nil {
		return ErrNoChoicePending
	}
	if a.Player != g.Pending.Player {
		return ErrNotYourChoice
	}
	if a.Option < 0 || a.Option >= len(g.Pending.Options) {
		return ErrBadChoice
	}
	return nil
}

func (a Choose) execute(g *Game) []Event {
	picked := g.Pending.Options[a.Option]
	*g.answer = picked
	ev := Event{Type: EvChoiceMade, Player: a.Player, Card: g.Pending.Source, Target: picked}
	g.Pending, g.answer = nil, nil
	return []Event{ev}
}

// choiceOptions lists every legal answer for filter, from chooser's point
// of view. The order is fixed (enemy player, enemy ships, own player, own
// ships, leaving out whatever the filter doesn't allow) so option numbers are the same for every client.
func (g *Game) choiceOptions(filter ChooseFilter, chooser PlayerID) []Target {
	enemy := chooser.Opponent()
	var players, enemyShips, ownShips, self bool
	switch filter {
	case ChooseAny:
		players, enemyShips, ownShips = true, true, true
	case ChooseShip:
		enemyShips, ownShips = true, true
	case ChooseEnemy:
		enemyShips = true
	case ChooseEnemyShip:
		enemyShips = true
	case ChooseFriendlyShip:
		ownShips = true
	case ChooseFriendly:
		self, ownShips = true, true
	}
	var out []Target
	if (players || filter == ChooseEnemy) && g.AdmiralExposed(enemy) {
		out = append(out, PlayerTarget(enemy)) // screened while they have ships
	}
	if enemyShips {
		out = append(out, shipTargets(g.Players[enemy].Board)...)
	}
	if players || self {
		out = append(out, PlayerTarget(chooser))
	}
	if ownShips {
		out = append(out, shipTargets(g.Players[chooser].Board)...)
	}
	return out
}

func checkChooseFilter(f ChooseFilter) error {
	if !chooseFilters[f] {
		return fmt.Errorf("unknown choose filter %q", f)
	}
	return nil
}
