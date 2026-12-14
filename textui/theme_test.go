package textui

import (
	"strings"
	"testing"
)

func TestThemes(t *testing.T) {
	defer SetTheme(Plain)

	// Plain output has no escape codes.
	g := newGame(t, "picket_corvette")
	if out := play(g, "play 1 close", "end"); strings.Contains(out, "\x1b[") {
		t.Errorf("plain theme printed color codes:\n%s", out)
	}

	if err := UseTheme("nope"); err == nil {
		t.Error("UseTheme accepted an unknown scheme")
	}
	for _, name := range ThemeNames() {
		if err := UseTheme(name); err != nil {
			t.Fatal(err)
		}
		g := newGame(t, "picket_corvette")
		out := play(g, "play 1 close", "end")
		if name != "none" && !strings.Contains(out, "\x1b[") {
			t.Errorf("%s theme printed no colors", name)
		}
	}

	// Health bar: hull color follows damage.
	if err := UseTheme("healthbar"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		cur, max int
		want     string
	}{{3, 3, theme.Hull}, {2, 3, theme.HullHurt}, {1, 3, theme.HullCritical}, {5, 10, theme.HullHurt}, {3, 10, theme.HullCritical}} {
		if got := hullColor(c.cur, c.max); got != c.want {
			t.Errorf("hullColor(%d, %d) = %q, want %q", c.cur, c.max, got, c.want)
		}
	}
}
