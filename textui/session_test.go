package textui

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"cardgame/cards"
	"cardgame/engine"
)

// newGame builds a game where every card in both decks is cardID, so the
// hands are known without depending on the shuffle.
func newGame(t *testing.T, cardID string) *engine.Game {
	t.Helper()
	defs, err := cards.Core()
	if err != nil {
		t.Fatal(err)
	}
	deck := make([]string, 10)
	for i := range deck {
		deck[i] = cardID
	}
	g, err := engine.NewGame(defs, [2][]string{deck, deck}, 1)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// play feeds the lines to a session and returns everything it printed.
func play(g *engine.Game, lines ...string) string {
	var out bytes.Buffer
	NewSession(g, strings.NewReader(strings.Join(lines, "\n")+"\n"), &out).Run()
	return out.String()
}

func expectOut(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("output is missing %q\n---\n%s", w, out)
		}
	}
}

func TestDeployMoveAndErrors(t *testing.T) {
	g := newGame(t, "picket_corvette")
	out := play(g,
		"play 1",          // no row
		"play 9 close",    // no such card
		"play 1 sideways", // bad row
		"play 1 close",
		"fire #1 player", // just deployed
		"dance",
		"end",
	)
	expectOut(t, out,
		"ships need a row",
		"pick a card from your hand by its number",
		`"sideways" isn't a row`,
		"Player 1 deploys Picket Corvette",
		"isn't one of your deployed ships", // #1 is in someone's deck, not deployed
		`unknown command "dance"`,
		"Player 2's turn begins",
	)
	if len(g.Players[0].Board) != 1 || g.Active != 1 {
		t.Errorf("board=%d active=%d, want one ship and player 2 to act", len(g.Players[0].Board), g.Active)
	}
}

func TestTargetedOrderAsksAndWins(t *testing.T) {
	g := newGame(t, "torpedo_salvo")
	g.Players[1].Life = 4
	out := play(g,
		"end", "end", // torpedo costs 2: wait until player 1 has 2 command
		"play 1",
		"end", // not allowed while choosing
		"7",   // not an option
		"1",   // option 1 is always the enemy player for "any"
	)
	expectOut(t, out,
		"Player 1: choose a target for Torpedo Salvo",
		"1) Player 2",
		"a choice has to be made first",
		"that isn't one of the options",
		"Player 1 picks Player 2",
		"Player 2 takes 4 damage",
		"GAME OVER: Player 1 wins!",
	)
	if !g.Over || g.Winner != 0 {
		t.Error("player 1 should have won")
	}
}

func TestFireNeedsWeaponWhenShipHasTwo(t *testing.T) {
	g := newGame(t, "strike_frigate")
	g.Players[0].Command, g.Players[0].MaxCommand = 10, 10
	out := play(g, "play 1 close", "end", "end")
	ship := g.Players[0].Board[0]
	out = play(g, "fire #"+strconv.Itoa(int(ship))+" player", "targets "+strconv.Itoa(int(ship)))
	expectOut(t, out, "has 2 weapons, so say which", "Missile Rack", "Player 2 (player)")
}
