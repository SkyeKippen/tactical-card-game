package cards

import (
	"strings"
	"testing"

	"cardgame/engine"
)

// This catches typos in core.json (unknown effect, bad trigger name,
// misspelled stat, impossible weapon range, ...).
func TestCoreSetLoads(t *testing.T) {
	defs, err := Core()
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) == 0 {
		t.Fatal("no cards loaded")
	}
	if !defs["torpedo_salvo"].NeedsTarget() {
		t.Error("torpedo_salvo should need a target")
	}
	// Attack cards hit enemy ships only; repair cards only help your side.
	for id, want := range map[string]engine.ChooseFilter{
		"torpedo_salvo":      engine.ChooseEnemyShip,
		"emergency_resupply": engine.ChooseFriendlyShip,
	} {
		if got := defs[id].Triggers[0].Choose; got != want {
			t.Errorf("%s targets %q, want %q", id, got, want)
		}
	}
}

func TestDecksLoad(t *testing.T) {
	decks, err := Decks()
	if err != nil {
		t.Fatal(err)
	}
	starter, ok := decks["starter"]
	if !ok {
		t.Fatal("no starter deck")
	}
	if n := len(starter.List()); n != 40 {
		t.Errorf("starter deck has %d cards, want 40", n)
	}
}

func TestDeckList(t *testing.T) {
	list, err := DeckList("starter")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 40 {
		t.Errorf("starter has %d cards, want 40", len(list))
	}
	if _, err := DeckList("nope"); err == nil || !strings.Contains(err.Error(), "have: starter") {
		t.Errorf("unknown deck error should list the decks: %v", err)
	}
}
