package engine

// TriggerType is what a card is listening for.
type TriggerType string

const (
	TrigPlayed           TriggerType = "Played"           // this card was played
	TrigDestroyed        TriggerType = "Destroyed"        // this ship was destroyed
	TrigAnyShipDestroyed TriggerType = "AnyShipDestroyed" // another ship was destroyed while this is deployed
	TrigTurnStart        TriggerType = "TurnStart"        // its owner's turn started while this is deployed
	TrigArrived          TriggerType = "Arrived"          // this ship finished moving to a new row
)

// A triggerMatcher decides whether an event sets off a trigger on a card.
// Adding a new trigger type = adding one entry here. Nothing else changes.
type triggerMatcher func(g *Game, self *CardInstance, ev Event) bool

var triggerMatchers = map[TriggerType]triggerMatcher{
	TrigPlayed: func(g *Game, self *CardInstance, ev Event) bool {
		return ev.Type == EvCardPlayed && ev.Card == self.ID
	},
	TrigDestroyed: func(g *Game, self *CardInstance, ev Event) bool {
		return ev.Type == EvShipDestroyed && ev.Card == self.ID
	},
	TrigAnyShipDestroyed: func(g *Game, self *CardInstance, ev Event) bool {
		return ev.Type == EvShipDestroyed && ev.Card != self.ID && self.Zone == ZoneBoard
	},
	TrigTurnStart: func(g *Game, self *CardInstance, ev Event) bool {
		return ev.Type == EvTurnStarted && ev.Player == self.Owner && self.Zone == ZoneBoard
	},
	TrigArrived: func(g *Game, self *CardInstance, ev Event) bool {
		return ev.Type == EvShipArrived && ev.Card == self.ID
	},
}

// collectTriggers checks every card that could care about ev and queues
// the effects of every trigger that matches.
//
// Who gets checked: everything deployed on both sides (active player
// first, so the order is always the same), plus the card the event is
// about, which may already have left the board (a destroyed ship, an
// order going to the discard pile).
func (g *Game) collectTriggers(ev Event) {
	var candidates []InstanceID
	for _, pid := range []PlayerID{g.Active, g.Active.Opponent()} {
		candidates = append(candidates, g.Players[pid].Board...)
	}
	if ev.Card != 0 && !contains(candidates, ev.Card) {
		candidates = append(candidates, ev.Card)
	}

	for _, id := range candidates {
		card := g.Cards[id]
		for _, trig := range card.Def.Triggers {
			if !triggerMatchers[trig.On](g, card, ev) {
				continue
			}
			ctx := EffectContext{Source: card.ID, Controller: card.Owner, Cause: ev}
			if trig.Choose != "" {
				// One shared answer for every effect of this activation, so
				// "restore supplies and shields to a ship" hits the same ship.
				ctx.Chosen = new(Target)
				g.queue = append(g.queue, queuedEffect{ctx: ctx, ask: trig.Choose, askIf: trig.ChooseIf})
			}
			for _, eff := range trig.compiled {
				g.queue = append(g.queue, queuedEffect{effect: eff, ctx: ctx})
			}
		}
	}
}

func contains(ids []InstanceID, id InstanceID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}
