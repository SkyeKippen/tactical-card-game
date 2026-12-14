package engine

import "testing"

// Playing a targeted order pays for it, then pauses until its owner picks.
func TestChoicePausesAndResumes(t *testing.T) {
	g := setup(t)
	enemy := g.ship(1, "corvette", RowClose)
	torpedo := g.hand(0, "torpedo")

	evs := g.apply(PlayCard{Player: 0, Card: torpedo})
	if g.Pending == nil || g.Pending.Player != 0 || g.Pending.Source != torpedo {
		t.Fatalf("Pending = %+v, want player 0 choosing for the torpedo", g.Pending)
	}
	if hasEvent(evs, EvHullHit) || g.Players[0].Command != MaxCommand-1 {
		t.Fatal("card should be paid for, but no damage dealt yet")
	}
	// "any": enemy player, enemy ships, own player, own ships, in that order
	// (the enemy player is left out: their corvette screens them).
	want := []Target{ShipTarget(enemy), PlayerTarget(0)}
	if len(g.Pending.Options) != len(want) {
		t.Fatalf("options = %+v, want %+v", g.Pending.Options, want)
	}
	for i := range want {
		if g.Pending.Options[i] != want[i] {
			t.Fatalf("options = %+v, want %+v", g.Pending.Options, want)
		}
	}

	_, err := g.Apply(EndTurn{Player: 0})
	expectErr(t, "other action while paused", err, ErrChoicePending)
	_, err = g.Apply(Choose{Player: 1, Option: 0})
	expectErr(t, "wrong player answers", err, ErrNotYourChoice)
	_, err = g.Apply(Choose{Player: 0, Option: 9})
	expectErr(t, "option out of range", err, ErrBadChoice)

	evs = g.choose(0, ShipTarget(enemy))
	if g.Pending != nil {
		t.Fatal("choice should be cleared")
	}
	if !hasEvent(evs, EvChoiceMade) || !hasEvent(evs, EvShipDestroyed) {
		t.Errorf("events = %v, want ChoiceMade and the corvette destroyed", evs)
	}
	_, err = g.Apply(Choose{Player: 0, Option: 0})
	expectErr(t, "answering twice", err, ErrNoChoicePending)
}

// Every effect of one trigger uses the same answer.
func TestOneChoiceFeedsEveryEffect(t *testing.T) {
	g := setup(t)
	mine := g.ship(0, "tank", RowMid)
	other := g.ship(0, "corvette", RowClose)
	g.Cards[mine].Shield = 0
	patch := g.hand(0, "patch")
	handBefore := len(g.Players[0].Hand)

	g.apply(PlayCard{Player: 0, Card: patch})
	if len(g.Pending.Options) != 2 {
		t.Fatalf("friendly_ship options = %+v, want my two ships", g.Pending.Options)
	}
	g.choose(0, ShipTarget(mine))

	if g.Cards[mine].Shield != 2 {
		t.Errorf("tank shield = %d, want 2", g.Cards[mine].Shield)
	}
	if g.Cards[other].Supplies != 4 {
		t.Errorf("corvette was touched: supplies = %d", g.Cards[other].Supplies)
	}
	// -1 for playing patch, +1 for its draw.
	if got := len(g.Players[0].Hand); got != handBefore {
		t.Errorf("hand = %d, want %d (the Draw effect should still run)", got, handBefore)
	}
}

// A trigger on the other player's card asks the other player, mid-turn.
func TestChoiceCanGoToTheInactivePlayer(t *testing.T) {
	g := setup(t)
	corvette := g.ship(0, "corvette", RowClose)
	g.Cards[corvette].Hull = 2
	spiteful := g.ship(1, "spiteful", RowClose)

	g.apply(Fire{Player: 0, Ship: corvette, Weapon: 0, Target: ShipTarget(spiteful)})
	if g.Pending == nil || g.Pending.Player != 1 {
		t.Fatalf("Pending = %+v, want player 1 to choose", g.Pending)
	}
	g.choose(1, ShipTarget(corvette))
	if g.Cards[corvette].Zone != ZoneDiscard {
		t.Error("corvette should have been destroyed by Spiteful's revenge")
	}
	if g.Active != 0 {
		t.Error("it should still be player 0's turn")
	}
}

// A trigger with nothing to pick doesn't pause; its chosen effects fizzle.
func TestChoiceWithNoOptionsFizzles(t *testing.T) {
	g := setup(t)
	spiteful := g.ship(1, "spiteful", RowClose)

	// Player 0 has no ships, so Spiteful's revenge has nothing to hit.
	g.apply(PlayCard{Player: 0, Card: g.hand(0, "torpedo")})
	evs := g.choose(0, ShipTarget(spiteful))
	if g.Pending != nil {
		t.Fatalf("should not pause: Pending = %+v", g.Pending)
	}
	if !hasEvent(evs, EvShipDestroyed) {
		t.Error("Spiteful should be destroyed")
	}
}

// You can't play a targeted card when it would have nothing to aim at.
func TestCantPlayCardWithNoTargets(t *testing.T) {
	g := setup(t)
	patch := g.hand(0, "patch")
	_, err := g.Apply(PlayCard{Player: 0, Card: patch})
	expectErr(t, "patch with no friendly ships", err, ErrNoTargets)
	if g.Players[0].Command != MaxCommand {
		t.Error("a refused play must not cost anything")
	}
}

// Running out of cards does nothing (for now) except report it.
func TestEmptyDeckDoesNothing(t *testing.T) {
	g := setup(t)
	g.Players[1].Deck = nil
	life := g.Players[1].Life

	evs := g.apply(EndTurn{Player: 0})
	if !hasEvent(evs, EvDeckEmpty) {
		t.Error("expected a DeckEmpty event")
	}
	if g.Players[1].Life != life || g.Over {
		t.Error("an empty deck shouldn't hurt (yet)")
	}
}

// Each filter offers exactly the right things, in the fixed order.
func TestChooseFilters(t *testing.T) {
	g := setup(t)
	mine := g.ship(0, "tank", RowMid)
	theirs := g.ship(1, "tank", RowMid)
	me, them := PlayerTarget(0), PlayerTarget(1)
	cases := map[ChooseFilter][]Target{
		ChooseAny:          {them, ShipTarget(theirs), me, ShipTarget(mine)},
		ChooseShip:         {ShipTarget(theirs), ShipTarget(mine)},
		ChooseEnemy:        {them, ShipTarget(theirs)},
		ChooseEnemyShip:    {ShipTarget(theirs)},
		ChooseFriendlyShip: {ShipTarget(mine)},
		ChooseFriendly:     {me, ShipTarget(mine)},
	}
	// The enemy player is screened by their tank, so only offered once it's gone.
	screened := map[ChooseFilter][]Target{
		ChooseAny:   {ShipTarget(theirs), me, ShipTarget(mine)},
		ChooseEnemy: {ShipTarget(theirs)},
	}
	for f, want := range screened {
		got := g.choiceOptions(f, nil, 0)
		if len(got) != len(want) || got[0] != want[0] {
			t.Errorf("%s with enemy ships: got %+v, want %+v", f, got, want)
		}
	}
	g.move(theirs, ZoneDiscard)
	cases[ChooseAny] = []Target{them, me, ShipTarget(mine)}
	cases[ChooseShip] = []Target{ShipTarget(mine)}
	cases[ChooseEnemy] = []Target{them}
	cases[ChooseEnemyShip] = nil
	for f, want := range cases {
		got := g.choiceOptions(f, nil, 0)
		if len(got) != len(want) {
			t.Errorf("%s: got %+v, want %+v", f, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: got %+v, want %+v", f, got, want)
				break
			}
		}
	}
}
