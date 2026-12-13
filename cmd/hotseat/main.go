// Command hotseat plays a game in the terminal, with both players taking
// turns at the same keyboard.
//
//	go run ./cmd/hotseat
//	go run ./cmd/hotseat -seed 42            replay the same shuffle
//	go run ./cmd/hotseat -deck1 starter -deck2 starter
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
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
	flag.Parse()

	if err := run(*seed, *deck1, *deck2); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(seed int64, deck1, deck2 string) error {
	defs, err := cards.Core()
	if err != nil {
		return err
	}
	decks, err := cards.Decks()
	if err != nil {
		return err
	}
	var lists [2][]string
	for i, name := range []string{deck1, deck2} {
		d, ok := decks[name]
		if !ok {
			var names []string
			for n := range decks {
				names = append(names, n)
			}
			sort.Strings(names)
			return fmt.Errorf("no deck %q (have: %s)", name, strings.Join(names, ", "))
		}
		lists[i] = d.List()
	}
	if seed == 0 {
		seed = time.Now().UnixNano() % 1_000_000
	}
	g, err := engine.NewGame(defs, lists, seed)
	if err != nil {
		return err
	}
	fmt.Printf("Fleet Commander hotseat · seed %d (use -seed %d to replay this shuffle)\n", seed, seed)
	textui.NewSession(g, os.Stdin, os.Stdout).Run()
	return nil
}
