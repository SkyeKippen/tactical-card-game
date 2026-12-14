package client

import (
	"testing"

	"cardgame/engine"
	"cardgame/protocol"
)

// TestShotTimeline fires a weapon and steps the animator frame by frame:
// the board must keep the old view until the shot lands, then switch, and
// a hit has to show its effects.
func TestShotTimeline(t *testing.T) {
	g, m0 := battle(t)
	m := &Model{Defs: m0.Defs}
	an := newAnim()
	applied := 0
	apply := func(msg protocol.ServerMsg) {
		applied++
		if err := m.SetView(msg.View); err != nil {
			t.Fatal(err)
		}
	}
	an.queue = append(an.queue, protocol.ServerMsg{Type: protocol.TypeUpdate, View: protocol.NewView(g, g.Active)})
	an.tick(m, apply)
	if applied != 1 || m.G == nil {
		t.Fatal("the first view should go straight onto the board")
	}

	s := armedShip(m)
	if s == nil {
		t.Skip("no armed ship")
	}
	m.ClickShip(s.ID)
	m.ClickWeapon(m.firstWeapon(s))
	var act *protocol.Action
	for _, id := range g.Players[m.Me.Opponent()].Board {
		if m.Targetable(engine.ShipTarget(id)) {
			act = m.ClickShip(id)
			break
		}
	}
	if act == nil {
		t.Skip("nothing in range")
	}
	e, _ := act.ToEngine(m.Me)
	evs, err := g.Apply(e)
	if err != nil {
		t.Fatal(err)
	}
	an.queue = append(an.queue, protocol.ServerMsg{Type: protocol.TypeUpdate, View: protocol.NewView(g, m.Me), Events: evs})

	seen := map[fxKind]bool{}
	switchedAt := -1
	for frame := 1; frame < 4*tps && (an.Busy() || an.tl != nil); frame++ {
		an.tick(m, apply)
		for _, e := range an.effects {
			seen[e.kind] = true
		}
		if applied == 2 && switchedAt < 0 {
			switchedAt = frame
		}
		if !an.Busy() == (applied < 2) {
			t.Fatalf("frame %d: Busy()=%v but the view has been applied %d times", frame, an.Busy(), applied)
		}
	}
	if switchedAt < 5 {
		t.Errorf("the view switched at frame %d: should wait for the shot to land", switchedAt)
	}
	if !seen[fxMuzzle] || !seen[fxNumber] {
		t.Errorf("expected a muzzle flash and a damage number, got %v", seen)
	}
	if an.tl != nil {
		t.Error("the timeline should have finished")
	}
}

func TestWeaponLook(t *testing.T) {
	for name, want := range map[string]fxKind{"Pulse Laser": fxBeam, "Missile Rack": fxMissile, "Autocannon": fxTracer, "Mass Driver": fxTracer} {
		if got, _ := weaponLook(name); got != want {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
}

// An intercepted missile stops short, and the interception shows.
func TestInterceptedShot(t *testing.T) {
	g, m := battle(t)
	an := newAnim()
	mine := g.Players[m.Me].Board[0]
	enemy := g.Players[m.Me.Opponent()].Board
	if len(enemy) < 2 {
		t.Skip("need two enemy ships")
	}
	evs := []engine.Event{
		{Type: engine.EvWeaponFired, Player: m.Me, Card: mine, Weapon: 0, Target: engine.ShipTarget(enemy[0])},
		{Type: engine.EvIntercepted, Player: m.Me.Opponent(), Card: enemy[1], Target: engine.ShipTarget(enemy[0])},
	}
	an.queue = append(an.queue, protocol.ServerMsg{Type: protocol.TypeUpdate, View: protocol.NewView(g, m.Me), Events: evs})
	found := false
	for frame := 0; frame < 4*tps; frame++ {
		an.tick(m, func(msg protocol.ServerMsg) { _ = m.SetView(msg.View) })
		for _, e := range an.effects {
			if e.kind == fxNumber && e.text == "INTERCEPTED" {
				found = true
			}
		}
	}
	if !found {
		t.Error("no INTERCEPTED effect")
	}
}
