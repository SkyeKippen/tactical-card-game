package protocol

import (
	"errors"
	"fmt"

	"cardgame/engine"
)

// ---- Client -> server -------------------------------------------------------

// Client message types.
const (
	TypeJoin   = "join"
	TypeAction = "action"
)

// ClientMsg is everything a client can send.
type ClientMsg struct {
	Type   string  `json:"type"`
	Join   *Join   `json:"join,omitempty"`
	Action *Action `json:"action,omitempty"`
}

// Join asks for a seat in a room. The first two players to join the same
// room play each other. Token, when set, reclaims the seat it was given
// for (after a dropped connection) instead of taking a new one.
type Join struct {
	Room  string `json:"room"`
	Name  string `json:"name,omitempty"`
	Token string `json:"token,omitempty"`
	// Version is the client's game version (version.Number), so the
	// server can warn about a mismatch. Empty from old clients.
	Version string `json:"version,omitempty"`
}

// Action kinds, one per engine action.
const (
	KindPlay   = "play"
	KindFire   = "fire"
	KindMove   = "move"
	KindEnd    = "end"
	KindChoose = "choose"
)

// Action is an engine action in a form that travels as JSON. Only the
// fields its Kind uses are set. There is deliberately no Player field.
type Action struct {
	Kind   string            `json:"kind"`
	Card   engine.InstanceID `json:"card,omitempty"`   // play
	Row    engine.Row        `json:"row,omitempty"`    // play (ships), move
	Ship   engine.InstanceID `json:"ship,omitempty"`   // fire, move
	Weapon int               `json:"weapon,omitempty"` // fire
	Target *engine.Target    `json:"target,omitempty"` // fire
	Option int               `json:"option,omitempty"` // choose
}

var ErrUnknownAction = errors.New("unknown action")

// FromEngine converts an engine action for sending. The player inside it
// is dropped: the server decides that.
func FromEngine(a engine.Action) (Action, error) {
	switch a := a.(type) {
	case engine.PlayCard:
		return Action{Kind: KindPlay, Card: a.Card, Row: a.Row}, nil
	case engine.Fire:
		t := a.Target
		return Action{Kind: KindFire, Ship: a.Ship, Weapon: a.Weapon, Target: &t}, nil
	case engine.Move:
		return Action{Kind: KindMove, Ship: a.Ship, Row: a.To}, nil
	case engine.EndTurn:
		return Action{Kind: KindEnd}, nil
	case engine.Choose:
		return Action{Kind: KindChoose, Option: a.Option}, nil
	}
	return Action{}, fmt.Errorf("%w: %T", ErrUnknownAction, a)
}

// ToEngine turns a received action into an engine action taken by seat.
// The engine's own validate still checks everything else (whose turn it
// is, whether the card is in that player's hand, range, and so on).
func (a Action) ToEngine(seat engine.PlayerID) (engine.Action, error) {
	switch a.Kind {
	case KindPlay:
		return engine.PlayCard{Player: seat, Card: a.Card, Row: a.Row}, nil
	case KindFire:
		if a.Target == nil {
			return nil, engine.ErrBadTarget
		}
		return engine.Fire{Player: seat, Ship: a.Ship, Weapon: a.Weapon, Target: *a.Target}, nil
	case KindMove:
		return engine.Move{Player: seat, Ship: a.Ship, To: a.Row}, nil
	case KindEnd:
		return engine.EndTurn{Player: seat}, nil
	case KindChoose:
		return engine.Choose{Player: seat, Option: a.Option}, nil
	}
	return nil, fmt.Errorf("%w %q", ErrUnknownAction, a.Kind)
}

// ---- Server -> client -------------------------------------------------------

// Server message types.
const (
	TypeWelcome = "welcome"
	TypeWaiting = "waiting"
	TypeUpdate  = "update"
	TypeError   = "error"
	TypeNotice  = "notice"
)

// ServerMsg is everything the server can send. Which fields are set
// depends on Type.
type ServerMsg struct {
	Type string `json:"type"`

	// welcome
	Seat  engine.PlayerID `json:"seat"`
	Token string          `json:"token,omitempty"` // keep it to rejoin the seat
	Room  string          `json:"room,omitempty"`
	// Version is the server's game version (version.Number).
	Version string `json:"version,omitempty"`

	// update
	View   *View          `json:"view,omitempty"`
	Events []engine.Event `json:"events,omitempty"` // only what this player may know

	// error, notice, waiting
	Text string `json:"text,omitempty"`
}
