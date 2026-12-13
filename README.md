# CardGame

A 2-player online, turn-based sci-fi fleet battle card game, written entirely in Go.

## Layout

```
engine/    the rules: state, actions, combat, effects, triggers (no networking, no graphics)
cards/     card definitions (core.json) and prebuilt decks (decks.json), embedded into the binary
textui/    draws the game as text and turns typed commands into actions
cmd/hotseat/  the terminal hotseat game (two players, one keyboard)
protocol/  client <-> server messages            (milestone 3, placeholder)
server/    runs matches, owns the real game state (milestone 3, placeholder)
client/    Ebitengine UI                          (milestone 4, placeholder)
```

Run the tests with `go test ./...`.

## Play it (hotseat)

```
go run ./cmd/hotseat              # new shuffle each time; the seed is printed at the top
go run ./cmd/hotseat -seed 42     # replay a particular shuffle
```

Both players use the same terminal and take turns. Type `help` in the game for every command. The main ones:

```
play 2 mid          deploy hand card 2 into your mid row (orders: just "play 3")
fire #7 2 #12       ship #7 fires its weapon 2 at enemy ship #12
fire #4 player      ship #4 fires (its only weapon) at the enemy player
move #7 rear        order ship #7 back one row
targets #7          what each of #7's weapons can reach right now
info 2 / info #7    full details of a hand card / any card
end                 end your turn
```

When a card asks for a choice (like Torpedo Salvo's target), the game lists numbered options; type the number.
Hand cards marked `x` cost more Command than you have right now.

## Fleet rules (current)

**Rows.** Each fleet has three rows: Close (1), Mid (2), Rear (3).

```
 YOUR FLEET                      ENEMY FLEET
 Rear(3)  Mid(2)  Close(1)  |  Close(1)  Mid(2)  Rear(3)
```

Distance between two ships = your row + their row − 1 (Close↔Close = 1, Rear↔Rear = 5).
At most 4 ships per row.

**Weapons.** Each ship has weapons with a range band (`minRange`–`maxRange`). A weapon can hit a target only if the distance is inside its band. Each weapon fires once per turn and may cost supplies. Ships can't fire on the turn they deploy. Fire is one-way: the target doesn't shoot back automatically.

**Damage pipeline** (`engine/combat.go`). All damage, from weapons and card effects alike:
1. Shields absorb first. They regenerate by `shieldRegen` at the start of their owner's turn.
2. Armor reduces each hit that gets past shields by a flat amount.
3. The rest comes off hull. A ship at 0 hull is destroyed.

**Supplies.** Per ship. Spent firing weapons and starting moves. Restored by effects (e.g. the Supply Tender).

**Command.** Per player (this game's "mana"). Pays for deploying ships and playing orders. Grows by 1 each turn, up to 10.

**Movement.** A ship can be ordered to an adjacent row. It pays `moveCost` supplies immediately, but only arrives after `moveTurns` of its owner's turns. Until then it stays in, fights from, and can be hit in its old row.

**Running out of cards.** Nothing happens yet (the game just reports it). The rule hook is `outOfCards` in `engine/game.go`.

**Attacking the player (provisional).** The enemy player counts as being in their Rear row for range purposes (`PlayerRow` in `combat.go`).

## How the engine works

Three kinds of thing, kept separate:

- **Actions**: what a player asks to do (`PlayCard`, `Fire`, `Move`, `EndTurn`, `Choose`). Checked by `validate`, then carried out.
- **Effects**: work the engine does (`DealDamage`, `Draw`, `GainLife`, `Resupply`, `RestoreShields`). Built from card data.
- **Events**: facts about what happened (`ShieldHit`, `ShipDestroyed`, `ShipArrived`, ...). Returned to the caller.

`Game.Apply(action)` runs the loop in `game.go` (`settle`):

```
action -> events
events -> triggers on cards -> effects queued
check state (0-hull ships destroyed, 0-life players lose) -> more events
queue -> resolve next effect -> more events
...until nothing is left, or until a card needs a decision
```

### Choices (pause-and-ask)

A trigger can ask its controller to pick a target partway through resolving. In card JSON, put a `choose` filter on the trigger and aim effects at `"chosen"`:

```json
{ "on": "Played", "choose": "enemy_ship", "effects": [ { "type": "DealDamage", "amount": 3, "target": "chosen" } ] }
```

Filters: `any`, `ship`, `enemy`, `enemy_ship`, `friendly_ship`. All effects in that trigger share the one answer.

When the engine reaches the question it stops and sets `Game.Pending` (who must answer, which card is asking, numbered options). `Apply` returns early, and the only legal action is `Choose{Player, Option}`; after that, resolution carries on exactly where it stopped. Everything is stored in the `Game`, so the network server can send the question to the right client and wait. Notes:

- The chooser is the card's controller, which can be the player whose turn it *isn't* (e.g. a ship's "when destroyed" trigger).
- `PlayCard` refuses a targeted card if it has no legal option right now, so a card is never wasted.
- A non-Played trigger with no legal options doesn't pause; its "chosen" effects just fizzle.

| File          | What's in it                                                    |
|---------------|-----------------------------------------------------------------|
| `types.go`    | Players, ships, zones, rows, `Distance`, targets                |
| `events.go`   | Event types                                                     |
| `actions.go`  | PlayCard, Fire, Move, EndTurn and their rule checks             |
| `combat.go`   | The shield → armor → hull pipeline, `PlayerRow`                 |
| `effects.go`  | Effect building blocks, target words, the effect registry       |
| `triggers.go` | Trigger types + how events are matched to cards                 |
| `cards.go`    | Card and weapon definitions; loading and validating card JSON   |
| `choice.go`   | Pause-and-ask: `Choice`, `Choose`, choose filters                |
| `game.go`     | Setup, `Apply`, the resolution loop, start-of-turn, helpers     |

### Adding things

- **A new card** using existing pieces: add it to `cards/core.json`.
- **A new effect**: write a struct with `Resolve`, add one entry to `effectRegistry` in `effects.go`.
- **A new trigger**: add one entry to `triggerMatchers` in `triggers.go`.
- **A new target word** (e.g. `ships_in_enemy_close`): add it to `targetWords` and `resolveTargets` in `effects.go`.

## Milestones

1. ~~Engine + sample cards + tests~~ (now with rows, range bands, layered defenses, supplies, delayed movement)
2. ~~Terminal hotseat to play-test the rules~~ (with pause-and-ask choices)
3. WebSocket server + terminal clients, per-player views (hide the opponent's hand)
4. Ebitengine client
5. Grow the card pool
