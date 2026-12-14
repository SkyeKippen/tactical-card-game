package protocol

import (
	"encoding/json"
	"strings"
	"testing"

	"cardgame/cards"
	"cardgame/engine"
)

func starterGame(t *testing.T) (*engine.Game, map[string]*engine.CardDef) {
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
	return g, defs
}

func TestViewHidesOpponentHandAndDecks(t *testing.T) {
	g, _ := starterGame(t)
	v := NewView(g, 1)

	if got := v.Players[0].Hand; len(got) != 0 {
		t.Errorf("Player 2 can see Player 1's hand: %v", got)
	}
	if v.Players[0].HandCount != len(g.Players[0].Hand) {
		t.Errorf("hand count %d, want %d", v.Players[0].HandCount, len(g.Players[0].Hand))
	}
	if len(v.Players[1].Hand) != len(g.Players[1].Hand) {
		t.Errorf("Player 2 should see their own hand")
	}
	if v.Players[1].DeckCount != len(g.Players[1].Deck) {
		t.Errorf("deck count wrong")
	}

	// The strongest check: nothing about hidden cards is in the JSON at all.
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[engine.InstanceID]bool{}
	for _, c := range v.Cards {
		seen[c.ID] = true
	}
	hidden := append(append([]engine.InstanceID{}, g.Players[0].Hand...), g.Players[0].Deck...)
	hidden = append(hidden, g.Players[1].Deck...)
	for _, id := range hidden {
		if seen[id] {
			t.Errorf("card #%d should be hidden from Player 2 but is in the view", id)
		}
	}
	if strings.Count(string(raw), `"def"`) != len(v.Cards) {
		t.Errorf("view JSON has card definitions that aren't in Cards: %s", raw)
	}
}

func TestOpponentDrawsAreRedacted(t *testing.T) {
	evs := []engine.Event{
		{Type: engine.EvCardDrawn, Player: 0, Card: 5},
		{Type: engine.EvCardDrawn, Player: 1, Card: 9},
		{Type: engine.EvCardPlayed, Player: 0, Card: 5},
	}
	got := FilterEvents(evs, 1)
	if got[0].Card != 0 {
		t.Error("Player 2 learned which card Player 1 drew")
	}
	if got[1].Card != 9 {
		t.Error("Player 2 should see their own draw")
	}
	if got[2].Card != 5 {
		t.Error("played cards are public")
	}
	if evs[0].Card != 5 {
		t.Error("FilterEvents changed the original events")
	}
}

func TestViewRebuildsAGame(t *testing.T) {
	g, defs := starterGame(t)
	raw, _ := json.Marshal(NewView(g, 0))
	var v View
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	got, err := v.Game(defs)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Players[1].Hand) != len(g.Players[1].Hand) || got.Players[1].Hand[0] != 0 {
		t.Errorf("opponent hand should be %d unknown cards, got %v", len(g.Players[1].Hand), got.Players[1].Hand)
	}
	for i, id := range g.Players[0].Hand {
		if got.Players[0].Hand[i] != id || got.Cards[id].Def != g.Cards[id].Def {
			t.Errorf("own hand card %d differs", i)
		}
	}
	if got.Turn != g.Turn || got.Active != g.Active || got.Players[0].Command != g.Players[0].Command {
		t.Error("turn state differs")
	}

	v.Cards[0].Def = "no_such_card"
	if _, err := v.Game(defs); err == nil {
		t.Error("an unknown card should be an error")
	}
}

func TestActionsRoundTripWithoutThePlayer(t *testing.T) {
	actions := []engine.Action{
		engine.PlayCard{Player: 0, Card: 7, Row: engine.RowMid},
		engine.Fire{Player: 0, Ship: 3, Weapon: 1, Target: engine.ShipTarget(12)},
		engine.Fire{Player: 0, Ship: 3, Target: engine.PlayerTarget(1)},
		engine.Move{Player: 0, Ship: 3, To: engine.RowRear},
		engine.EndTurn{Player: 0},
		engine.Choose{Player: 0, Option: 2},
	}
	for _, a := range actions {
		pa, err := FromEngine(a)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(pa)
		var back Action
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatal(err)
		}
		got, err := back.ToEngine(0)
		if err != nil {
			t.Fatal(err)
		}
		if got != a {
			t.Errorf("%T: got %+v, want %+v (json %s)", a, got, a, raw)
		}
		// The seat, not the message, decides who acts.
		if p, _ := back.ToEngine(1); p == a {
			t.Errorf("%T: player was not taken from the seat", a)
		}
	}
	if _, err := (Action{Kind: "teleport"}).ToEngine(0); err == nil {
		t.Error("unknown kind should be refused")
	}
	if _, err := (Action{Kind: KindFire, Ship: 3}).ToEngine(0); err == nil {
		t.Error("fire with no target should be refused")
	}
}
