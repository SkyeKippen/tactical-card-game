package client

import (
	"fmt"
	"image/color"
	"strings"

	"cardgame/engine"
)

// ---- Ship close-up ----------------------------------------------------
//
// Text on the tilted table is small, so clicking a ship (yours or the
// enemy's) opens a close-up beside it: a flat, unprojected panel with
// everything about the ship in large type. While you're aiming, hovering
// over a ship you could fire at shows its close-up too, so you can check
// its shields and armor before you shoot. A click on the panel, on empty
// table, or Esc closes it.

const closeW = 320.0

// closeUp is the laid-out panel for one ship.
type closeUp struct {
	s      *engine.CardInstance
	R      Rect // the panel, in screen layout coordinates
	ship   Rect // the ship's slot as it appears on screen (projected bounds)
	text   []string
	height float64
}

// closeUpFor lays out the panel for the inspected ship, if there is one.
func (a *App) closeUpFor() (closeUp, bool) {
	m := &a.m
	s := m.Inspected(a.hoverShip())
	if s == nil {
		return closeUp{}, false
	}
	slot, ok := m.shipRects()[s.ID]
	if !ok {
		return closeUp{}, false
	}
	// Where the slot lands on screen: the bounding box of its four corners.
	x0, y0 := a.proj.Project(slot.X, slot.Y)
	x1, y1 := x0, y0
	for _, p := range [][2]float64{{slot.Right(), slot.Y}, {slot.X, slot.Bottom()}, {slot.Right(), slot.Bottom()}} {
		x, y := a.proj.Project(p[0], p[1])
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	cu := closeUp{s: s, ship: Rect{x0, y0, x1 - x0, y1 - y0}}
	cu.text = Wrap(s.Def.Text, body(16), closeW-36-16) // slack: scaled text runs a little wider
	cu.height = 52 + 34 + 96 + 4*30 + 16 + float64(max(1, len(s.Def.Weapons)))*50 + 12
	if len(cu.text) > 0 {
		cu.height += float64(len(cu.text))*20 + 12
	}
	if closeStatus(s) != "" {
		cu.height += 24
	}

	// Beside the ship, on the outer side (over its own fleet's back rows)
	// so the rows facing it stay visible; the other side if there's no
	// room there. Kept inside the space left of the sidebar.
	mine := s.Owner == m.Me
	left, right := x0-28-closeW, x1+28
	fitsL, fitsR := left >= 16, right+closeW <= sideX-16
	var x float64
	switch {
	case mine && fitsR, !mine && !fitsL && fitsR:
		x = right
	case fitsL:
		x = left
	default:
		x = max(16, min(right, sideX-16-closeW))
	}
	y := max(110, min(cu.ship.CY()-cu.height/2, 800-cu.height))
	cu.R = Rect{x, y, closeW, cu.height}
	return cu, true
}

func (a *App) closeUpRect() (Rect, bool) {
	cu, ok := a.closeUpFor()
	return cu.R, ok
}

func closeStatus(s *engine.CardInstance) string {
	switch {
	case s.Disabled():
		return "DISABLED · NO FIRE, MOVE OR INTERCEPT"
	case s.OverchargeUntil != 0:
		return "OVERCHARGED · ENDS ITS NEXT TURN"
	case s.ArmorCut > 0:
		return fmt.Sprintf("ARMOR CUT BY %d · BACK NEXT TURN", s.ArmorCut)
	case s.Def.Intercept > 0 && s.Moving == nil && !s.JustDeployed:
		return fmt.Sprintf("POINT DEFENSE · %d%% VS MISSILES", s.Def.Intercept)
	case s.Moving != nil:
		return fmt.Sprintf("MOVING TO %s ROW · ARRIVES IN %d TURN%s", rowWord(s.Moving.To), s.Moving.TurnsLeft, plural(s.Moving.TurnsLeft))
	case s.JustDeployed:
		return "JUST DEPLOYED · CAN'T FIRE THIS TURN"
	}
	return ""
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "S"
}

func (a *App) drawCloseUp(c Canvas) {
	cu, ok := a.closeUpFor()
	if !ok {
		return
	}
	m := &a.m
	s := cu.s
	mine := s.Owner == m.Me
	ink := sideInk(mine)
	r := cu.R

	// Brackets round the ship on the table, and a line out to the panel.
	b := cu.ship.Inset(-6)
	const arm = 14.0
	for _, k := range [][4]float64{{b.X, b.Y, 1, 1}, {b.Right(), b.Y, -1, 1}, {b.X, b.Bottom(), 1, -1}, {b.Right(), b.Bottom(), -1, -1}} {
		c.Line(k[0], k[1], k[0]+arm*k[2], k[1], 2, ink)
		c.Line(k[0], k[1], k[0], k[1]+arm*k[3], 2, ink)
	}
	lx, px := b.Right(), r.X
	if r.X < b.X {
		lx, px = b.X, r.Right()
	}
	ly := min(max(b.CY(), r.Y+20), r.Bottom()-20)
	c.Line(lx, b.CY(), px, ly, 1.5, fade(ink, 0.7))
	c.Circle(lx, b.CY(), 3, ink)

	// The panel.
	c.Glow(r, ink, 12)
	c.Fill(r, colBG)
	c.Fill(r, fade(ink, 0.05))
	c.Stroke(r, 1.5, ink)

	x, w := r.X+18, r.W-36
	y := r.Y + 14
	side := "ENEMY SHIP"
	if mine {
		side = "YOUR SHIP"
	}
	where := fmt.Sprintf("%s · %s ROW", side, rowWord(s.Row))
	if sel := m.Selected(); !mine && sel != nil {
		where += fmt.Sprintf(" · %d FROM YOUR %s", engine.Distance(sel.Row, s.Row), strings.ToUpper(sel.Def.Name))
	}
	c.Text(Fit(where, mono(12), w), mono(12), x, y, Left, colDim)
	y += 20
	name, nf := strings.ToUpper(s.Def.Name), head(32)
	for nf.Size > 22 && Width(name, nf) > w {
		nf.Size -= 2 // long names get a smaller size before they get cut
	}
	c.Text(Fit(name, nf, w), nf, x, y+(32-nf.Size)*0.6, Left, ink)
	y += 44

	c.Ship(hullShape(s.Def.ID), r.CX(), y+44, 2.4, !mine, ink)
	y += 96

	// Stats, each with a bar.
	stat := func(label, value string, frac float64, barInk color.RGBA) {
		c.Text(label, mono(13), x, y, Left, colDim)
		c.Text(value, head(20), x+w, y-4, Right, colInk)
		bar := Rect{x, y + 20, w, 5}
		c.Fill(bar, rgba(0xFFFFFF, 0.08))
		if frac > 0 {
			c.Fill(Rect{bar.X, bar.Y, bar.W * min(1, frac), bar.H}, barInk)
		}
		y += 30
	}
	hullInk := ink
	if s.Hull*3 <= s.Def.Hull {
		hullInk = colRed
	}
	stat("HULL", fmt.Sprintf("%d / %d", s.Hull, s.Def.Hull), ratio(s.Hull, s.Def.Hull), hullInk)
	shield := fmt.Sprintf("%d / %d", s.Shield, s.Def.Shield)
	if s.Def.ShieldRegen > 0 {
		shield += fmt.Sprintf("  +%d/T", s.Def.ShieldRegen)
	}
	stat("SHIELDS", shield, ratio(s.Shield, s.Def.Shield), rgb(0xB8F3FF))
	armor := "NONE"
	if s.Armor() > 0 {
		armor = fmt.Sprintf("−%d PER HIT", s.Armor())
	}
	stat("ARMOR", armor, 0, ink)
	stat("SUPPLIES", fmt.Sprintf("%d / %d", s.Supplies, s.Def.Supplies), ratio(s.Supplies, s.Def.Supplies), fade(ink, 0.7))
	y += 16

	// Weapons.
	if len(s.Def.Weapons) == 0 {
		c.Text("NO WEAPONS", mono(13), x, y, Left, colDim)
		y += 50
	}
	for i, wp := range s.Def.Weapons {
		c.Text(strings.ToUpper(wp.Name), head(20), x, y, Left, colInk)
		c.Text(fmt.Sprintf("%d DMG", wp.Damage), head(20), x+w, y, Right, ink)
		line := "RANGE " + rangeText(wp, m.G.RangeBonus(s))
		if wp.SupplyCost > 0 {
			line += fmt.Sprintf(" · %d SUPPLY", wp.SupplyCost)
		}
		if wp.Interceptable {
			line += " · MISSILE"
		}
		fired := mine && i < len(s.Fired) && s.Fired[i]
		room := w
		if fired {
			room -= 60
		}
		c.Text(Fit(line, mono(13), room), mono(13), x, y+25, Left, colSoft)
		if fired {
			c.Text("FIRED", mono(13), x+w, y+25, Right, colAmber)
		}
		y += 50
	}
	y += 12

	if len(cu.text) > 0 {
		for _, line := range cu.text {
			c.Text(line, body(16), x, y, Left, colSoft)
			y += 20
		}
		y += 12
	}
	if st := closeStatus(s); st != "" {
		c.Text(Fit(st, mono(12), w), mono(12), x, y, Left, ink)
	}
}

func ratio(a, b int) float64 {
	if b <= 0 {
		return 0
	}
	return float64(a) / float64(b)
}
