// Package textui draws the game as plain text and turns typed commands into
// engine actions. The hotseat program (cmd/hotseat) uses it today; the
// terminal clients in milestone 3 can reuse the drawing and parsing.
package textui

import (
	"fmt"
	"io"
	"strings"

	"cardgame/engine"
)

// PlayerName is how players are shown: PlayerID 0 is "Player 1".
func PlayerName(p engine.PlayerID) string { return fmt.Sprintf("Player %d", p+1) }

// CardName is a card's name plus its id, e.g. "Strike Frigate #7". The id is
// what you type to refer to a ship.
func CardName(g *engine.Game, id engine.InstanceID) string {
	c, ok := g.Cards[id]
	if !ok {
		return fmt.Sprintf("#%d", id)
	}
	return fmt.Sprintf("%s #%d", c.Def.Name, id)
}

// TargetName describes a target in words.
func TargetName(g *engine.Game, t engine.Target) string {
	switch t.Kind {
	case engine.TargetPlayer:
		return PlayerName(t.Player)
	case engine.TargetShip:
		return CardName(g, t.Card)
	}
	return "nothing"
}

// Board draws the whole table from the point of view of the active player:
// the opponent's fleet on top, the active player's fleet below, both with
// their Close row nearest the front line in the middle.
func Board(w io.Writer, g *engine.Game) {
	me := g.Active
	them := me.Opponent()

	fmt.Fprintf(w, "\n══════ Turn %d · %s to act ══════\n", g.Turn, PlayerName(me))
	playerLine(w, g, them)
	for _, r := range []engine.Row{engine.RowRear, engine.RowMid, engine.RowClose} {
		rowLines(w, g, them, r)
	}
	fmt.Fprintln(w, "        ┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄ front line ┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄")
	for _, r := range []engine.Row{engine.RowClose, engine.RowMid, engine.RowRear} {
		rowLines(w, g, me, r)
	}
	playerLine(w, g, me)

	fmt.Fprintf(w, "\n%s's hand:\n", PlayerName(me))
	Hand(w, g, me)
}

func playerLine(w io.Writer, g *engine.Game, pid engine.PlayerID) {
	p := g.Players[pid]
	fmt.Fprintf(w, "%-9s Life %-3d Command %d/%d   Hand %d  Deck %d  Discard %d\n",
		PlayerName(pid), p.Life, p.Command, p.MaxCommand, len(p.Hand), len(p.Deck), len(p.Discard))
}

func rowLines(w io.Writer, g *engine.Game, pid engine.PlayerID, row engine.Row) {
	label := fmt.Sprintf("  %-5s │ ", row)
	blank := "        │ "
	var ships []*engine.CardInstance
	for _, id := range g.Players[pid].Board {
		if s := g.Cards[id]; s.Row == row {
			ships = append(ships, s)
		}
	}
	if len(ships) == 0 {
		fmt.Fprintln(w, label+"·")
		return
	}
	for i, s := range ships {
		if i > 0 {
			label = blank
		}
		fmt.Fprintln(w, label+shipSummary(s))
		if ws := weaponList(s); ws != "" {
			fmt.Fprintln(w, blank+"    "+ws)
		}
	}
}

// shipSummary is one line of current ship stats and status.
func shipSummary(s *engine.CardInstance) string {
	d := s.Def
	var b strings.Builder
	fmt.Fprintf(&b, "#%-3d %-20s hull %d/%d  armor %d  shield %d/%d", s.ID, d.Name, s.Hull, d.Hull, s.Armor(), s.Shield, d.Shield)
	if d.ShieldRegen > 0 {
		fmt.Fprintf(&b, " (+%d)", d.ShieldRegen)
	}
	fmt.Fprintf(&b, "  supplies %d/%d", s.Supplies, d.Supplies)
	if s.JustDeployed {
		b.WriteString("  [just deployed]")
	}
	if s.Moving != nil {
		fmt.Fprintf(&b, "  [→ %s in %d]", s.Moving.To, s.Moving.TurnsLeft)
	}
	return b.String()
}

// weaponList shows a ship's weapons, numbered the way "fire" expects.
func weaponList(s *engine.CardInstance) string {
	var parts []string
	for i, wd := range s.Def.Weapons {
		p := fmt.Sprintf("%d) %s", i+1, weaponStats(wd))
		if i < len(s.Fired) && s.Fired[i] {
			p += " [fired]"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, "   ")
}

func weaponStats(w engine.WeaponDef) string {
	s := fmt.Sprintf("%s %d dmg, range %d-%d", w.Name, w.Damage, w.MinRange, w.MaxRange)
	if w.SupplyCost > 0 {
		s += fmt.Sprintf(", %d sup", w.SupplyCost)
	}
	return s
}

// Hand lists a player's hand, numbered the way "play" expects.
func Hand(w io.Writer, g *engine.Game, pid engine.PlayerID) {
	p := g.Players[pid]
	if len(p.Hand) == 0 {
		fmt.Fprintln(w, "  (empty)")
		return
	}
	for i, id := range p.Hand {
		d := g.Cards[id].Def
		mark := " "
		if d.Cost > p.Command {
			mark = "x" // can't afford it this turn
		}
		fmt.Fprintf(w, " %s[%d] %-20s %2d cmd  %-5s  %s\n", mark, i+1, d.Name, d.Cost, d.Type, cardBrief(d))
	}
}

func cardBrief(d *engine.CardDef) string {
	if d.Type != engine.TypeShip {
		return d.Text
	}
	s := fmt.Sprintf("hull %d, armor %d, shield %d, supplies %d", d.Hull, d.Armor, d.Shield, d.Supplies)
	for _, w := range d.Weapons {
		s += " | " + weaponStats(w)
	}
	return s
}

// CardInfo prints everything about one card.
func CardInfo(w io.Writer, g *engine.Game, id engine.InstanceID) {
	c := g.Cards[id]
	d := c.Def
	fmt.Fprintf(w, "%s  (%s, cost %d, owned by %s, in %s)\n", CardName(g, id), d.Type, d.Cost, PlayerName(c.Owner), c.Zone)
	if d.Text != "" {
		fmt.Fprintf(w, "  %s\n", d.Text)
	}
	if d.Type == engine.TypeShip {
		fmt.Fprintf(w, "  hull %d, armor %d, shield %d (+%d per turn), supplies %d\n", d.Hull, d.Armor, d.Shield, d.ShieldRegen, d.Supplies)
		fmt.Fprintf(w, "  moving one row costs %d supplies and takes %d turn(s)\n", d.MoveCost, d.MoveTurns)
		for i, wd := range d.Weapons {
			fmt.Fprintf(w, "  weapon %d: %s\n", i+1, weaponStats(wd))
		}
		if c.Zone == engine.ZoneBoard {
			fmt.Fprintf(w, "  now: %s row, %s\n", c.Row, shipSummary(c))
		}
	}
}

// Prompt describes a pending choice and numbers its options.
func Prompt(w io.Writer, g *engine.Game, ch *engine.Choice) {
	fmt.Fprintf(w, "\n%s: choose a target for %s (%s):\n", PlayerName(ch.Player), CardName(g, ch.Source), filterWords(ch.Filter))
	for i, t := range ch.Options {
		extra := ""
		if t.Kind == engine.TargetShip {
			s := g.Cards[t.Card]
			extra = fmt.Sprintf("  (%s's %s row, hull %d/%d, shield %d)", PlayerName(s.Owner), s.Row, s.Hull, s.Def.Hull, s.Shield)
		} else {
			extra = fmt.Sprintf("  (life %d)", g.Players[t.Player].Life)
		}
		fmt.Fprintf(w, "  %d) %s%s\n", i+1, TargetName(g, t), extra)
	}
	fmt.Fprintln(w, "Type the number of your pick.")
}

func filterWords(f engine.ChooseFilter) string {
	switch f {
	case engine.ChooseAny:
		return "any ship or player"
	case engine.ChooseShip:
		return "any ship"
	case engine.ChooseEnemy:
		return "an enemy ship or the enemy player"
	case engine.ChooseEnemyShip:
		return "an enemy ship"
	case engine.ChooseFriendlyShip:
		return "one of your ships"
	}
	return string(f)
}

// Events prints what happened, one line per event.
func Events(w io.Writer, g *engine.Game, evs []engine.Event) {
	for _, ev := range evs {
		if line := describe(g, ev); line != "" {
			fmt.Fprintln(w, line)
		}
	}
}

func describe(g *engine.Game, ev engine.Event) string {
	switch ev.Type {
	case engine.EvTurnStarted:
		return fmt.Sprintf("── %s's turn begins ──", PlayerName(ev.Player))
	case engine.EvCardDrawn:
		return fmt.Sprintf("%s draws %s", PlayerName(ev.Player), g.Cards[ev.Card].Def.Name)
	case engine.EvDeckEmpty:
		return fmt.Sprintf("%s's deck is empty: no card drawn", PlayerName(ev.Player))
	case engine.EvCardPlayed:
		if ev.Row != engine.RowNone {
			return fmt.Sprintf("%s deploys %s to %s", PlayerName(ev.Player), CardName(g, ev.Card), ev.Row)
		}
		return fmt.Sprintf("%s plays %s", PlayerName(ev.Player), g.Cards[ev.Card].Def.Name)
	case engine.EvChoiceMade:
		return fmt.Sprintf("%s picks %s", PlayerName(ev.Player), TargetName(g, ev.Target))
	case engine.EvWeaponFired:
		w := g.Cards[ev.Card].Def.Weapons[ev.Weapon]
		return fmt.Sprintf("%s fires %s at %s", CardName(g, ev.Card), w.Name, TargetName(g, ev.Target))
	case engine.EvShieldHit:
		return fmt.Sprintf("   %s: shields absorb %d", TargetName(g, ev.Target), ev.Amount)
	case engine.EvArmorBlocked:
		return fmt.Sprintf("   %s: armor blocks %d", TargetName(g, ev.Target), ev.Amount)
	case engine.EvHullHit:
		return fmt.Sprintf("   %s: %d hull damage", TargetName(g, ev.Target), ev.Amount)
	case engine.EvPlayerHit:
		return fmt.Sprintf("   %s takes %d damage", TargetName(g, ev.Target), ev.Amount)
	case engine.EvLifeGained:
		return fmt.Sprintf("%s gains %d life", PlayerName(ev.Player), ev.Amount)
	case engine.EvResupplied:
		return fmt.Sprintf("   %s: +%d supplies", CardName(g, ev.Card), ev.Amount)
	case engine.EvShieldsUp:
		return fmt.Sprintf("   %s: +%d shields", CardName(g, ev.Card), ev.Amount)
	case engine.EvMoveOrdered:
		return fmt.Sprintf("%s starts moving to %s (arrives in %d turn(s))", CardName(g, ev.Card), ev.Row, ev.Amount)
	case engine.EvShipArrived:
		return fmt.Sprintf("%s arrives in %s", CardName(g, ev.Card), ev.Row)
	case engine.EvShipDestroyed:
		return fmt.Sprintf("*** %s is destroyed ***", CardName(g, ev.Card))
	case engine.EvGameOver:
		if ev.Amount == 1 {
			return "*** GAME OVER: both fleets fall. It's a draw. ***"
		}
		return fmt.Sprintf("*** GAME OVER: %s wins! ***", PlayerName(ev.Player))
	}
	return string(ev.Type)
}
