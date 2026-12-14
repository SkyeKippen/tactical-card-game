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

// Board draws the whole table from the point of view of the active player
// (the hotseat view, where whoever is acting sits at the keyboard).
func Board(w io.Writer, g *engine.Game) { BoardFor(w, g, g.Active) }

// BoardFor draws the table from me's point of view: the opponent's fleet on
// top, me's fleet below, both with their Close row nearest the front line
// in the middle, and me's hand at the bottom. Network clients use this, so
// each player always sees their own fleet at the bottom.
func BoardFor(w io.Writer, g *engine.Game, me engine.PlayerID) {
	them := me.Opponent()

	fmt.Fprintln(w, "\n"+paint(theme.Heading, fmt.Sprintf("══════ Turn %d · %s to act ══════", g.Turn, PlayerName(g.Active))))
	playerLine(w, g, them, false)
	for i, r := range []engine.Row{engine.RowRear, engine.RowMid, engine.RowClose} {
		if i > 0 {
			fmt.Fprintln(w, bandGap)
		}
		rowLines(w, g, them, r, false)
	}
	fmt.Fprintln(w, "        "+paint(theme.Heading, "┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄ front line ┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄"))
	for i, r := range []engine.Row{engine.RowClose, engine.RowMid, engine.RowRear} {
		if i > 0 {
			fmt.Fprintln(w, bandGap)
		}
		rowLines(w, g, me, r, true)
	}
	playerLine(w, g, me, true)

	fmt.Fprintf(w, "\n%s's hand:\n", PlayerName(me))
	Hand(w, g, me)
}

func playerLine(w io.Writer, g *engine.Game, pid engine.PlayerID, mine bool) {
	p := g.Players[pid]
	fmt.Fprintf(w, "%s Life %s Command %s   Hand %d  Deck %d  Discard %d\n",
		paint(sideColor(mine), fmt.Sprintf("%-9s", PlayerName(pid))),
		paint(theme.Life, fmt.Sprintf("%-3d", p.Life)),
		paint(theme.Command, fmt.Sprintf("%d/%d", p.Command, p.MaxCommand)),
		len(p.Hand), len(p.Deck), len(p.Discard))
}

// bandGap is the empty line between range bands, so it's easy to see which
// ships are in which band.
const bandGap = "        │"

func rowLines(w io.Writer, g *engine.Game, pid engine.PlayerID, row engine.Row, mine bool) {
	label := "  " + paint(theme.Heading, fmt.Sprintf("%-5s", row)) + " │ "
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
		fmt.Fprintln(w, label+shipSummary(s, mine))
		if ws := weaponList(s); ws != "" {
			fmt.Fprintln(w, blank+"    "+ws)
		}
	}
}

// shipSummary is one line of current ship stats and status. mine says
// whether the ship belongs to the player looking at the board.
func shipSummary(s *engine.CardInstance, mine bool) string {
	d := s.Def
	var b strings.Builder
	fmt.Fprintf(&b, "#%-3d %s %s  %s  %s",
		s.ID,
		paint(sideColor(mine), fmt.Sprintf("%-20s", d.Name)),
		paint(hullColor(s.Hull, d.Hull), fmt.Sprintf("hull %d/%d", s.Hull, d.Hull)),
		paint(theme.Armor, fmt.Sprintf("armor %d", s.Armor())),
		paint(theme.Shield, fmt.Sprintf("shield %d/%d", s.Shield, d.Shield)))
	if d.ShieldRegen > 0 {
		b.WriteString(paint(theme.Shield, fmt.Sprintf(" (+%d)", d.ShieldRegen)))
	}
	b.WriteString("  " + paint(theme.Supplies, fmt.Sprintf("supplies %d/%d", s.Supplies, d.Supplies)))
	if s.JustDeployed {
		b.WriteString("  " + paint(theme.Note, "[just deployed]"))
	}
	if s.Disabled() {
		b.WriteString("  " + paint(theme.Note, "[DISABLED]"))
	}
	if s.OverchargeUntil != 0 {
		b.WriteString("  " + paint(theme.Note, "[overcharged]"))
	}
	if s.ArmorCut > 0 {
		b.WriteString("  " + paint(theme.Note, fmt.Sprintf("[armor -%d]", s.ArmorCut)))
	}
	if s.Moving != nil {
		b.WriteString("  " + paint(theme.Note, fmt.Sprintf("[→ %s in %d]", s.Moving.To, s.Moving.TurnsLeft)))
	}
	return b.String()
}

// weaponList shows a ship's weapons, numbered the way "fire" expects.
func weaponList(s *engine.CardInstance) string {
	var parts []string
	for i, wd := range s.Def.Weapons {
		p := fmt.Sprintf("%d) %s", i+1, weaponStats(wd))
		if i < len(s.Fired) && s.Fired[i] {
			p += " " + paint(theme.Note, "[fired]")
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, "   ")
}

func weaponStats(w engine.WeaponDef) string {
	s := fmt.Sprintf("%s %s, %s", w.Name,
		paint(theme.Damage, fmt.Sprintf("%d dmg", w.Damage)),
		paint(theme.Range, fmt.Sprintf("range %d-%d", w.MinRange, w.MaxRange)))
	if w.SupplyCost > 0 {
		s += ", " + paint(theme.Supplies, fmt.Sprintf("%d sup", w.SupplyCost))
	}
	if w.Interceptable {
		s += ", missile (can be intercepted)"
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
		mark, name := " ", paint(theme.Own, fmt.Sprintf("%-20s", d.Name))
		if d.Cost > p.Command {
			mark = "x" // can't afford it this turn
			name = paint(theme.Note, fmt.Sprintf("%-20s", d.Name))
		}
		fmt.Fprintf(w, " %s[%d] %s %s  %-5s  %s\n", mark, i+1, name,
			paint(theme.Command, fmt.Sprintf("%2d cmd", d.Cost)), d.Type, cardBrief(d))
	}
}

func cardBrief(d *engine.CardDef) string {
	if d.Type != engine.TypeShip {
		return d.Text
	}
	s := fmt.Sprintf("%s, %s, %s, %s",
		paint(theme.Hull, fmt.Sprintf("hull %d", d.Hull)),
		paint(theme.Armor, fmt.Sprintf("armor %d", d.Armor)),
		paint(theme.Shield, fmt.Sprintf("shield %d", d.Shield)),
		paint(theme.Supplies, fmt.Sprintf("supplies %d", d.Supplies)))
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
		fmt.Fprintf(w, "  %s, %s, %s, %s\n",
			paint(theme.Hull, fmt.Sprintf("hull %d", d.Hull)),
			paint(theme.Armor, fmt.Sprintf("armor %d", d.Armor)),
			paint(theme.Shield, fmt.Sprintf("shield %d (+%d per turn)", d.Shield, d.ShieldRegen)),
			paint(theme.Supplies, fmt.Sprintf("supplies %d", d.Supplies)))
		fmt.Fprintf(w, "  moving one row costs %d supplies and takes %d turn(s)\n", d.MoveCost, d.MoveTurns)
		for i, wd := range d.Weapons {
			fmt.Fprintf(w, "  weapon %d: %s\n", i+1, weaponStats(wd))
		}
		if c.Zone == engine.ZoneBoard {
			fmt.Fprintf(w, "  now: %s row, %s\n", c.Row, shipSummary(c, c.Owner == g.Active))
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
			extra = fmt.Sprintf("  (%s's %s row, %s, %s)", PlayerName(s.Owner), s.Row,
				paint(hullColor(s.Hull, s.Def.Hull), fmt.Sprintf("hull %d/%d", s.Hull, s.Def.Hull)),
				paint(theme.Shield, fmt.Sprintf("shield %d", s.Shield)))
		} else {
			extra = "  (" + paint(theme.Life, fmt.Sprintf("life %d", g.Players[t.Player].Life)) + ")"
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
	case engine.ChooseFriendly:
		return "one of your ships or yourself"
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
		return paint(theme.Heading, fmt.Sprintf("── %s's turn begins ──", PlayerName(ev.Player)))
	case engine.EvCardDrawn:
		c, ok := g.Cards[ev.Card]
		if !ok { // the opponent's draw, which the server keeps secret
			return fmt.Sprintf("%s draws a card", PlayerName(ev.Player))
		}
		return fmt.Sprintf("%s draws %s", PlayerName(ev.Player), c.Def.Name)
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
	case engine.EvSuppliesSpent:
		return fmt.Sprintf("   %s: %d supplies spent", TargetName(g, ev.Target), ev.Amount)
	case engine.EvOvercharged:
		return fmt.Sprintf("   %s: shields overcharged to %d", TargetName(g, ev.Target), ev.Amount)
	case engine.EvDisabled:
		return fmt.Sprintf("   %s is disabled", TargetName(g, ev.Target))
	case engine.EvArmorReduced:
		return fmt.Sprintf("   %s: armor cut to %d", TargetName(g, ev.Target), ev.Amount)
	case engine.EvIntercepted:
		return fmt.Sprintf("   shot down by %s!", CardName(g, ev.Card))
	case engine.EvShieldHit:
		return fmt.Sprintf("   %s: %s", TargetName(g, ev.Target), paint(theme.Shield, fmt.Sprintf("shields absorb %d", ev.Amount)))
	case engine.EvArmorBlocked:
		return fmt.Sprintf("   %s: %s", TargetName(g, ev.Target), paint(theme.Armor, fmt.Sprintf("armor blocks %d", ev.Amount)))
	case engine.EvHullHit:
		return fmt.Sprintf("   %s: %s", TargetName(g, ev.Target), paint(theme.Damage, fmt.Sprintf("%d hull damage", ev.Amount)))
	case engine.EvPlayerHit:
		return fmt.Sprintf("   %s takes %s", TargetName(g, ev.Target), paint(theme.Damage, fmt.Sprintf("%d damage", ev.Amount)))
	case engine.EvLifeGained:
		return fmt.Sprintf("%s gains %s", PlayerName(ev.Player), paint(theme.Life, fmt.Sprintf("%d life", ev.Amount)))
	case engine.EvResupplied:
		return fmt.Sprintf("   %s: %s", CardName(g, ev.Card), paint(theme.Supplies, fmt.Sprintf("+%d supplies", ev.Amount)))
	case engine.EvShieldsUp:
		return fmt.Sprintf("   %s: %s", CardName(g, ev.Card), paint(theme.Shield, fmt.Sprintf("+%d shields", ev.Amount)))
	case engine.EvMoveOrdered:
		return fmt.Sprintf("%s starts moving to %s (arrives in %d turn(s))", CardName(g, ev.Card), ev.Row, ev.Amount)
	case engine.EvShipArrived:
		return fmt.Sprintf("%s arrives in %s", CardName(g, ev.Card), ev.Row)
	case engine.EvShipDestroyed:
		return paint(theme.Destroyed, fmt.Sprintf("*** %s is destroyed ***", CardName(g, ev.Card)))
	case engine.EvGameOver:
		if ev.Amount == 1 {
			return paint(theme.Destroyed, "*** GAME OVER: both fleets fall. It's a draw. ***")
		}
		return paint(theme.Destroyed, fmt.Sprintf("*** GAME OVER: %s wins! ***", PlayerName(ev.Player)))
	}
	return string(ev.Type)
}
