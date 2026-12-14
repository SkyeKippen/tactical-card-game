// Package engine holds the pure rules of the game.
//
// It knows nothing about networking or graphics. Callers (tests, the server,
// an AI) hand it Actions through Game.Apply and get back the Events that
// happened. Everything else in the project is built on top of this package.
package engine

// PlayerID is 0 or 1.
type PlayerID int

// Opponent returns the other player.
func (p PlayerID) Opponent() PlayerID { return 1 - p }

// InstanceID identifies one physical card in a game. Two copies of the
// same card have the same CardDef but different InstanceIDs. 0 means "none".
type InstanceID int

// Zone is where a card currently lives.
type Zone int

const (
	ZoneDeck Zone = iota
	ZoneHand
	ZoneBoard // deployed on the battlefield
	ZoneDiscard
)

func (z Zone) String() string {
	return [...]string{"deck", "hand", "board", "discard"}[z]
}

// ---- Rows and distance ----------------------------------------------------

// Row is one of a fleet's three distance bands. 1 is nearest the enemy.
//
//	YOUR FLEET                      ENEMY FLEET
//	Rear(3)  Mid(2)  Close(1)  |  Close(1)  Mid(2)  Rear(3)
type Row int

const (
	RowNone  Row = 0 // not on the battlefield
	RowClose Row = 1
	RowMid   Row = 2
	RowRear  Row = 3
)

// MaxDistance is the furthest apart two ships can be (Rear to Rear).
const MaxDistance = 5

func (r Row) Valid() bool { return r >= RowClose && r <= RowRear }

func (r Row) String() string {
	switch r {
	case RowClose:
		return "close"
	case RowMid:
		return "mid"
	case RowRear:
		return "rear"
	}
	return "none"
}

// Distance between a ship in row a of one fleet and a ship in row b of the
// other fleet. Close-to-Close is 1, Rear-to-Rear is 5.
func Distance(a, b Row) int { return int(a) + int(b) - 1 }

// Transit is a move order in progress. The ship stays (and fights) in its
// current row until TurnsLeft reaches 0, then arrives in To.
type Transit struct {
	To        Row `json:"to"`
	TurnsLeft int `json:"turnsLeft"`
}

// ---- Cards in play --------------------------------------------------------

// CardInstance is one card in a game, pointing at its shared definition.
// The ship fields only mean something while the card is on the board.
type CardInstance struct {
	ID    InstanceID
	Def   *CardDef
	Owner PlayerID
	Zone  Zone

	Row          Row
	Hull         int
	Shield       int
	Supplies     int
	Moving       *Transit // nil if not moving
	JustDeployed bool     // can't fire on the turn it arrives
	Fired        []bool   // Fired[i]: weapon i has fired this turn

	// Temporary effects from order cards. Each is active while Game.Turn
	// is at most its value (0 = not active) and wears off at the start of
	// the turn after that (see Game.expireEffects). Played on your turn
	// with "1 turn", that's the rest of your turn and the enemy's next one.
	OverchargeUntil int // shields may be above max; back to max when it ends
	DisabledUntil   int // can't fire, move or intercept
	ArmorCut        int // armor taken off by an effect (see Armor)
	ArmorCutUntil   int
}

// Disabled reports whether the ship is knocked out (by an EMP).
func (c *CardInstance) Disabled() bool { return c.DisabledUntil != 0 }

// Armor is a method, not a field, on purpose: later, continuous effects
// ("+1 armor while next to a Bulwark") get applied here as modifiers on
// top of the base value instead of changing the card itself.
func (c *CardInstance) Armor() int { return max(0, c.Def.Armor-c.ArmorCut) }

// Player is one side of the table. Zones hold InstanceIDs in order;
// the end of Deck is the top. A ship's row is stored on the ship, so all
// deployed ships share the one Board list.
type Player struct {
	ID         PlayerID
	Life       int // the fleet's command ship / overall integrity
	Command    int // spent to deploy ships and play orders (this game's "mana")
	MaxCommand int
	Deck       []InstanceID
	Hand       []InstanceID
	Board      []InstanceID
	Discard    []InstanceID
}

// ---- Targets --------------------------------------------------------------

// TargetKind says what a Target points at.
type TargetKind int

const (
	TargetNone TargetKind = iota
	TargetPlayer
	TargetShip
)

// Target is something an effect or weapon can be aimed at.
type Target struct {
	Kind   TargetKind `json:"kind"`
	Player PlayerID   `json:"player"`         // used when Kind == TargetPlayer
	Card   InstanceID `json:"card,omitempty"` // used when Kind == TargetShip
}

func PlayerTarget(p PlayerID) Target { return Target{Kind: TargetPlayer, Player: p} }
func ShipTarget(c InstanceID) Target { return Target{Kind: TargetShip, Card: c} }
