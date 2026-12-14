// Command hotseat plays a game in the terminal, with both players taking
// turns at the same keyboard.
//
//	go run ./cmd/hotseat
//	go run ./cmd/hotseat -seed 42            replay the same shuffle
//	go run ./cmd/hotseat -deck1 starter -deck2 starter
//	go run ./cmd/hotseat -colors classic     try another color scheme
//	go run ./cmd/hotseat -nocolor            plain text (so does NO_COLOR=1)
//	go run ./cmd/hotseat -noclear            keep scrolling output instead of redrawing
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"cardgame/cards"
	"cardgame/engine"
	"cardgame/textui"
)

func main() {
	seed := flag.Int64("seed", 0, "shuffle seed (0 = pick one from the clock)")
	deck1 := flag.String("deck1", "starter", "deck for Player 1")
	deck2 := flag.String("deck2", "starter", "deck for Player 2")
	colors := flag.String("colors", textui.DefaultTheme, "color scheme: "+strings.Join(textui.ThemeNames(), ", "))
	noColor := flag.Bool("nocolor", false, "plain text, no colors")
	noClear := flag.Bool("noclear", false, "don't clear the screen and redraw after each command")
	flag.Parse()

	// NO_COLOR is a common convention (no-color.org): set to anything, it
	// turns colors off.
	if *noColor || os.Getenv("NO_COLOR") != "" {
		*colors = "none"
	}
	if err := textui.UseTheme(*colors); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}

	if err := run(*seed, *deck1, *deck2, !*noClear && isTerminal(os.Stdout)); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(seed int64, deck1, deck2 string, clear bool) error {
	defs, err := cards.Core()
	if err != nil {
		return err
	}
	var lists [2][]string
	for i, name := range []string{deck1, deck2} {
		if lists[i], err = cards.DeckList(name); err != nil {
			return err
		}
	}
	if seed == 0 {
		seed = time.Now().UnixNano() % 1_000_000
	}
	g, err := engine.NewGame(defs, lists, seed)
	if err != nil {
		return err
	}
	intro := fmt.Sprintf("Fleet Commander hotseat · seed %d (use -seed %d to replay this shuffle)\n", seed, seed)
	sess := textui.NewSession(g, os.Stdin, os.Stdout)
	if clear {
		sess.Intro = intro
	} else {
		fmt.Print(intro)
	}
	sess.Interrupts = interrupts()
	sess.ClearScreen = clear
	sess.Run()
	return nil
}

// interrupts catches Ctrl+C so the session can ask before exiting, instead
// of the program dying mid-game.
func interrupts() <-chan struct{} {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	out := make(chan struct{})
	go func() {
		for range sig {
			out <- struct{}{}
		}
	}()
	return out
}

// isTerminal reports whether f is a terminal rather than a file or pipe, so
// screen clearing is skipped when output is being saved.
func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
