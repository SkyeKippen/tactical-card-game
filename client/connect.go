package client

import (
	"cardgame/version"
	"strings"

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
	if a.waiting {
		a.updateWaiting()
		return
	}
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
	c := a.canvas(screen)
	if a.waiting {
		a.drawWaiting(screen, c)
		return
	}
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
	c.Text("HOLO-TABLE LINK · "+version.String(), mono(13), panel.CX(), panelY+92, Center, colDim)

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
	c.Text(version.String(), mono(11), ScreenW-24, ScreenH-40, Right, fade(colDim, 0.8))
}

// ---- Waiting for an opponent ---------------------------------------------
//
// Once connected, until a second player joins the room, the screen shows
// the How to play guide, with a CANCEL button to go back.

func cancelBtn() Rect { return Rect{ScreenW - 60 - 200, 44, 200, 50} }
func waitPanel() Rect { return Rect{60, 140, ScreenW - 120, ScreenH - 140 - 40} }
func waitBody() Rect  { p := waitPanel(); return Rect{p.X + 36, p.Y + 84, p.W - 72, p.H - 108} }

func (a *App) updateWaiting() {
	_, dy := ebiten.Wheel()
	a.waitScroll = max(0, min(a.waitScroll-dy*48, a.waitH-waitBody().H))
	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) || (a.clicked() && cancelBtn().Contains(a.mx, a.my)) {
		if a.conn != nil {
			a.conn.Close()
			a.conn = nil
		}
		a.waiting = false
		a.setStatus("", false)
	}
}

func (a *App) drawWaiting(screen *ebiten.Image, c Canvas) {
	for x := 0.0; x < ScreenW; x += 40 {
		c.Line(x, 0, x, ScreenH, 1, rgba(0x5FE3FF, 0.05))
	}
	for y := 0.0; y < ScreenH; y += 40 {
		c.Line(0, y, ScreenW, y, 1, rgba(0x5FE3FF, 0.05))
	}
	c.Text("FLEET COMMANDER", head(30), 60, 34, Left, colCyan)
	dots := strings.Repeat(".", a.frame/30%4)
	status := strings.TrimRight(a.status, ".")
	if status == "" {
		status = "Waiting for an opponent"
	}
	c.Text(status+dots, body(20), 60, 78, Left, colInk)
	if a.versionMsg != "" {
		c.Text(Fit(a.versionMsg, body(16), cancelBtn().X-80), body(16), 60, 108, Left, colAmber)
	}

	b := cancelBtn()
	button(c, b, false, b.Contains(a.mx, a.my), true)
	c.TextMid("CANCEL", head(20), b.CX(), b.CY(), Center, colInk)

	p := waitPanel()
	c.Glow(p, colCyan, 14)
	c.Fill(p, rgba(0x081828, 0.92))
	c.Stroke(p, 1.5, rgba(0x5FE3FF, 0.6))
	c.Text("HOW TO PLAY", head(32), p.X+36, p.Y+24, Left, colCyan)
	c.Text("WHILE YOU WAIT", mono(12), p.Right()-36, p.Y+36, Right, colDim)
	body := waitBody()
	a.waitH = a.drawScrolled(screen, c, body, a.waitScroll, func(c Canvas, r Rect) float64 { return drawGuide(c, r) })
	if a.waitH > body.H {
		c.Text("SCROLL FOR MORE", mono(11), p.Right()-36, p.Bottom()-22, Right, colDim)
	}
}
