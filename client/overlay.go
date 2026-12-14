package client

import (
	"cardgame/version"
	"fmt"
	"image"
	"sort"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"

	"cardgame/engine"
)

// ---- Options menu, How to play and the Card encyclopedia ---------------
//
// An OPTIONS button at the top of the battle screen opens a dropdown.
// Each entry opens a window over the table (Esc, the × or a click outside
// closes it; the mouse wheel scrolls). New entries go in menuItems.
//
// The How to play guide is also shown on its own while you wait for an
// opponent to join (see drawWaiting).

type overlay int

const (
	ovNone overlay = iota
	ovHowTo
	ovCards
)

var menuItems = []struct {
	label string
	open  overlay
}{
	{"HOW TO PLAY", ovHowTo},
	{"CARD ENCYCLOPEDIA", ovCards},
}

func menuBtn() Rect { return Rect{sideX - 20 - 170, 30, 170, 44} }

func menuItemRect(i int) Rect {
	b := menuBtn()
	const w = 260.0
	return Rect{b.Right() - w, b.Bottom() + 6 + float64(i)*46, w, 46}
}

func overlayPanel() Rect { return Rect{ScreenW/2 - 580, 60, 1160, 790} }
func overlayClose() Rect { p := overlayPanel(); return Rect{p.Right() - 64, p.Y + 16, 44, 44} }
func overlayBody() Rect  { p := overlayPanel(); return Rect{p.X + 36, p.Y + 88, p.W - 72, p.H - 112} }

// menuState is the dropdown and the window it opened.
type menuState struct {
	open     bool    // dropdown showing
	shown    overlay // window showing
	scroll   float64 // how far the window's contents are scrolled
	contentH float64 // height of the window's contents (from the last draw)
}

// updateMenu handles the options button, its dropdown and any open
// window. It returns true when it used this frame's input, so the battle
// screen underneath shouldn't react to it.
func (a *App) updateMenu() bool {
	mu := &a.menu
	esc := inpututil.IsKeyJustPressed(ebiten.KeyEscape)
	if mu.shown != ovNone {
		_, dy := ebiten.Wheel()
		mu.scroll -= dy * 48
		body := overlayBody()
		mu.scroll = max(0, min(mu.scroll, mu.contentH-body.H))
		if esc || inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) ||
			(a.clicked() && (overlayClose().Contains(a.mx, a.my) || !overlayPanel().Contains(a.mx, a.my))) {
			mu.shown = ovNone
		}
		return true // the window covers the table: nothing gets through
	}
	if mu.open {
		if esc || inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) {
			mu.open = false
			return true
		}
		if a.clicked() {
			for i, it := range menuItems {
				if menuItemRect(i).Contains(a.mx, a.my) {
					mu.shown, mu.scroll, mu.contentH = it.open, 0, 0
				}
			}
			mu.open = false // any click closes the dropdown
			return true
		}
		return false
	}
	if a.clicked() && menuBtn().Contains(a.mx, a.my) {
		mu.open = true
		return true
	}
	return false
}

func (a *App) drawMenu(screen *ebiten.Image, c Canvas) {
	mu := &a.menu
	b := menuBtn()
	button(c, b, mu.open, b.Contains(a.mx, a.my), true)
	c.TextMid("OPTIONS", head(18), b.X+18, b.CY(), Left, colCyan)
	chevron(c, b.Right()-24, b.CY(), mu.open)
	if mu.open {
		for i, it := range menuItems {
			r := menuItemRect(i)
			c.Fill(r, colBG)
			button(c, r, false, r.Contains(a.mx, a.my), true)
			c.TextMid(it.label, head(17), r.X+18, r.CY(), Left, colInk)
		}
		last := menuItemRect(len(menuItems) - 1)
		c.Text("FLEET COMMANDER "+version.String(), mono(11), last.Right()-4, last.Bottom()+8, Right, colDim)
	}
	switch mu.shown {
	case ovHowTo:
		a.drawWindow(screen, c, "HOW TO PLAY", func(c Canvas, r Rect) float64 { return drawGuide(c, r) })
	case ovCards:
		a.drawWindow(screen, c, "CARD ENCYCLOPEDIA", func(c Canvas, r Rect) float64 { return a.m.drawEncyclopedia(c, r) })
	}
}

// chevron draws a small ▾ (or ▴ when up).
func chevron(c Canvas, x, y float64, up bool) {
	d := 5.0
	if up {
		d = -d
	}
	c.Line(x-6, y-d/2, x, y+d/2, 2, colCyan)
	c.Line(x, y+d/2, x+6, y-d/2, 2, colCyan)
}

// drawWindow draws a window over the screen; content draws its contents
// into r (top-left at r.X, r.Y, width r.W) and returns their height.
func (a *App) drawWindow(screen *ebiten.Image, c Canvas, title string, content func(Canvas, Rect) float64) {
	mu := &a.menu
	c.Fill(Rect{0, 0, ScreenW, ScreenH}, rgba(0x03070D, 0.7))
	p := overlayPanel()
	c.Glow(p, colCyan, 14)
	c.Fill(p, colBG)
	c.Fill(p, rgba(0x5FE3FF, 0.03))
	c.Stroke(p, 1.5, rgba(0x5FE3FF, 0.7))
	c.Text(title, head(32), p.X+36, p.Y+24, Left, colCyan)
	x := overlayClose()
	button(c, x, false, x.Contains(a.mx, a.my), true)
	c.Line(x.X+14, x.Y+14, x.Right()-14, x.Bottom()-14, 2, colInk)
	c.Line(x.Right()-14, x.Y+14, x.X+14, x.Bottom()-14, 2, colInk)

	body := overlayBody()
	mu.contentH = a.drawScrolled(screen, c, body, mu.scroll, content)
	if mu.contentH > body.H { // scrollbar
		track := Rect{body.Right() + 14, body.Y, 4, body.H}
		c.Fill(track, rgba(0x5FE3FF, 0.1))
		h := track.H * body.H / mu.contentH
		y := track.Y + (track.H-h)*mu.scroll/(mu.contentH-body.H)
		c.Fill(Rect{track.X, y, track.W, h}, rgba(0x5FE3FF, 0.6))
		c.Text("SCROLL FOR MORE", mono(11), p.Right()-36, p.Bottom()-22, Right, colDim)
	}
}

// drawScrolled draws content into body, shifted up by scroll and clipped
// to body, and returns the content's height.
func (a *App) drawScrolled(screen *ebiten.Image, c Canvas, body Rect, scroll float64, content func(Canvas, Rect) float64) float64 {
	clip := image.Rect(int(body.X*c.S+c.OX), int(body.Y*c.S+c.OY), int(body.Right()*c.S+c.OX)+1, int(body.Bottom()*c.S+c.OY)+1)
	cc := c
	cc.Dst = screen.SubImage(clip).(*ebiten.Image) // same coordinates, drawing clipped to body
	return content(cc, Rect{body.X, body.Y - scroll, body.W, body.H})
}

// ---- How to play --------------------------------------------------------

var guide = []struct{ title, text string }{
	{"THE GOAL", "Two fleets face each other across the holo-table, each led by an Admiral with 20 strength (the big number in each side's box). Bring the enemy Admiral down to 0 to win. Their ships screen them: the Admiral can only be attacked once their side has no ships left on the field."},
	{"YOUR TURN", "At the start of your turn you draw a card and get your Command back, one more than last turn, up to 10. Spend Command on cards from your hand, give orders to your ships, then press END TURN."},
	{"THE TABLE", "The enemy is on the left, you're on the right. Each side has three rows, Close, Mid and Rear, with room for 4 ships each. Distance between two rows is their numbers added together, minus 1: Close to Close is 1, Rear to Rear is 5. The enemy Admiral counts as sitting in their Rear row."},
	{"FIRING", "Click one of your ships to see its close-up, then pick a weapon on the right (or press 1-4); click the ship again to bring the close-up back. The enemy rows it can reach light up with their distance. Click a lit ship to fire, or the enemy's box once all their ships are gone and the Admiral is in range. Each weapon fires once per turn, some use supplies, and a ship can't fire on the turn it's deployed."},
	{"CLOSING THE GAP", "While the enemy's Close row is empty, every ship in your Close row gets +1 max range, so short-range ships can reach the enemy's Mid row. Weapons show the bonus as (+1). The same goes for the enemy when your Close row is empty."},
	{"MISSILES AND POINT DEFENSE", "Missile weapons can be shot down on the way. Every Picket Corvette on the defending side gets its own 25% roll to stop each missile, so one corvette stops 25%, two about 44%, four about 68%. A missile that's shot down does no damage. The weapon's button shows the current chance."},
	{"DAMAGE", "A hit hits the shields first. Whatever gets through is reduced by the ship's armor, then comes off its hull. At 0 hull the ship is destroyed. Shields recharge at the start of their owner's turn, so spread fire or focus it, depending on the target."},
	{"MOVING", "Select a ship and press MOVE, then click the next row over. You pay the supplies straight away; the ship arrives after 1 or 2 turns and keeps fighting from its old row on the way."},
	{"CARDS", "Ship cards cost Command and go into one of your rows: click the card, then a lit row. Order cards are one-off effects, and some ask you to pick a target. Supplies are limited: Supply Tenders and Emergency Resupply top them up."},
	{"CONTROLS", "Left-click: select, fire, play a card. Right-click or Esc: back out. 1-4: pick a weapon. Click any ship, yours or the enemy's, for a close-up of its stats. OPTIONS at the top opens this guide and the card encyclopedia."},
}

// drawGuide lays the guide out in two columns, each section going into
// whichever column is shorter, and returns the height used.
func drawGuide(c Canvas, r Rect) float64 {
	const gap = 40.0
	colW := (r.W - gap) / 2
	var hs [2]float64
	for _, s := range guide {
		i := 0
		if hs[1] < hs[0] {
			i = 1
		}
		x, y := r.X+float64(i)*(colW+gap), r.Y+hs[i]
		c.Line(x, y+2, x+28, y+2, 2, colCyan)
		c.Text(s.title, head(22), x, y+10, Left, colCyan)
		y += 42
		for _, line := range Wrap(s.text, body(18), colW-24) { // a little slack: text is a bit wider when scaled up
			c.Text(line, body(18), x, y, Left, colInk)
			y += 25
		}
		hs[i] = y + 26 - r.Y
	}
	return max(hs[0], hs[1])
}

// ---- Card encyclopedia --------------------------------------------------

// encyclopedia lists every card: ships first, then orders, cheapest first.
func (m *Model) encyclopedia() []*engine.CardDef {
	var out []*engine.CardDef
	for _, d := range m.Defs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Type != b.Type {
			return a.Type == engine.TypeShip
		}
		if a.Cost != b.Cost {
			return a.Cost < b.Cost
		}
		return a.Name < b.Name
	})
	return out
}

const encCols = 3

func (m *Model) drawEncyclopedia(c Canvas, r Rect) float64 {
	const gap = 20.0
	w := (r.W - gap*(encCols-1)) / encCols
	y := r.Y
	defs := m.encyclopedia()
	for row := 0; row < len(defs); row += encCols {
		end := min(row+encCols, len(defs))
		h := 0.0
		for _, d := range defs[row:end] {
			h = max(h, entryHeight(d, w))
		}
		for i, d := range defs[row:end] {
			drawEntry(c, d, Rect{r.X + float64(i)*(w+gap), y, w, h})
		}
		y += h + gap
	}
	return y - r.Y
}

// entryLines is what an entry says under its name and picture.
func entryLines(d *engine.CardDef) (stats []string, weapons [][2]string) {
	if d.Type != engine.TypeShip {
		return nil, nil
	}
	shield := fmt.Sprint(d.Shield)
	if d.ShieldRegen > 0 {
		shield += fmt.Sprintf(" (+%d/turn)", d.ShieldRegen)
	}
	stats = []string{
		fmt.Sprintf("HULL %d · ARMOR %d", d.Hull, d.Armor),
		"SHIELDS " + shield,
		fmt.Sprintf("SUPPLIES %d", d.Supplies),
		fmt.Sprintf("MOVE %d SUPPLY · %d TURN%s", d.MoveCost, max(1, d.MoveTurns), plural(max(1, d.MoveTurns))),
	}
	if d.Intercept > 0 {
		stats = append(stats, fmt.Sprintf("POINT DEFENSE %d%% VS MISSILES", d.Intercept))
	}
	for _, wp := range d.Weapons {
		rng := fmt.Sprint(wp.MinRange)
		if wp.MaxRange != wp.MinRange {
			rng = fmt.Sprintf("%d-%d", wp.MinRange, wp.MaxRange)
		}
		info := fmt.Sprintf("%d DMG · RANGE %s", wp.Damage, rng)
		if wp.SupplyCost > 0 {
			info += fmt.Sprintf(" · %d SUP", wp.SupplyCost)
		}
		if wp.Interceptable {
			info += " · MISSILE"
		}
		weapons = append(weapons, [2]string{strings.ToUpper(wp.Name), info})
	}
	return stats, weapons
}

func entryHeight(d *engine.CardDef, w float64) float64 {
	stats, weapons := entryLines(d)
	h := 18 + 30 + 24 + 16.0 // name, type line, padding
	if d.Type == engine.TypeShip {
		h += 64 // picture
	}
	h += float64(len(stats)) * 21
	if len(stats) > 0 {
		h += 10
	}
	h += float64(len(weapons)) * 44
	h += float64(len(Wrap(d.Text, body(17), w-36)))*22 + 12
	return h
}

func drawEntry(c Canvas, d *engine.CardDef, r Rect) {
	ship := d.Type == engine.TypeShip
	ink := colCyan
	if !ship {
		ink = rgb(0xB8F3FF)
	}
	c.Fill(r, rgba(0x5FE3FF, 0.04))
	c.Stroke(r, 1, rgba(0x5FE3FF, 0.35))
	x, w := r.X+18, r.W-36
	y := r.Y + 16

	// Cost in a box at the top right, like a hand card.
	cost := Rect{r.Right() - 18 - 34, y, 34, 34}
	c.Stroke(cost, 1.5, ink)
	c.TextMid(fmt.Sprint(d.Cost), head(22), cost.CX(), cost.CY(), Center, ink)

	c.Text(Fit(strings.ToUpper(d.Name), head(24), w-44), head(24), x, y, Left, ink)
	y += 30
	kind := "SHIP"
	if !ship {
		kind = "ORDER"
	}
	c.Text(fmt.Sprintf("%s · %d COMMAND", kind, d.Cost), mono(12), x, y, Left, colDim)
	y += 24
	if ship {
		c.Ship(hullShape(d.ID), r.CX(), y+28, 1.5, false, ink)
		y += 64
	}
	stats, weapons := entryLines(d)
	for _, s := range stats {
		c.Text(s, mono(13), x, y, Left, colSoft)
		y += 21
	}
	if len(stats) > 0 {
		y += 10
	}
	for _, wp := range weapons {
		c.Text(wp[0], head(18), x, y, Left, colInk)
		c.Text(wp[1], mono(12), x, y+21, Left, colSoft)
		y += 44
	}
	for _, line := range Wrap(d.Text, body(17), w) {
		c.Text(line, body(17), x, y, Left, colInk)
		y += 22
	}
}
