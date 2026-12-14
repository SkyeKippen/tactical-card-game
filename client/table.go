package client

import (
	"fmt"
	"image/color"

	"cardgame/engine"
)

// ---- The flat table ---------------------------------------------------------
//
// Everything here is in table coordinates: (0,0) is the far left corner of
// the table, before it is projected. Six columns, left to right:
//
//	E-REAR  E-MID  E-CLOSE || CLOSE  MID  REAR
//
// with up to four ship slots in each.

const (
	TableW = 1060.0
	TableH = 740.0

	tablePad  = 20.0
	colGap    = 14.0
	colHeadH  = 64.0
	slotH     = 142.0
	slotGap   = 14.0
	slotInset = 6.0
)

var colW = (TableW - 2*tablePad - 5*colGap) / 6

// tableCol is one column on the table.
type tableCol struct {
	Owner engine.PlayerID
	Row   engine.Row
	R     Rect
}

// columns lists the six columns for the player me, left to right.
func columns(me engine.PlayerID) []tableCol {
	var out []tableCol
	x := tablePad
	add := func(owner engine.PlayerID, rows []engine.Row) {
		for _, r := range rows {
			out = append(out, tableCol{owner, r, Rect{x, tablePad, colW, TableH - 2*tablePad}})
			x += colW + colGap
		}
	}
	add(me.Opponent(), sortedRows(true))
	add(me, sortedRows(false))
	return out
}

// slotRect is the i-th ship slot of a column.
func slotRect(col Rect, i int) Rect {
	return Rect{col.X + slotInset, col.Y + colHeadH + float64(i)*(slotH+slotGap), col.W - 2*slotInset, slotH}
}

// tableHit is what's under a point on the flat table.
type tableHit struct {
	OK    bool
	Owner engine.PlayerID
	Row   engine.Row
	Ship  engine.InstanceID // 0 if not over a ship
}

func (m *Model) hitTable(x, y float64) tableHit {
	for _, c := range columns(m.Me) {
		if !c.R.Contains(x, y) {
			continue
		}
		h := tableHit{OK: true, Owner: c.Owner, Row: c.Row}
		for i, s := range m.Ships(c.Owner, c.Row) {
			if slotRect(c.R, i).Contains(x, y) {
				h.Ship = s.ID
			}
		}
		return h
	}
	return tableHit{}
}

// shipRects is where every ship on the table belongs: its slot.
func (m *Model) shipRects() map[engine.InstanceID]Rect {
	out := map[engine.InstanceID]Rect{}
	for _, col := range columns(m.Me) {
		for i, s := range m.Ships(col.Owner, col.Row) {
			out[s.ID] = slotRect(col.R, i)
		}
	}
	return out
}

// shipLook says where a ship is drawn right now (it may be gliding
// between slots) and how solid it is (0..1, while it materialises).
type shipLook func(id engine.InstanceID) (Rect, float64)

// drawTable draws the whole flat table. hover is the ship under the mouse.
func (m *Model) drawTable(c Canvas, hover engine.InstanceID, look shipLook) {
	c.Dst.Clear()
	full := Rect{0, 0, TableW, TableH}
	c.Fill(full, colTableBG)
	for x := 40.0; x < TableW; x += 40 {
		c.Line(x, 0, x, TableH, 1, colGridLine)
	}
	for y := 40.0; y < TableH; y += 40 {
		c.Line(0, y, TableW, y, 1, colGridLine)
	}
	c.Stroke(full, 2, rgba(0x5FE3FF, 0.55))

	cols := columns(m.Me)
	for i, col := range cols {
		if i == 3 { // the line between the two fleets
			x := col.R.X - colGap/2
			c.Line(x, tablePad, x, TableH-tablePad, 2, rgba(0xCFEFFF, 0.55))
		}
		m.drawColumn(c, col)
	}
	// Ships go on top of the columns, since a ship that's moving can be
	// between two of them.
	for _, pid := range []engine.PlayerID{m.Me.Opponent(), m.Me} {
		for _, id := range m.G.Players[pid].Board {
			s := m.G.Cards[id]
			if s == nil {
				continue
			}
			r, alpha := look(id)
			sc := c
			sc.Alpha = alpha
			m.drawShip(sc, r, s, hover == id)
		}
	}
}

func sideInk(mine bool) color.RGBA {
	if mine {
		return colCyan
	}
	return colAmber
}

func (m *Model) drawColumn(c Canvas, col tableCol) {
	mine := col.Owner == m.Me
	ink := sideInk(mine)
	st := m.Column(col.Owner, col.Row)

	// Background for highlighted columns.
	switch {
	case st.InRange:
		c.Fill(col.R, rgba(0xFFB547, 0.08))
		c.Stroke(col.R, 1.5, rgba(0xFFB547, 0.6))
	case st.Pickable:
		c.Fill(col.R, rgba(0x5FE3FF, 0.08))
		c.Stroke(col.R, 1.5, rgba(0x5FE3FF, 0.7))
	}

	// Heading: row name and a badge (distance, band, or "deploy here").
	name := map[engine.Row]string{engine.RowClose: "CLOSE", engine.RowMid: "MID", engine.RowRear: "REAR"}[col.Row]
	c.Text(name, head(17), col.R.CX(), col.R.Y+6, Center, ink)
	c.Line(col.R.X+8, col.R.Y+colHeadH-10, col.R.Right()-8, col.R.Y+colHeadH-10, 1, fade(ink, 0.4))

	badge := fmt.Sprintf("BAND %d", col.Row)
	var badgeInk, badgeBG, badgeEdge color.RGBA = colDim, color.RGBA{}, rgba(0x8FB3C8, 0.3)
	switch {
	case st.InRange:
		badge = fmt.Sprintf("DIST %d · IN RANGE", st.Dist)
		badgeInk, badgeBG, badgeEdge = colBG, colAmber, colAmber
	case st.Dist > 0:
		badge = fmt.Sprintf("DIST %d", st.Dist)
	case st.Pickable && m.Mode == ModeDeploy:
		badge = "DEPLOY HERE"
		badgeInk, badgeBG, badgeEdge = colBG, colCyan, colCyan
	case st.Pickable && m.Mode == ModeMove:
		badge = "MOVE HERE"
		badgeInk, badgeBG, badgeEdge = colBG, colCyan, colCyan
	}
	bw := Width(badge, mono(10)) + 16
	br := Rect{col.R.CX() - bw/2, col.R.Y + 30, bw, 17}
	c.Fill(br, badgeBG)
	c.Stroke(br, 1, badgeEdge)
	c.TextMid(badge, mono(10), br.CX(), br.CY(), Center, badgeInk)

	for i := len(m.Ships(col.Owner, col.Row)); i < engine.MaxShipsPerRow; i++ {
		dashed(c, slotRect(col.R, i), rgba(0x8FB3C8, 0.16))
	}
}

// dashed draws a dashed outline, for empty slots.
func dashed(c Canvas, r Rect, col color.Color) {
	const dash, gap = 6.0, 5.0
	for x := r.X; x < r.Right(); x += dash + gap {
		e := min(x+dash, r.Right())
		c.Line(x, r.Y, e, r.Y, 1, col)
		c.Line(x, r.Bottom(), e, r.Bottom(), 1, col)
	}
	for y := r.Y; y < r.Bottom(); y += dash + gap {
		e := min(y+dash, r.Bottom())
		c.Line(r.X, y, r.X, e, 1, col)
		c.Line(r.Right(), y, r.Right(), e, 1, col)
	}
}

func (m *Model) drawShip(c Canvas, r Rect, s *engine.CardInstance, hovered bool) {
	mine := s.Owner == m.Me
	ink := sideInk(mine)
	selected := mine && s.ID == m.Sel
	target := m.Targetable(engine.ShipTarget(s.ID))
	pickRow := mine && m.Mode != ModeIdle && m.Column(m.Me, s.Row).Pickable

	switch {
	case selected:
		c.Glow(r, colCyan, 12)
		c.Fill(r, rgba(0x5FE3FF, 0.12))
		c.Stroke(r, 2, colWhite)
	case target:
		tint := colAmber
		if mine {
			tint = colCyan
		}
		c.Glow(r, tint, 10)
		c.Fill(r, fade(tint, 0.10))
		c.Stroke(r, hoverW(hovered, 1.5), tint)
	case hovered && (mine || pickRow):
		c.Stroke(r, 1, fade(ink, 0.6))
	default:
		c.Stroke(r, 1, fade(ink, 0.18))
	}

	c.Ship(hullShape(s.Def.ID), r.CX(), r.Y+30, 1.05, !mine, ink)

	name := Fit(s.Def.Name, head(15), r.W-8)
	c.Text(name, head(15), r.CX(), r.Y+54, Center, ink)

	// Hull bar, red when badly damaged.
	bar := Rect{r.X + r.W*0.1, r.Y + 78, r.W * 0.8, 5}
	c.Fill(bar, rgba(0xFFFFFF, 0.1))
	frac := float64(s.Hull) / float64(s.Def.Hull)
	barInk := ink
	if frac <= 0.34 {
		barInk = colRed
	}
	c.Fill(Rect{bar.X, bar.Y, bar.W * max(0, frac), bar.H}, barInk)
	// Shield bar, thinner, under it.
	if s.Def.Shield > 0 {
		sb := Rect{bar.X, bar.Y + 8, bar.W, 3}
		c.Fill(sb, rgba(0xFFFFFF, 0.07))
		sh := rgba(0xB8F3FF, 0.85)
		if s.OverchargeUntil != 0 {
			sh = colWhite
		}
		c.Fill(Rect{sb.X, sb.Y, sb.W * min(1, float64(s.Shield)/float64(s.Def.Shield)), sb.H}, sh)
	}

	stats := fmt.Sprintf("HL %d/%d SH %d AR %d", s.Hull, s.Def.Hull, s.Shield, s.Armor())
	c.Text(stats, mono(10.5), r.CX(), r.Y+96, Center, colSoft)

	status, statusInk := fmt.Sprintf("SUP %d/%d", s.Supplies, s.Def.Supplies), color.Color(colDim)
	switch {
	case selected:
		status, statusInk = "SELECTED", colWhite
	case target:
		status, statusInk = "TARGET", colAmber
		if mine {
			statusInk = colCyan
		}
	case s.Disabled():
		status, statusInk = "DISABLED", rgb(0xC9A7FF)
	case s.Moving != nil:
		status = fmt.Sprintf("MOVING → %s · %dT", rowWord(s.Moving.To), s.Moving.TurnsLeft)
		statusInk = ink
	case s.JustDeployed:
		status = "DEPLOYING"
	case s.OverchargeUntil != 0:
		status, statusInk = "OVERCHARGED", colWhite
	case s.ArmorCut > 0:
		status, statusInk = "ARMOR CUT", colAmber
	}
	c.Text(status, mono(10.5), r.CX(), r.Y+114, Center, statusInk)
}

func hoverW(h bool, w float64) float64 {
	if h {
		return w + 1
	}
	return w
}

func rowWord(r engine.Row) string {
	switch r {
	case engine.RowClose:
		return "CLOSE"
	case engine.RowMid:
		return "MID"
	case engine.RowRear:
		return "REAR"
	}
	return "?"
}
