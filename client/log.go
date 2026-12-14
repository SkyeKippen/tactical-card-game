package client

import (
	"fmt"

	"cardgame/engine"
)

// describe turns an event into a short line for the combat log, from my
// side of the table ("You", "Enemy"). Lines that aren't worth showing
// come back empty.
func (m *Model) describe(ev engine.Event) string {
	g := m.G
	who := func(p engine.PlayerID) string {
		if p == m.Me {
			return "You"
		}
		return "Enemy"
	}
	card := func(id engine.InstanceID) string {
		if c, ok := g.Cards[id]; ok {
			return c.Def.Name
		}
		return "a ship"
	}
	target := func(t engine.Target) string {
		switch t.Kind {
		case engine.TargetPlayer:
			if t.Player == m.Me {
				return "your Admiral"
			}
			return "the enemy Admiral"
		case engine.TargetShip:
			return card(t.Card)
		}
		return "nothing"
	}
	switch ev.Type {
	case engine.EvTurnStarted:
		if ev.Player == m.Me {
			return "— Your turn —"
		}
		return "— Enemy turn —"
	case engine.EvCardDrawn:
		if c, ok := g.Cards[ev.Card]; ok && ev.Player == m.Me {
			return "You draw " + c.Def.Name
		}
		return ""
	case engine.EvDeckEmpty:
		return who(ev.Player) + ": deck empty"
	case engine.EvCardPlayed:
		if ev.Row != engine.RowNone {
			return fmt.Sprintf("%s deploy %s to %s", who(ev.Player), card(ev.Card), rowWord(ev.Row))
		}
		return fmt.Sprintf("%s play %s", who(ev.Player), card(ev.Card))
	case engine.EvChoiceMade:
		return fmt.Sprintf("%s target %s", who(ev.Player), target(ev.Target))
	case engine.EvWeaponFired:
		name := "a weapon"
		if c, ok := g.Cards[ev.Card]; ok && ev.Weapon < len(c.Def.Weapons) {
			name = c.Def.Weapons[ev.Weapon].Name
		}
		return fmt.Sprintf("%s fires %s at %s", card(ev.Card), name, target(ev.Target))
	case engine.EvSuppliesSpent:
		return fmt.Sprintf("   %s: %d supplies spent", target(ev.Target), ev.Amount)
	case engine.EvOvercharged:
		return fmt.Sprintf("   %s: shields overcharged to %d", target(ev.Target), ev.Amount)
	case engine.EvDisabled:
		return fmt.Sprintf("   %s is disabled", target(ev.Target))
	case engine.EvArmorReduced:
		return fmt.Sprintf("   %s: armor cut to %d", target(ev.Target), ev.Amount)
	case engine.EvIntercepted:
		whose := "the enemy"
		if ev.Player == m.Me {
			whose = "your"
		}
		return fmt.Sprintf("   shot down by %s %s!", whose, card(ev.Card))
	case engine.EvShieldHit:
		return fmt.Sprintf("   %s: shields absorb %d", target(ev.Target), ev.Amount)
	case engine.EvArmorBlocked:
		return fmt.Sprintf("   %s: armor blocks %d", target(ev.Target), ev.Amount)
	case engine.EvHullHit:
		return fmt.Sprintf("   %s: %d hull damage", target(ev.Target), ev.Amount)
	case engine.EvPlayerHit:
		return fmt.Sprintf("   %s takes %d damage", target(ev.Target), ev.Amount)
	case engine.EvLifeGained:
		return fmt.Sprintf("%s gain %d life", who(ev.Player), ev.Amount)
	case engine.EvResupplied, engine.EvShieldsUp:
		return "" // routine start-of-turn upkeep: too noisy for the log
	case engine.EvMoveOrdered:
		return fmt.Sprintf("%s heads for %s (%d turn)", card(ev.Card), rowWord(ev.Row), ev.Amount)
	case engine.EvShipArrived:
		return fmt.Sprintf("%s arrives in %s", card(ev.Card), rowWord(ev.Row))
	case engine.EvShipDestroyed:
		if ev.Player == m.Me {
			return fmt.Sprintf("Your %s is destroyed", card(ev.Card))
		}
		return fmt.Sprintf("Enemy %s is destroyed", card(ev.Card))
	case engine.EvGameOver:
		if ev.Amount == 1 {
			return "Both fleets fall: a draw"
		}
		if ev.Player == m.Me {
			return "Victory!"
		}
		return "Defeat."
	}
	return ""
}
