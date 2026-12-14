package server

import (
	"cardgame/version"
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"cardgame/cards"
	"cardgame/engine"
	"cardgame/protocol"
)

// player is one test client.
type player struct {
	t  *testing.T
	ws *websocket.Conn
}

func startServer(t *testing.T, decks [2][]string) (url string, srv *Server) {
	t.Helper()
	defs, err := cards.Core()
	if err != nil {
		t.Fatal(err)
	}
	srv = New(Config{
		Cards: defs, Decks: decks,
		Seed: func() int64 { return 1 },
		Logf: testLog(t),
	})
	hs := httptest.NewServer(srv)
	t.Cleanup(hs.Close)
	return "ws" + strings.TrimPrefix(hs.URL, "http"), srv
}

// testLog logs through t, but stops once the test is over: rooms can
// still be tidying up after the last check.
func testLog(t *testing.T) func(string, ...any) {
	var mu sync.Mutex
	over := false
	t.Cleanup(func() { mu.Lock(); over = true; mu.Unlock() })
	return func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		if !over {
			t.Logf(format, args...)
		}
	}
}

func starterDecks(t *testing.T) [2][]string {
	d, err := cards.DeckList("starter")
	if err != nil {
		t.Fatal(err)
	}
	return [2][]string{d, d}
}

func same(id string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = id
	}
	return out
}

func join(t *testing.T, url string, j protocol.Join) *player {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	ws.SetReadLimit(1 << 20)
	t.Cleanup(func() { ws.CloseNow() })
	p := &player{t: t, ws: ws}
	p.write(protocol.ClientMsg{Type: protocol.TypeJoin, Join: &j})
	return p
}

func (p *player) write(m protocol.ClientMsg) {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, p.ws, m); err != nil {
		p.t.Fatal(err)
	}
}

func (p *player) act(a protocol.Action) {
	p.t.Helper()
	p.write(protocol.ClientMsg{Type: protocol.TypeAction, Action: &a})
}

func (p *player) read() (protocol.ServerMsg, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var m protocol.ServerMsg
	err := wsjson.Read(ctx, p.ws, &m)
	return m, err
}

// expect reads messages until one of type typ arrives, and returns it.
func (p *player) expect(typ string) protocol.ServerMsg {
	p.t.Helper()
	for {
		m, err := p.read()
		if err != nil {
			p.t.Fatalf("waiting for %q: %v", typ, err)
		}
		if m.Type == typ {
			return m
		}
		if m.Type == protocol.TypeError && typ != protocol.TypeError {
			p.t.Fatalf("waiting for %q, got error %q", typ, m.Text)
		}
	}
}

// startGame joins two players to room "test" and reads up to the first update.
func startGame(t *testing.T, url string) (p1, p2 *player, tok1, tok2 string) {
	t.Helper()
	p1 = join(t, url, protocol.Join{Room: "test", Name: "Ann"})
	w := p1.expect(protocol.TypeWelcome)
	if w.Seat != 0 || w.Token == "" {
		t.Fatalf("first player: %+v", w)
	}
	p1.expect(protocol.TypeWaiting)
	p2 = join(t, url, protocol.Join{Room: "test", Name: "Bo"})
	w2 := p2.expect(protocol.TypeWelcome)
	if w2.Seat != 1 || w2.Token == w.Token {
		t.Fatalf("second player: %+v", w2)
	}
	p1.expect(protocol.TypeUpdate)
	p2.expect(protocol.TypeUpdate)
	return p1, p2, w.Token, w2.Token
}

func TestEachPlayerGetsTheirOwnView(t *testing.T) {
	url, _ := startServer(t, starterDecks(t))
	p1, p2, _, _ := startGame(t, url)

	// Player 2 ends Player 1's turn: refused, and nobody gets an update.
	p2.act(protocol.Action{Kind: protocol.KindEnd})
	if e := p2.expect(protocol.TypeError); e.Text != engine.ErrNotYourTurn.Error() {
		t.Errorf("got %q", e.Text)
	}

	p1.act(protocol.Action{Kind: protocol.KindEnd})
	u1 := p1.expect(protocol.TypeUpdate)
	u2 := p2.expect(protocol.TypeUpdate)

	for _, u := range []protocol.ServerMsg{u1, u2} {
		if u.View.Active != 1 || u.View.Turn != 2 {
			t.Errorf("view for seat %d: active %d turn %d", u.View.You, u.View.Active, u.View.Turn)
		}
	}
	if len(u1.View.Players[1].Hand) != 0 || u1.View.Players[1].HandCount != 4 {
		t.Errorf("Player 1 sees Player 2's hand: %+v", u1.View.Players[1])
	}
	if len(u2.View.Players[1].Hand) != 4 || len(u2.View.Players[0].Hand) != 0 {
		t.Errorf("Player 2's view of the hands is wrong: %+v", u2.View.Players)
	}

	drawn := func(evs []engine.Event) engine.InstanceID {
		for _, e := range evs {
			if e.Type == engine.EvCardDrawn {
				return e.Card
			}
		}
		t.Fatal("no draw event")
		return 0
	}
	if id := drawn(u1.Events); id != 0 {
		t.Errorf("Player 1 was told Player 2 drew #%d", id)
	}
	if id := drawn(u2.Events); id == 0 {
		t.Error("Player 2 should see their own draw")
	}
}

func TestChoiceGoesToTheRightPlayer(t *testing.T) {
	url, _ := startServer(t, [2][]string{same("torpedo_salvo", 10), same("picket_corvette", 10)})
	p1, p2, _, _ := startGame(t, url)

	p1.act(protocol.Action{Kind: protocol.KindEnd})
	p1.expect(protocol.TypeUpdate)
	u := p2.expect(protocol.TypeUpdate)
	p2.act(protocol.Action{Kind: protocol.KindPlay, Card: u.View.Players[1].Hand[0], Row: engine.RowClose})
	p1.expect(protocol.TypeUpdate)
	p2.expect(protocol.TypeUpdate)
	p2.act(protocol.Action{Kind: protocol.KindEnd})
	u = p1.expect(protocol.TypeUpdate)
	p2.expect(protocol.TypeUpdate)

	p1.act(protocol.Action{Kind: protocol.KindPlay, Card: u.View.Players[0].Hand[0]})
	u1 := p1.expect(protocol.TypeUpdate)
	u2 := p2.expect(protocol.TypeUpdate)
	for _, u := range []protocol.ServerMsg{u1, u2} {
		if u.View.Pending == nil || u.View.Pending.Player != 0 || len(u.View.Pending.Options) != 1 {
			t.Fatalf("seat %d should see Player 1 choosing from 1 option: %+v", u.View.You, u.View.Pending)
		}
	}

	p2.act(protocol.Action{Kind: protocol.KindChoose, Option: 0})
	if e := p2.expect(protocol.TypeError); e.Text != engine.ErrNotYourChoice.Error() {
		t.Errorf("got %q", e.Text)
	}
	p1.act(protocol.Action{Kind: protocol.KindChoose, Option: 0})
	u1 = p1.expect(protocol.TypeUpdate)
	if u1.View.Pending != nil {
		t.Error("choice should be answered")
	}
	ship := u1.View.Players[1].Board[0]
	for _, c := range u1.View.Cards {
		if c.ID == ship && c.Hull != 1 { // 4 damage: 2 to shields, 2 off 3 hull
			t.Errorf("corvette hull %d, want 1", c.Hull)
		}
	}
}

func TestRoomFullAndBadToken(t *testing.T) {
	url, _ := startServer(t, starterDecks(t))
	startGame(t, url)

	p3 := join(t, url, protocol.Join{Room: "test"})
	if e := p3.expect(protocol.TypeError); e.Text != ErrRoomFull.Error() {
		t.Errorf("got %q", e.Text)
	}
	p4 := join(t, url, protocol.Join{Room: "test", Token: "guess"})
	if e := p4.expect(protocol.TypeError); e.Text != ErrBadToken.Error() {
		t.Errorf("got %q", e.Text)
	}
	other := join(t, url, protocol.Join{Room: "other"})
	other.expect(protocol.TypeWelcome)
}

func TestRejoinAfterDisconnect(t *testing.T) {
	url, _ := startServer(t, starterDecks(t))
	p1, p2, _, tok2 := startGame(t, url)

	p2.ws.CloseNow()
	if n := p1.expect(protocol.TypeNotice); !strings.Contains(n.Text, "Bo (Player 2) disconnected") {
		t.Errorf("notice: %q", n.Text)
	}
	p1.act(protocol.Action{Kind: protocol.KindEnd}) // the game goes on without them
	p1.expect(protocol.TypeUpdate)

	back := join(t, url, protocol.Join{Room: "test", Token: tok2})
	if w := back.expect(protocol.TypeWelcome); w.Seat != 1 {
		t.Fatalf("rejoined as seat %d", w.Seat)
	}
	u := back.expect(protocol.TypeUpdate)
	if u.View.Active != 1 || len(u.View.Players[1].Hand) != 4 {
		t.Errorf("rejoined view is out of date: active %d hand %v", u.View.Active, u.View.Players[1].Hand)
	}
	if n := p1.expect(protocol.TypeNotice); !strings.Contains(n.Text, "is back") {
		t.Errorf("notice: %q", n.Text)
	}
	back.act(protocol.Action{Kind: protocol.KindEnd})
	p1.expect(protocol.TypeUpdate)
}

func TestUnstartedRoomFreesTheSeat(t *testing.T) {
	url, srv := startServer(t, starterDecks(t))
	p1 := join(t, url, protocol.Join{Room: "lonely"})
	p1.expect(protocol.TypeWaiting)
	p1.ws.Close(websocket.StatusNormalClosure, "")
	deadline := time.Now().Add(2 * time.Second)
	for srv.Rooms() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("empty room was not closed")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestGameOverEndsTheRoom(t *testing.T) {
	url, srv := startServer(t, starterDecks(t))
	p1, p2, _, _ := startGame(t, url)
	srv.mu.Lock()
	rm := srv.rooms["test"]
	srv.mu.Unlock()

	// Set up a quick finish from inside the room's goroutine (the only
	// place allowed to touch its game): Player 2 is on 0 life, and the
	// next action's state check notices.
	rm.post(testReq(func(r *room) { r.game.Players[1].Life = 0 }))
	p1.act(protocol.Action{Kind: protocol.KindEnd})

	for _, p := range []*player{p1, p2} {
		u := p.expect(protocol.TypeUpdate)
		if !u.View.Over || u.View.Winner != 0 {
			t.Errorf("seat %d: over=%v winner=%d", u.View.You, u.View.Over, u.View.Winner)
		}
		_, err := p.read()
		if websocket.CloseStatus(err) != websocket.StatusNormalClosure {
			t.Errorf("seat %d: connection should close normally, got %v", u.View.You, err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for srv.Rooms() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("finished room was not removed")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// The server says its version on welcome, and warns a client whose
// MAJOR.MINOR differs (but still lets it play).
func TestVersionMismatchWarns(t *testing.T) {
	url, _ := startServer(t, starterDecks(t))
	p := join(t, url, protocol.Join{Room: "v", Name: "Old", Version: "0.0.9"})
	w := p.expect(protocol.TypeWelcome)
	if w.Version != version.Number() {
		t.Errorf("welcome version = %q, want %q", w.Version, version.Number())
	}
	if n := p.expect(protocol.TypeNotice); !strings.Contains(n.Text, "Version mismatch") {
		t.Errorf("notice = %q", n.Text)
	}
	p.expect(protocol.TypeWaiting)
}
