package textui

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"cardgame/engine"
)

// ErrQuit is returned by Commands.Handle when the player types quit.
var ErrQuit = errors.New("quit")

// errQuit is the old name, kept for the hotseat session.
var errQuit = ErrQuit

// Commands turns one typed line into what it means for one player.
//
// Commands that only look at the game (help, board, info, targets) are
// answered straight away by printing to Out. Commands that change the game
// (play, fire, move, end, and choosing) are NOT carried out here: Handle
// returns the engine.Action and the caller decides what to do with it.
// The hotseat Session hands it to Game.Apply; the network client sends it
// to the server. That is the whole trick that lets both share this parser.
type Commands struct {
	G   *engine.Game    // the game as this player can see it
	Me  engine.PlayerID // who is typing
	Out io.Writer

	// HelpOnScreen means help is already drawn above the board (cleared
	// mode), so "help" and "board" don't need to print anything.
	HelpOnScreen bool
}

// Handle reads one line. It returns an action to perform (or nil if the
// line was only a question), or an error to show the player, or ErrQuit.
func (c *Commands) Handle(line string) (engine.Action, error) {
	f := strings.Fields(strings.ToLower(line))
	if len(f) == 0 {
		return nil, nil
	}
	g, me := c.G, c.Me
	cmd, args := f[0], f[1:]

	// While a choice is pending, a bare number answers it.
	if g.Pending != nil {
		if n, err := strconv.Atoi(cmd); err == nil {
			return engine.Choose{Player: g.Pending.Player, Option: n - 1}, nil
		}
	}

	switch cmd {
	case "help", "h", "?":
		if !c.HelpOnScreen {
			fmt.Fprintln(c.Out, helpText)
		}
		return nil, nil
	case "quit", "q", "exit":
		return nil, ErrQuit
	case "board", "b", "look":
		if !c.HelpOnScreen { // cleared mode redraws every time anyway
			BoardFor(c.Out, g, me)
		}
		return nil, nil

	case "choose", "c":
		if g.Pending == nil {
			return nil, engine.ErrNoChoicePending
		}
		if len(args) != 1 {
			return nil, errors.New("usage: choose <number>")
		}
		n, err := strconv.Atoi(args[0])
		if err != nil {
			return nil, fmt.Errorf("%q isn't a number", args[0])
		}
		return engine.Choose{Player: g.Pending.Player, Option: n - 1}, nil

	case "play", "p":
		if len(args) < 1 || len(args) > 2 {
			return nil, errors.New("usage: play <hand#> [row]   e.g. play 2 mid")
		}
		card, err := c.handCard(args[0])
		if err != nil {
			return nil, err
		}
		a := engine.PlayCard{Player: me, Card: card}
		if g.Cards[card].Def.Type == engine.TypeShip {
			if len(args) < 2 {
				return nil, errors.New("ships need a row: play " + args[0] + " close|mid|rear")
			}
			if a.Row, err = parseRow(args[1]); err != nil {
				return nil, err
			}
		}
		return a, nil

	case "fire", "f":
		if len(args) < 2 || len(args) > 3 {
			return nil, errors.New("usage: fire <ship> [weapon] <target>   e.g. fire #7 2 #12, fire #4 player")
		}
		ship, err := c.ownShip(args[0])
		if err != nil {
			return nil, err
		}
		weapon := 0
		if len(args) == 3 {
			n, err := strconv.Atoi(args[1])
			if err != nil {
				return nil, fmt.Errorf("weapon %q should be a number (see the numbers under the ship)", args[1])
			}
			weapon = n - 1
		} else if nw := len(g.Cards[ship].Def.Weapons); nw != 1 {
			if nw == 0 {
				return nil, errors.New("that ship has no weapons")
			}
			return nil, fmt.Errorf("that ship has %d weapons, so say which: fire %s <1-%d> %s", nw, args[0], nw, args[1])
		}
		target, err := parseTarget(me, args[len(args)-1])
		if err != nil {
			return nil, err
		}
		return engine.Fire{Player: me, Ship: ship, Weapon: weapon, Target: target}, nil

	case "move", "m":
		if len(args) != 2 {
			return nil, errors.New("usage: move <ship> <row>   e.g. move #7 mid")
		}
		ship, err := c.ownShip(args[0])
		if err != nil {
			return nil, err
		}
		row, err := parseRow(args[1])
		if err != nil {
			return nil, err
		}
		return engine.Move{Player: me, Ship: ship, To: row}, nil

	case "end", "e", "pass":
		return engine.EndTurn{Player: me}, nil

	case "targets", "t":
		if len(args) != 1 {
			return nil, errors.New("usage: targets <ship>")
		}
		ship, err := c.ownShip(args[0])
		if err != nil {
			return nil, err
		}
		c.showTargets(ship)
		return nil, nil

	case "info", "i":
		if len(args) != 1 {
			return nil, errors.New("usage: info <hand#> or info <#id>")
		}
		var id engine.InstanceID
		var err error
		if strings.HasPrefix(args[0], "#") {
			id, err = parseID(args[0])
			if err == nil {
				if _, ok := g.Cards[id]; !ok {
					err = fmt.Errorf("there's no card %s you can see", args[0])
				}
			}
		} else {
			id, err = c.handCard(args[0])
		}
		if err != nil {
			return nil, err
		}
		CardInfo(c.Out, g, id)
		return nil, nil
	}
	return nil, fmt.Errorf("unknown command %q (type help)", cmd)
}

func (c *Commands) handCard(arg string) (engine.InstanceID, error) {
	n, err := strconv.Atoi(arg)
	hand := c.G.Players[c.Me].Hand
	if err != nil || n < 1 || n > len(hand) {
		return 0, fmt.Errorf("pick a card from your hand by its number, 1-%d", len(hand))
	}
	return hand[n-1], nil
}

func (c *Commands) ownShip(arg string) (engine.InstanceID, error) {
	id, err := parseID(arg)
	if err != nil {
		return 0, err
	}
	s, ok := c.G.Cards[id]
	if !ok || s.Zone != engine.ZoneBoard || s.Owner != c.Me {
		return 0, fmt.Errorf("#%d isn't one of your deployed ships", id)
	}
	return id, nil
}

// showTargets lists, for each weapon, what it can reach from where the
// ship is now. It only explains range; fire still does the full check.
func (c *Commands) showTargets(ship engine.InstanceID) {
	g, out := c.G, c.Out
	sh := g.Cards[ship]
	enemy := sh.Owner.Opponent()
	if len(sh.Def.Weapons) == 0 {
		fmt.Fprintln(out, "  that ship has no weapons")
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
		fmt.Fprintf(out, "  %d) %s%s\n", i+1, weaponStats(w), status)
		var hits []string
		if g.AdmiralExposed(enemy) && g.WeaponReaches(sh, i, engine.Distance(sh.Row, engine.PlayerRow)) {
			hits = append(hits, PlayerName(enemy)+" (player)")
		}
		for _, id := range g.Players[enemy].Board {
			t := g.Cards[id]
			if g.WeaponReaches(sh, i, engine.Distance(sh.Row, t.Row)) {
				hits = append(hits, CardName(g, id))
			}
		}
		if len(hits) == 0 {
			fmt.Fprintln(out, "       nothing in range")
		}
		for _, h := range hits {
			fmt.Fprintln(out, "       "+h)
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

func parseTarget(me engine.PlayerID, arg string) (engine.Target, error) {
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
