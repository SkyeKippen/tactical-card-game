package engine

import (
	"errors"
	"strings"
	"testing"
)

// Tests define their own small card set so they don't depend on the real
// card files (and so rebalancing a card never breaks a test about rules).
const testCards = `[
  {"id":"corvette","name":"Corvette","type":"ship","cost":1,
   "hull":3,"supplies":4,"moveTurns":1,"moveCost":1,
   "weapons":[{"name":"Laser","damage":2,"minRange":1,"maxRange":1}]},

  {"id":"artillery","name":"Artillery","type":"ship","cost":6,
   "hull":10,"supplies":8,"moveTurns":2,"moveCost":3,
   "weapons":[{"name":"Mass Driver","damage":5,"minRange":3,"maxRange":5,"supplyCost":2}]},

  {"id":"tank","name":"Tank","type":"ship","cost":3,
   "hull":5,"armor":1,"shield":2,"shieldRegen":1},

  {"id":"fireship","name":"Fireship","type":"ship","cost":2,"hull":1,
   "triggers":[{"on":"Destroyed","effects":[{"type":"DealDamage","amount":2,"target":"enemy_ships"}]}]},

  {"id":"observer","name":"Observer","type":"ship","cost":2,"hull":5,
   "triggers":[{"on":"AnyShipDestroyed","effects":[{"type":"Draw","amount":1}]}]},

  {"id":"tender","name":"Tender","type":"ship","cost":3,"hull":5,
   "triggers":[{"on":"TurnStart","effects":[{"type":"Resupply","amount":1,"target":"friendly_ships"}]}]},

  {"id":"torpedo","name":"Torpedo","type":"order","cost":1,
   "triggers":[{"on":"Played","choose":"any","effects":[{"type":"DealDamage","amount":3,"target":"chosen"}]}]},

  {"id":"patch","name":"Patch","type":"order","cost":1,
   "triggers":[{"on":"Played","choose":"friendly_ship","effects":[
     {"type":"Resupply","amount":2,"target":"chosen"},
     {"type":"RestoreShields","amount":2,"target":"chosen"},
     {"type":"Draw","amount":1}]}]},

  {"id":"spiteful","name":"Spiteful","type":"ship","cost":2,"hull":1,
   "triggers":[{"on":"Destroyed","choose":"enemy_ship","effects":[{"type":"DealDamage","amount":2,"target":"chosen"}]}]}
]`

type testGame struct {
	*Game
	defs map[string]*CardDef
	t    *testing.T
}

// setup makes a game where both decks are filler, both hands are empty,
// and both players have full command, so each test places exactly the
// cards it cares about.
func setup(t *testing.T) *testGame {
	t.Helper()
	defs, err := LoadCards(strings.NewReader(testCards))
	if err != nil {
		t.Fatal(err)
	}
	deck := []string{"tank", "tank", "tank", "tank", "tank", "tank", "tank", "tank"}
	g, err := NewGame(defs, [2][]string{deck, deck}, 42)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range g.Players {
		for len(p.Hand) > 0 {
			g.move(p.Hand[0], ZoneDeck)
		}
		p.Command, p.MaxCommand = MaxCommand, MaxCommand
	}
	return &testGame{Game: g, defs: defs, t: t}
}

// ship puts a ship straight onto the battlefield, ready to fire.
func (tg *testGame) ship(pid PlayerID, id string, row Row) InstanceID {
	c := tg.spawn(tg.defs[id], pid, ZoneHand)
	tg.deploy(c, row)
	tg.Cards[c].JustDeployed = false
	return c
}

// hand puts a card into a player's hand.
func (tg *testGame) hand(pid PlayerID, id string) InstanceID {
	return tg.spawn(tg.defs[id], pid, ZoneHand)
}

func (tg *testGame) apply(a Action) []Event {
	tg.t.Helper()
	evs, err := tg.Apply(a)
	if err != nil {
		tg.t.Fatalf("Apply(%#v): %v", a, err)
	}
	return evs
}

// endRound ends player 0's turn and then player 1's, so it's player 0's
// turn again and both "start of turn" steps have happened once.
func (tg *testGame) endRound() []Event {
	tg.t.Helper()
	evs := tg.apply(EndTurn{Player: tg.Active})
	return append(evs, tg.apply(EndTurn{Player: tg.Active})...)
}

// choose answers the pending choice by picking target t.
func (tg *testGame) choose(pid PlayerID, t Target) []Event {
	tg.t.Helper()
	if tg.Pending == nil {
		tg.t.Fatal("expected a pending choice")
	}
	for i, o := range tg.Pending.Options {
		if o == t {
			return tg.apply(Choose{Player: pid, Option: i})
		}
	}
	tg.t.Fatalf("%+v is not an option in %+v", t, tg.Pending.Options)
	return nil
}

func expectErr(t *testing.T, name string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: err = %v, want %v", name, err, want)
	}
}

func hasEvent(evs []Event, typ EventType) bool {
	for _, e := range evs {
		if e.Type == typ {
			return true
		}
	}
	return false
}

// ---- Distance and range ---------------------------------------------------

func TestDistanceTable(t *testing.T) {
	want := map[[2]Row]int{
		{RowClose, RowClose}: 1, {RowClose, RowMid}: 2, {RowClose, RowRear}: 3,
		{RowMid, RowMid}: 3, {RowMid, RowRear}: 4, {RowRear, RowRear}: 5,
	}
	for rows, d := range want {
		if got := Distance(rows[0], rows[1]); got != d {
			t.Errorf("Distance(%v, %v) = %d, want %d", rows[0], rows[1], got, d)
		}
		if Distance(rows[1], rows[0]) != d {
			t.Errorf("Distance should be symmetric for %v", rows)
		}
	}
}

func TestRangeBands(t *testing.T) {
	cases := []struct {
		name     string
		shooter  string
		from, at Row
		want     error // nil = should hit
	}{
		{"corvette hits enemy close", "corvette", RowClose, RowClose, nil},
		{"corvette reaches enemy mid when their close row is empty", "corvette", RowClose, RowMid, nil},
		{"corvette can't reach enemy rear even then", "corvette", RowClose, RowRear, ErrOutOfRange},
		{"corvette in mid can't reach anything", "corvette", RowMid, RowClose, ErrOutOfRange},
		{"artillery in rear hits enemy close (d=3)", "artillery", RowRear, RowClose, nil},
		{"artillery in rear hits enemy rear (d=5)", "artillery", RowRear, RowRear, nil},
		{"artillery in close: enemy close is too near (d=1)", "artillery", RowClose, RowClose, ErrOutOfRange},
		{"artillery in close: enemy mid still too near (d=2)", "artillery", RowClose, RowMid, ErrOutOfRange},
		{"artillery in close hits enemy rear (d=3)", "artillery", RowClose, RowRear, nil},
	}
	for _, c := range cases {
		g := setup(t)
		shooter := g.ship(0, c.shooter, c.from)
		target := g.ship(1, "tank", c.at)
		_, err := g.Apply(Fire{Player: 0, Ship: shooter, Weapon: 0, Target: ShipTarget(target)})
		expectErr(t, c.name, err, c.want)
	}
}

// The enemy player counts as sitting in their Rear row (PlayerRow).
func TestFiringAtThePlayerUsesPlayerRow(t *testing.T) {
	g := setup(t)
	corvette := g.ship(0, "corvette", RowClose)
	artillery := g.ship(0, "artillery", RowClose)

	_, err := g.Apply(Fire{Player: 0, Ship: corvette, Weapon: 0, Target: PlayerTarget(1)})
	expectErr(t, "corvette at player", err, ErrOutOfRange)

	g.apply(Fire{Player: 0, Ship: artillery, Weapon: 0, Target: PlayerTarget(1)})
	if got := g.Players[1].Life; got != StartingLife-5 {
		t.Errorf("player 1 life = %d, want %d", got, StartingLife-5)
	}
}

// Closing the gap: +1 max range for your Close row while the enemy's Close
// row is empty, and only then.
func TestClosingTheGap(t *testing.T) {
	g := setup(t)
	corvette := g.ship(0, "corvette", RowClose)
	inMid := g.ship(0, "corvette", RowMid)
	target := g.ship(1, "tank", RowMid)
	blocker := g.ship(1, "tank", RowClose)

	_, err := g.Apply(Fire{Player: 0, Ship: corvette, Weapon: 0, Target: ShipTarget(target)})
	expectErr(t, "enemy close row occupied", err, ErrOutOfRange)

	// The blocker starts moving back: it still sits in Close until it arrives.
	g.Cards[blocker].Moving = &Transit{To: RowMid, TurnsLeft: 1}
	_, err = g.Apply(Fire{Player: 0, Ship: corvette, Weapon: 0, Target: ShipTarget(target)})
	expectErr(t, "blocker leaving but not gone", err, ErrOutOfRange)

	g.move(blocker, ZoneDiscard)
	if g.RangeBonus(g.Cards[inMid]) != 0 {
		t.Error("only ships in the Close row get the bonus")
	}
	g.apply(Fire{Player: 0, Ship: corvette, Weapon: 0, Target: ShipTarget(target)})
}

// The Admiral (the enemy player) is screened while they have ships.
func TestAdmiralScreenedByShips(t *testing.T) {
	g := setup(t)
	artillery := g.ship(0, "artillery", RowRear)
	escort := g.ship(1, "tank", RowRear)

	_, err := g.Apply(Fire{Player: 0, Ship: artillery, Weapon: 0, Target: PlayerTarget(1)})
	expectErr(t, "admiral with escort", err, ErrAdmiralScreened)

	g.move(escort, ZoneDiscard)
	g.apply(Fire{Player: 0, Ship: artillery, Weapon: 0, Target: PlayerTarget(1)})
	if g.Players[1].Life != StartingLife-5 {
		t.Errorf("life = %d, want %d", g.Players[1].Life, StartingLife-5)
	}
}

// A DealDamage with a range only reaches enemy ships that close to the
// card's ship, measured from where it died for a "when destroyed" effect.
func TestFireshipBlastRange(t *testing.T) {
	defs, err := LoadCards(strings.NewReader(`[
	  {"id":"tank","name":"Tank","type":"ship","cost":1,"hull":5},
	  {"id":"corvette","name":"Corvette","type":"ship","cost":1,"hull":3,
	   "weapons":[{"name":"Laser","damage":2,"minRange":1,"maxRange":1}]},
	  {"id":"artillery","name":"Artillery","type":"ship","cost":1,"hull":9,
	   "weapons":[{"name":"Gun","damage":5,"minRange":1,"maxRange":5}]},
	  {"id":"fireship","name":"Fireship","type":"ship","cost":2,"hull":1,
	   "triggers":[{"on":"Destroyed","effects":[{"type":"DealDamage","amount":2,"target":"enemy_ships","range":1}]}]}]`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		at      Row
		hitsRow Row // the one enemy row it should damage (RowNone = none)
	}{
		{"fireship in close hits only enemy close", RowClose, RowClose},
		{"fireship in mid hits nothing", RowMid, RowNone},
	} {
		g := setup(t)
		g.defs = defs
		shooter := g.ship(0, "artillery", RowRear)
		byRow := map[Row]InstanceID{}
		for _, r := range []Row{RowClose, RowMid, RowRear} {
			byRow[r] = g.ship(0, "tank", r)
		}
		fire := g.ship(1, "fireship", c.at)
		g.apply(Fire{Player: 0, Ship: shooter, Weapon: 0, Target: ShipTarget(fire)})
		for r, id := range byRow {
			want := 5
			if r == c.hitsRow {
				want = 3
			}
			if got := g.Cards[id].Hull; got != want {
				t.Errorf("%s: tank in row %d hull = %d, want %d", c.name, r, got, want)
			}
		}
		if got := g.Cards[shooter].Hull; got != 9 {
			t.Errorf("%s: shooter hull = %d, want 9", c.name, got)
		}
	}
}

// ---- Damage pipeline ------------------------------------------------------

func TestShieldArmorHull(t *testing.T) {
	g := setup(t)
	artillery := g.ship(0, "artillery", RowRear)
	corvette := g.ship(0, "corvette", RowClose)
	tank := g.ship(1, "tank", RowClose) // shield 2, armor 1, hull 5

	// 5 damage: shield absorbs 2, armor blocks 1, hull takes 2.
	evs := g.apply(Fire{Player: 0, Ship: artillery, Weapon: 0, Target: ShipTarget(tank)})
	s := g.Cards[tank]
	if s.Shield != 0 || s.Hull != 3 {
		t.Fatalf("after 5 damage: shield=%d hull=%d, want 0 and 3", s.Shield, s.Hull)
	}
	want := []struct {
		typ    EventType
		amount int
	}{{EvWeaponFired, 0}, {EvShieldHit, 2}, {EvArmorBlocked, 1}, {EvHullHit, 2}}
	if len(evs) != len(want) {
		t.Fatalf("got %d events, want %d: %+v", len(evs), len(want), evs)
	}
	for i, w := range want {
		if evs[i].Type != w.typ || evs[i].Amount != w.amount {
			t.Errorf("event %d = %s(%d), want %s(%d)", i, evs[i].Type, evs[i].Amount, w.typ, w.amount)
		}
	}

	// Shields are down now. 2 damage: armor blocks 1, hull takes 1.
	g.apply(Fire{Player: 0, Ship: corvette, Weapon: 0, Target: ShipTarget(tank)})
	if s.Hull != 2 {
		t.Errorf("after 2 more damage: hull=%d, want 2", s.Hull)
	}
}

func TestShieldsRegenerateOnOwnersTurn(t *testing.T) {
	g := setup(t)
	tank := g.ship(1, "tank", RowClose) // shield 2, regen 1
	g.Cards[tank].Shield = 0

	g.apply(EndTurn{Player: 0}) // player 1's turn starts
	if got := g.Cards[tank].Shield; got != 1 {
		t.Fatalf("shield = %d after one regen, want 1", got)
	}
	g.apply(EndTurn{Player: 1}) // player 0's turn: no regen for player 1's ship
	if got := g.Cards[tank].Shield; got != 1 {
		t.Fatalf("shield = %d, regenerated on the wrong turn", got)
	}
	g.apply(EndTurn{Player: 0}) // player 1 again: 1 -> 2
	g.apply(EndTurn{Player: 1})
	g.apply(EndTurn{Player: 0}) // and again: stays at max
	if got := g.Cards[tank].Shield; got != 2 {
		t.Errorf("shield = %d, want capped at max 2", got)
	}
}

// ---- Weapons and supplies -------------------------------------------------

func TestWeaponsFireOncePerTurnAndCostSupplies(t *testing.T) {
	g := setup(t)
	artillery := g.ship(0, "artillery", RowRear)
	target := g.ship(1, "tank", RowRear)
	g.Cards[artillery].Supplies = 3
	fire := Fire{Player: 0, Ship: artillery, Weapon: 0, Target: ShipTarget(target)}

	g.apply(fire)
	if got := g.Cards[artillery].Supplies; got != 1 {
		t.Errorf("supplies = %d, want 1", got)
	}
	_, err := g.Apply(fire)
	expectErr(t, "second shot same turn", err, ErrAlreadyFired)

	g.endRound()
	_, err = g.Apply(fire)
	expectErr(t, "shot with 1 supply", err, ErrNoSupplies)
}

func TestNewShipsCantFireOnDeployTurn(t *testing.T) {
	g := setup(t)
	c := g.hand(0, "corvette")
	enemy := g.ship(1, "tank", RowClose)

	g.apply(PlayCard{Player: 0, Card: c, Row: RowClose})
	_, err := g.Apply(Fire{Player: 0, Ship: c, Weapon: 0, Target: ShipTarget(enemy)})
	expectErr(t, "fire on deploy turn", err, ErrJustDeployed)

	g.endRound()
	g.apply(Fire{Player: 0, Ship: c, Weapon: 0, Target: ShipTarget(enemy)})
}

func TestTenderResupplies(t *testing.T) {
	g := setup(t)
	g.ship(0, "tender", RowRear)
	corvette := g.ship(0, "corvette", RowClose)
	g.Cards[corvette].Supplies = 0

	g.endRound()
	if got := g.Cards[corvette].Supplies; got != 1 {
		t.Errorf("supplies = %d, want 1", got)
	}
}

// ---- Movement -------------------------------------------------------------

func TestMoveIsDelayedAndShipKeepsFighting(t *testing.T) {
	g := setup(t)
	artillery := g.ship(0, "artillery", RowMid) // moveTurns 2, moveCost 3, supplies 8
	enemy := g.ship(1, "tank", RowMid)

	evs := g.apply(Move{Player: 0, Ship: artillery, To: RowClose})
	s := g.Cards[artillery]
	if s.Row != RowMid || s.Moving == nil || s.Supplies != 5 {
		t.Fatalf("after ordering move: row=%v moving=%v supplies=%d", s.Row, s.Moving, s.Supplies)
	}
	if evs[0].Type != EvMoveOrdered || evs[0].Amount != 2 {
		t.Errorf("first event = %+v, want MoveOrdered taking 2 turns", evs[0])
	}

	// Still in Mid, so it can fire at enemy Mid (distance 3).
	g.apply(Fire{Player: 0, Ship: artillery, Weapon: 0, Target: ShipTarget(enemy)})

	_, err := g.Apply(Move{Player: 0, Ship: artillery, To: RowRear})
	expectErr(t, "second move order", err, ErrAlreadyMoving)

	g.endRound() // one of its owner's turns has passed
	if s.Row != RowMid {
		t.Fatalf("arrived too early: row=%v", s.Row)
	}

	evs = g.endRound() // two have passed: it arrives
	if s.Row != RowClose || s.Moving != nil {
		t.Fatalf("should have arrived in close: row=%v moving=%v", s.Row, s.Moving)
	}
	if !hasEvent(evs, EvShipArrived) {
		t.Error("no ShipArrived event")
	}

	// From Close, enemy Mid is distance 2: too close for the Mass Driver now.
	_, err = g.Apply(Fire{Player: 0, Ship: artillery, Weapon: 0, Target: ShipTarget(enemy)})
	expectErr(t, "artillery after advancing", err, ErrOutOfRange)
}

func TestMoveRules(t *testing.T) {
	g := setup(t)
	rear := g.ship(0, "corvette", RowRear)
	_, err := g.Apply(Move{Player: 0, Ship: rear, To: RowClose})
	expectErr(t, "jump two rows", err, ErrBadMove)

	g.Cards[rear].Supplies = 0
	_, err = g.Apply(Move{Player: 0, Ship: rear, To: RowMid})
	expectErr(t, "move with no supplies", err, ErrNoSupplies)

	enemy := g.ship(1, "corvette", RowClose)
	_, err = g.Apply(Move{Player: 0, Ship: enemy, To: RowMid})
	expectErr(t, "move enemy ship", err, ErrNotYourShip)
}

func TestRowsHaveALimit(t *testing.T) {
	g := setup(t)
	for i := 0; i < MaxShipsPerRow; i++ {
		g.ship(0, "corvette", RowClose)
	}
	c := g.hand(0, "corvette")
	_, err := g.Apply(PlayCard{Player: 0, Card: c, Row: RowClose})
	expectErr(t, "deploy into full row", err, ErrRowFull)

	mid := g.ship(0, "corvette", RowMid)
	_, err = g.Apply(Move{Player: 0, Ship: mid, To: RowClose})
	expectErr(t, "move into full row", err, ErrRowFull)

	_, err = g.Apply(PlayCard{Player: 0, Card: c, Row: RowNone})
	expectErr(t, "deploy with no row", err, ErrBadRow)
}

// ---- Triggers -------------------------------------------------------------

// One shot sets off a chain: fireship destroyed -> its Destroyed trigger
// hits every enemy ship, AND the observer's AnyShipDestroyed trigger draws.
func TestDestroyedChainReaction(t *testing.T) {
	g := setup(t)
	corvette := g.ship(0, "corvette", RowClose) // hull 3
	tank := g.ship(0, "tank", RowMid)           // shield 2
	fireship := g.ship(1, "fireship", RowClose)
	g.ship(1, "observer", RowRear)
	handBefore := len(g.Players[1].Hand)

	g.apply(Fire{Player: 0, Ship: corvette, Weapon: 0, Target: ShipTarget(fireship)})

	if g.Cards[fireship].Zone != ZoneDiscard {
		t.Fatal("fireship should be destroyed")
	}
	if got := g.Cards[corvette].Hull; got != 1 {
		t.Errorf("corvette hull = %d, want 1", got)
	}
	if got := g.Cards[tank]; got.Shield != 0 || got.Hull != 5 {
		t.Errorf("tank shield/hull = %d/%d, want 0/5 (shield soaked it)", got.Shield, got.Hull)
	}
	if got := len(g.Players[1].Hand); got != handBefore+1 {
		t.Errorf("observer owner's hand = %d, want %d", got, handBefore+1)
	}
}

// ---- Orders, turns, game over --------------------------------------------

func TestOrdersAndTurnRules(t *testing.T) {
	g := setup(t)
	torpedo := g.hand(0, "torpedo")
	theirs := g.hand(1, "torpedo")

	_, err := g.Apply(PlayCard{Player: 1, Card: theirs})
	expectErr(t, "out of turn", err, ErrNotYourTurn)
	_, err = g.Apply(PlayCard{Player: 0, Card: theirs})
	expectErr(t, "someone else's card", err, ErrNotInHand)

	g.Players[0].Command = 0
	_, err = g.Apply(PlayCard{Player: 0, Card: torpedo})
	expectErr(t, "no command", err, ErrNotEnoughCommand)
}

func TestGameOver(t *testing.T) {
	g := setup(t)
	g.Players[1].Life = 3
	torpedo := g.hand(0, "torpedo")

	evs := g.apply(PlayCard{Player: 0, Card: torpedo})
	evs = append(evs, g.choose(0, PlayerTarget(1))...)

	if !g.Over || g.Draw || g.Winner != 0 {
		t.Fatalf("over=%v draw=%v winner=%v, want player 0 to win", g.Over, g.Draw, g.Winner)
	}
	if last := evs[len(evs)-1]; last.Type != EvGameOver {
		t.Errorf("last event = %v, want GameOver", last.Type)
	}
	_, err := g.Apply(EndTurn{Player: 0})
	expectErr(t, "acting after game over", err, ErrGameOver)
}

// Same seed, same decks -> same shuffle. This is what makes replays possible.
func TestSeedIsDeterministic(t *testing.T) {
	defs, _ := LoadCards(strings.NewReader(testCards))
	deck := []string{"corvette", "tank", "artillery", "fireship", "torpedo", "observer", "tender"}
	a, _ := NewGame(defs, [2][]string{deck, deck}, 7)
	b, _ := NewGame(defs, [2][]string{deck, deck}, 7)
	for i, id := range a.Players[0].Hand {
		if a.Cards[id].Def.ID != b.Cards[b.Players[0].Hand[i]].Def.ID {
			t.Fatal("same seed gave different hands")
		}
	}
}

func TestBadCardFilesAreRejected(t *testing.T) {
	bad := map[string]string{
		"unknown effect":     `[{"id":"x","name":"X","type":"order","cost":1,"triggers":[{"on":"Played","effects":[{"type":"Explode"}]}]}]`,
		"unknown trigger":    `[{"id":"x","name":"X","type":"order","cost":1,"triggers":[{"on":"Sometimes","effects":[]}]}]`,
		"bad target":         `[{"id":"x","name":"X","type":"order","cost":1,"triggers":[{"on":"Played","effects":[{"type":"DealDamage","amount":1,"target":"everyone"}]}]}]`,
		"ship with no hull":  `[{"id":"x","name":"X","type":"ship","cost":1}]`,
		"range past rear":    `[{"id":"x","name":"X","type":"ship","cost":1,"hull":1,"weapons":[{"name":"W","damage":1,"minRange":1,"maxRange":6}]}]`,
		"min above max":      `[{"id":"x","name":"X","type":"ship","cost":1,"hull":1,"weapons":[{"name":"W","damage":1,"minRange":3,"maxRange":2}]}]`,
		"misspelled stat":    `[{"id":"x","name":"X","type":"ship","cost":1,"hull":1,"sheild":3}]`,
		"chosen, no choose":  `[{"id":"x","name":"X","type":"order","cost":1,"triggers":[{"on":"Played","effects":[{"type":"DealDamage","amount":1,"target":"chosen"}]}]}]`,
		"choose, no chosen":  `[{"id":"x","name":"X","type":"order","cost":1,"triggers":[{"on":"Played","choose":"any","effects":[{"type":"Draw","amount":1}]}]}]`,
		"unknown filter":     `[{"id":"x","name":"X","type":"order","cost":1,"triggers":[{"on":"Played","choose":"anything","effects":[{"type":"DealDamage","amount":1,"target":"chosen"}]}]}]`,
		"order with weapons": `[{"id":"x","name":"X","type":"order","cost":1,"weapons":[{"name":"W","damage":1,"minRange":1,"maxRange":1}]}]`,
	}
	for name, src := range bad {
		if _, err := LoadCards(strings.NewReader(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// Interceptable shots can be stopped by the defender's interceptors, each
// rolling on its own.
func TestInterception(t *testing.T) {
	defs, err := LoadCards(strings.NewReader(`[
	  {"id":"tank","name":"Tank","type":"ship","cost":1,"hull":50},
	  {"id":"launcher","name":"Launcher","type":"ship","cost":1,"hull":5,
	   "weapons":[{"name":"Missile","damage":3,"minRange":1,"maxRange":5,"interceptable":true},
	              {"name":"Gun","damage":3,"minRange":1,"maxRange":5}]},
	  {"id":"wall","name":"Wall","type":"ship","cost":1,"hull":5,"intercept":100},
	  {"id":"picket","name":"Picket","type":"ship","cost":1,"hull":5,"intercept":25}]`))
	if err != nil {
		t.Fatal(err)
	}
	shoot := func(g *testGame, launcher, target InstanceID, weapon int) []Event {
		g.Cards[launcher].Fired[weapon] = false
		return g.apply(Fire{Player: 0, Ship: launcher, Weapon: weapon, Target: ShipTarget(target)})
	}

	g := setup(t)
	g.defs = defs
	launcher := g.ship(0, "launcher", RowMid)
	target := g.ship(1, "tank", RowMid)
	wall := g.ship(1, "wall", RowRear)
	evs := shoot(g, launcher, target, 0)
	if !hasEvent(evs, EvIntercepted) || hasEvent(evs, EvHullHit) {
		t.Fatalf("100%% interceptor should stop the missile: %+v", evs)
	}
	if evs[len(evs)-1].Card != wall {
		t.Error("Intercepted should name the interceptor")
	}
	evs = shoot(g, launcher, target, 1)
	if hasEvent(evs, EvIntercepted) || !hasEvent(evs, EvHullHit) {
		t.Fatal("a gun isn't interceptable")
	}

	// Two 25% pickets: about 1 - 0.75² = 43.75% of missiles stopped.
	g = setup(t)
	g.defs = defs
	launcher = g.ship(0, "launcher", RowMid)
	target = g.ship(1, "tank", RowMid)
	g.ship(1, "picket", RowClose)
	g.ship(1, "picket", RowRear)
	if c := g.InterceptChance(1); c < 0.437 || c > 0.438 {
		t.Errorf("InterceptChance = %v, want 0.4375", c)
	}
	stopped := 0
	const shots = 4000
	for i := 0; i < shots; i++ {
		g.Cards[target].Hull = 50
		if hasEvent(shoot(g, launcher, target, 0), EvIntercepted) {
			stopped++
		}
	}
	if f := float64(stopped) / shots; f < 0.40 || f > 0.48 {
		t.Errorf("stopped %.1f%% of missiles, want about 43.75%%", 100*f)
	}
}

// The order-card effects: overcharge, EMP, anti-shield and anti-armor.
func TestStatusOrders(t *testing.T) {
	defs, err := LoadCards(strings.NewReader(`[
	  {"id":"ship","name":"Ship","type":"ship","cost":1,"hull":10,"armor":3,"shield":4,"shieldRegen":1,"supplies":4,
	   "moveTurns":1,"moveCost":1,"intercept":100,
	   "weapons":[{"name":"Gun","damage":5,"minRange":1,"maxRange":5}]},
	  {"id":"launcher","name":"Launcher","type":"ship","cost":1,"hull":5,
	   "weapons":[{"name":"Missile","damage":3,"minRange":1,"maxRange":5,"interceptable":true}]},
	  {"id":"overcharge","name":"Overcharge","type":"order","cost":2,"triggers":[{"on":"Played","choose":"friendly_ship",
	   "chooseIf":{"minSupplies":2,"hasShields":true},"effects":[
	   {"type":"SpendSupplies","amount":2,"target":"chosen"},{"type":"OverchargeShields","amount":2,"target":"chosen"}]}]},
	  {"id":"emp","name":"EMP","type":"order","cost":3,"triggers":[{"on":"Played","choose":"enemy_ship",
	   "chooseIf":{"noShields":true},"effects":[{"type":"Disable","amount":1,"target":"chosen"}]}]},
	  {"id":"antishield","name":"AS","type":"order","cost":2,"triggers":[{"on":"Played","choose":"enemy_ship",
	   "effects":[{"type":"DamageShields","amount":8,"target":"chosen"}]}]},
	  {"id":"antiarmor","name":"AA","type":"order","cost":2,"triggers":[{"on":"Played","choose":"enemy_ship",
	   "effects":[{"type":"HalveArmor","amount":1,"target":"chosen"}]}]}]`))
	if err != nil {
		t.Fatal(err)
	}
	g := setup(t)
	g.defs = defs
	mine := g.ship(0, "ship", RowMid)
	enemy := g.ship(1, "ship", RowMid)
	play := func(pid PlayerID, id string, target InstanceID) {
		t.Helper()
		c := g.hand(pid, id)
		g.Players[pid].Command = MaxCommand
		g.apply(PlayCard{Player: pid, Card: c})
		g.choose(pid, ShipTarget(target))
	}

	// Overcharge: 2 supplies for double shields, until our next turn.
	play(0, "overcharge", mine)
	if s := g.Cards[mine]; s.Shield != 8 || s.Supplies != 2 {
		t.Fatalf("overcharged shield/supplies = %d/%d, want 8/2", s.Shield, s.Supplies)
	}
	g.Cards[mine].Supplies = 1
	c := g.hand(0, "overcharge")
	_, err = g.Apply(PlayCard{Player: 0, Card: c})
	expectErr(t, "overcharge without 2 supplies", err, ErrNoTargets)
	g.move(c, ZoneDiscard)

	// EMP needs the shields down first.
	empCard := g.hand(0, "emp")
	_, err = g.Apply(PlayCard{Player: 0, Card: empCard})
	expectErr(t, "EMP on shielded ship", err, ErrNoTargets)
	g.move(empCard, ZoneDiscard)
	play(0, "antishield", enemy)
	if s := g.Cards[enemy]; s.Shield != 0 || s.Hull != 10 {
		t.Fatalf("anti-shield: shield/hull = %d/%d, want 0/10", s.Shield, s.Hull)
	}
	play(0, "emp", enemy)
	if !g.Cards[enemy].Disabled() {
		t.Fatal("EMP should disable")
	}
	// Disabled: doesn't intercept (it has 100%), can't fire or move on its turn.
	launcher := g.ship(0, "launcher", RowMid)
	if evs := g.apply(Fire{Player: 0, Ship: launcher, Weapon: 0, Target: ShipTarget(enemy)}); hasEvent(evs, EvIntercepted) {
		t.Error("a disabled ship shouldn't intercept")
	}

	// Anti-armor: 3 armor loses 2 (half, rounded up).
	play(0, "antiarmor", enemy)
	if a := g.Cards[enemy].Armor(); a != 1 {
		t.Fatalf("armor = %d, want 1", a)
	}

	g.apply(EndTurn{Player: 0}) // enemy's turn
	if s := g.Cards[mine]; s.Shield != 8 {
		t.Errorf("overcharge should last through the enemy turn, shield = %d", s.Shield)
	}
	_, err = g.Apply(Fire{Player: 1, Ship: enemy, Weapon: 0, Target: ShipTarget(mine)})
	expectErr(t, "disabled ship firing", err, ErrDisabled)
	_, err = g.Apply(Move{Player: 1, Ship: enemy, To: RowRear})
	expectErr(t, "disabled ship moving", err, ErrDisabled)

	g.apply(EndTurn{Player: 1}) // our turn again: everything wears off
	if s := g.Cards[mine]; s.Shield != 4 || s.OverchargeUntil != 0 {
		t.Errorf("overcharge should end at max 4, got %d", s.Shield)
	}
	if s := g.Cards[enemy]; s.Disabled() || s.Armor() != 3 {
		t.Errorf("enemy disabled=%v armor=%d, want recovered", s.Disabled(), s.Armor())
	}
}
