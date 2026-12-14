package textui

import (
	"fmt"
	"sort"
	"strings"
)

// A Theme says which color each kind of text is drawn in. Each field is an
// ANSI SGR code such as "32" (green) or "1;31" (bold red); "" means no color.
//
// To try a new scheme, add an entry to Themes and run
// go run ./cmd/hotseat -colors yourname
type Theme struct {
	Name string

	Hull     string // hull numbers (or the "full" color when HullByHealth is set)
	Armor    string
	Shield   string
	Supplies string
	Damage   string // damage numbers on weapons and in combat reports
	Command  string
	Life     string
	Range    string

	// HullByHealth makes hull numbers shift color as the ship is damaged:
	// Hull above 2/3, HullHurt above 1/3, HullCritical below that.
	HullByHealth bool
	HullHurt     string
	HullCritical string

	Own   string // names of the active player's ships and cards
	Enemy string // names of the opponent's ships

	Heading   string // turn banner, row labels, front line
	Note      string // [just deployed], [fired], unaffordable cards
	Destroyed string // destroyed ships, game over
}

// ANSI color codes, so themes read like words.
const (
	black   = "30"
	red     = "31"
	green   = "32"
	yellow  = "33"
	blue    = "34"
	magenta = "35"
	cyan    = "36"
	white   = "37"
	gray    = "90"

	brightRed     = "91"
	brightGreen   = "92"
	brightYellow  = "93"
	brightBlue    = "94"
	brightMagenta = "95"
	brightCyan    = "96"
	brightWhite   = "97"

	bold = "1"
)

func both(a, b string) string { return a + ";" + b }

// Plain draws no colors at all. It is the default, so tests and piped
// output stay plain text.
var Plain = Theme{Name: "none"}

// Themes holds every built-in color scheme by name.
var Themes = map[string]Theme{
	"none": Plain,
	"healthbar": {
		Name: "healthbar", HullByHealth: true,
		Hull: brightGreen, HullHurt: brightYellow, HullCritical: brightRed,
		Armor: white, Shield: brightCyan, Supplies: yellow,
		Damage: brightRed, Command: brightMagenta, Life: both(bold, brightGreen), Range: gray,
		Own: both(bold, brightWhite), Enemy: both(bold, brightWhite),
		Heading: both(bold, cyan), Note: gray, Destroyed: both(bold, red),
	},
	"classic": {
		Name: "classic",
		Hull: green, Armor: white, Shield: cyan, Supplies: yellow,
		Damage: red, Command: magenta, Life: both(bold, green), Range: gray,
		Own: bold, Enemy: bold,
		Heading: both(bold, cyan), Note: gray, Destroyed: both(bold, red),
	},
	"console": {
		Name: "console",
		Hull: yellow, Armor: brightWhite, Shield: brightBlue, Supplies: brightMagenta,
		Damage: brightRed, Command: brightYellow, Life: both(bold, yellow), Range: gray,
		Own: both(bold, yellow), Enemy: both(bold, yellow),
		Heading: both(bold, yellow), Note: gray, Destroyed: both(bold, red),
	},
	"faction": {
		Name: "faction",
		Hull: green, Armor: white, Shield: cyan, Supplies: yellow,
		Damage: red, Command: magenta, Life: bold, Range: gray,
		Own: both(bold, brightBlue), Enemy: both(bold, brightRed),
		Heading: bold, Note: gray, Destroyed: both(bold, red),
	},
}

// DefaultTheme is the scheme the hotseat program uses unless told otherwise.
const DefaultTheme = "healthbar"

// ThemeNames lists the built-in schemes, sorted.
func ThemeNames() []string {
	var names []string
	for n := range Themes {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// theme is the scheme in use. Only the hotseat program changes it.
var theme = Plain

// SetTheme picks the color scheme for everything this package draws.
func SetTheme(t Theme) { theme = t }

// UseTheme picks a built-in scheme by name.
func UseTheme(name string) error {
	t, ok := Themes[strings.ToLower(name)]
	if !ok {
		return fmt.Errorf("no color scheme %q (have: %s)", name, strings.Join(ThemeNames(), ", "))
	}
	theme = t
	return nil
}

// paint wraps s in a color code, or returns it unchanged for "".
func paint(code, s string) string {
	if code == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// hullColor picks the color for a ship at cur of max hull.
func hullColor(cur, max int) string {
	if !theme.HullByHealth || max <= 0 {
		return theme.Hull
	}
	switch {
	case cur*3 > max*2:
		return theme.Hull
	case cur*3 > max:
		return theme.HullHurt
	default:
		return theme.HullCritical
	}
}

// sideColor is the name color for something owned by an active-player-relative side.
func sideColor(mine bool) string {
	if mine {
		return theme.Own
	}
	return theme.Enemy
}
