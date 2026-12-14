package client

import (
	_ "embed"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// ---- The holo-table projection ------------------------------------------
//
// The table is drawn flat, like a map lying on a desk, into an off-screen
// image. Then a shader draws that image onto the screen as if the map were
// tipped away from you by Tilt degrees and seen through a camera that sits
// Dist pixels in front of the screen. Far things (the top of the table)
// come out a bit smaller than near things (the bottom), which is what
// makes it read as a surface in 3D rather than a squashed rectangle.
//
// Clicks go the other way: Unproject takes a point on the screen and
// works out which point of the flat table is under it, so all hit-testing
// on the table happens in flat table coordinates, where every column and
// ship is a plain rectangle.
//
// The maths, for a table point (u, v) measured from the Pivot:
//
//	tipping the table back by θ:  y = v·cosθ,  distance away z = -v·sinθ
//	perspective:                  screen = Center + Scale·(u, y)·Dist/(Dist+z)

//
// (the top of the table, v < 0, moves away from you, so it shrinks).
//
// and solving that backwards for (u, v) gives Unproject. The shader runs
// the same backwards formula for every pixel on the screen: "which bit of
// the table belongs here?"

// Projection describes where and how the flat table appears on screen.
type Projection struct {
	TableW, TableH float64    // size of the flat table, in table pixels
	Pivot          [2]float64 // the table point the tilt turns around
	Center         [2]float64 // where Pivot lands on the screen
	TiltDeg        float64    // 0 = seen straight from above
	Dist           float64    // camera distance; smaller = stronger perspective
	Scale          float64    // overall size on screen
}

func (p Projection) sincos() (sin, cos float64) {
	return math.Sincos(p.TiltDeg * math.Pi / 180)
}

// Project maps a point on the flat table to the screen.
func (p Projection) Project(x, y float64) (sx, sy float64) {
	sin, cos := p.sincos()
	u, v := x-p.Pivot[0], y-p.Pivot[1]
	f := p.Dist / (p.Dist - v*sin)
	return p.Center[0] + p.Scale*u*f, p.Center[1] + p.Scale*v*cos*f
}

// Unproject maps a screen point back onto the flat table. ok is false
// when the point isn't over the table at all.
func (p Projection) Unproject(sx, sy float64) (x, y float64, ok bool) {
	sin, cos := p.sincos()
	px, py := (sx-p.Center[0])/p.Scale, (sy-p.Center[1])/p.Scale
	k := py / p.Dist
	den := cos + k*sin
	if den <= 1e-6 {
		return 0, 0, false // above the horizon: no table there
	}
	v := k * p.Dist / den
	u := px * (p.Dist - v*sin) / p.Dist
	x, y = u+p.Pivot[0], v+p.Pivot[1]
	return x, y, x >= 0 && y >= 0 && x < p.TableW && y < p.TableH
}

// Bounds is the screen rectangle the projected table covers.
func (p Projection) Bounds() (x0, y0, x1, y1 float64) {
	x0, y0 = math.Inf(1), math.Inf(1)
	x1, y1 = math.Inf(-1), math.Inf(-1)
	for _, c := range [][2]float64{{0, 0}, {p.TableW, 0}, {0, p.TableH}, {p.TableW, p.TableH}} {
		sx, sy := p.Project(c[0], c[1])
		x0, y0 = math.Min(x0, sx), math.Min(y0, sy)
		x1, y1 = math.Max(x1, sx), math.Max(y1, sy)
	}
	return
}

//go:embed holo.kage
var holoShaderSrc []byte

var holoShader *ebiten.Shader

func loadShader() error {
	if holoShader != nil {
		return nil
	}
	s, err := ebiten.NewShader(holoShaderSrc)
	if err != nil {
		return err
	}
	holoShader = s
	return nil
}

// drawProjected draws the flat table image, with the effects layer fx added
// on top, onto dst through the shader. Both images are ss times larger than
// TableW×TableH (drawn supersampled, so text stays sharp after it has been
// squeezed by the perspective). glitch (0..1) shakes the hologram.
func (p Projection) drawProjected(dst, table, fx *ebiten.Image, ss float64, glow [3]float32, t, glitch float64) {
	x0, y0, x1, y1 := p.Bounds()
	const margin = 40 // room for the glow around the edge
	x0, y0, x1, y1 = x0-margin, y0-margin, x1+margin, y1+margin
	sin, cos := p.sincos()
	vs := []ebiten.Vertex{
		{DstX: float32(x0), DstY: float32(y0), ColorA: 1},
		{DstX: float32(x1), DstY: float32(y0), ColorA: 1},
		{DstX: float32(x0), DstY: float32(y1), ColorA: 1},
		{DstX: float32(x1), DstY: float32(y1), ColorA: 1},
	}
	is := []uint16{0, 1, 2, 1, 3, 2}
	op := &ebiten.DrawTrianglesShaderOptions{
		Images: [4]*ebiten.Image{table, fx},
		Uniforms: map[string]any{
			"Center":    []float32{float32(p.Center[0]), float32(p.Center[1])},
			"Pivot":     []float32{float32(p.Pivot[0]), float32(p.Pivot[1])},
			"TableSize": []float32{float32(p.TableW), float32(p.TableH)},
			"Dist":      float32(p.Dist),
			"Sin":       float32(sin),
			"Cos":       float32(cos),
			"Scale":     float32(p.Scale),
			"SS":        float32(ss),
			"Glow":      glow[:],
			"Time":      float32(t),
			"Glitch":    float32(glitch),
		},
	}
	dst.DrawTrianglesShader(vs, is, holoShader, op)
}
