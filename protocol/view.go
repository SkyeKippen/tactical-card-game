package protocol

import (
	"fmt"

	"cardgame/engine"
)

// View is the game as one player is allowed to see it. The server builds a
// separate View for each player after every change.
//
// What's hidden:
//   - the opponent's hand: only how many cards are in it
//   - both decks: only how many cards are left (not even your own order,
//     or you'd know your next draw)
//   - which card the opponent just drew (see FilterEvents)
//
// Everything on the board and in both discard piles is public.
type View struct {
	You     engine.PlayerID `json:"you"`
	Turn    int             `json:"turn"`
	Active  engine.PlayerID `json:"active"`
	Over    bool            `json:"over,omitempty"`
	Winner  engine.PlayerID `json:"winner,omitempty"`
	Draw    bool            `json:"draw,omitempty"`
	Pending *engine.Choice  `json:"pending,omitempty"` // a choice is being made (maybe by the opponent)

	Players [2]PlayerView `json:"players"`
	Cards   []CardView    `json:"cards"` // every card listed in a Players zone you can see
}

// PlayerView is one side of the table.
type PlayerView struct {
	Life       int                 `json:"life"`
	Command    int                 `json:"command"`
	MaxCommand int                 `json:"maxCommand"`
	Hand       []engine.InstanceID `json:"hand,omitempty"` // only your own
	HandCount  int                 `json:"handCount"`
	DeckCount  int                 `json:"deckCount"`
	Board      []engine.InstanceID `json:"board"`
	Discard    []engine.InstanceID `json:"discard"`
}

// CardView is one visible card. Def is the card's id in the card data
// (e.g. "strike_frigate"); the client has the same embedded card data and
// looks the rest up itself, so only changing numbers travel.
type CardView struct {
	ID           engine.InstanceID `json:"id"`
	Def          string            `json:"def"`
	Owner        engine.PlayerID   `json:"owner"`
	Zone         engine.Zone       `json:"zone"`
	Row          engine.Row        `json:"row,omitempty"`
	Hull         int               `json:"hull,omitempty"`
	Shield       int               `json:"shield,omitempty"`
	Supplies     int               `json:"supplies,omitempty"`
	Moving       *engine.Transit   `json:"moving,omitempty"`
	JustDeployed bool              `json:"justDeployed,omitempty"`
	Fired        []bool            `json:"fired,omitempty"`

	// Temporary card effects (see engine.CardInstance).
	OverchargeUntil int `json:"overchargeUntil,omitempty"`
	DisabledUntil   int `json:"disabledUntil,omitempty"`
	ArmorCut        int `json:"armorCut,omitempty"`
	ArmorCutUntil   int `json:"armorCutUntil,omitempty"`
}

// NewView builds what viewer may see of g.
func NewView(g *engine.Game, viewer engine.PlayerID) *View {
	v := &View{
		You: viewer, Turn: g.Turn, Active: g.Active,
		Over: g.Over, Winner: g.Winner, Draw: g.Draw,
	}
	if g.Pending != nil {
		p := *g.Pending
		p.Options = append([]engine.Target(nil), p.Options...)
		v.Pending = &p
	}
	addCards := func(ids []engine.InstanceID) {
		for _, id := range ids {
			c := g.Cards[id]
			v.Cards = append(v.Cards, CardView{
				ID: c.ID, Def: c.Def.ID, Owner: c.Owner, Zone: c.Zone,
				Row: c.Row, Hull: c.Hull, Shield: c.Shield, Supplies: c.Supplies,
				Moving: copyTransit(c.Moving), JustDeployed: c.JustDeployed,
				Fired:           append([]bool(nil), c.Fired...),
				OverchargeUntil: c.OverchargeUntil, DisabledUntil: c.DisabledUntil,
				ArmorCut: c.ArmorCut, ArmorCutUntil: c.ArmorCutUntil,
			})
		}
	}
	for pid, p := range g.Players {
		pv := PlayerView{
			Life: p.Life, Command: p.Command, MaxCommand: p.MaxCommand,
			HandCount: len(p.Hand), DeckCount: len(p.Deck),
			Board:   append([]engine.InstanceID{}, p.Board...),
			Discard: append([]engine.InstanceID{}, p.Discard...),
		}
		addCards(p.Board)
		addCards(p.Discard)
		if engine.PlayerID(pid) == viewer {
			pv.Hand = append([]engine.InstanceID{}, p.Hand...)
			addCards(p.Hand)
		}
		v.Players[pid] = pv
	}
	return v
}

func copyTransit(t *engine.Transit) *engine.Transit {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

// FilterEvents returns the events viewer may see. Right now the only
// secret is which card the opponent drew: card ids are handed out in deck
// list order before shuffling, so an id alone could give the card away.
func FilterEvents(evs []engine.Event, viewer engine.PlayerID) []engine.Event {
	out := make([]engine.Event, len(evs))
	for i, ev := range evs {
		if ev.Type == engine.EvCardDrawn && ev.Player != viewer {
			ev.Card = 0
		}
		out[i] = ev
	}
	return out
}

// Game rebuilds a read-only engine.Game from the view, so the client can
// draw it and check commands with the same code the hotseat uses. Hidden
// cards (the opponent's hand, both decks) are filled with id 0, which
// matches no card: only their count means anything. Never call Apply on
// the result; the server's Game is the real one.
func (v *View) Game(defs map[string]*engine.CardDef) (*engine.Game, error) {
	g := &engine.Game{
		Cards: make(map[engine.InstanceID]*engine.CardInstance, len(v.Cards)),
		Turn:  v.Turn, Active: v.Active,
		Over: v.Over, Winner: v.Winner, Draw: v.Draw,
		Pending: v.Pending,
	}
	for _, cv := range v.Cards {
		def, ok := defs[cv.Def]
		if !ok {
			return nil, fmt.Errorf("server sent unknown card %q (is the client out of date?)", cv.Def)
		}
		g.Cards[cv.ID] = &engine.CardInstance{
			ID: cv.ID, Def: def, Owner: cv.Owner, Zone: cv.Zone,
			Row: cv.Row, Hull: cv.Hull, Shield: cv.Shield, Supplies: cv.Supplies,
			Moving: copyTransit(cv.Moving), JustDeployed: cv.JustDeployed,
			Fired:           append([]bool(nil), cv.Fired...),
			OverchargeUntil: cv.OverchargeUntil, DisabledUntil: cv.DisabledUntil,
			ArmorCut: cv.ArmorCut, ArmorCutUntil: cv.ArmorCutUntil,
		}
	}
	for pid, pv := range v.Players {
		p := &engine.Player{
			ID: engine.PlayerID(pid), Life: pv.Life,
			Command: pv.Command, MaxCommand: pv.MaxCommand,
			Hand:    pv.Hand,
			Deck:    make([]engine.InstanceID, pv.DeckCount),
			Board:   pv.Board,
			Discard: pv.Discard,
		}
		if engine.PlayerID(pid) != v.You {
			p.Hand = make([]engine.InstanceID, pv.HandCount)
		}
		g.Players[pid] = p
	}
	return g, nil
}
