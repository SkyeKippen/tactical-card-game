package engine

import (
	"encoding/json"
	"fmt"
	"io"
)

// CardType is the broad kind of card.
type CardType string

const (
	TypeShip  CardType = "ship"  // deployed into a row, stays until destroyed
	TypeOrder CardType = "order" // one-shot effect, then discarded
)

// CardDef is the shared, read-only definition of a card, loaded from data.
type CardDef struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Type CardType `json:"type"`
	Cost int      `json:"cost"`           // Command needed to play it
	Text string   `json:"text,omitempty"` // rules text shown to players

	// Ship stats. Hull, Shield and Supplies are maximums; each ship in
	// play tracks its current values.
	Hull        int         `json:"hull,omitempty"`
	Armor       int         `json:"armor,omitempty"`       // flat reduction on every hit that gets past shields
	Shield      int         `json:"shield,omitempty"`      // absorbs damage first
	ShieldRegen int         `json:"shieldRegen,omitempty"` // restored at the start of its owner's turn
	Supplies    int         `json:"supplies,omitempty"`    // spent on firing and moving
	MoveTurns   int         `json:"moveTurns,omitempty"`   // turns to move one row (default 1)
	MoveCost    int         `json:"moveCost,omitempty"`    // supplies to start a move
	Weapons     []WeaponDef `json:"weapons,omitempty"`
	Intercept   int         `json:"intercept,omitempty"` // % chance to stop each interceptable shot at its side

	Triggers []TriggerDef `json:"triggers,omitempty"`

	// needsTarget is worked out at load time: true if playing this card
	// asks the player to choose a target.
	needsTarget bool
	// playChoices are the choose filters of its Played triggers, so
	// PlayCard can refuse a card that would have nothing to target.
	playChoices []chooseAsk
}

// NeedsTarget reports whether playing this card requires choosing a target.
func (d *CardDef) NeedsTarget() bool { return d.needsTarget }

// WeaponDef is one of a ship's weapons. It can hit anything whose Distance
// is between MinRange and MaxRange, inclusive. Each weapon fires at most
// once per turn.
type WeaponDef struct {
	Name       string `json:"name"`
	Damage     int    `json:"damage"`
	MinRange   int    `json:"minRange"`
	MaxRange   int    `json:"maxRange"`
	SupplyCost int    `json:"supplyCost,omitempty"`
	// Interceptable shots (missiles) can be shot down on the way by the
	// defending side's interceptors (see Game.intercept).
	Interceptable bool `json:"interceptable,omitempty"`
}

// InRange reports whether a target at distance d is inside this weapon's band.
func (w WeaponDef) InRange(d int) bool { return d >= w.MinRange && d <= w.MaxRange }

// TriggerDef says "when <On> happens, do <Effects>". If Choose is set,
// the controller is asked to pick a target first (see choice.go), and
// effects use it with "target": "chosen".
type TriggerDef struct {
	On       TriggerType  `json:"on"`
	Choose   ChooseFilter `json:"choose,omitempty"`
	ChooseIf *ChooseIf    `json:"chooseIf,omitempty"` // extra conditions on ships that can be picked
	Effects  []EffectSpec `json:"effects"`

	compiled []Effect // built from Effects at load time
}

// LoadCards reads a JSON array of card definitions and checks them.
// Every effect is compiled up front, so a typo in a card file is caught
// when the game starts, not halfway through a match.
func LoadCards(r io.Reader) (map[string]*CardDef, error) {
	var list []*CardDef
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields() // "sheild": 3 is an error, not a silent 0
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("decoding cards: %w", err)
	}
	defs := make(map[string]*CardDef, len(list))
	for _, d := range list {
		if err := d.compile(); err != nil {
			return nil, fmt.Errorf("card %q: %w", d.ID, err)
		}
		if _, dup := defs[d.ID]; dup {
			return nil, fmt.Errorf("duplicate card id %q", d.ID)
		}
		defs[d.ID] = d
	}
	return defs, nil
}

func (d *CardDef) compile() error {
	if d.ID == "" {
		return fmt.Errorf("missing id")
	}
	switch d.Type {
	case TypeShip:
		if d.Hull <= 0 {
			return fmt.Errorf("ship needs hull > 0")
		}
		if d.MoveTurns == 0 {
			d.MoveTurns = 1
		}
		if d.MoveTurns < 0 || d.Armor < 0 || d.Shield < 0 || d.ShieldRegen < 0 || d.Supplies < 0 || d.MoveCost < 0 {
			return fmt.Errorf("ship stats can't be negative")
		}
		for _, w := range d.Weapons {
			if w.Damage <= 0 {
				return fmt.Errorf("weapon %q needs damage > 0", w.Name)
			}
			if w.MinRange < 1 || w.MaxRange < w.MinRange || w.MaxRange > MaxDistance {
				return fmt.Errorf("weapon %q: range must satisfy 1 <= min <= max <= %d", w.Name, MaxDistance)
			}
			if w.SupplyCost < 0 {
				return fmt.Errorf("weapon %q: supply cost can't be negative", w.Name)
			}
		}
	case TypeOrder:
		if d.Hull != 0 || len(d.Weapons) != 0 {
			return fmt.Errorf("orders can't have ship stats")
		}
	default:
		return fmt.Errorf("unknown type %q", d.Type)
	}
	for i := range d.Triggers {
		t := &d.Triggers[i]
		if _, ok := triggerMatchers[t.On]; !ok {
			return fmt.Errorf("unknown trigger %q", t.On)
		}
		if t.Choose != "" {
			if err := checkChooseFilter(t.Choose); err != nil {
				return err
			}
		}
		t.compiled = t.compiled[:0]
		usesChosen := false
		for _, spec := range t.Effects {
			eff, err := BuildEffect(spec)
			if err != nil {
				return err
			}
			t.compiled = append(t.compiled, eff)
			usesChosen = usesChosen || spec.Target == "chosen"
		}
		switch {
		case usesChosen && t.Choose == "":
			return fmt.Errorf("trigger %q targets \"chosen\" but has no \"choose\" filter", t.On)
		case !usesChosen && t.Choose != "":
			return fmt.Errorf("trigger %q has a \"choose\" filter but no effect targets \"chosen\"", t.On)
		case t.ChooseIf != nil && t.Choose == "":
			return fmt.Errorf("trigger %q has \"chooseIf\" but no \"choose\" filter", t.On)
		}
		if t.On == TrigPlayed && t.Choose != "" {
			d.needsTarget = true
			d.playChoices = append(d.playChoices, chooseAsk{t.Choose, t.ChooseIf})
		}
	}
	return nil
}
