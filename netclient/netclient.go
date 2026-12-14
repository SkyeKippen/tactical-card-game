// Package netclient connects to the game server. It knows nothing about
// how the game is shown, so the terminal client (milestone 3) and the
// Ebitengine client (milestone 4) can both use it.
//
//	c := netclient.New("ws://localhost:8080/play", protocol.Join{Room: "main", Name: "Skye"})
//	go c.Run(ctx)
//	for m := range c.Incoming { ... }          // welcome, update, error, notice
//	c.Send(protocol.Action{Kind: protocol.KindEnd})
//
// If the connection drops in the middle of a game, Run reconnects on its
// own using the rejoin token from the welcome message, and the server
// sends a fresh view. Incoming stays open the whole time and is closed
// only when Run gives up or the server ends the connection on purpose.
package netclient

import (
	"cardgame/version"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"cardgame/protocol"
)

// ErrNotConnected is returned by Send while (re)connecting.
var ErrNotConnected = errors.New("not connected to the server right now")

// Retry waits between reconnect attempts. After the last one, Run gives up.
var Retry = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second}

type Client struct {
	URL  string
	Join protocol.Join

	// Incoming carries every server message, plus notices from the client
	// itself about the connection (they have Type "notice" too).
	Incoming chan protocol.ServerMsg

	mu    sync.Mutex
	ws    *websocket.Conn
	token string
	err   error
}

func New(url string, join protocol.Join) *Client {
	if join.Version == "" {
		join.Version = version.Number() // lets the server warn about a mismatch
	}
	return &Client{URL: url, Join: join, Incoming: make(chan protocol.ServerMsg, 16)}
}

// Err says why Run stopped (nil if the server closed the game normally).
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Run connects and keeps the connection going until the server closes it
// on purpose, reconnecting fails, or ctx ends. It closes Incoming when it
// returns.
func (c *Client) Run(ctx context.Context) {
	defer close(c.Incoming)
	err := c.session(ctx)
	for attempt := 0; err != nil && !final(err) && ctx.Err() == nil && c.hasToken() && attempt < len(Retry); {
		c.notice(fmt.Sprintf("Lost the connection (%s). Reconnecting...", short(err)))
		select {
		case <-time.After(Retry[attempt]):
		case <-ctx.Done():
		}
		err = c.session(ctx)
		if errors.Is(err, errDial) {
			attempt++
		} else {
			attempt = 0 // it got back in, then dropped again: start the backoff over
		}
	}
	if final(err) {
		err = nil
	}
	c.mu.Lock()
	c.err = err
	c.mu.Unlock()
}

var errDial = errors.New("can't reach the server")

// hasToken: only a player who has been given a seat can rejoin it.
func (c *Client) hasToken() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.token != ""
}

// final reports whether the server closed the connection on purpose
// (game over, room full, replaced by a newer connection), so there's no
// point reconnecting.
func final(err error) bool {
	switch websocket.CloseStatus(err) {
	case websocket.StatusNormalClosure, websocket.StatusPolicyViolation:
		return true
	}
	return false
}

func short(err error) string {
	if errors.Is(err, errDial) {
		return errDial.Error()
	}
	return "connection closed"
}

// session is one connection: dial, join, then pass messages on until it ends.
func (c *Client) session(ctx context.Context) error {
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	ws, _, err := websocket.Dial(dctx, c.URL, nil)
	cancel()
	if err != nil {
		return fmt.Errorf("%w: %w", errDial, err)
	}
	ws.SetReadLimit(1 << 20)

	join := c.Join
	c.mu.Lock()
	join.Token = c.token
	c.mu.Unlock()
	if err := c.write(ctx, ws, protocol.ClientMsg{Type: protocol.TypeJoin, Join: &join}); err != nil {
		ws.CloseNow()
		return err
	}

	c.mu.Lock()
	c.ws = ws
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.ws = nil
		c.mu.Unlock()
		ws.CloseNow()
	}()

	for {
		var m protocol.ServerMsg
		if err := wsjson.Read(ctx, ws, &m); err != nil {
			return err
		}
		if m.Type == protocol.TypeWelcome {
			c.mu.Lock()
			c.token = m.Token
			c.mu.Unlock()
		}
		select {
		case c.Incoming <- m:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (c *Client) write(ctx context.Context, ws *websocket.Conn, m protocol.ClientMsg) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, ws, m)
}

// Send sends one action. The answer arrives on Incoming: an update if it
// worked, an error if the server refused it.
func (c *Client) Send(a protocol.Action) error {
	c.mu.Lock()
	ws := c.ws
	c.mu.Unlock()
	if ws == nil {
		return ErrNotConnected
	}
	return c.write(context.Background(), ws, protocol.ClientMsg{Type: protocol.TypeAction, Action: &a})
}

func (c *Client) notice(text string) {
	select {
	case c.Incoming <- protocol.ServerMsg{Type: protocol.TypeNotice, Text: text}:
	default:
	}
}
