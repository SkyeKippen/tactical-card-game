package client

import (
	"context"
	"errors"
	"strings"
	"time"

	"cardgame/cards"
	"cardgame/engine"
	"cardgame/netclient"
	"cardgame/protocol"
)

// Conn is where the client's game comes from: the real server, or a local
// practice game. Either way the client only sees ServerMsgs coming in and
// sends Actions out.
type Conn interface {
	Incoming() <-chan protocol.ServerMsg
	Send(protocol.Action) error
	Err() error // why the connection ended (nil = closed normally)
	Close()
}

// ---- The real server ---------------------------------------------------

type netConn struct {
	c      *netclient.Client
	cancel context.CancelFunc
}

// ServerURL accepts "host:port" as well as a full ws:// or wss:// URL.
// Port 443 means TLS (wss://), as when the server sits behind Caddy.
func ServerURL(addr string) string {
	addr = strings.TrimSpace(addr)
	if strings.Contains(addr, "://") {
		return addr
	}
	if strings.HasSuffix(addr, ":443") {
		return "wss://" + strings.TrimSuffix(addr, ":443") + "/play"
	}
	return "ws://" + addr + "/play"
}

// Dial starts connecting in the background; messages (and connection
// notices) arrive on Incoming.
func Dial(addr, room, name string) Conn {
	ctx, cancel := context.WithCancel(context.Background())
	c := netclient.New(ServerURL(addr), protocol.Join{Room: room, Name: name})
	go c.Run(ctx)
	return &netConn{c: c, cancel: cancel}
}

func (n *netConn) Incoming() <-chan protocol.ServerMsg { return n.c.Incoming }
func (n *netConn) Send(a protocol.Action) error        { return n.c.Send(a) }
func (n *netConn) Close()                              { n.cancel() }
func (n *netConn) Err() error {
	if err := n.c.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// ---- Local practice game ----------------------------------------------------

// localConn runs the engine inside the client and plays both sides, like
// the terminal hotseat: the view always belongs to whoever has to act next.
// It's for trying the client out without a server.
type localConn struct {
	g   *engine.Game
	in  chan protocol.ServerMsg
	err error
}

// Local starts a practice game with the starter deck on both sides. With
// midBattle set, both fleets first play a few scripted turns, so the
// table starts full of ships (handy for a look around).
func Local(seed int64, midBattle bool) (Conn, error) {
	defs, err := cards.Core()
	if err != nil {
		return nil, err
	}
	deck, err := cards.DeckList("starter")
	if err != nil {
		return nil, err
	}
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	g, err := engine.NewGame(defs, [2][]string{deck, deck}, seed)
	if err != nil {
		return nil, err
	}
	if midBattle {
		skirmish(g)
	}
	l := &localConn{g: g, in: make(chan protocol.ServerMsg, 16)}
	l.in <- protocol.ServerMsg{Type: protocol.TypeWelcome, Seat: g.Active, Text: "Practice game: you play both fleets."}
	l.update(nil)
	return l, nil
}

func (l *localConn) actor() engine.PlayerID {
	if l.g.Pending != nil {
		return l.g.Pending.Player
	}
	return l.g.Active
}

func (l *localConn) update(evs []engine.Event) {
	who := l.actor()
	l.in <- protocol.ServerMsg{
		Type:   protocol.TypeUpdate,
		View:   protocol.NewView(l.g, who),
		Events: protocol.FilterEvents(evs, who),
	}
}

func (l *localConn) Incoming() <-chan protocol.ServerMsg { return l.in }
func (l *localConn) Err() error                          { return l.err }
func (l *localConn) Close()                              {}

func (l *localConn) Send(a protocol.Action) error {
	act, err := a.ToEngine(l.actor())
	if err == nil {
		var evs []engine.Event
		if evs, err = l.g.Apply(act); err == nil {
			l.update(evs)
			return nil
		}
	}
	l.in <- protocol.ServerMsg{Type: protocol.TypeError, Text: err.Error()}
	return nil
}

// skirmish plays some quick, simple turns for both sides: deploy whatever
// ships fit, fire everything that can hit something, end the turn. Errors
// are fine and ignored: a refused action just doesn't happen.
func skirmish(g *engine.Game) {
	for i := 0; i < 6; i++ { // a few empty turns to build up command
		g.Apply(engine.EndTurn{Player: g.Active})
	}
	rows := []engine.Row{engine.RowClose, engine.RowMid, engine.RowRear}
	for turn := 0; turn < 8 && !g.Over; turn++ {
		p := g.Active
		for i, id := range append([]engine.InstanceID(nil), g.Players[p].Hand...) {
			if c := g.Cards[id]; c.Def.Type == engine.TypeShip {
				g.Apply(engine.PlayCard{Player: p, Card: id, Row: rows[(turn+i)%3]})
			}
		}
		if turn >= 4 { // hold fire for a while so both fleets build up
			for _, sid := range append([]engine.InstanceID(nil), g.Players[p].Board...) {
				s := g.Cards[sid]
				for w := range s.Def.Weapons {
					for _, tid := range g.Players[p.Opponent()].Board {
						if _, err := g.Apply(engine.Fire{Player: p, Ship: sid, Weapon: w, Target: engine.ShipTarget(tid)}); err == nil {
							break
						}
					}
				}
			}
		}
		if g.Pending == nil {
			g.Apply(engine.EndTurn{Player: p})
		}
	}
}
