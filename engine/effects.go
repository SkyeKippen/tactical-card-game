package engine

import "fmt"

// EffectSpec is how an effect is written in a card file:
//
//	{"type": "DealDamage", "amount": 2, "target": "enemy_ships"}
type EffectSpec struct {
	Type   string `json:"type"`
	Amount int    `json:"amount,omitempty"`
	Target string `json:"target,omitempty"`
	// Range, if set, keeps only enemy ships within this distance of the
	// card's own ship (where it was, for a "when destroyed" effect).
	Range int `json:"range,omitempty"`
}

// EffectContext is everything an effect needs to know about why it's
// resolving: which card it came from, who controls it, the event that set
// it off, and (if its trigger asked a question) the answer.
type EffectContext struct {
	Source     InstanceID
	Controller PlayerID
	Cause      Event
	Chosen     *Target // nil unless the trigger has a "choose" filter
}

// Effect is one building block of card behaviour. Resolve changes the game
// state and reports what happened as events. It must not run other effects
// directly: anything that follows on happens through triggers.
type Effect interface {
	Resolve(g *Game, ctx EffectContext) []Event
}

type effectBuilder func(spec EffectSpec) (Effect, error)

// effectRegistry maps the "type" in card files to Go code.
// Adding a new kind of effect = one struct + one entry here.
var effectRegistry = map[string]effectBuilder{
	"DealDamage": func(s EffectSpec) (Effect, error) {
		if err := needAmountAndTarget(s); err != nil {
			return nil, err
		}
		if s.Range < 0 || (s.Range > 0 && s.Target != "enemy_ships" && s.Target != "chosen") {
			return nil, fmt.Errorf("DealDamage: range only works with enemy_ships or chosen")
		}
		return dealDamage{amount: s.Amount, target: s.Target, rng: s.Range}, nil
	},
	"Draw": func(s EffectSpec) (Effect, error) {
		if s.Amount <= 0 {
			return nil, fmt.Errorf("Draw needs amount > 0")
		}
		return draw{amount: s.Amount}, nil
	},
	"GainLife": func(s EffectSpec) (Effect, error) {
		if s.Amount <= 0 {
			return nil, fmt.Errorf("GainLife needs amount > 0")
		}
		return gainLife{amount: s.Amount}, nil
	},
	"Resupply": func(s EffectSpec) (Effect, error) {
		if err := needAmountAndTarget(s); err != nil {
			return nil, err
		}
		return resupply{amount: s.Amount, target: s.Target}, nil
	},
	"RestoreShields": func(s EffectSpec) (Effect, error) {
		if err := needAmountAndTarget(s); err != nil {
			return nil, err
		}
		return restoreShields{amount: s.Amount, target: s.Target}, nil
	},
}

// BuildEffect turns a spec from a card file into a runnable Effect.
func BuildEffect(spec EffectSpec) (Effect, error) {
	build, ok := effectRegistry[spec.Type]
	if !ok {
		return nil, fmt.Errorf("unknown effect type %q", spec.Type)
	}
	return build(spec)
}

func needAmountAndTarget(s EffectSpec) error {
	if s.Amount <= 0 {
		return fmt.Errorf("%s needs amount > 0", s.Type)
	}
	if !targetWords[s.Target] {
		return fmt.Errorf("%s: unknown target %q", s.Type, s.Target)
	}
	return nil
}

// ---- Targeting ------------------------------------------------------------

// Target words a card file may use:
//
//	chosen          what the player picked (needs "choose" on the trigger)
//	enemy_player    the controller's opponent
//	self_player     the controller
//	self            the card itself
//	friendly_ships  every ship the controller has deployed
//	enemy_ships     every ship the opponent has deployed
var targetWords = map[string]bool{
	"chosen": true, "enemy_player": true, "self_player": true, "self": true,
	"friendly_ships": true, "enemy_ships": true,
}

// resolveTargets turns a target word into concrete targets at the moment
// the effect resolves. Ship lists are copied, so an effect that destroys
// ships can't disturb the loop that's applying it.
func resolveTargets(g *Game, word string, ctx EffectContext) []Target {
	switch word {
	case "chosen":
		if ctx.Chosen == nil || ctx.Chosen.Kind == TargetNone {
			return nil // nothing was picked: fizzle
		}
		return []Target{*ctx.Chosen}
	case "enemy_player":
		return []Target{PlayerTarget(ctx.Controller.Opponent())}
	case "self_player":
		return []Target{PlayerTarget(ctx.Controller)}
	case "self":
		return []Target{ShipTarget(ctx.Source)}
	case "friendly_ships":
		return shipTargets(g.Players[ctx.Controller].Board)
	case "enemy_ships":
		return shipTargets(g.Players[ctx.Controller.Opponent()].Board)
	}
	return nil
}

func shipTargets(ids []InstanceID) []Target {
	out := make([]Target, len(ids))
	for i, id := range ids {
		out[i] = ShipTarget(id)
	}
	return out
}

// ship returns the deployed ship a target points at, or nil if the target
// isn't a ship or the ship is gone. Effects use this to "fizzle" quietly.
func (g *Game) ship(t Target) *CardInstance {
	if t.Kind != TargetShip {
		return nil
	}
	c, ok := g.Cards[t.Card]
	if !ok || c.Zone != ZoneBoard {
		return nil
	}
	return c
}

// sourceRow is the row of the card an effect comes from: where its ship
// is, or where it was if this effect was set off by its destruction.
// RowNone for orders.
func sourceRow(g *Game, ctx EffectContext) Row {
	if s := g.ship(ShipTarget(ctx.Source)); s != nil {
		return s.Row
	}
	if ctx.Cause.Type == EvShipDestroyed && ctx.Cause.Card == ctx.Source {
		return ctx.Cause.Row
	}
	return RowNone
}

// withinRange reports whether target t is an enemy ship at most rng away
// from the effect's source ship.
func withinRange(g *Game, ctx EffectContext, t Target, rng int) bool {
	from := sourceRow(g, ctx)
	s := g.ship(t)
	if from == RowNone || s == nil || s.Owner == ctx.Controller {
		return false
	}
	return Distance(from, s.Row) <= rng
}

// ---- Effects --------------------------------------------------------------

// dealDamage goes through the same shield -> armor -> hull pipeline as
// weapon fire, so "deal 3 damage" means the same thing everywhere.
type dealDamage struct {
	amount int
	target string
	rng    int // 0 = any distance
}

func (e dealDamage) Resolve(g *Game, ctx EffectContext) []Event {
	var evs []Event
	for _, t := range resolveTargets(g, e.target, ctx) {
		if e.rng > 0 && !withinRange(g, ctx, t, e.rng) {
			continue
		}
		evs = append(evs, g.hit(t, e.amount, ctx.Source)...)
	}
	return evs
}

type draw struct{ amount int }

func (e draw) Resolve(g *Game, ctx EffectContext) []Event {
	return g.draw(ctx.Controller, e.amount)
}

type gainLife struct{ amount int }

func (e gainLife) Resolve(g *Game, ctx EffectContext) []Event {
	g.Players[ctx.Controller].Life += e.amount
	return []Event{{Type: EvLifeGained, Player: ctx.Controller, Amount: e.amount}}
}

type resupply struct {
	amount int
	target string
}

func (e resupply) Resolve(g *Game, ctx EffectContext) []Event {
	var evs []Event
	for _, t := range resolveTargets(g, e.target, ctx) {
		if s := g.ship(t); s != nil {
			if n := restore(&s.Supplies, s.Def.Supplies, e.amount); n > 0 {
				evs = append(evs, Event{Type: EvResupplied, Card: s.ID, Amount: n})
			}
		}
	}
	return evs
}

type restoreShields struct {
	amount int
	target string
}

func (e restoreShields) Resolve(g *Game, ctx EffectContext) []Event {
	var evs []Event
	for _, t := range resolveTargets(g, e.target, ctx) {
		if s := g.ship(t); s != nil {
			if n := restore(&s.Shield, s.Def.Shield, e.amount); n > 0 {
				evs = append(evs, Event{Type: EvShieldsUp, Card: s.ID, Amount: n})
			}
		}
	}
	return evs
}

// restore adds up to amount to *v without passing max, and returns how
// much was actually added.
func restore(v *int, max, amount int) int {
	before := *v
	*v += amount
	if *v > max {
		*v = max
	}
	return *v - before
}
