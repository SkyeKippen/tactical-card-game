package textui

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"cardgame/engine"
	"cardgame/protocol"
)

// Remote is the terminal client for a networked game. It looks and reads
// commands just like the hotseat Session, but:
//
//   - the board is always drawn from this player's side;
//   - actions are sent to the server instead of applied here, and the board
//     only changes when the server sends an update back;
//   - updates can arrive at any time (the opponent's moves), not only after
//     you type something.
type Remote struct {
	Defs map[string]*engine.CardDef // the same card data the server uses
	In   io.Reader
	Out  io.Writer

	Incoming <-chan protocol.ServerMsg   // from the server; closed when the connection ends for good
	Send     func(protocol.Action) error // to the server

	Interrupts  <-chan struct{} // Ctrl+C: ask before exiting
	ClearScreen bool            // redraw the whole screen after every change
	Intro       string

	g          *engine.Game // the latest view, rebuilt from each update
	seat       engine.PlayerID
	msg        strings.Builder // ClearScreen mode: what's shown under the board
	confirming bool            // asked "are you sure you want to exit?"
	atPrompt   bool            // the cursor is after a prompt, not at the start of a line
}

// Run plays until the game ends, the connection closes, or the player quits.
func (r *Remote) Run() error {
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(r.In)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	r.say(r.Intro)
	r.say(`Connecting... Type "help" for commands once the game starts.`)
	r.refresh(false)
	for {
		select {
		case m, ok := <-r.Incoming:
			if !ok {
				if r.g == nil || !r.g.Over {
					r.say("Disconnected from the server.")
				}
				r.refresh(false)
				return nil
			}
			if err := r.receive(m); err != nil {
				r.say("✗ " + err.Error())
				r.refresh(false)
				return err
			}

		case line, ok := <-lines:
			if !ok {
				return nil
			}
			quit, err := r.typed(line)
			if quit || err != nil {
				return err
			}

		case <-r.Interrupts:
			r.confirming, r.atPrompt = true, true
			fmt.Fprint(r.Out, "\nAre you sure you want to exit? [y/N] ")
		}
	}
}

// receive handles one message from the server.
func (r *Remote) receive(m protocol.ServerMsg) error {
	switch m.Type {
	case protocol.TypeWelcome:
		r.seat = m.Seat
		r.say(m.Text)
	case protocol.TypeWaiting, protocol.TypeNotice:
		r.say(m.Text)
	case protocol.TypeError:
		r.say("  ✗ " + m.Text)
	case protocol.TypeUpdate:
		if m.View == nil {
			return errors.New("server sent an update with no view")
		}
		g, err := m.View.Game(r.Defs)
		if err != nil {
			return err
		}
		r.g = g
		var buf bytes.Buffer
		Events(&buf, g, m.Events)
		r.say(strings.TrimRight(buf.String(), "\n"))
		r.refresh(true)
		return nil
	default:
		return nil // something newer than this client understands: ignore it
	}
	r.refresh(false)
	return nil
}

// typed handles one line from the keyboard. quit is true when the player
// has decided to leave.
func (r *Remote) typed(line string) (quit bool, err error) {
	r.atPrompt = false // Enter moved the cursor to a new line
	if r.confirming {
		r.confirming = false
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			return true, nil
		}
		r.refresh(false)
		return false, nil
	}
	if r.ClearScreen {
		r.msg.Reset() // like the hotseat: show the results of this command
	}
	if r.g == nil {
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "quit", "q", "exit":
			return true, nil
		case "":
		default:
			r.say("The game hasn't started yet.")
		}
		r.refresh(false)
		return false, nil
	}

	var buf bytes.Buffer
	c := Commands{G: r.g, Me: r.seat, Out: &buf, HelpOnScreen: r.ClearScreen}
	a, err := c.Handle(line)
	r.say(strings.TrimRight(buf.String(), "\n"))
	switch {
	case errors.Is(err, ErrQuit):
		return true, nil
	case err != nil:
		r.say("  ✗ " + err.Error())
	case a != nil:
		pa, err := protocol.FromEngine(a)
		if err == nil {
			err = r.Send(pa)
		}
		if err != nil {
			r.say("  ✗ " + err.Error())
		}
		if err == nil && !r.ClearScreen {
			return false, nil // the server's reply redraws
		}
	}
	r.refresh(false)
	return false, nil
}

// say shows a line: straight away normally, or under the board next time
// it's drawn in ClearScreen mode.
func (r *Remote) say(text string) {
	if text == "" {
		return
	}
	if r.ClearScreen {
		r.msg.WriteString(text + "\n")
		return
	}
	if r.atPrompt { // news arrived while waiting at the prompt: start a fresh line
		fmt.Fprintln(r.Out)
		r.atPrompt = false
	}
	fmt.Fprintln(r.Out, text)
}

// refresh redraws. In ClearScreen mode that is the whole screen. Otherwise
// it's the board (only when it changed) and the prompt.
func (r *Remote) refresh(boardChanged bool) {
	w := r.Out
	if r.ClearScreen {
		fmt.Fprint(w, clearScreen)
		if r.g != nil {
			fmt.Fprintln(w, helpText)
			BoardFor(w, r.g, r.seat)
			fmt.Fprintln(w)
		}
		fmt.Fprint(w, lastLines(r.msg.String(), maxMsgLines))
	} else if boardChanged && r.g != nil && !r.g.Over {
		if r.atPrompt {
			fmt.Fprintln(w)
		}
		BoardFor(w, r.g, r.seat)
	}
	r.atPrompt = true
	r.prompt()
}

func (r *Remote) prompt() {
	w, g := r.Out, r.g
	if g == nil || g.Over {
		r.atPrompt = false // no prompt before the game starts or after it ends
		return
	}
	me := PlayerName(r.seat)
	if p := g.Pending; p != nil {
		if p.Player == r.seat {
			Prompt(w, g, p)
			fmt.Fprint(w, me+"> ")
		} else {
			fmt.Fprintf(w, "%s is choosing a target...\n%s (waiting)> ", PlayerName(p.Player), me)
		}
		return
	}
	if g.Active == r.seat {
		fmt.Fprint(w, me+"> ")
	} else {
		fmt.Fprintf(w, "%s (%s's turn)> ", me, PlayerName(g.Active))
	}
}

// maxMsgLines keeps a long opponent turn from pushing the board off screen.
const maxMsgLines = 30

func lastLines(s string, n int) string {
	lines := strings.SplitAfter(s, "\n")
	if len(lines) <= n {
		return s
	}
	return "  ...\n" + strings.Join(lines[len(lines)-n:], "")
}
