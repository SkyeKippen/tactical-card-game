package cards

import "testing"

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
	if n := len(starter.List()); n != 20 {
		t.Errorf("starter deck has %d cards, want 20", n)
	}
}
