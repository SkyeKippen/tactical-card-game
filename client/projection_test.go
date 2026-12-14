package client

import (
	"math"
	"testing"
)

func TestProjectionRoundTrip(t *testing.T) {
	p := tableProjection()
	for _, pt := range [][2]float64{{0.5, 0.5}, {TableW - 1, 0.5}, {0.5, TableH - 1}, {TableW / 2, TableH / 2}, {123, 456}, {900, 50}} {
		sx, sy := p.Project(pt[0], pt[1])
		x, y, ok := p.Unproject(sx, sy)
		if !ok || math.Abs(x-pt[0]) > 1e-6 || math.Abs(y-pt[1]) > 1e-6 {
			t.Errorf("%v -> screen (%.1f, %.1f) -> %v, %v, %v", pt, sx, sy, x, y, ok)
		}
	}
}

func TestProjectionLooksTilted(t *testing.T) {
	p := tableProjection()
	// The far (top) edge is narrower than the near (bottom) edge...
	tl, _ := p.Project(0, 0)
	tr, _ := p.Project(TableW, 0)
	bl, _ := p.Project(0, TableH)
	br, _ := p.Project(TableW, TableH)
	if tr-tl >= br-bl {
		t.Errorf("top edge %.0f px wide, bottom %.0f: want the top narrower", tr-tl, br-bl)
	}
	// ...the table is squashed vertically by roughly cos(25°)...
	_, top := p.Project(TableW/2, 0)
	_, bottom := p.Project(TableW/2, TableH)
	if k := (bottom - top) / (TableH * p.Scale); k < 0.85 || k > 0.95 {
		t.Errorf("vertical squash %.2f, want about cos 25° = 0.91", k)
	}
	// ...and it stays clear of the header and the sidebar.
	x0, y0, x1, y1 := p.Bounds()
	if x0 < 0 || y0 < 90 || x1 > sideX-10 || y1 > 800 {
		t.Errorf("table covers (%.0f,%.0f)-(%.0f,%.0f): overlaps the HUD", x0, y0, x1, y1)
	}
}

func TestUnprojectOffTable(t *testing.T) {
	p := tableProjection()
	for _, s := range [][2]float64{{5, 5}, {1300, 400}, {600, 880}} {
		if _, _, ok := p.Unproject(s[0], s[1]); ok {
			t.Errorf("screen point %v should be off the table", s)
		}
	}
}
