package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"cardgame/engine"
	"cardgame/protocol"
)

// Config says what games the server runs.
type Config struct {
	Cards map[string]*engine.CardDef
	Decks [2][]string // Player 1's and Player 2's deck lists

	// Seed picks the shuffle seed for each new game. Nil means "from the
	// clock". Tests set it so games are repeatable.
	Seed func() int64

	// Logf is where the server logs joins, leaves and games. Nil means log.Printf.
	Logf func(format string, args ...any)

	// EmptyRoomTimeout is how long a room with a game in it waits for
	// someone to come back after both players disconnect. Default 10 minutes.
	EmptyRoomTimeout time.Duration
}

// Server hands WebSocket connections to rooms. Mount it at a path, e.g.
//
//	http.Handle("/play", server.New(cfg))
type Server struct {
	cfg   Config
	mu    sync.Mutex
	rooms map[string]*room
}

const (
	joinTimeout  = 30 * time.Second // to send the join message after connecting
	writeTimeout = 10 * time.Second
	pingEvery    = 30 * time.Second // keeps idle connections (NAT, Tailscale) open
	outBuffer    = 64               // messages queued per client before it's dropped as too slow
	maxRoomName  = 40
)

func New(cfg Config) *Server {
	if cfg.Seed == nil {
		cfg.Seed = func() int64 { return time.Now().UnixNano() % 1_000_000 }
	}
	if cfg.Logf == nil {
		cfg.Logf = log.Printf
	}
	if cfg.EmptyRoomTimeout == 0 {
		cfg.EmptyRoomTimeout = 10 * time.Minute
	}
	return &Server{cfg: cfg, rooms: make(map[string]*room)}
}

// ServeHTTP upgrades the request to a WebSocket and runs that client until
// it disconnects.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept has already written an HTTP error
	}
	ctx := r.Context()

	join, err := readJoin(ctx, ws)
	if err != nil {
		sendNow(ctx, ws, protocol.ServerMsg{Type: protocol.TypeError, Text: err.Error()})
		ws.Close(websocket.StatusPolicyViolation, err.Error())
		return
	}

	c := &conn{ws: ws, out: make(chan protocol.ServerMsg, outBuffer)}
	rm, err := s.join(c, join)
	if err != nil {
		sendNow(ctx, ws, protocol.ServerMsg{Type: protocol.TypeError, Text: err.Error()})
		ws.Close(websocket.StatusPolicyViolation, err.Error())
		return
	}
	go c.writeLoop(ctx)
	c.readLoop(ctx, rm)
	rm.post(leaveReq{c: c})
}

func readJoin(ctx context.Context, ws *websocket.Conn) (protocol.Join, error) {
	ctx, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()
	var m protocol.ClientMsg
	if err := wsjson.Read(ctx, ws, &m); err != nil {
		return protocol.Join{}, errors.New("expected a join message")
	}
	if m.Type != protocol.TypeJoin || m.Join == nil {
		return protocol.Join{}, errors.New("the first message must be a join")
	}
	j := *m.Join
	j.Room = strings.TrimSpace(j.Room)
	if j.Room == "" {
		j.Room = "main"
	}
	if len(j.Room) > maxRoomName {
		return j, errors.New("room name is too long")
	}
	j.Name = strings.TrimSpace(j.Name)
	if len(j.Name) > maxRoomName {
		j.Name = j.Name[:maxRoomName]
	}
	return j, nil
}

// join finds or creates the room and asks it for a seat. If the room
// shuts down at that exact moment, it tries once more with a fresh room.
func (s *Server) join(c *conn, j protocol.Join) (*room, error) {
	for try := 0; try < 2; try++ {
		rm := s.room(j.Room)
		reply := make(chan error, 1)
		if !rm.post(joinReq{c: c, join: j, reply: reply}) {
			continue
		}
		select {
		case err := <-reply:
			return rm, err
		case <-rm.done:
		}
	}
	return nil, errors.New("couldn't join the room, try again")
}

func (s *Server) room(name string) *room {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rm, ok := s.rooms[name]; ok {
		return rm
	}
	rm := newRoom(name, s)
	s.rooms[name] = rm
	go rm.run()
	return rm
}

func (s *Server) removeRoom(rm *room) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rooms[rm.name] == rm {
		delete(s.rooms, rm.name)
	}
}

// Rooms reports how many rooms are open (for logs and tests).
func (s *Server) Rooms() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rooms)
}

// ---- One connected client -----------------------------------------------------

// conn is one client. Only its room's goroutine calls send and finish, so
// closed needs no lock.
type conn struct {
	ws     *websocket.Conn
	out    chan protocol.ServerMsg
	closed bool
	reason string
}

// send queues a message without ever blocking the room. A client that
// falls far behind is disconnected rather than holding up the game.
func (c *conn) send(m protocol.ServerMsg) {
	if c.closed {
		return
	}
	select {
	case c.out <- m:
	default:
		c.finish("too far behind")
	}
}

// finish stops sending: queued messages still go out, then the
// connection closes.
func (c *conn) finish(reason string) {
	if c.closed {
		return
	}
	c.closed, c.reason = true, reason
	close(c.out)
}

func (c *conn) writeLoop(ctx context.Context) {
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		select {
		case m, ok := <-c.out:
			if !ok {
				c.ws.Close(websocket.StatusNormalClosure, c.reason)
				return
			}
			if err := sendNow(ctx, c.ws, m); err != nil {
				c.ws.CloseNow()
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := c.ws.Ping(pctx)
			cancel()
			if err != nil {
				c.ws.CloseNow()
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

func sendNow(ctx context.Context, ws *websocket.Conn, m protocol.ServerMsg) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return wsjson.Write(ctx, ws, m)
}

// readLoop forwards everything the client sends to its room until the
// connection ends.
func (c *conn) readLoop(ctx context.Context, rm *room) {
	for {
		var m protocol.ClientMsg
		if err := wsjson.Read(ctx, c.ws, &m); err != nil {
			return
		}
		if !rm.post(msgReq{c: c, msg: m}) {
			return
		}
	}
}
