package textui

import (
	"io"
	"strings"
	"testing"
	"time"

	"cardgame/cards"
	"cardgame/engine"
	"cardgame/protocol"
)

// fakeServer stands in for the network: the test plays the server's part
// with a real engine.Game, the way package server does.
type fakeServer struct {
	t    *testing.T
	g    *engine.Game
	seat engine.PlayerID
	in   chan protocol.ServerMsg
	sent chan protocol.Action
}

func (f *fakeServer) push(evs []engine.Event) {
	f.in <- protocol.ServerMsg{Type: protocol.TypeUpdate, View: protocol.NewView(f.g, f.seat), Events: protocol.FilterEvents(evs, f.seat)}
}

// apply plays an action for whoever it names and sends the client its update.
func (f *fakeServer) apply(a engine.Action) {
	f.t.Helper()
	evs, err := f.g.Apply(a)
	if err != nil {
		f.t.Fatal(err)
	}
	f.push(evs)
}

// relay waits for the client to send an action and applies it for the client's seat.
func (f *fakeServer) relay() protocol.Action {
	f.t.Helper()
	select {
	case a := <-f.sent:
		ea, err := a.ToEngine(f.seat)
		if err != nil {
			f.t.Fatal(err)
		}
		f.apply(ea)
		return a
	case <-time.After(2 * time.Second):
		f.t.Fatal("client sent nothing")
	}
	return protocol.Action{}
}

func TestRemoteClientPlaysFromItsOwnSide(t *testing.T) {
	defs, err := cards.Core()
	if err != nil {
		t.Fatal(err)
	}
	deck := make([]string, 10)
	for i := range deck {
		deck[i] = "picket_corvette"
	}
	g, err := engine.NewGame(defs, [2][]string{deck, deck}, 1)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeServer{t: t, g: g, seat: 1, in: make(chan protocol.ServerMsg, 8), sent: make(chan protocol.Action, 8)}

	inR, inW := io.Pipe()
	var out syncBuffer
	r := &Remote{
		Defs: defs, In: inR, Out: &out, Incoming: f.in,
		Send: func(a protocol.Action) error { f.sent <- a; return nil },
	}
	done := make(chan error)
	go func() { done <- r.Run() }()

	f.in <- protocol.ServerMsg{Type: protocol.TypeWelcome, Seat: 1, Text: "You are Player 2."}
	f.push(nil)
	waitFor(t, &out, "Player 2 (Player 1's turn)> ")

	io.WriteString(inW, "info 1\n") // local: answered without the server
	waitFor(t, &out, "Picket Corvette #")

	f.apply(engine.EndTurn{Player: 0}) // the opponent ends their turn
	waitFor(t, &out, "Player 2's turn begins")
	waitFor(t, &out, "Player 2 draws Picket Corvette")
	waitFor(t, &out, "\nPlayer 2> ")

	io.WriteString(inW, "play 1 close\n")
	if a := f.relay(); a.Kind != protocol.KindPlay || a.Row != engine.RowClose {
		t.Errorf("sent %+v", a)
	}
	waitFor(t, &out, "Player 2 deploys Picket Corvette")

	io.WriteString(inW, "end\n")
	f.relay()
	waitFor(t, &out, "Player 1 draws a card") // the opponent's draw stays secret

	f.in <- protocol.ServerMsg{Type: protocol.TypeError, Text: "not your turn"}
	waitFor(t, &out, "✗ not your turn")

	close(f.in) // server goes away
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("client did not stop when the connection closed")
	}
	got := out.String()
	expectOut(t, got, "Disconnected from the server.")
	// Player 2's own fleet is drawn at the bottom: their hand is listed.
	if !strings.Contains(got, "Player 2's hand:") || strings.Contains(got, "Player 1's hand:") {
		t.Errorf("board should be drawn from Player 2's side\n%s", got)
	}
}
