package engine

// PlayerRow is where the enemy player (their command ship) counts as being
// for range purposes. Rear means a weapon needs to reach the enemy's back
// line to hit them directly.
//
// PROVISIONAL: this is a placeholder rule, kept in one place so it's easy
// to change once you decide how attacking the opponent should work.
const PlayerRow = RowRear

// AdmiralExposed reports whether a player (their Admiral) can be attacked:
// only once they have no ships left on the field. Until then their fleet
// screens them.
func (g *Game) AdmiralExposed(pid PlayerID) bool { return len(g.Players[pid].Board) == 0 }

// RangeBonus is added to the max range of every weapon on ship s.
//
// "Closing the gap": a ship in its Close row gets +1 max range while the
// enemy's Close row is empty (no ship sits in it; one still on its way
// in doesn't count yet), so short-range ships can reach the enemy's Mid
// row.
func (g *Game) RangeBonus(s *CardInstance) int {
	if s.Row != RowClose {
		return 0
	}
	for _, id := range g.Players[s.Owner.Opponent()].Board {
		if g.Cards[id].Row == RowClose {
			return 0
		}
	}
	return 1
}

// WeaponReaches reports whether weapon w of ship s can hit something at
// distance d right now, counting RangeBonus.
func (g *Game) WeaponReaches(s *CardInstance, w int, d int) bool {
	wd := s.Def.Weapons[w]
	return d >= wd.MinRange && d <= wd.MaxRange+g.RangeBonus(s)
}

// intercept rolls for the defender's interceptors against one incoming
// interceptable shot, and returns the ship that stopped it (0 = it gets
// through). Every ship with an Intercept chance on the field (any row,
// moving or just deployed) rolls on its own, so they stack: two 25%
// corvettes stop 1-0.75² ≈ 44% of missiles, four stop ≈ 68%, and a
// missile always has some chance to get through.
func (g *Game) intercept(defender PlayerID) InstanceID {
	for _, id := range g.Players[defender].Board {
		s := g.Cards[id]
		if s.Disabled() {
			continue // an EMP'd ship can't shoot anything down
		}
		if pct := s.Def.Intercept; pct > 0 && g.rng.Intn(100) < pct {
			return id
		}
	}
	return 0
}

// InterceptChance is the chance (0..1) that one interceptable shot at
// pid's side gets stopped, for showing to players.
func (g *Game) InterceptChance(pid PlayerID) float64 {
	through := 1.0
	for _, id := range g.Players[pid].Board {
		if s := g.Cards[id]; !s.Disabled() {
			through *= 1 - float64(s.Def.Intercept)/100
		}
	}
	return 1 - through
}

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
