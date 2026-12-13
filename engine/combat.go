package engine

// PlayerRow is where the enemy player (their command ship) counts as being
// for range purposes. Rear means a weapon needs to reach the enemy's back
// line to hit them directly.
//
// PROVISIONAL: this is a placeholder rule, kept in one place so it's easy
// to change once you decide how attacking the opponent should work.
const PlayerRow = RowRear

// targetRow returns which enemy row a target sits in, for range checks.
func (g *Game) targetRow(t Target) Row {
	switch t.Kind {
	case TargetPlayer:
		return PlayerRow
	case TargetShip:
		if s := g.ship(t); s != nil {
			return s.Row
		}
	}
	return RowNone
}

// hit is the damage pipeline. Everything that deals damage (weapons, card
// effects) goes through here, so the rules are the same everywhere:
//
//  1. Shields absorb as much as they can.
//  2. Whatever gets past the shields is reduced by armor (per hit).
//  3. What's left comes off the hull.
//
// Players have no shields or armor (for now): damage comes straight off Life.
// A ship at 0 hull isn't removed here: checkState does that after the
// current step, so every "destroyed" goes through one place.
func (g *Game) hit(t Target, amount int, source InstanceID) []Event {
	if amount <= 0 {
		return nil
	}
	if t.Kind == TargetPlayer {
		g.Players[t.Player].Life -= amount
		return []Event{{Type: EvPlayerHit, Card: source, Target: t, Amount: amount}}
	}
	s := g.ship(t)
	if s == nil {
		return nil // target already gone: the hit "fizzles"
	}

	var evs []Event
	remaining := amount

	if absorbed := min(s.Shield, remaining); absorbed > 0 {
		s.Shield -= absorbed
		remaining -= absorbed
		evs = append(evs, Event{Type: EvShieldHit, Card: source, Target: t, Amount: absorbed})
	}
	if remaining > 0 {
		if blocked := min(s.Armor(), remaining); blocked > 0 {
			remaining -= blocked
			evs = append(evs, Event{Type: EvArmorBlocked, Card: source, Target: t, Amount: blocked})
		}
	}
	if remaining > 0 {
		s.Hull -= remaining
		evs = append(evs, Event{Type: EvHullHit, Card: source, Target: t, Amount: remaining})
	}
	return evs
}
