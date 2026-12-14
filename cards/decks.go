package cards

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

//go:embed decks.json
var decksJSON []byte

// Deck is a named deck list. Cards is a list (not a map) on purpose: the
// order has to be the same every run so that a seed always gives the same
// shuffle.
type Deck struct {
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	Cards []DeckEntry `json:"cards"`
}

// DeckEntry is "count copies of card".
type DeckEntry struct {
	Card  string `json:"card"`
	Count int    `json:"count"`
}

// List expands the deck into one card ID per copy, ready for engine.NewGame.
func (d Deck) List() []string {
	var out []string
	for _, e := range d.Cards {
		for i := 0; i < e.Count; i++ {
			out = append(out, e.Card)
		}
	}
	return out
}

// Decks loads the prebuilt decks and checks every card in them exists in
// the core set.
func Decks() (map[string]Deck, error) {
	var list []Deck
	dec := json.NewDecoder(bytes.NewReader(decksJSON))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("decoding decks: %w", err)
	}
	defs, err := Core()
	if err != nil {
		return nil, err
	}
	out := make(map[string]Deck, len(list))
	for _, d := range list {
		for _, e := range d.Cards {
			if _, ok := defs[e.Card]; !ok {
				return nil, fmt.Errorf("deck %q: unknown card %q", d.ID, e.Card)
			}
			if e.Count <= 0 {
				return nil, fmt.Errorf("deck %q: %q needs count > 0", d.ID, e.Card)
			}
		}
		if _, dup := out[d.ID]; dup {
			return nil, fmt.Errorf("duplicate deck id %q", d.ID)
		}
		out[d.ID] = d
	}
	return out, nil
}

// DeckList looks up a prebuilt deck by id and expands it for
// engine.NewGame. The error lists the decks that do exist.
func DeckList(id string) ([]string, error) {
	decks, err := Decks()
	if err != nil {
		return nil, err
	}
	d, ok := decks[id]
	if !ok {
		var names []string
		for n := range decks {
			names = append(names, n)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("no deck %q (have: %s)", id, strings.Join(names, ", "))
	}
	return d.List(), nil
}
