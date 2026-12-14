package client

import (
	"fmt"
	"sort"

	"cardgame/engine"
	"cardgame/protocol"
)

// Model is what the player is looking at and doing, with no drawing in it:
// the latest view from the server, which ship and weapon are selected,
// and whether a card or move is waiting for a row to be picked. Clicks
// come in as calls (ClickShip, ClickColumn, ...) and may hand back an
// action to send. The server stays in charge: nothing here changes the
// game, it only decides what to ask for.
type Model struct {
	Defs map[string]*engine.CardDef
	Me   engine.PlayerID
	G    *engine.Game // rebuilt from each view; read-only

	Sel    engine.InstanceID // selected ship of yours (0 = none)
	Weapon int               // selected weapon of Sel (-1 = none picked yet)
	Mode   Mode
	Card   engine.InstanceID // the hand card being deployed (ModeDeploy)

	Inspect engine.InstanceID // ship (either side) whose close-up is open (0 = none)
}

// Mode is what a click on one of your columns means right now.
type Mode int

const (
	ModeIdle   Mode = iota
	ModeMove        // pick a row for Sel to move to
	ModeDeploy      // pick a row to deploy Card into
)

// SetView takes a new view from the server, keeping the selection if it
// still makes sense.
func (m *Model) SetView(v *protocol.View) error {
	g, err := v.Game(m.Defs)
	if err != nil {
		return err
	}
	m.G, m.Me = g, v.You
	if s := m.myShip(m.Sel); s == nil {
		m.Sel, m.Weapon = 0, -1
		if m.Mode == ModeMove {
			m.Mode = ModeIdle
		}
	} else if m.Weapon >= 0 && (m.Weapon >= len(s.Def.Weapons) || !m.canFire(s, m.Weapon)) {
		m.Weapon = m.firstWeapon(s) // after firing, move on to a weapon that's still ready
	}
	if m.Mode == ModeDeploy {
		if c := m.G.Cards[m.Card]; c == nil || c.Zone != engine.ZoneHand || c.Owner != m.Me {
			m.Mode, m.Card = ModeIdle, 0
		}
	}
	if !m.MyTurn() {
		m.Mode, m.Card = ModeIdle, 0
	}
	return nil
}

// ---- Questions the drawing code asks ------------------------------------

// MyTurn: it's my turn and nothing is waiting on a choice.
func (m *Model) MyTurn() bool {
	return m.G != nil && !m.G.Over && m.G.Active == m.Me && m.G.Pending == nil
}

// MyChoice: the game is paused waiting for me to pick a target.
func (m *Model) MyChoice() bool {
	return m.G != nil && !m.G.Over && m.G.Pending != nil && m.G.Pending.Player == m.Me
}

// Ships returns one side's ships in a row, in the order they were deployed.
func (m *Model) Ships(pid engine.PlayerID, row engine.Row) []*engine.CardInstance {
	var out []*engine.CardInstance
	for _, id := range m.G.Players[pid].Board {
		if c := m.G.Cards[id]; c != nil && c.Row == row {
			out = append(out, c)
		}
	}
	return out
}

// Selected is the selected ship, or nil.
func (m *Model) Selected() *engine.CardInstance { return m.myShip(m.Sel) }

func (m *Model) myShip(id engine.InstanceID) *engine.CardInstance {
	if m.G == nil || id == 0 {
		return nil
	}
	c := m.G.Cards[id]
	if c == nil || c.Owner != m.Me || c.Zone != engine.ZoneBoard {
		return nil
	}
	return c
}

func (m *Model) canFire(s *engine.CardInstance, w int) bool {
	if w < 0 || w >= len(s.Def.Weapons) || s.JustDeployed || s.Disabled() {
		return false
	}
	if w < len(s.Fired) && s.Fired[w] {
		return false
	}
	return s.Supplies >= s.Def.Weapons[w].SupplyCost
}

// WeaponState says why a weapon can or can't fire, for its button.
func (m *Model) WeaponState(s *engine.CardInstance, w int) (ready bool, why string) {
	switch {
	case s.Disabled():
		return false, "DISABLED"
	case s.JustDeployed:
		return false, "DEPLOYING"
	case w < len(s.Fired) && s.Fired[w]:
		return false, "FIRED"
	case s.Supplies < s.Def.Weapons[w].SupplyCost:
		return false, "NO SUPPLY"
	}
	return true, ""
}

func (m *Model) firstWeapon(s *engine.CardInstance) int {
	for i := range s.Def.Weapons {
		if m.canFire(s, i) {
			return i
		}
	}
	return 0
}

// Weapon returns the selected weapon, or nil.
func (m *Model) SelWeapon() *engine.WeaponDef {
	s := m.Selected()
	if s == nil || m.Weapon < 0 || m.Weapon >= len(s.Def.Weapons) {
		return nil
	}
	return &s.Def.Weapons[m.Weapon]
}

// Column is how one row of one fleet should be shown.
type Column struct {
	Dist     int  // distance from the selected ship (enemy rows; 0 = no ship selected)
	InRange  bool // the selected weapon reaches this row
	Pickable bool // a click here deploys or moves (ModeDeploy / ModeMove)
}

func (m *Model) Column(pid engine.PlayerID, row engine.Row) Column {
	var col Column
	if pid != m.Me {
		if s := m.Selected(); s != nil {
			col.Dist = engine.Distance(s.Row, row)
			if m.SelWeapon() != nil {
				col.InRange = m.G.WeaponReaches(s, m.Weapon, col.Dist)
			}
		}
		return col
	}
	full := len(m.Ships(m.Me, row)) >= engine.MaxShipsPerRow
	switch m.Mode {
	case ModeDeploy:
		col.Pickable = !full
	case ModeMove:
		if s := m.Selected(); s != nil {
			col.Pickable = !full && (row == s.Row+1 || row == s.Row-1)
		}
	}
	return col
}

// Targetable reports whether clicking t right now would do something to it
// (fire the selected weapon at it, or answer a choice with it).
func (m *Model) Targetable(t engine.Target) bool {
	_, ok := m.targetAction(t)
	return ok
}

// targetAction is what clicking target t should send, if anything.
func (m *Model) targetAction(t engine.Target) (protocol.Action, bool) {
	if m.MyChoice() {
		for i, o := range m.G.Pending.Options {
			if o == t {
				return protocol.Action{Kind: protocol.KindChoose, Option: i}, true
			}
		}
		return protocol.Action{}, false
	}
	if !m.MyTurn() || m.Mode != ModeIdle {
		return protocol.Action{}, false
	}
	s := m.Selected()
	if s == nil || !m.canFire(s, m.Weapon) {
		return protocol.Action{}, false
	}
	var row engine.Row
	switch t.Kind {
	case engine.TargetPlayer:
		if t.Player == m.Me || !m.G.AdmiralExposed(t.Player) {
			return protocol.Action{}, false // screened while they have ships
		}
		row = engine.PlayerRow
	case engine.TargetShip:
		c := m.G.Cards[t.Card]
		if c == nil || c.Owner == m.Me || c.Zone != engine.ZoneBoard {
			return protocol.Action{}, false
		}
		row = c.Row
	default:
		return protocol.Action{}, false
	}
	if !m.G.WeaponReaches(s, m.Weapon, engine.Distance(s.Row, row)) {
		return protocol.Action{}, false
	}
	tt := t
	return protocol.Action{Kind: protocol.KindFire, Ship: s.ID, Weapon: m.Weapon, Target: &tt}, true
}

// anyTarget reports whether some enemy can be fired at right now.
func (m *Model) anyTarget() bool {
	enemy := m.Me.Opponent()
	if m.Targetable(engine.PlayerTarget(enemy)) {
		return true
	}
	for _, id := range m.G.Players[enemy].Board {
		if m.Targetable(engine.ShipTarget(id)) {
			return true
		}
	}
	return false
}

// Playable reports whether a hand card can be played now.
func (m *Model) Playable(id engine.InstanceID) bool {
	c := m.G.Cards[id]
	return m.MyTurn() && c != nil && c.Def.Cost <= m.G.Players[m.Me].Command && m.G.HasTargets(c.Def, m.Me)
}

// CanMove reports whether the selected ship could be ordered to move.
func (m *Model) CanMove() bool {
	s := m.Selected()
	return m.MyTurn() && s != nil && s.Moving == nil && !s.Disabled() && s.Supplies >= s.Def.MoveCost
}

// Hint is a one-line prompt telling the player what they can do now.
func (m *Model) Hint() string {
	switch {
	case m.G == nil:
		return ""
	case m.G.Over:
		return "The battle is over."
	case m.MyChoice():
		src := "the card"
		if c := m.G.Cards[m.G.Pending.Source]; c != nil {
			src = c.Def.Name
		}
		return fmt.Sprintf("Choose a target for %s (glowing).", src)
	case m.G.Pending != nil:
		return "Waiting for the enemy to choose a target..."
	case m.G.Active != m.Me:
		return "Enemy fleet is giving orders..."
	case m.Mode == ModeDeploy:
		return "Pick one of your rows to deploy into. Right-click or Esc cancels."
	case m.Mode == ModeMove:
		return "Pick the row to move to. Right-click or Esc cancels."
	case m.Selected() != nil && m.SelWeapon() != nil:
		if s := m.Selected(); !m.canFire(s, m.Weapon) {
			_, why := m.WeaponState(s, m.Weapon)
			return "That weapon can't fire: " + why + "."
		}
		if !m.anyTarget() {
			return fmt.Sprintf("Nothing is in range of %s from here.", m.SelWeapon().Name)
		}
		return "Click a highlighted enemy to fire."
	case m.Selected() != nil && len(m.Selected().Def.Weapons) > 0:
		return "Pick a weapon on the right (or press 1-4) to aim, or MOVE."
	case m.Selected() != nil:
		return "This ship has no weapons."
	}
	return "Select one of your ships, or play a card from your hand."
}

// ---- Clicks ----------------------------------------------------------------

// ClickShip handles a click on a ship on the table.
func (m *Model) ClickShip(id engine.InstanceID) *protocol.Action {
	c := m.G.Cards[id]
	if c == nil {
		return nil
	}
	if c.Owner == m.Me && m.Mode != ModeIdle {
		return m.ClickColumn(m.Me, c.Row) // a ship in a row you're picking counts as the row
	}
	if a, ok := m.targetAction(engine.ShipTarget(id)); ok {
		return &a
	}
	if c.Owner == m.Me {
		// Selecting a ship (or clicking the selected one again) shows its
		// close-up with no weapon picked; picking a weapon hides it.
		m.Sel, m.Weapon, m.Inspect = id, -1, id
		return nil
	}
	// An enemy ship that isn't a target right now: open (or close) its
	// close-up.
	if m.Inspect == id {
		m.Inspect = 0
	} else {
		m.Inspect = id
	}
	return nil
}

// Inspected is the ship whose close-up is showing: the ship under the
// mouse when it's a target you could click (a preview before you fire),
// otherwise the last ship you clicked, while it's still on the table.
func (m *Model) Inspected(hover engine.InstanceID) *engine.CardInstance {
	if hover != 0 && m.Targetable(engine.ShipTarget(hover)) {
		if c := m.G.Cards[hover]; c != nil && c.Zone == engine.ZoneBoard {
			return c
		}
	}
	if c := m.G.Cards[m.Inspect]; c != nil && c.Zone == engine.ZoneBoard {
		return c
	}
	return nil
}

// ClickPlayer handles a click on a fleet's status box (the player).
func (m *Model) ClickPlayer(pid engine.PlayerID) *protocol.Action {
	if a, ok := m.targetAction(engine.PlayerTarget(pid)); ok {
		return &a
	}
	return nil
}

// ClickColumn handles a click on an empty part of a row.
func (m *Model) ClickColumn(pid engine.PlayerID, row engine.Row) *protocol.Action {
	if pid != m.Me || !m.Column(pid, row).Pickable {
		return nil
	}
	switch m.Mode {
	case ModeDeploy:
		a := protocol.Action{Kind: protocol.KindPlay, Card: m.Card, Row: row}
		m.Mode, m.Card = ModeIdle, 0
		return &a
	case ModeMove:
		a := protocol.Action{Kind: protocol.KindMove, Ship: m.Sel, Row: row}
		m.Mode = ModeIdle
		return &a
	}
	return nil
}

// ClickHand handles a click on a card in your hand. Orders are played at
// once (if they need a target, the server then asks for it); ships wait
// for a row.
func (m *Model) ClickHand(id engine.InstanceID) *protocol.Action {
	if !m.Playable(id) {
		return nil
	}
	if m.Mode == ModeDeploy && m.Card == id {
		m.Cancel()
		return nil
	}
	c := m.G.Cards[id]
	if c.Def.Type == engine.TypeShip {
		m.Mode, m.Card = ModeDeploy, id
		return nil
	}
	m.Mode, m.Card = ModeIdle, 0
	return &protocol.Action{Kind: protocol.KindPlay, Card: id}
}

// ClickWeapon picks one of the selected ship's weapons.
func (m *Model) ClickWeapon(i int) {
	if s := m.Selected(); s != nil && i >= 0 && i < len(s.Def.Weapons) {
		m.Weapon = i
		if m.Inspect == s.ID {
			m.Inspect = 0 // aiming: the close-up would be in the way
		}
		if m.Mode == ModeMove {
			m.Mode = ModeIdle
		}
	}
}

// ClickMove starts (or cancels) picking a row for the selected ship.
func (m *Model) ClickMove() {
	if m.Mode == ModeMove {
		m.Mode = ModeIdle
		return
	}
	if m.CanMove() {
		m.Mode, m.Card = ModeMove, 0
		if m.Inspect == m.Sel {
			m.Inspect = 0 // picking a row: the close-up would be in the way
		}
	}
}

// ClickEnd ends the turn.
func (m *Model) ClickEnd() *protocol.Action {
	if !m.MyTurn() {
		return nil
	}
	m.Mode, m.Card = ModeIdle, 0
	return &protocol.Action{Kind: protocol.KindEnd}
}

// Cancel backs out of the current mode, or else drops the selection.
func (m *Model) Cancel() {
	if m.Mode != ModeIdle {
		m.Mode, m.Card = ModeIdle, 0
		return
	}
	if m.Inspect != 0 {
		m.Inspect = 0 // close the close-up first, keep your selection
		return
	}
	m.Sel, m.Inspect = 0, 0
}

// HandCards is my hand, in order.
func (m *Model) HandCards() []*engine.CardInstance {
	var out []*engine.CardInstance
	for _, id := range m.G.Players[m.Me].Hand {
		if c := m.G.Cards[id]; c != nil {
			out = append(out, c)
		}
	}
	return out
}

// sortedRows lists rows in the order they appear left to right for one side.
func sortedRows(enemy bool) []engine.Row {
	rows := []engine.Row{engine.RowClose, engine.RowMid, engine.RowRear}
	if enemy {
		sort.Slice(rows, func(i, j int) bool { return rows[i] > rows[j] })
	}
	return rows
}
