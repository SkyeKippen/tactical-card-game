package netclient

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cardgame/cards"
	"cardgame/protocol"
	"cardgame/server"
)

func startServer(t *testing.T) string {
	t.Helper()
	defs, err := cards.Core()
	if err != nil {
		t.Fatal(err)
	}
	deck, err := cards.DeckList("starter")
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(server.New(server.Config{
		Cards: defs, Decks: [2][]string{deck, deck},
		Seed: func() int64 { return 1 }, Logf: func(string, ...any) {},
	}))
	t.Cleanup(hs.Close)
	return "ws" + strings.TrimPrefix(hs.URL, "http")
}

func next(t *testing.T, c *Client, typ string) protocol.ServerMsg {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-c.Incoming:
			if !ok {
				t.Fatalf("connection ended while waiting for %q: %v", typ, c.Err())
			}
			if m.Type == typ {
				return m
			}
		case <-timeout:
			t.Fatalf("no %q message", typ)
		}
	}
}

func TestPlayAndReconnect(t *testing.T) {
	Retry = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}
	url := startServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	a := New(url, protocol.Join{Room: "r", Name: "Ann"})
	b := New(url, protocol.Join{Room: "r", Name: "Bo"})
	go a.Run(ctx)
	next(t, a, protocol.TypeWaiting)
	go b.Run(ctx)
	next(t, a, protocol.TypeUpdate)
	next(t, b, protocol.TypeUpdate)

	// Drop b's connection underneath it, as a flaky network would.
	b.mu.Lock()
	b.ws.CloseNow()
	b.mu.Unlock()

	if n := next(t, b, protocol.TypeNotice); !strings.Contains(n.Text, "Reconnecting") {
		t.Errorf("notice: %q", n.Text)
	}
	if w := next(t, b, protocol.TypeWelcome); w.Seat != 1 {
		t.Errorf("came back as seat %d, want the same seat (1)", w.Seat)
	}
	next(t, b, protocol.TypeUpdate)

	// And the game carries on.
	if err := a.Send(protocol.Action{Kind: protocol.KindEnd}); err != nil {
		t.Fatal(err)
	}
	if u := next(t, b, protocol.TypeUpdate); u.View.Active != 1 {
		t.Errorf("active %d, want 1", u.View.Active)
	}
}

func TestRoomFullDoesNotRetry(t *testing.T) {
	url := startServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, name := range []string{"a", "b"} {
		c := New(url, protocol.Join{Room: "full", Name: name})
		go c.Run(ctx)
		next(t, c, protocol.TypeWelcome)
	}
	c := New(url, protocol.Join{Room: "full"})
	done := make(chan struct{})
	go func() { c.Run(ctx); close(done) }()
	if e := next(t, c, protocol.TypeError); e.Text != server.ErrRoomFull.Error() {
		t.Errorf("got %q", e.Text)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("client kept trying after being refused")
	}
	if c.Err() != nil {
		t.Errorf("refusal is not a connection error: %v", c.Err())
	}
}
