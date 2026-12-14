package textui

import (
	"bytes"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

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

func TestTargetedOrderAsksForAnEnemyShip(t *testing.T) {
	defs, err := cards.Core()
	if err != nil {
		t.Fatal(err)
	}
	torpedoes := make([]string, 10)
	corvettes := make([]string, 10)
	for i := range torpedoes {
		torpedoes[i], corvettes[i] = "torpedo_salvo", "picket_corvette"
	}
	g, err := engine.NewGame(defs, [2][]string{torpedoes, corvettes}, 1)
	if err != nil {
		t.Fatal(err)
	}
	g.Players[0].Command, g.Players[0].MaxCommand = 5, 5
	out := play(g,
		"play 1",       // no enemy ships yet: refused
		"end",          // Player 2 deploys a corvette
		"play 1 close", //
		"end",
		"play 1",
		"end", // not allowed while choosing
		"7",   // not an option
		"1",   // the only option: the corvette
	)
	expectOut(t, out,
		"this card has nothing it can target right now",
		"Player 1: choose a target for Torpedo Salvo",
		"(an enemy ship)",
		"a choice has to be made first",
		"that isn't one of the options",
		"Player 1 picks Picket Corvette",
		"shields absorb 2",
		"2 hull damage",
	)
	if p := g.Pending; p != nil {
		t.Fatalf("still choosing: %+v", p)
	}
}

func TestWinAtZeroLife(t *testing.T) {
	g := newGame(t, "strike_frigate")
	g.Players[0].Command, g.Players[0].MaxCommand = 10, 10
	g.Players[1].Life = 3
	play(g, "play 1 close", "end", "end")
	ship := strconv.Itoa(int(g.Players[0].Board[0]))
	out := play(g, "fire #"+ship+" 2 player") // Missile Rack from close reaches the enemy rear
	expectOut(t, out, "Player 2 takes 3 damage", "GAME OVER: Player 1 wins!")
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

func TestCtrlCAsksBeforeExit(t *testing.T) {
	g := newGame(t, "picket_corvette")
	inR, inW := io.Pipe()
	var out syncBuffer
	intr := make(chan struct{})
	s := NewSession(g, inR, &out)
	s.Interrupts = intr

	done := make(chan struct{})
	go func() { s.Run(); close(done) }()

	intr <- struct{}{}           // Ctrl+C at the command prompt
	io.WriteString(inW, "\n")    // Enter = default No: keep playing
	io.WriteString(inW, "end\n") // still playing: this command runs
	waitFor(t, &out, "Player 2's turn begins")
	intr <- struct{}{}
	intr <- struct{}{}         // Ctrl+C again while being asked: ask again
	io.WriteString(inW, "y\n") // now really exit

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("session did not exit after confirming")
	}
	got := out.String()
	expectOut(t, got, "Are you sure you want to exit? [y/N]", "Player 2's turn begins")
	if n := strings.Count(got, "Are you sure"); n != 3 {
		t.Errorf("asked %d times, want 3\n%s", n, got)
	}
	if g.Over {
		t.Error("exiting should not end the game in the engine")
	}
}

// syncBuffer is a bytes.Buffer safe to read while the session writes.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// waitFor waits until the session has printed want.
func waitFor(t *testing.T, out *syncBuffer, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(out.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("never printed %q\n%s", want, out.String())
		}
		time.Sleep(time.Millisecond)
	}
}

func TestClearScreenRedrawsEachCommand(t *testing.T) {
	g := newGame(t, "picket_corvette")
	var out bytes.Buffer
	s := NewSession(g, strings.NewReader("play 1 close\ndance\nboard\nhelp\n"), &out)
	s.ClearScreen = true
	s.Intro = "seed 1\n"
	s.Run()
	got := out.String()

	// Start, then one wipe per command.
	if n := strings.Count(got, clearScreen); n != 5 {
		t.Errorf("cleared %d times, want 5", n)
	}
	screens := strings.Split(got, clearScreen)
	last := func(i int) string { return screens[i] }
	expectOut(t, last(1), "seed 1")
	for i := 1; i <= 5; i++ {
		sc := last(i)
		help, turn := strings.Index(sc, "Commands (short forms"), strings.Index(sc, "══════ Turn")
		if help < 0 || turn < 0 || help > turn {
			t.Errorf("screen %d: help should come right before the Turn line", i)
		}
		if strings.Count(sc, "Commands (short forms") != 1 {
			t.Errorf("screen %d: help shown %d times, want once", i, strings.Count(sc, "Commands (short forms"))
		}
	}
	expectOut(t, last(2), "Picket Corvette #", "deploys")
	expectOut(t, last(3), `✗ unknown command "dance"`)
	if strings.Contains(last(3), "deploys") {
		t.Error("old results bled into the next screen")
	}
	if strings.Count(last(4), "front line") != 1 {
		t.Error(`"board" should draw the board once, not twice`)
	}
}
