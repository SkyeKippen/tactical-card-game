package server

import (
	"cardgame/version"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"cardgame/engine"
	"cardgame/protocol"
)

var (
	ErrRoomFull  = errors.New("that room already has two players: pick another room name")
	ErrBadToken  = errors.New("that rejoin token doesn't match a seat in this room (has the game ended?)")
	ErrNotInGame = errors.New("the game hasn't started yet: waiting for an opponent")
)

// Requests a room's goroutine receives on its inbox.
type (
	joinReq struct {
		c     *conn
		join  protocol.Join
		reply chan error
	}
	msgReq struct {
		c   *conn
		msg protocol.ClientMsg
	}
	leaveReq struct{ c *conn }
	testReq  func(r *room) // tests only: run code on the room's goroutine
)

type seat struct {
	taken bool
	name  string
	token string
	c     *conn // nil while disconnected
}

// room is one match: two seats and, once both are filled, a game. All of
// its fields belong to its run goroutine.
type room struct {
	name  string
	srv   *Server
	inbox chan any
	done  chan struct{} // closed when the room has shut down

	seats    [2]seat
	game     *engine.Game
	finished bool
}

func newRoom(name string, srv *Server) *room {
	return &room{name: name, srv: srv, inbox: make(chan any), done: make(chan struct{})}
}

// post delivers a request to the room. It returns false if the room has
// already shut down.
func (r *room) post(req any) bool {
	select {
	case r.inbox <- req:
		return true
	case <-r.done:
		return false
	}
}

func (r *room) run() {
	defer close(r.done)
	defer r.srv.removeRoom(r)

	var emptyTimer *time.Timer
	var emptyC <-chan time.Time
	for !r.finished {
		select {
		case req := <-r.inbox:
			switch req := req.(type) {
			case joinReq:
				req.reply <- r.join(req.c, req.join)
			case msgReq:
				r.handle(req.c, req.msg)
			case leaveReq:
				r.leave(req.c)
			case testReq:
				req(r)
			}
		case <-emptyC:
			r.srv.cfg.Logf("room %q: nobody came back, closing", r.name)
			return
		}

		// Nobody here at all: an unstarted room closes now, a game in
		// progress waits a while for someone to rejoin.
		if r.connected() == 0 && !r.finished {
			if r.game == nil {
				return
			}
			if emptyTimer == nil {
				emptyTimer = time.NewTimer(r.srv.cfg.EmptyRoomTimeout)
				emptyC = emptyTimer.C
			}
		} else if emptyTimer != nil {
			emptyTimer.Stop()
			emptyTimer, emptyC = nil, nil
		}
	}
}

func (r *room) connected() int {
	n := 0
	for _, s := range r.seats {
		if s.c != nil {
			n++
		}
	}
	return n
}

func (r *room) seatOf(c *conn) (engine.PlayerID, bool) {
	for i, s := range r.seats {
		if s.c == c {
			return engine.PlayerID(i), true
		}
	}
	return 0, false
}

func (r *room) label(p engine.PlayerID) string {
	if n := r.seats[p].name; n != "" {
		return fmt.Sprintf("%s (Player %d)", n, p+1)
	}
	return fmt.Sprintf("Player %d", p+1)
}

func (r *room) notice(p engine.PlayerID, text string) {
	if c := r.seats[p].c; c != nil {
		c.send(protocol.ServerMsg{Type: protocol.TypeNotice, Text: text})
	}
}

func (r *room) welcome(p engine.PlayerID) {
	r.seats[p].c.send(protocol.ServerMsg{
		Type: protocol.TypeWelcome, Seat: p, Token: r.seats[p].token, Room: r.name, Version: version.Number(),
		Text: fmt.Sprintf("You are %s in room %q.", r.label(p), r.name),
	})
}

// update sends player p the current view and the events they may see.
func (r *room) update(p engine.PlayerID, evs []engine.Event) {
	if c := r.seats[p].c; c != nil && r.game != nil {
		c.send(protocol.ServerMsg{
			Type:   protocol.TypeUpdate,
			View:   protocol.NewView(r.game, p),
			Events: protocol.FilterEvents(evs, p),
		})
	}
}

func (r *room) join(c *conn, j protocol.Join) error {
	if j.Token != "" {
		return r.rejoin(c, j.Token)
	}
	p := engine.PlayerID(-1)
	for i := range r.seats {
		if !r.seats[i].taken {
			p = engine.PlayerID(i)
			break
		}
	}
	if p < 0 {
		return ErrRoomFull
	}
	r.seats[p] = seat{taken: true, name: j.Name, token: newToken(), c: c}
	r.welcome(p)
	r.srv.cfg.Logf("room %q: %s joined (client %s)", r.name, r.label(p), clientVersion(j))
	if j.Version != "" && !version.Compatible(j.Version, version.Number()) {
		c.send(protocol.ServerMsg{Type: protocol.TypeNotice, Text: fmt.Sprintf(
			"Version mismatch: this server runs v%s and your game is v%s. Rules may differ; update to match.", version.Number(), j.Version)})
	}

	other := p.Opponent()
	if !r.seats[other].taken {
		c.send(protocol.ServerMsg{Type: protocol.TypeWaiting, Text: fmt.Sprintf("Waiting for an opponent to join room %q...", r.name)})
		return nil
	}
	r.notice(other, r.label(p)+" has joined.")
	return r.start()
}

func (r *room) rejoin(c *conn, token string) error {
	for i := range r.seats {
		s := &r.seats[i]
		if !s.taken || s.token != token {
			continue
		}
		p := engine.PlayerID(i)
		if s.c != nil {
			s.c.finish("you connected again from somewhere else")
		}
		s.c = c
		r.welcome(p)
		r.srv.cfg.Logf("room %q: %s rejoined", r.name, r.label(p))
		if r.game == nil {
			c.send(protocol.ServerMsg{Type: protocol.TypeWaiting, Text: "Still waiting for an opponent..."})
			return nil
		}
		r.update(p, nil)
		r.notice(p.Opponent(), r.label(p)+" is back.")
		return nil
	}
	return ErrBadToken
}

func (r *room) start() error {
	cfg := r.srv.cfg
	seed := cfg.Seed()
	g, err := engine.NewGame(cfg.Cards, cfg.Decks, seed)
	if err != nil {
		cfg.Logf("room %q: can't start game: %v", r.name, err)
		r.finished = true
		for p := range r.seats {
			if c := r.seats[p].c; c != nil {
				c.send(protocol.ServerMsg{Type: protocol.TypeError, Text: "the server couldn't start the game: " + err.Error()})
				c.finish("server error")
			}
		}
		return err
	}
	r.game = g
	cfg.Logf("room %q: game started, seed %d", r.name, seed)
	for p := engine.PlayerID(0); p < 2; p++ {
		r.notice(p, fmt.Sprintf("Game on! %s vs %s. Player 1 goes first.", r.label(0), r.label(1)))
		r.update(p, nil)
	}
	return nil
}

func (r *room) handle(c *conn, m protocol.ClientMsg) {
	p, ok := r.seatOf(c)
	if !ok {
		return // an old connection that has been replaced
	}
	fail := func(err error) {
		c.send(protocol.ServerMsg{Type: protocol.TypeError, Text: err.Error()})
	}
	if m.Type != protocol.TypeAction || m.Action == nil {
		fail(fmt.Errorf("unexpected %q message", m.Type))
		return
	}
	if r.game == nil {
		fail(ErrNotInGame)
		return
	}
	a, err := m.Action.ToEngine(p) // the player is always the seat's, never the client's say-so
	if err != nil {
		fail(err)
		return
	}
	evs, err := r.game.Apply(a)
	if err != nil {
		fail(err)
	}
	if len(evs) > 0 {
		r.update(0, evs)
		r.update(1, evs)
	}
	if r.game.Over {
		r.srv.cfg.Logf("room %q: game over", r.name)
		r.finished = true
		for i := range r.seats {
			if c := r.seats[i].c; c != nil {
				c.finish("game over")
			}
		}
	}
}

func (r *room) leave(c *conn) {
	p, ok := r.seatOf(c)
	if !ok {
		return
	}
	c.finish("")
	r.seats[p].c = nil
	r.srv.cfg.Logf("room %q: %s disconnected", r.name, r.label(p))
	if r.game == nil {
		r.seats[p] = seat{} // not started: give the seat up
		return
	}
	r.notice(p.Opponent(), r.label(p)+" disconnected. Their seat is kept: they can rejoin and carry on.")
}

func newToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported systems
	}
	return hex.EncodeToString(b)
}

func clientVersion(j protocol.Join) string {
	if j.Version == "" {
		return "unknown version"
	}
	return "v" + j.Version
}
