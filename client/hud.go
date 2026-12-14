package client

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"cardgame/engine"
)

// ---- Everything around the table (drawn straight onto the screen) -----

const (
	ScreenW = 1600
	ScreenH = 900

	sideX = ScreenW - 28 - 280.0
	sideW = 280.0
)

// hud holds the clickable rectangles of the screen around the table.
// It's rebuilt from the model every frame, so drawing and clicking always
// agree on where things are.
type hud struct {
	EnemyBox, MyBox Rect
	SelBox          Rect
	Weapons         []Rect
	MoveBtn         Rect
	Hand            []handSlot
	HandLabelY      float64
	EndBtn          Rect
}

type handSlot struct {
	ID    engine.InstanceID
	R     Rect
	Lines []string // wrapped rules text (may be empty when space is short)
}

// (functions, not variables: the fonts aren't loaded yet when package
// variables are set up)
func handNameFont() Font { return head(16) }
func handTextFont() Font { return body(13.5) }

const handTextW = sideW - 20 - 38

func (m *Model) layoutHUD() hud {
	var h hud
	h.EnemyBox = Rect{40, 24, 380, 58}
	h.MyBox = Rect{sideX, 24, sideW, 104}

	y := h.MyBox.Bottom() + 12
	if s := m.Selected(); s != nil {
		top := y
		y += 12 + 16 + 28 + 18 // label, name, stats
		for range s.Def.Weapons {
			h.Weapons = append(h.Weapons, Rect{sideX + 16, y, sideW - 32, 46})
			y += 46 + 8
		}
		if len(s.Def.Weapons) == 0 {
			y += 22
		}
		h.MoveBtn = Rect{sideX + 16, y, sideW - 32, 40}
		y += 40 + 14
		h.SelBox = Rect{sideX, top, sideW, y - top}
	} else {
		h.SelBox = Rect{sideX, y, sideW, 58}
		y += 58
	}

	h.EndBtn = Rect{sideX, ScreenH - 28 - 52, sideW, 52}
	y += 18
	h.HandLabelY = y
	y += 24

	cards := m.HandCards()
	room := h.EndBtn.Y - 14 - y
	withText := true
	need := 0.0
	for _, c := range cards {
		need += cardHeight(len(Wrap(c.Def.Text, handTextFont(), handTextW))) + 8
	}
	if need > room {
		withText = false // too many cards: names only
	}
	for _, c := range cards {
		var lines []string
		if withText {
			lines = Wrap(c.Def.Text, handTextFont(), handTextW)
		}
		ch := cardHeight(len(lines))
		h.Hand = append(h.Hand, handSlot{c.ID, Rect{sideX, y, sideW, ch}, lines})
		y += ch + 8
	}
	return h
}

func cardHeight(lines int) float64 { return 16 + 20 + float64(lines)*17 }

// hudHit is what a screen click outside the table landed on.
type hudHit struct {
	Player    engine.PlayerID
	IsPlayer  bool
	Weapon    int // -1 = none
	Move, End bool
	Card      engine.InstanceID
}

func (h hud) hit(m *Model, x, y float64) (hudHit, bool) {
	out := hudHit{Weapon: -1}
	switch {
	case h.EnemyBox.Contains(x, y):
		out.IsPlayer, out.Player = true, m.Me.Opponent()
	case h.MyBox.Contains(x, y):
		out.IsPlayer, out.Player = true, m.Me
	case h.MoveBtn.W > 0 && h.MoveBtn.Contains(x, y):
		out.Move = true
	case h.EndBtn.Contains(x, y):
		out.End = true
	default:
		for i, r := range h.Weapons {
			if r.Contains(x, y) {
				out.Weapon = i
				return out, true
			}
		}
		for _, s := range h.Hand {
			if s.R.Contains(x, y) {
				out.Card = s.ID
				return out, true
			}
		}
		return out, false
	}
	return out, true
}

// button draws a bordered box, brighter when on or hovered.
func button(c Canvas, r Rect, on, hovered, enabled bool) {
	edge, bg := rgba(0x5FE3FF, 0.3), color.RGBA{}
	switch {
	case !enabled:
		edge = rgba(0x8FB3C8, 0.2)
	case on:
		edge, bg = colCyan, rgba(0x5FE3FF, 0.14)
	case hovered:
		edge, bg = rgba(0x5FE3FF, 0.7), rgba(0x5FE3FF, 0.06)
	}
	c.Fill(r, bg)
	c.Stroke(r, 1, edge)
}

// handIn says how far each hand card has slid in (0..1), for new cards.
func (m *Model) drawHUD(c Canvas, h hud, mx, my float64, handIn func(engine.InstanceID) float64) {
	g := m.G
	me, them := g.Players[m.Me], g.Players[m.Me.Opponent()]

	// Enemy status, top left.
	eb := h.EnemyBox
	enemyTarget := m.Targetable(engine.PlayerTarget(m.Me.Opponent()))
	if enemyTarget {
		c.Glow(eb, colAmber, 10)
		c.Fill(eb, rgba(0xFFB547, 0.16))
		c.Stroke(eb, hoverW(eb.Contains(mx, my), 1.5), colAmber)
	} else {
		c.Fill(eb, rgba(0xFFB547, 0.06))
		c.Stroke(eb, 1, rgba(0xFFB547, 0.45))
	}
	c.TextMid("ENEMY FLEET", head(15), eb.X+16, eb.CY(), Left, colAmber)
	lx := eb.X + 16 + Width("ENEMY FLEET", head(15)) + 16
	life := fmt.Sprint(them.Life)
	c.TextMid(life, head(30), lx, eb.CY(), Left, colAmber)
	lx += Width(life, head(30))
	c.TextMid("/20", head(15), lx, eb.CY()+5, Left, colDim)
	lx += Width("/20", head(15)) + 16
	info := fmt.Sprintf("CMD %d/%d · HAND %d · DECK %d", them.Command, them.MaxCommand, len(them.Hand), len(them.Deck))
	switch {
	case enemyTarget:
		info = "CLICK TO TARGET"
	case m.Selected() != nil && m.MyTurn() && !m.G.AdmiralExposed(m.Me.Opponent()):
		info = "SCREENED BY THEIR SHIPS"
	}
	c.TextMid(info, mono(11), lx, eb.CY(), Left, colSoft)

	// Turn and whose orders, centred above the table.
	tx := 570.0
	c.Text(fmt.Sprintf("TURN %02d", g.Turn), head(14), tx, 26, Center, colDim)
	state, stateInk := "YOUR ORDERS", colCyan
	switch {
	case g.Over && g.Draw:
		state, stateInk = "DRAW", colInk
	case g.Over && g.Winner == m.Me:
		state = "VICTORY"
	case g.Over:
		state, stateInk = "DEFEAT", colAmber
	case m.MyChoice():
		state = "CHOOSE A TARGET"
	case g.Pending != nil:
		state, stateInk = "ENEMY IS CHOOSING", colAmber
	case g.Active != m.Me:
		state, stateInk = "ENEMY ORDERS", colAmber
	}
	c.Text(state, head(24), tx, 44, Center, stateInk)

	// Your fleet.
	mb := h.MyBox
	meTarget := m.Targetable(engine.PlayerTarget(m.Me))
	if meTarget {
		c.Glow(mb, colCyan, 10)
		c.Fill(mb, rgba(0x5FE3FF, 0.14))
		c.Stroke(mb, 1.5, colCyan)
	} else {
		c.Fill(mb, rgba(0x5FE3FF, 0.06))
		c.Stroke(mb, 1, rgba(0x5FE3FF, 0.5))
	}
	c.Text("YOUR FLEET", head(15), mb.X+16, mb.Y+10, Left, colCyan)
	c.Text(fmt.Sprintf("DECK %d · DISC %d", len(me.Deck), len(me.Discard)), mono(11), mb.Right()-16, mb.Y+12, Right, colSoft)
	life = fmt.Sprint(me.Life)
	c.Text(life, head(42), mb.X+16, mb.Y+28, Left, colCyan)
	c.Text(" / 20", head(18), mb.X+16+Width(life, head(42)), mb.Y+46, Left, colDim)
	c.Text(fmt.Sprintf("CMD %d / %d", me.Command, me.MaxCommand), mono(11), mb.Right()-16, mb.Y+48, Right, colDim)
	pw := (mb.W - 32 - 9*3) / 10
	for i := 0; i < engine.MaxCommand; i++ {
		r := Rect{mb.X + 16 + float64(i)*(pw+3), mb.Y + 82, pw, 10}
		if i < me.Command {
			c.Fill(r, colCyan)
		}
		edge := rgba(0x8FB3C8, 0.15)
		if i < me.MaxCommand {
			edge = rgba(0x5FE3FF, 0.6)
		}
		c.Stroke(r, 1, edge)
	}

	m.drawSelected(c, h, mx, my)

	// Hand.
	c.Text("HAND", head(15), sideX, h.HandLabelY, Left, colDim)
	for _, hs := range h.Hand {
		card := g.Cards[hs.ID]
		playable := m.Playable(hs.ID)
		on := m.Mode == ModeDeploy && m.Card == hs.ID
		r := hs.R
		k := easeOut(handIn(hs.ID))
		r.X += (1 - k) * 90
		c := c // this card's own canvas, faded while it slides in
		if k < 1 {
			c.Alpha = math.Max(k, 0.01)
		}
		switch {
		case on:
			c.Glow(r, colCyan, 8)
			c.Fill(r, rgba(0x5FE3FF, 0.16))
			c.Stroke(r, 2, colWhite)
		case playable:
			c.Fill(r, rgba(0x5FE3FF, 0.07))
			c.Stroke(r, hoverW(r.Contains(mx, my), 1), rgba(0x5FE3FF, 0.7))
		default:
			c.Stroke(r, 1, rgba(0x8FB3C8, 0.25))
		}
		ink, soft := colInk, colSoft
		if !playable && !on {
			ink, soft = fade(colInk, 0.5), fade(colSoft, 0.5)
		}
		cost := Rect{r.X + 10, r.Y + 8, 28, 28}
		c.Stroke(cost, 1, fade(colCyan, ternary(playable, 1, 0.4)))
		c.TextMid(fmt.Sprint(card.Def.Cost), head(18), cost.CX(), cost.CY(), Center, fade(colCyan, ternary(playable, 1, 0.5)))
		tx := r.X + 48
		name := strings.ToUpper(card.Def.Name)
		c.Text(name, handNameFont(), tx, r.Y+8, Left, ink)
		c.Text(strings.ToUpper(string(card.Def.Type)), mono(10), tx+Width(name, handNameFont())+8, r.Y+12, Left, colDim)
		for i, line := range hs.Lines {
			c.Text(line, handTextFont(), tx, r.Y+30+float64(i)*17, Left, soft)
		}
	}

	// End turn.
	eb2 := h.EndBtn
	enabled := m.MyTurn()
	button(c, eb2, enabled, eb2.Contains(mx, my), enabled)
	c.TextMid("END TURN", head(18), eb2.CX(), eb2.CY(), Center, fade(colCyan, ternary(enabled, 1, 0.35)))
}

func (m *Model) drawSelected(c Canvas, h hud, mx, my float64) {
	r := h.SelBox
	s := m.Selected()
	if s == nil {
		c.Stroke(r, 1, rgba(0xCFEFFF, 0.2))
		c.TextMid("NO SHIP SELECTED", mono(11), r.X+16, r.CY(), Left, colDim)
		return
	}
	c.Fill(r, rgba(0x5FE3FF, 0.04))
	c.Stroke(r, 1, rgba(0xCFEFFF, 0.55))
	y := r.Y + 12
	label := fmt.Sprintf("SELECTED · %s ROW", rowWord(s.Row))
	if s.Moving != nil {
		label += fmt.Sprintf(" → %s", rowWord(s.Moving.To))
	}
	c.Text(label, mono(11), r.X+16, y, Left, colDim)
	y += 16
	c.Text(strings.ToUpper(s.Def.Name), head(24), r.X+16, y, Left, colCyan)
	y += 28
	c.Text(fmt.Sprintf("HULL %d/%d · SHLD %d/%d · ARM %d · SUP %d/%d",
		s.Hull, s.Def.Hull, s.Shield, s.Def.Shield, s.Armor(), s.Supplies, s.Def.Supplies), mono(10.5), r.X+16, y, Left, colSoft)
	y += 18
	if len(s.Def.Weapons) == 0 {
		c.Text("No weapons.", body(14), r.X+16, y, Left, colDim)
	}
	for i, w := range s.Def.Weapons {
		wr := h.Weapons[i]
		ready, why := m.WeaponState(s, i)
		on := i == m.Weapon && m.Mode != ModeMove
		button(c, wr, on, wr.Contains(mx, my), true)
		ink := colInk
		if !ready {
			ink = fade(colInk, 0.5)
		}
		c.Text(strings.ToUpper(w.Name), head(16), wr.X+10, wr.Y+6, Left, ink)
		c.Text(fmt.Sprintf("%d DMG", w.Damage), head(16), wr.Right()-10, wr.Y+6, Right, colCyan)
		rng := rangeText(w, m.G.RangeBonus(s))
		cost := "NO SUPPLY COST"
		if w.SupplyCost > 0 {
			cost = fmt.Sprintf("%d SUPPLY", w.SupplyCost)
		}
		line := fmt.Sprintf("RANGE %s · %s", rng, cost)
		if ic := m.G.InterceptChance(m.Me.Opponent()); w.Interceptable && ic > 0 {
			line += fmt.Sprintf(" · %.0f%% INTERCEPT", 100*ic)
		}
		c.Text(line, mono(10), wr.X+10, wr.Y+27, Left, colSoft)
		if !ready {
			c.Text(why, mono(10), wr.Right()-10, wr.Y+27, Right, colAmber)
		}
	}
	mv := h.MoveBtn
	canMove := m.CanMove()
	button(c, mv, m.Mode == ModeMove, mv.Contains(mx, my), canMove)
	label = "MOVE"
	switch {
	case m.Mode == ModeMove:
		label = "MOVE · PICK A ROW"
	case s.Moving != nil:
		label = "ALREADY MOVING"
	case canMove || m.MyTurn():
		label = fmt.Sprintf("MOVE · %d SUPPLY · %dT", s.Def.MoveCost, s.Def.MoveTurns)
	}
	c.TextMid(label, head(15), mv.CX(), mv.CY(), Center, fade(colInk, ternary(canMove, 1, 0.4)))
}

func ternary(b bool, x, y float64) float64 {
	if b {
		return x
	}
	return y
}

// rangeText is a weapon's range band, including any bonus from closing
// the gap (shown as "1–2 (+1)").
func rangeText(w engine.WeaponDef, bonus int) string {
	hi := w.MaxRange + bonus
	out := fmt.Sprint(w.MinRange)
	if hi != w.MinRange {
		out = fmt.Sprintf("%d–%d", w.MinRange, hi)
	}
	if bonus > 0 {
		out += fmt.Sprintf(" (+%d)", bonus)
	}
	return out
}
