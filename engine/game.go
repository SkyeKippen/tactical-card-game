package engine

import (
	"errors"
	"fmt"
	"math/rand"
)

const (
	StartingLife     = 20
	StartingHandSize = 3
	MaxCommand       = 10
	MaxShipsPerRow   = 4

	// maxResolutionSteps guards against two cards triggering each other
	// forever. Hitting it means a card design bug, not a player mistake.
	maxResolutionSteps = 1000
)

var (
	ErrGameOver     = errors.New("game is over")
	ErrInfiniteLoop = errors.New("effect resolution did not finish (infinite trigger loop?)")
)

// Game is the complete state of one match.
type Game struct {
	Players [2]*Player
	Cards   map[InstanceID]*CardInstance
	Active  PlayerID // whose turn it is
	Turn    int
	Over    bool
	Winner  PlayerID // valid when Over && !Draw
	Draw    bool

	// Pending is set while the engine is paused waiting for a player to
	// answer a question (see choice.go). Only Choose is allowed until then.
	Pending *Choice

	queue  []queuedEffect
	answer *Target // where the answer to Pending gets written
	nextID InstanceID
	rng    *rand.Rand
}

// queuedEffect is one step waiting in the queue: either an effect to
// resolve, or (when ask is set) a question to put to ctx.Controller, whose
// answer is written into ctx.Chosen for the effects queued behind it.
type queuedEffect struct {
	effect Effect
	ctx    EffectContext
	ask    ChooseFilter
	askIf  *ChooseIf
}

// NewGame sets up a match. decks holds card IDs for each player. The seed
// makes shuffling repeatable: same seed + same actions = same game, which
// is handy for tests and for replaying bug reports.
func NewGame(defs map[string]*CardDef, decks [2][]string, seed int64) (*Game, error) {
	g := &Game{
		Cards: make(map[InstanceID]*CardInstance),
		rng:   rand.New(rand.NewSource(seed)),
	}
	for pid := range g.Players {
		g.Players[pid] = &Player{ID: PlayerID(pid), Life: StartingLife}
		for _, cardID := range decks[pid] {
			def, ok := defs[cardID]
			if !ok {
				return nil, fmt.Errorf("player %d deck: unknown card %q", pid, cardID)
			}
			g.spawn(def, PlayerID(pid), ZoneDeck)
		}
		deck := g.Players[pid].Deck
		g.rng.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
		g.draw(PlayerID(pid), StartingHandSize)
	}
	g.Active = 1 // startTurn flips this to player 0
	g.startTurn()
	g.queue = nil // nothing should trigger during setup
	return g, nil
}

// Apply is the single entry point for changing the game. It checks the
// action, performs it, then resolves everything that follows from it, and
// returns every event in order.
func (g *Game) Apply(a Action) ([]Event, error) {
	if g.Over {
		return nil, ErrGameOver
	}
	if _, answering := a.(Choose); g.Pending != nil && !answering {
		return nil, ErrChoicePending
	}
	if err := a.validate(g); err != nil {
		return nil, err
	}
	return g.settle(a.execute(g))
}

// settle is the core loop:
//
//	events  -> check triggers -> queue effects
//	        -> check state (destroyed ships, game over) -> more events
//	queue   -> resolve the next effect -> more events
//	        -> or, if the next step is a question, pause (see choice.go)
//
// It keeps going until there are no new events and the queue is empty, or
// until it pauses for a choice. A Choose action picks up where it left off,
// because everything still to do is sitting in g.queue.
func (g *Game) settle(pending []Event) ([]Event, error) {
	var log []Event
	for step := 0; ; step++ {
		if step > maxResolutionSteps {
			return log, ErrInfiniteLoop
		}
		for _, ev := range pending {
			log = append(log, ev)
			if !g.Over {
				g.collectTriggers(ev)
			}
		}
		pending = g.checkState()
		if len(pending) > 0 {
			continue
		}
		if g.Over {
			g.queue = nil
			return log, nil
		}
		if len(g.queue) == 0 {
			return log, nil
		}
		next := g.queue[0]
		g.queue = g.queue[1:]
		if next.ask != "" {
			opts := g.choiceOptions(next.ask, next.askIf, next.ctx.Controller)
			if len(opts) == 0 {
				// Nothing legal to pick: the answer stays TargetNone, so
				// effects aimed at "chosen" fizzle. Others still happen.
				pending = nil
				continue
			}
			g.Pending = &Choice{Player: next.ctx.Controller, Source: next.ctx.Source, Filter: next.ask, Options: opts}
			g.answer = next.ctx.Chosen
			return log, nil
		}
		pending = next.effect.Resolve(g, next.ctx)
	}
}

// checkState applies the rules that are always true, after every step:
// ships with no hull left are destroyed, players with no life left lose.
func (g *Game) checkState() []Event {
	var evs []Event
	for _, pid := range []PlayerID{g.Active, g.Active.Opponent()} {
		// Copy first: moving cards changes the Board slice we're looping over.
		board := append([]InstanceID(nil), g.Players[pid].Board...)
		for _, id := range board {
			c := g.Cards[id]
			if c.Hull <= 0 {
				row := c.Row // remembered for "when destroyed" effects with a range
				g.move(id, ZoneDiscard)
				evs = append(evs, Event{Type: EvShipDestroyed, Player: c.Owner, Card: id, Row: row})
			}
		}
	}
	if !g.Over {
		dead0 := g.Players[0].Life <= 0
		dead1 := g.Players[1].Life <= 0
		if dead0 || dead1 {
			g.Over = true
			ev := Event{Type: EvGameOver}
			switch {
			case dead0 && dead1:
				g.Draw = true
				ev.Amount = 1
			case dead0:
				g.Winner = 1
			default:
				g.Winner = 0
			}
			ev.Player = g.Winner
			evs = append(evs, ev)
		}
	}
	return evs
}

// ---- Turn structure -------------------------------------------------------

// startTurn hands the turn to the other player and runs everything that
// happens "at the start of your turn", in this order:
//
//  1. Command refills (and grows by 1, up to MaxCommand).
//  2. Each of their ships: weapons reload, shields regenerate, and any
//     move order ticks down by one turn (arriving if it hits 0).
//  3. They draw a card.
func (g *Game) startTurn() []Event {
	g.Active = g.Active.Opponent()
	g.Turn++
	g.expireEffects()
	p := g.Players[g.Active]
	if p.MaxCommand < MaxCommand {
		p.MaxCommand++
	}
	p.Command = p.MaxCommand

	evs := []Event{{Type: EvTurnStarted, Player: g.Active}}
	for _, id := range p.Board {
		s := g.Cards[id]
		s.JustDeployed = false
		for i := range s.Fired {
			s.Fired[i] = false
		}
		if n := restore(&s.Shield, s.Def.Shield, s.Def.ShieldRegen); n > 0 {
			evs = append(evs, Event{Type: EvShieldsUp, Card: s.ID, Amount: n})
		}
		if s.Moving != nil {
			s.Moving.TurnsLeft--
			if s.Moving.TurnsLeft <= 0 {
				s.Row = s.Moving.To
				s.Moving = nil
				evs = append(evs, Event{Type: EvShipArrived, Player: s.Owner, Card: s.ID, Row: s.Row})
			}
		}
	}
	return append(evs, g.draw(g.Active, 1)...)
}

// ---- State helpers used by actions and effects -----------------------------

func (g *Game) spawn(def *CardDef, owner PlayerID, zone Zone) InstanceID {
	g.nextID++
	c := &CardInstance{ID: g.nextID, Def: def, Owner: owner, Zone: zone}
	g.Cards[c.ID] = c
	p := g.Players[owner]
	*p.zone(zone) = append(*p.zone(zone), c.ID)
	return c.ID
}

func (p *Player) zone(z Zone) *[]InstanceID {
	switch z {
	case ZoneDeck:
		return &p.Deck
	case ZoneHand:
		return &p.Hand
	case ZoneBoard:
		return &p.Board
	default:
		return &p.Discard
	}
}

// move takes a card out of its current zone and puts it on the end of
// another. Leaving the board wipes all of a ship's in-battle state.
func (g *Game) move(id InstanceID, to Zone) {
	c := g.Cards[id]
	p := g.Players[c.Owner]
	from := p.zone(c.Zone)
	for i, x := range *from {
		if x == id {
			*from = append((*from)[:i], (*from)[i+1:]...)
			break
		}
	}
	if c.Zone == ZoneBoard {
		c.Row, c.Moving, c.Fired, c.JustDeployed = RowNone, nil, nil, false
		c.OverchargeUntil, c.DisabledUntil, c.ArmorCut, c.ArmorCutUntil = 0, 0, 0, 0
		c.Hull, c.Shield, c.Supplies = 0, 0, 0
	}
	c.Zone = to
	*p.zone(to) = append(*p.zone(to), id)
}

// deploy puts a ship from hand onto the battlefield at full strength.
func (g *Game) deploy(id InstanceID, row Row) {
	g.move(id, ZoneBoard)
	s := g.Cards[id]
	s.Row = row
	s.Hull = s.Def.Hull
	s.Shield = s.Def.Shield
	s.Supplies = s.Def.Supplies
	s.Fired = make([]bool, len(s.Def.Weapons))
	s.JustDeployed = true
}

// rowCount counts the ships that occupy a row or are on their way to it.
// A ship that's leaving still counts in its old row until it arrives.
func (g *Game) rowCount(pid PlayerID, row Row) int {
	n := 0
	for _, id := range g.Players[pid].Board {
		s := g.Cards[id]
		if s.Row == row || (s.Moving != nil && s.Moving.To == row) {
			n++
		}
	}
	return n
}

func (g *Game) draw(pid PlayerID, n int) []Event {
	var evs []Event
	p := g.Players[pid]
	for i := 0; i < n; i++ {
		if len(p.Deck) == 0 {
			evs = append(evs, g.outOfCards(pid)...)
			continue
		}
		top := p.Deck[len(p.Deck)-1]
		g.move(top, ZoneHand)
		evs = append(evs, Event{Type: EvCardDrawn, Player: pid, Card: top})
	}
	return evs
}

// outOfCards runs once for every card pid should have drawn but couldn't.
//
// RULE HOOK: for now running out of cards does nothing except report it.
// To add a rule later, change only this function, for example:
//
//	fatigue:  p.Fatigue++; return append(evs, g.hit(PlayerTarget(pid), p.Fatigue, 0)...)
//	deck-out: g.Players[pid].Life = 0   (checkState then ends the game)
//
// A card could also react to it with a trigger on EvDeckEmpty.
func (g *Game) outOfCards(pid PlayerID) []Event {
	return []Event{{Type: EvDeckEmpty, Player: pid}}
}

// expireEffects ends every temporary card effect whose last turn has
// passed, on both sides. It runs first thing in a new turn, so an
// overcharged ship is back to its max before its shields regenerate.
func (g *Game) expireEffects() {
	for _, p := range g.Players {
		for _, id := range p.Board {
			s := g.Cards[id]
			if s.OverchargeUntil != 0 && g.Turn > s.OverchargeUntil {
				s.OverchargeUntil = 0
				s.Shield = min(s.Shield, s.Def.Shield)
			}
			if s.DisabledUntil != 0 && g.Turn > s.DisabledUntil {
				s.DisabledUntil = 0
			}
			if s.ArmorCutUntil != 0 && g.Turn > s.ArmorCutUntil {
				s.ArmorCut, s.ArmorCutUntil = 0, 0
			}
		}
	}
}
