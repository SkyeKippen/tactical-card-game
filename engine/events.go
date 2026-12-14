package engine

// EventType names something that happened. Events are facts in the past
// tense: they are never "requests", and nothing can reject them.
type EventType string

const (
	EvTurnStarted   EventType = "TurnStarted"
	EvCardDrawn     EventType = "CardDrawn"
	EvCardPlayed    EventType = "CardPlayed"
	EvWeaponFired   EventType = "WeaponFired"
	EvShieldHit     EventType = "ShieldHit"
	EvArmorBlocked  EventType = "ArmorBlocked"
	EvHullHit       EventType = "HullHit"
	EvPlayerHit     EventType = "PlayerHit"
	EvLifeGained    EventType = "LifeGained"
	EvResupplied    EventType = "Resupplied"
	EvShieldsUp     EventType = "ShieldsUp"
	EvMoveOrdered   EventType = "MoveOrdered"
	EvShipArrived   EventType = "ShipArrived"
	EvShipDestroyed EventType = "ShipDestroyed"
	EvGameOver      EventType = "GameOver"
	EvDeckEmpty     EventType = "DeckEmpty"
	EvChoiceMade    EventType = "ChoiceMade"
	EvIntercepted   EventType = "Intercepted"
	EvSuppliesSpent EventType = "SuppliesSpent"
	EvOvercharged   EventType = "Overcharged"
	EvDisabled      EventType = "Disabled"
	EvArmorReduced  EventType = "ArmorReduced"
)

// Event is one thing that happened. Not every field is used by every type:
//
//	TurnStarted    Player
//	CardDrawn      Player, Card
//	CardPlayed     Player, Card, Row (ships)
//	WeaponFired    Player, Card (ship), Weapon, Target
//	ShieldHit      Card (source, may be 0), Target, Amount absorbed by shields
//	ArmorBlocked   Card (source), Target, Amount stopped by armor
//	HullHit        Card (source), Target, Amount of hull lost
//	PlayerHit      Card (source), Target, Amount
//	LifeGained     Player, Amount
//	Resupplied     Card (ship), Amount
//	ShieldsUp      Card (ship), Amount restored
//	MoveOrdered    Player, Card, Row (destination), Amount (turns to arrive)
//	ShipArrived    Player, Card, Row
//	ShipDestroyed  Player (owner), Card
//	GameOver       Player (winner), Amount (1 if it was a draw)
//	DeckEmpty      Player (who tried to draw from an empty deck)
//	ChoiceMade     Player (who chose), Card (the card that asked), Target (the pick)
//	Intercepted    Player (defender), Card (the interceptor), Target (what the shot was aimed at)
//	SuppliesSpent  Card (source), Target (ship), Amount spent
//	Overcharged    Card (source), Target (ship), Amount (its shields now)
//	Disabled       Card (source), Target (ship), Amount (turns)
//	ArmorReduced   Card (source), Target (ship), Amount (its armor now)
//
// The UI animates these; triggers listen for them.
//
// The json tags are how events travel to network clients.
type Event struct {
	Type   EventType  `json:"type"`
	Player PlayerID   `json:"player"`
	Card   InstanceID `json:"card,omitempty"`
	Target Target     `json:"target"`
	Row    Row        `json:"row,omitempty"`
	Weapon int        `json:"weapon,omitempty"`
	Amount int        `json:"amount,omitempty"`
}
