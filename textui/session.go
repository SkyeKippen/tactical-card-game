package textui

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"cardgame/engine"
)

const helpText = `Commands (short forms in brackets):
  play <hand#> [row]         [p]  play a card from your hand; ships need a row
                                  e.g.  play 2 mid     play 3
  fire <ship> [weapon] <target>  [f]  fire one of your ship's weapons
                                  target is an enemy ship (#12) or "player"
                                  weapon can be left out if the ship has only one
                                  e.g.  fire #7 2 #12    fire #4 player
  move <ship> <row>          [m]  order a ship to an adjacent row
  targets <ship>             [t]  what each of that ship's weapons can hit now
  end                        [e]  end your turn
  info <hand#> | info <#id>  [i]  full details of a card
  board                      [b]  draw the board again
  help                       [h]  this text
  quit                       [q]  leave the game
Rows: close, mid, rear (or c, m, r, or 1, 2, 3).
Ships are referred to by their #id; "#" is optional for fire, move, targets.
When a card asks you to choose, just type the number of your pick.`

// Session runs a hotseat game: it reads commands from in and writes the
// board and results to out until the game ends, the input runs out, or a
// player types quit.
type Session struct {
	g   *engine.Game
	in  *bufio.Scanner
	out io.Writer

	// Interrupts, when set, receives a value each time the player presses
	// Ctrl+C. The session then asks before exiting instead of dying at once.
	Interrupts <-chan struct{}

	// ClearScreen wipes the terminal and redraws the board after every
	// command, with that command's results shown below the board. Leave it
	// off when output is not a terminal (tests, pipes, logs).
	ClearScreen bool

	// Intro is shown under the first board in ClearScreen mode, since
	// anything printed before Run is wiped.
	Intro string

	lines chan string // filled by a goroutine reading in, closed at EOF
}

func NewSession(g *engine.Game, in io.Reader, out io.Writer) *Session {
	return &Session{g: g, in: bufio.NewScanner(in), out: out}
}

// readLine shows prompt and waits for a line of input. It returns errQuit
// when the player confirms they want to exit after Ctrl+C, and io.EOF when
// the input runs out.
func (s *Session) readLine(prompt string) (string, error) {
	fmt.Fprint(s.out, prompt)
	for {
		select {
		case line, ok := <-s.lines:
			if !ok {
				fmt.Fprintln(s.out)
				return "", io.EOF
			}
			return line, nil
		case <-s.Interrupts:
			fmt.Fprintln(s.out)
			sure, err := s.confirmExit()
			if err != nil {
				return "", err
			}
			if sure {
				return "", errQuit
			}
			fmt.Fprint(s.out, prompt)
		}
	}
}

// confirmExit asks "are you sure?" until it gets an answer. Only y or yes
// exits; anything else, including just Enter, keeps playing. Another Ctrl+C
// while asking just asks again.
func (s *Session) confirmExit() (bool, error) {
	const ask = "Are you sure you want to exit? [y/N] "
	fmt.Fprint(s.out, ask)
	for {
		select {
		case line, ok := <-s.lines:
			if !ok {
				fmt.Fprintln(s.out)
				return false, io.EOF
			}
			switch strings.ToLower(strings.TrimSpace(line)) {
			case "y", "yes":
				return true, nil
			}
			return false, nil
		case <-s.Interrupts:
			fmt.Fprint(s.out, "\n"+ask)
		}
	}
}

func (s *Session) Run() {
	s.lines = make(chan string)
	go func() {
		for s.in.Scan() {
			s.lines <- s.in.Text()
		}
		close(s.lines)
	}()

	if s.ClearScreen {
		s.runCleared()
		return
	}

	fmt.Fprintln(s.out, `Type "help" for commands.`)
	Board(s.out, s.g)
	for !s.g.Over {
		who := s.g.Active
		if s.g.Pending != nil {
			Prompt(s.out, s.g, s.g.Pending)
			who = s.g.Pending.Player
		}
		line, err := s.readLine(PlayerName(who) + "> ")
		if err != nil {
			return // input ran out, or the player confirmed exit
		}
		redraw, err := s.handle(line)
		if errors.Is(err, errQuit) {
			return
		}
		if err != nil {
			fmt.Fprintf(s.out, "  ✗ %v\n", err)
			continue
		}
		if redraw && !s.g.Over && s.g.Pending == nil {
			Board(s.out, s.g)
		}
	}
}

// clearScreen moves the cursor home, clears the screen, and clears the
// scrollback so earlier turns don't show when scrolling up.
const clearScreen = "\x1b[H\x1b[2J\x1b[3J"

// runCleared is Run with ClearScreen on: each command's output is collected,
// then the screen is wiped and the help and board drawn fresh with that
// output below.
func (s *Session) runCleared() {
	term := s.out
	msg := s.Intro
	for {
		fmt.Fprint(term, clearScreen)
		fmt.Fprintln(term, helpText) // above the board, for now
		Board(term, s.g)
		if msg != "" {
			fmt.Fprint(term, "\n"+msg)
		}
		if s.g.Over {
			return
		}
		who := s.g.Active
		if s.g.Pending != nil {
			Prompt(term, s.g, s.g.Pending)
			who = s.g.Pending.Player
		}
		line, err := s.readLine(PlayerName(who) + "> ")
		if err != nil {
			return // input ran out, or the player confirmed exit
		}
		var buf bytes.Buffer
		s.out = &buf
		_, err = s.handle(line)
		s.out = term
		if errors.Is(err, errQuit) {
			return
		}
		if err != nil {
			fmt.Fprintf(&buf, "  ✗ %v\n", err)
		}
		msg = buf.String()
	}
}

// handle runs one line of input for whoever has to act now. redraw is
// true when the game changed.
func (s *Session) handle(line string) (redraw bool, err error) {
	c := Commands{G: s.g, Me: s.g.Active, Out: s.out, HelpOnScreen: s.ClearScreen}
	a, err := c.Handle(line)
	if err != nil || a == nil {
		return false, err
	}
	return true, s.apply(a)
}

// apply sends an action to the engine and prints what happened.
func (s *Session) apply(a engine.Action) error {
	evs, err := s.g.Apply(a)
	Events(s.out, s.g, evs)
	return err
}
