package engine

import "errors"

// Action is something a player asks to do. validate says whether it's
// allowed right now; execute performs it and returns the first events.
// Apply handles everything that follows (triggers, destroyed ships).
//
// These are the only things that will ever come over the network from a
// client, which is why every rule check lives in validate.
type Action interface {
	validate(g *Game) error
	execute(g *Game) []Event
}

var (
	ErrNotYourTurn      = errors.New("not your turn")
	ErrNotInHand        = errors.New("that card is not in your hand")
	ErrNotEnoughCommand = errors.New("not enough command")
	ErrBadRow           = errors.New("ships must be deployed to close, mid or rear")
	ErrRowFull          = errors.New("that row is full")
	ErrNotYourShip      = errors.New("that isn't one of your deployed ships")
	ErrJustDeployed     = errors.New("ships can't fire on the turn they deploy")
	ErrBadWeapon        = errors.New("that ship has no such weapon")
	ErrAlreadyFired     = errors.New("that weapon has already fired this turn")
	ErrNoSupplies       = errors.New("not enough supplies")
	ErrBadTarget        = errors.New("invalid target")
	ErrOutOfRange       = errors.New("target is outside that weapon's range")
	ErrAdmiralScreened  = errors.New("the enemy Admiral can't be attacked while they still have ships on the field")
	ErrAlreadyMoving    = errors.New("that ship is already moving")
	ErrDisabled         = errors.New("that ship is disabled this turn")
	ErrBadMove          = errors.New("ships move one row at a time")
)

// ownShip returns the acting player's deployed ship, or an error.
func (g *Game) ownShip(player PlayerID, id InstanceID) (*CardInstance, error) {
	if player != g.Active {
		return nil, ErrNotYourTurn
	}
	s := g.ship(ShipTarget(id))
	if s == nil || s.Owner != player {
		return nil, ErrNotYourShip
	}
	return s, nil
}

// ---- PlayCard -------------------------------------------------------------

// PlayCard deploys a ship into Row, or plays an order (Row is ignored).
// If the card needs a target, the engine asks for it after the card is
// played (Game.Pending), rather than taking it here.
type PlayCard struct {
	Player PlayerID
	Card   InstanceID
	Row    Row // ships only
}

func (a PlayCard) validate(g *Game) error {
	if a.Player != g.Active {
		return ErrNotYourTurn
	}
	c, ok := g.Cards[a.Card]
	if !ok || c.Owner != a.Player || c.Zone != ZoneHand {
		return ErrNotInHand
	}
	if g.Players[a.Player].Command < c.Def.Cost {
		return ErrNotEnoughCommand
	}
	if c.Def.Type == TypeShip {
		if !a.Row.Valid() {
			return ErrBadRow
		}
		if g.rowCount(a.Player, a.Row) >= MaxShipsPerRow {
			return ErrRowFull
		}
	}
	// Don't let a card be wasted: if it will ask for a target, there has
	// to be at least one legal option right now.
	for _, q := range c.Def.playChoices {
		if len(g.choiceOptions(q.filter, q.cond, a.Player)) == 0 {
			return ErrNoTargets
		}
	}
	return nil
}

// HasTargets reports whether card d, played by pid now, would have
// something to target (always true for cards that don't ask).
func (g *Game) HasTargets(d *CardDef, pid PlayerID) bool {
	for _, q := range d.playChoices {
		if len(g.choiceOptions(q.filter, q.cond, pid)) == 0 {
			return false
		}
	}
	return true
}

func (a PlayCard) execute(g *Game) []Event {
	c := g.Cards[a.Card]
	g.Players[a.Player].Command -= c.Def.Cost
	ev := Event{Type: EvCardPlayed, Player: a.Player, Card: c.ID}
	if c.Def.Type == TypeShip {
		g.deploy(c.ID, a.Row)
		ev.Row = a.Row
	} else {
		g.move(c.ID, ZoneDiscard) // orders go straight to discard; their Played trigger still fires
	}
	return []Event{ev}
}

// ---- Fire -----------------------------------------------------------------

// Fire shoots one of a ship's weapons at an enemy ship or the enemy player.
// The distance between the two rows must be inside the weapon's band.
// Fire is one-way: the target doesn't shoot back automatically.
type Fire struct {
	Player PlayerID
	Ship   InstanceID
	Weapon int // index into the ship's Weapons
	Target Target
}

func (a Fire) validate(g *Game) error {
	s, err := g.ownShip(a.Player, a.Ship)
	if err != nil {
		return err
	}
	if s.JustDeployed {
		return ErrJustDeployed
	}
	if s.Disabled() {
		return ErrDisabled
	}
	if a.Weapon < 0 || a.Weapon >= len(s.Def.Weapons) {
		return ErrBadWeapon
	}
	if s.Fired[a.Weapon] {
		return ErrAlreadyFired
	}
	w := s.Def.Weapons[a.Weapon]
	if s.Supplies < w.SupplyCost {
		return ErrNoSupplies
	}

	enemy := a.Player.Opponent()
	switch a.Target.Kind {
	case TargetPlayer:
		if a.Target.Player != enemy {
			return ErrBadTarget
		}
		if !g.AdmiralExposed(enemy) {
			return ErrAdmiralScreened
		}
	case TargetShip:
		t := g.ship(a.Target)
		if t == nil || t.Owner != enemy {
			return ErrBadTarget
		}
	default:
		return ErrBadTarget
	}
	// Note: a ship that's mid-move still fires from (and is hit in) its old row.
	if !g.WeaponReaches(s, a.Weapon, Distance(s.Row, g.targetRow(a.Target))) {
		return ErrOutOfRange
	}
	return nil
}

func (a Fire) execute(g *Game) []Event {
	s := g.Cards[a.Ship]
	w := s.Def.Weapons[a.Weapon]
	s.Fired[a.Weapon] = true
	s.Supplies -= w.SupplyCost
	evs := []Event{{Type: EvWeaponFired, Player: a.Player, Card: s.ID, Weapon: a.Weapon, Target: a.Target}}
	if w.Interceptable {
		defender := a.Player.Opponent()
		if by := g.intercept(defender); by != 0 {
			return append(evs, Event{Type: EvIntercepted, Player: defender, Card: by, Target: a.Target})
		}
	}
	return append(evs, g.hit(a.Target, w.Damage, s.ID)...)
}

// ---- Move -----------------------------------------------------------------

// Move orders a ship to an adjacent row. It costs supplies now, but the
// ship only arrives after its MoveTurns have passed (counted at the start
// of its owner's turns). Until then it keeps fighting from its old row.
type Move struct {
	Player PlayerID
	Ship   InstanceID
	To     Row
}

func (a Move) validate(g *Game) error {
	s, err := g.ownShip(a.Player, a.Ship)
	if err != nil {
		return err
	}
	if s.Moving != nil {
		return ErrAlreadyMoving
	}
	if s.Disabled() {
		return ErrDisabled
	}
	if !a.To.Valid() || (a.To != s.Row+1 && a.To != s.Row-1) {
		return ErrBadMove
	}
	if s.Supplies < s.Def.MoveCost {
		return ErrNoSupplies
	}
	if g.rowCount(a.Player, a.To) >= MaxShipsPerRow {
		return ErrRowFull
	}
	return nil
}

func (a Move) execute(g *Game) []Event {
	s := g.Cards[a.Ship]
	s.Supplies -= s.Def.MoveCost
	s.Moving = &Transit{To: a.To, TurnsLeft: s.Def.MoveTurns}
	return []Event{{Type: EvMoveOrdered, Player: a.Player, Card: s.ID, Row: a.To, Amount: s.Def.MoveTurns}}
}

// ---- EndTurn --------------------------------------------------------------

type EndTurn struct {
	Player PlayerID
}

func (a EndTurn) validate(g *Game) error {
	if a.Player != g.Active {
		return ErrNotYourTurn
	}
	return nil
}

func (a EndTurn) execute(g *Game) []Event {
	return g.startTurn()
}
