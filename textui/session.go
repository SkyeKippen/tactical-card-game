package textui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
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

// errQuit ends the session early.
var errQuit = errors.New("quit")

// Session runs a hotseat game: it reads commands from in and writes the
// board and results to out until the game ends, the input runs out, or a
// player types quit.
type Session struct {
	g   *engine.Game
	in  *bufio.Scanner
	out io.Writer
}

func NewSession(g *engine.Game, in io.Reader, out io.Writer) *Session {
	return &Session{g: g, in: bufio.NewScanner(in), out: out}
}

func (s *Session) Run() {
	fmt.Fprintln(s.out, `Type "help" for commands.`)
	Board(s.out, s.g)
	for !s.g.Over {
		who := s.g.Active
		if s.g.Pending != nil {
			Prompt(s.out, s.g, s.g.Pending)
			who = s.g.Pending.Player
		}
		fmt.Fprintf(s.out, "%s> ", PlayerName(who))
		if !s.in.Scan() {
			fmt.Fprintln(s.out)
			return
		}
		redraw, err := s.handle(s.in.Text())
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

// handle runs one line of input. redraw is true when the board changed.
func (s *Session) handle(line string) (redraw bool, err error) {
	f := strings.Fields(strings.ToLower(line))
	if len(f) == 0 {
		return false, nil
	}
	g := s.g
	cmd, args := f[0], f[1:]

	// While a choice is pending, a bare number answers it.
	if g.Pending != nil {
		if n, err := strconv.Atoi(cmd); err == nil {
			return true, s.apply(engine.Choose{Player: g.Pending.Player, Option: n - 1})
		}
	}

	me := g.Active
	switch cmd {
	case "help", "h", "?":
		fmt.Fprintln(s.out, helpText)
		return false, nil
	case "quit", "q", "exit":
		return false, errQuit
	case "board", "b", "look":
		Board(s.out, g)
		return false, nil

	case "choose", "c":
		if g.Pending == nil {
			return false, engine.ErrNoChoicePending
		}
		if len(args) != 1 {
			return false, errors.New("usage: choose <number>")
		}
		n, err := strconv.Atoi(args[0])
		if err != nil {
			return false, fmt.Errorf("%q isn't a number", args[0])
		}
		return true, s.apply(engine.Choose{Player: g.Pending.Player, Option: n - 1})

	case "play", "p":
		if len(args) < 1 || len(args) > 2 {
			return false, errors.New("usage: play <hand#> [row]   e.g. play 2 mid")
		}
		card, err := s.handCard(me, args[0])
		if err != nil {
			return false, err
		}
		a := engine.PlayCard{Player: me, Card: card}
		if g.Cards[card].Def.Type == engine.TypeShip {
			if len(args) < 2 {
				return false, errors.New("ships need a row: play " + args[0] + " close|mid|rear")
			}
			if a.Row, err = parseRow(args[1]); err != nil {
				return false, err
			}
		}
		return true, s.apply(a)

	case "fire", "f":
		if len(args) < 2 || len(args) > 3 {
			return false, errors.New("usage: fire <ship> [weapon] <target>   e.g. fire #7 2 #12, fire #4 player")
		}
		ship, err := s.ownShip(me, args[0])
		if err != nil {
			return false, err
		}
		weapon := 0
		if len(args) == 3 {
			n, err := strconv.Atoi(args[1])
			if err != nil {
				return false, fmt.Errorf("weapon %q should be a number (see the numbers under the ship)", args[1])
			}
			weapon = n - 1
		} else if nw := len(g.Cards[ship].Def.Weapons); nw != 1 {
			if nw == 0 {
				return false, errors.New("that ship has no weapons")
			}
			return false, fmt.Errorf("that ship has %d weapons, so say which: fire %s <1-%d> %s", nw, args[0], nw, args[1])
		}
		target, err := parseTarget(g, me, args[len(args)-1])
		if err != nil {
			return false, err
		}
		return true, s.apply(engine.Fire{Player: me, Ship: ship, Weapon: weapon, Target: target})

	case "move", "m":
		if len(args) != 2 {
			return false, errors.New("usage: move <ship> <row>   e.g. move #7 mid")
		}
		ship, err := s.ownShip(me, args[0])
		if err != nil {
			return false, err
		}
		row, err := parseRow(args[1])
		if err != nil {
			return false, err
		}
		return true, s.apply(engine.Move{Player: me, Ship: ship, To: row})

	case "end", "e", "pass":
		return true, s.apply(engine.EndTurn{Player: me})

	case "targets", "t":
		if len(args) != 1 {
			return false, errors.New("usage: targets <ship>")
		}
		ship, err := s.ownShip(me, args[0])
		if err != nil {
			return false, err
		}
		s.showTargets(ship)
		return false, nil

	case "info", "i":
		if len(args) != 1 {
			return false, errors.New("usage: info <hand#> or info <#id>")
		}
		var id engine.InstanceID
		if strings.HasPrefix(args[0], "#") {
			id, err = parseID(args[0])
			if err == nil {
				if _, ok := g.Cards[id]; !ok {
					err = fmt.Errorf("there's no card %s", args[0])
				}
			}
		} else {
			id, err = s.handCard(me, args[0])
		}
		if err != nil {
			return false, err
		}
		CardInfo(s.out, g, id)
		return false, nil
	}
	return false, fmt.Errorf("unknown command %q (type help)", cmd)
}

// apply sends an action to the engine and prints what happened.
func (s *Session) apply(a engine.Action) error {
	evs, err := s.g.Apply(a)
	Events(s.out, s.g, evs)
	return err
}

func (s *Session) handCard(pid engine.PlayerID, arg string) (engine.InstanceID, error) {
	n, err := strconv.Atoi(arg)
	hand := s.g.Players[pid].Hand
	if err != nil || n < 1 || n > len(hand) {
		return 0, fmt.Errorf("pick a card from your hand by its number, 1-%d", len(hand))
	}
	return hand[n-1], nil
}

func (s *Session) ownShip(pid engine.PlayerID, arg string) (engine.InstanceID, error) {
	id, err := parseID(arg)
	if err != nil {
		return 0, err
	}
	c, ok := s.g.Cards[id]
	if !ok || c.Zone != engine.ZoneBoard || c.Owner != pid {
		return 0, fmt.Errorf("#%d isn't one of your deployed ships", id)
	}
	return id, nil
}

// showTargets lists, for each weapon, what it can reach from where the
// ship is now. It only explains range; fire still does the full check.
func (s *Session) showTargets(ship engine.InstanceID) {
	g := s.g
	sh := g.Cards[ship]
	enemy := sh.Owner.Opponent()
	if len(sh.Def.Weapons) == 0 {
		fmt.Fprintln(s.out, "  that ship has no weapons")
		return
	}
	for i, w := range sh.Def.Weapons {
		var notes []string
		if sh.JustDeployed {
			notes = append(notes, "just deployed")
		}
		if sh.Fired[i] {
			notes = append(notes, "already fired")
		}
		if sh.Supplies < w.SupplyCost {
			notes = append(notes, "not enough supplies")
		}
		status := ""
		if len(notes) > 0 {
			status = "  (can't fire now: " + strings.Join(notes, ", ") + ")"
		}
		fmt.Fprintf(s.out, "  %d) %s%s\n", i+1, weaponStats(w), status)
		var hits []string
		if w.InRange(engine.Distance(sh.Row, engine.PlayerRow)) {
			hits = append(hits, PlayerName(enemy)+" (player)")
		}
		for _, id := range g.Players[enemy].Board {
			t := g.Cards[id]
			if w.InRange(engine.Distance(sh.Row, t.Row)) {
				hits = append(hits, CardName(g, id))
			}
		}
		if len(hits) == 0 {
			fmt.Fprintln(s.out, "       nothing in range")
		}
		for _, h := range hits {
			fmt.Fprintln(s.out, "       "+h)
		}
	}
}

func parseID(arg string) (engine.InstanceID, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(arg, "#"))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%q isn't a ship id (ships look like #12)", arg)
	}
	return engine.InstanceID(n), nil
}

func parseRow(arg string) (engine.Row, error) {
	switch arg {
	case "close", "c", "1":
		return engine.RowClose, nil
	case "mid", "m", "2":
		return engine.RowMid, nil
	case "rear", "r", "3":
		return engine.RowRear, nil
	}
	return engine.RowNone, fmt.Errorf("%q isn't a row: use close, mid or rear", arg)
}

func parseTarget(g *engine.Game, me engine.PlayerID, arg string) (engine.Target, error) {
	switch arg {
	case "player", "p", "enemy", "face":
		return engine.PlayerTarget(me.Opponent()), nil
	}
	id, err := parseID(arg)
	if err != nil {
		return engine.Target{}, fmt.Errorf("target %q should be an enemy ship (#12) or \"player\"", arg)
	}
	return engine.ShipTarget(id), nil
}
