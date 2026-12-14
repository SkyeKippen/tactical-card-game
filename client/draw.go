package client

import (
	"bytes"
	"embed"
	"image/color"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// ---- Colours (from the approved mock-up, board D) -------------------------

var (
	colBG       = rgb(0x03070D)
	colCyan     = rgb(0x5FE3FF) // you
	colAmber    = rgb(0xFFB547) // the enemy
	colInk      = rgb(0xCFEFFF) // ordinary text
	colDim      = rgb(0x8FB3C8) // labels
	colSoft     = rgb(0xA9C7D8) // secondary text
	colWhite    = rgb(0xFFFFFF)
	colRed      = rgb(0xFF5C6C)
	colTableBG  = rgba(0x081828, 0.6)
	colGridLine = rgba(0x5FE3FF, 0.12)
)

func rgb(hex uint32) color.RGBA { return rgba(hex, 1) }

// rgba returns a premultiplied colour, which is what Ebitengine expects.
func rgba(hex uint32, a float64) color.RGBA {
	r, g, b := float64(hex>>16&0xff), float64(hex>>8&0xff), float64(hex&0xff)
	return color.RGBA{uint8(r * a), uint8(g * a), uint8(b * a), uint8(255 * a)}
}

// fade returns c with its opacity multiplied by a.
func fade(c color.RGBA, a float64) color.RGBA {
	return color.RGBA{uint8(float64(c.R) * a), uint8(float64(c.G) * a), uint8(float64(c.B) * a), uint8(float64(c.A) * a)}
}

// ---- Fonts ----------------------------------------------------------------

//go:embed assets/fonts/*.ttf
var fontFiles embed.FS

// The four typefaces, both under the SIL Open Font License (the licence
// texts sit next to the font files).
var (
	fontHead     *text.GoTextFaceSource // Rajdhani Bold: headings, names
	fontHeadSemi *text.GoTextFaceSource // Rajdhani SemiBold: body text
	fontMono     *text.GoTextFaceSource // IBM Plex Mono: numbers, stats
	fontMonoMed  *text.GoTextFaceSource
)

func loadFonts() error {
	load := func(name string) (*text.GoTextFaceSource, error) {
		b, err := fontFiles.ReadFile("assets/fonts/" + name)
		if err != nil {
			return nil, err
		}
		return text.NewGoTextFaceSource(bytes.NewReader(b))
	}
	var err error
	for _, f := range []struct {
		dst  **text.GoTextFaceSource
		name string
	}{
		{&fontHead, "Rajdhani-Bold.ttf"},
		{&fontHeadSemi, "Rajdhani-SemiBold.ttf"},
		{&fontMono, "IBMPlexMono-Regular.ttf"},
		{&fontMonoMed, "IBMPlexMono-Medium.ttf"},
	} {
		if *f.dst, err = load(f.name); err != nil {
			return err
		}
	}
	return nil
}

// Font picks a typeface and size.
type Font struct {
	Src  *text.GoTextFaceSource
	Size float64
}

func head(size float64) Font { return Font{fontHead, size} }
func body(size float64) Font { return Font{fontHeadSemi, size} }
func mono(size float64) Font { return Font{fontMono, size} }

// ---- Canvas ---------------------------------------------------------------

// Canvas draws onto an image in logical coordinates, multiplied by S. The
// table is drawn with S=2 (supersampled for the projection), the rest of
// the screen with S=1; the drawing code is the same either way.
type Canvas struct {
	Dst *ebiten.Image
	S   float64
	// Alpha, when between 0 and 1, makes everything drawn see-through
	// (used to fade ships in as they deploy). 0 means fully solid.
	Alpha float64
	// OX, OY shift everything, in real pixels (centres the picture when
	// the window's shape isn't 16:9).
	OX, OY float64
}

// k applies the canvas's Alpha to a colour.
func (c Canvas) k(col color.Color) color.Color {
	if c.Alpha <= 0 || c.Alpha >= 1 {
		return col
	}
	r, g, b, a := col.RGBA()
	f := c.Alpha
	return color.RGBA64{uint16(float64(r) * f), uint16(float64(g) * f), uint16(float64(b) * f), uint16(float64(a) * f)}
}

type Rect struct{ X, Y, W, H float64 }

func (r Rect) Contains(x, y float64) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}
func (r Rect) Inset(d float64) Rect { return Rect{r.X + d, r.Y + d, r.W - 2*d, r.H - 2*d} }
func (r Rect) CX() float64          { return r.X + r.W/2 }
func (r Rect) CY() float64          { return r.Y + r.H/2 }
func (r Rect) Bottom() float64      { return r.Y + r.H }
func (r Rect) Right() float64       { return r.X + r.W }

func (c Canvas) f(v float64) float32  { return float32(v * c.S) }      // a length
func (c Canvas) fx(x float64) float32 { return float32(x*c.S + c.OX) } // a position
func (c Canvas) fy(y float64) float32 { return float32(y*c.S + c.OY) }

func (c Canvas) Fill(r Rect, col color.Color) {
	vector.DrawFilledRect(c.Dst, c.fx(r.X), c.fy(r.Y), c.f(r.W), c.f(r.H), c.k(col), false)
}

// Stroke draws a rectangle outline whose line sits inside r.
func (c Canvas) Stroke(r Rect, width float64, col color.Color) {
	r = r.Inset(width / 2)
	vector.StrokeRect(c.Dst, c.fx(r.X), c.fy(r.Y), c.f(r.W), c.f(r.H), c.f(width), c.k(col), true)
}

// Glow fakes a soft light around r with a few widening, fading outlines.
func (c Canvas) Glow(r Rect, col color.RGBA, size float64) {
	const steps = 6
	for i := 1; i <= steps; i++ {
		d := size * float64(i) / steps
		a := 0.22 * (1 - float64(i-1)/steps)
		c.Stroke(r.Inset(-d), size/steps+0.5, fade(col, a))
	}
}

func (c Canvas) Line(x0, y0, x1, y1, width float64, col color.Color) {
	vector.StrokeLine(c.Dst, c.fx(x0), c.fy(y0), c.fx(x1), c.fy(y1), c.f(width), c.k(col), true)
}

func (c Canvas) Circle(x, y, r float64, col color.Color) {
	vector.DrawFilledCircle(c.Dst, c.fx(x), c.fy(y), c.f(r), c.k(col), true)
}

func (c Canvas) Ring(x, y, r, width float64, col color.Color) {
	vector.StrokeCircle(c.Dst, c.fx(x), c.fy(y), c.f(r), c.f(width), c.k(col), true)
}

func (c Canvas) face(f Font) *text.GoTextFace {
	return &text.GoTextFace{Source: f.Src, Size: f.Size * c.S}
}

// Align is where a text's anchor point is.
type Align int

const (
	Left Align = iota
	Center
	Right
)

// Text draws one line with its top edge at y.
func (c Canvas) Text(s string, f Font, x, y float64, align Align, col color.Color) {
	op := &text.DrawOptions{}
	op.GeoM.Translate(x*c.S+c.OX, y*c.S+c.OY)
	op.ColorScale.ScaleWithColor(c.k(col))
	op.PrimaryAlign = [...]text.Align{text.AlignStart, text.AlignCenter, text.AlignEnd}[align]
	text.Draw(c.Dst, s, c.face(f), op)
}

// TextMid draws one line vertically centred on y.
func (c Canvas) TextMid(s string, f Font, x, y float64, align Align, col color.Color) {
	op := &text.DrawOptions{}
	op.GeoM.Translate(x*c.S+c.OX, y*c.S+c.OY)
	op.ColorScale.ScaleWithColor(c.k(col))
	op.PrimaryAlign = [...]text.Align{text.AlignStart, text.AlignCenter, text.AlignEnd}[align]
	op.SecondaryAlign = text.AlignCenter
	text.Draw(c.Dst, s, c.face(f), op)
}

// Width is how wide s would be, in logical pixels.
func Width(s string, f Font) float64 {
	return text.Advance(s, &text.GoTextFace{Source: f.Src, Size: f.Size})
}

// Wrap splits s into lines no wider than w.
func Wrap(s string, f Font, w float64) []string {
	var lines []string
	var cur string
	for _, word := range strings.Fields(s) {
		try := word
		if cur != "" {
			try = cur + " " + word
		}
		if cur != "" && Width(try, f) > w {
			lines = append(lines, cur)
			cur = word
		} else {
			cur = try
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// Fit shortens s with "…" until it fits in w.
func Fit(s string, f Font, w float64) string {
	if Width(s, f) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && Width(string(r)+"…", f) > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// ---- Ship silhouettes -----------------------------------------------------

// Wireframe outlines in a 56×34 box, the same shapes as the mock-up. Each
// shape is a list of polylines; the ship points right (towards the enemy
// when it's yours) and is mirrored for the enemy.
var silhouettes = map[string][][][2]float64{
	"corvette":   {{{4, 17}, {30, 8}, {52, 17}, {30, 26}, {4, 17}}},
	"frigate":    {{{2, 17}, {22, 5}, {52, 12}, {52, 22}, {22, 29}, {2, 17}}, {{22, 5}, {22, 29}}},
	"battleship": {{{2, 17}, {14, 3}, {54, 7}, {54, 27}, {14, 31}, {2, 17}}, {{14, 3}, {14, 31}}, {{30, 5}, {30, 29}}},
	"tender":     {{{6, 9}, {50, 9}, {50, 25}, {6, 25}, {6, 9}}, {{6, 17}, {50, 17}}},
	"fireship":   {{{4, 17}, {28, 6}, {52, 17}, {28, 28}, {4, 17}}, {{16, 17}, {40, 17}}},
}

// hullShape picks the silhouette for a card. Until there's real art, every
// card id maps to one of the five outlines.
func hullShape(def string) string {
	switch def {
	case "picket_corvette":
		return "corvette"
	case "strike_frigate":
		return "frigate"
	case "artillery_battleship":
		return "battleship"
	case "supply_tender":
		return "tender"
	case "fireship":
		return "fireship"
	}
	return "frigate"
}

// Ship draws a silhouette centred on (cx, cy), k times its 56×34 size.
func (c Canvas) Ship(shape string, cx, cy, k float64, mirror bool, col color.RGBA) {
	draw := func(width float64, col color.Color) {
		for _, line := range silhouettes[shape] {
			for i := 1; i < len(line); i++ {
				a, b := line[i-1], line[i]
				ax, bx := a[0]-28, b[0]-28
				if mirror {
					ax, bx = -ax, -bx
				}
				c.Line(cx+ax*k, cy+(a[1]-17)*k, cx+bx*k, cy+(b[1]-17)*k, width, col)
			}
		}
	}
	draw(6, fade(col, 0.15)) // soft glow under the lines
	draw(2, col)
}
