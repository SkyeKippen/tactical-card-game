package client

import (
	"testing"

	"cardgame/cards"
	"cardgame/engine"
	"cardgame/protocol"
)

// battle sets up a game with ships on both sides (the same scripted
// skirmish as the -demo practice game) and a Model looking at it as the
// active player.
func battle(t *testing.T) (*engine.Game, *Model) {
	t.Helper()
	defs, err := cards.Core()
	if err != nil {
		t.Fatal(err)
	}
	deck, err := cards.DeckList("starter")
	if err != nil {
		t.Fatal(err)
	}
	g, err := engine.NewGame(defs, [2][]string{deck, deck}, 7)
	if err != nil {
		t.Fatal(err)
	}
	skirmish(g)
	m := &Model{Defs: defs}
	if err := m.SetView(protocol.NewView(g, g.Active)); err != nil {
		t.Fatal(err)
	}
	if !m.MyTurn() {
		t.Fatal("expected it to be the viewer's turn")
	}
	return g, m
}

// apply sends a client action through the real engine, the way the
// server would.
func apply(t *testing.T, g *engine.Game, m *Model, a *protocol.Action) {
	t.Helper()
	if a == nil {
		t.Fatal("expected an action")
	}
	act, err := a.ToEngine(m.Me)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Apply(act); err != nil {
		t.Fatalf("engine refused %+v: %v", *a, err)
	}
	if err := m.SetView(protocol.NewView(g, m.Me)); err != nil {
		t.Fatal(err)
	}
}

// armedShip finds one of my ships with a weapon ready to fire.
func armedShip(m *Model) *engine.CardInstance {
	for _, id := range m.G.Players[m.Me].Board {
		s := m.G.Cards[id]
		for w := range s.Def.Weapons {
			if m.canFire(s, w) {
				return s
			}
		}
	}
	return nil
}

func TestRangeHighlightMatchesEngine(t *testing.T) {
	g, m := battle(t)
	s := armedShip(m)
	if s == nil {
		t.Skip("no armed ship in this setup")
	}
	if m.ClickShip(s.ID) != nil || m.Sel != s.ID {
		t.Fatal("clicking my ship should select it and send nothing")
	}
	if m.SelWeapon() != nil || m.Inspect != s.ID {
		t.Fatal("selecting a ship should show its close-up with no weapon picked")
	}
	m.ClickWeapon(m.firstWeapon(s))
	if m.Inspect != 0 {
		t.Fatal("picking a weapon should hide the close-up")
	}
	m.ClickShip(s.ID)
	if m.Inspect != s.ID || m.Sel != s.ID {
		t.Fatal("clicking the selected ship again should bring the close-up back")
	}
	m.ClickWeapon(m.firstWeapon(s))
	w := s.Def.Weapons[m.Weapon]
	enemy := m.Me.Opponent()
	for _, row := range []engine.Row{engine.RowClose, engine.RowMid, engine.RowRear} {
		col := m.Column(enemy, row)
		if col.Dist != engine.Distance(s.Row, row) || col.InRange != w.InRange(col.Dist) {
			t.Errorf("row %v: column says %+v", row, col)
		}
	}
	// Every ship the client lights up must be one the engine accepts a
	// shot at, and vice versa.
	// (Each shot is tried on a fresh copy of the same game.)
	targets := append([]engine.Target{engine.PlayerTarget(enemy)}, shipTargets(g.Players[enemy].Board)...)
	hits := 0
	for _, tg := range targets {
		fresh, _ := battle(t)
		_, err := fresh.Apply(engine.Fire{Player: m.Me, Ship: s.ID, Weapon: m.Weapon, Target: tg})
		got := m.Targetable(tg)
		if got != (err == nil) {
			t.Errorf("%+v: client says targetable=%v, engine says %v", tg, got, err)
		}
		if got {
			hits++
		}
	}
	t.Logf("%s's %s (row %v) can hit %d of %d targets", s.Def.Name, w.Name, s.Row, hits, len(targets))
}

func shipTargets(ids []engine.InstanceID) []engine.Target {
	var out []engine.Target
	for _, id := range ids {
		out = append(out, engine.ShipTarget(id))
	}
	return out
}

func TestFireDeployMoveEnd(t *testing.T) {
	g, m := battle(t)

	// Fire: select an armed ship, click a lit enemy, the engine takes it.
	if s := armedShip(m); s != nil {
		m.ClickShip(s.ID)
		m.ClickWeapon(m.firstWeapon(s))
		for _, id := range g.Players[m.Me.Opponent()].Board {
			if m.Targetable(engine.ShipTarget(id)) {
				a := m.ClickShip(id)
				if a == nil || a.Kind != protocol.KindFire {
					t.Fatalf("clicking a lit enemy gave %+v", a)
				}
				apply(t, g, m, a)
				break
			}
		}
	}

	// Deploy: click an affordable ship card, then a row with room.
	for _, c := range m.HandCards() {
		if c.Def.Type != engine.TypeShip || !m.Playable(c.ID) {
			continue
		}
		if m.ClickHand(c.ID) != nil || m.Mode != ModeDeploy {
			t.Fatal("a ship card should wait for a row")
		}
		var row engine.Row
		for _, r := range []engine.Row{engine.RowClose, engine.RowMid, engine.RowRear} {
			if m.Column(m.Me, r).Pickable {
				row = r
				break
			}
		}
		if row == engine.RowNone {
			t.Fatal("no row offered for deploying")
		}
		if m.ClickColumn(m.Me.Opponent(), row) != nil {
			t.Error("enemy columns must not take a deploy")
		}
		apply(t, g, m, m.ClickColumn(m.Me, row))
		if m.Mode != ModeIdle {
			t.Error("deploying should end deploy mode")
		}
		break
	}

	// Move: a ship that isn't moving yet, to an offered row.
	for _, id := range g.Players[m.Me].Board {
		m.Sel = id
		if !m.CanMove() {
			continue
		}
		m.ClickMove()
		for _, r := range []engine.Row{engine.RowClose, engine.RowMid, engine.RowRear} {
			if m.Column(m.Me, r).Pickable {
				apply(t, g, m, m.ClickColumn(m.Me, r))
				break
			}
		}
		break
	}

	// End turn: afterwards it's not my turn and clicks send nothing.
	apply(t, g, m, m.ClickEnd())
	if m.MyTurn() || m.ClickEnd() != nil {
		t.Error("after ending the turn it should be the enemy's")
	}
}

func TestEscapeBacksOut(t *testing.T) {
	_, m := battle(t)
	var ship engine.InstanceID
	for _, c := range m.HandCards() {
		if c.Def.Type == engine.TypeShip && m.Playable(c.ID) {
			ship = c.ID
		}
	}
	if ship == 0 {
		t.Skip("no playable ship card in hand")
	}
	m.Sel = m.G.Players[m.Me].Board[0]
	m.ClickHand(ship)
	m.Cancel()
	if m.Mode != ModeIdle || m.Sel == 0 {
		t.Error("first Esc should only leave deploy mode")
	}
	m.Cancel()
	if m.Sel != 0 {
		t.Error("second Esc should clear the selection")
	}
}

func TestChoiceOptionsAreClickable(t *testing.T) {
	g, m := battle(t)
	var torpedo engine.InstanceID
	for _, c := range m.HandCards() {
		if c.Def.ID == "torpedo_salvo" && m.Playable(c.ID) {
			torpedo = c.ID
		}
	}
	if torpedo == 0 {
		t.Skip("no torpedo in hand")
	}
	apply(t, g, m, m.ClickHand(torpedo))
	if !m.MyChoice() {
		t.Fatal("the torpedo should ask for a target")
	}
	if m.Targetable(engine.PlayerTarget(m.Me.Opponent())) {
		t.Error("torpedoes target ships only")
	}
	for _, id := range g.Players[m.Me].Board {
		if m.Targetable(engine.ShipTarget(id)) {
			t.Error("torpedoes can't target my own ships")
		}
	}
	enemy := g.Players[m.Me.Opponent()].Board[0]
	a := m.ClickShip(enemy)
	if a == nil || a.Kind != protocol.KindChoose {
		t.Fatalf("clicking an option gave %+v", a)
	}
	apply(t, g, m, a)
	if m.G.Pending != nil {
		t.Error("the choice should be answered")
	}
}

func TestCloseUpOpensForEitherSide(t *testing.T) {
	_, m := battle(t)
	mine := m.G.Players[m.Me].Board[0]
	enemy := m.G.Players[m.Me.Opponent()].Board[0]

	m.ClickShip(enemy)
	if got := m.Inspected(0); got == nil || got.ID != enemy {
		t.Fatal("clicking an enemy ship should open its close-up")
	}
	m.ClickShip(enemy)
	if m.Inspected(0) != nil {
		t.Fatal("a second click should close it")
	}

	m.ClickShip(mine)
	if got := m.Inspected(0); got == nil || got.ID != mine || m.Sel != mine {
		t.Fatal("clicking your ship should select it and open its close-up")
	}
	m.Cancel()
	if m.Sel != mine || m.Inspect != 0 {
		t.Fatal("first Esc should close the close-up and keep the selection")
	}
	m.Cancel()
	if m.Sel != 0 {
		t.Fatal("second Esc should clear the selection")
	}
}

func TestMoveHidesCloseUp(t *testing.T) {
	_, m := battle(t)
	for _, id := range m.G.Players[m.Me].Board {
		m.ClickShip(id)
		if !m.CanMove() {
			continue
		}
		m.ClickMove()
		if m.Mode != ModeMove || m.Inspect != 0 {
			t.Fatal("MOVE should hide the close-up")
		}
		return
	}
	t.Skip("no ship can move")
}
