package client

import (
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// ---- The connect screen -------------------------------------------------
//
// Three text boxes (server, room, callsign) and two buttons: CONNECT joins
// the room on the server, PRACTICE starts a local game against yourself.
// Tab moves between boxes, Enter connects.

type field struct {
	label string
	text  string
}

const panelX, panelY, panelW = ScreenW/2 - 280.0, 200.0, 560.0

func fieldRect(i int) Rect { return Rect{panelX + 40, panelY + 150 + float64(i)*78, panelW - 80, 44} }
func connectBtn() Rect {
	return Rect{panelX + 40, panelY + 150 + 3*78 + 10, (panelW - 80 - 16) * 0.6, 52}
}
func practiceBtn() Rect {
	b := connectBtn()
	return Rect{b.Right() + 16, b.Y, panelW - 80 - 16 - b.W, 52}
}

func (a *App) updateConnect() {
	f := &a.fields[a.focus]
	f.text += string(ebiten.AppendInputChars(nil))
	if repeat(ebiten.KeyBackspace) && len(f.text) > 0 {
		r := []rune(f.text)
		f.text = string(r[:len(r)-1])
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyTab) {
		step := 1
		if ebiten.IsKeyPressed(ebiten.KeyShift) {
			step = len(a.fields) - 1
		}
		a.focus = (a.focus + step) % len(a.fields)
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyNumpadEnter) {
		a.connect()
	}
	if !a.clicked() {
		return
	}
	for i := range a.fields {
		if fieldRect(i).Contains(a.mx, a.my) {
			a.focus = i
		}
	}
	switch {
	case connectBtn().Contains(a.mx, a.my):
		a.connect()
	case practiceBtn().Contains(a.mx, a.my):
		a.practice()
	}
}

// repeat is true when k was just pressed, and then every few frames
// while it's held, like a normal key repeat.
func repeat(k ebiten.Key) bool {
	d := inpututil.KeyPressDuration(k)
	return d == 1 || (d > 30 && d%4 == 0)
}

func (a *App) drawConnect(screen *ebiten.Image) {
	c := Canvas{Dst: screen, S: 1}
	// A faint grid behind everything, like the table.
	for x := 0.0; x < ScreenW; x += 40 {
		c.Line(x, 0, x, ScreenH, 1, rgba(0x5FE3FF, 0.05))
	}
	for y := 0.0; y < ScreenH; y += 40 {
		c.Line(0, y, ScreenW, y, 1, rgba(0x5FE3FF, 0.05))
	}

	panel := Rect{panelX, panelY, panelW, 500}
	c.Glow(panel, colCyan, 16)
	c.Fill(panel, rgba(0x081828, 0.92))
	c.Stroke(panel, 1.5, rgba(0x5FE3FF, 0.6))
	c.Text("FLEET COMMANDER", head(44), panel.CX(), panelY+34, Center, colCyan)
	c.Text("HOLO-TABLE LINK", mono(13), panel.CX(), panelY+92, Center, colDim)

	blink := (a.frame/30)%2 == 0
	for i, f := range a.fields {
		r := fieldRect(i)
		c.Text(f.label, mono(11), r.X, r.Y-18, Left, colDim)
		focused := i == a.focus
		edge := rgba(0x5FE3FF, 0.3)
		if focused {
			edge = colCyan
			c.Fill(r, rgba(0x5FE3FF, 0.06))
		}
		c.Stroke(r, 1, edge)
		shown := Fit(f.text, body(20), r.W-28)
		c.TextMid(shown, body(20), r.X+12, r.CY(), Left, colInk)
		if focused && blink {
			x := r.X + 12 + Width(shown, body(20)) + 2
			c.Line(x, r.Y+10, x, r.Bottom()-10, 2, colCyan)
		}
	}

	cb, pb := connectBtn(), practiceBtn()
	button(c, cb, true, cb.Contains(a.mx, a.my), true)
	c.TextMid("CONNECT", head(20), cb.CX(), cb.CY(), Center, colCyan)
	button(c, pb, false, pb.Contains(a.mx, a.my), true)
	c.TextMid("PRACTICE", head(20), pb.CX(), pb.CY(), Center, colInk)

	if a.status != "" {
		ink := colSoft
		if a.isError {
			ink = colAmber
		}
		for i, line := range Wrap(a.status, body(16), panelW-40) {
			c.Text(line, body(16), panel.CX(), panel.Bottom()+24+float64(i)*20, Center, ink)
		}
	}
	c.Text("Tab: next box · Enter: connect · Practice: play both fleets on this screen",
		mono(11), ScreenW/2, ScreenH-40, Center, fade(colDim, 0.8))
}
