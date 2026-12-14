# CardGame

A 2-player online, turn-based sci-fi fleet battle card game, written entirely in Go.

## Layout

```
engine/    the rules: state, actions, combat, effects, triggers (no networking, no graphics)
cards/     card definitions (core.json) and prebuilt decks (decks.json), embedded into the binary
textui/    draws the game as text and turns typed commands into actions (hotseat and network)
protocol/  client <-> server messages, and the per-player View that hides secret cards
server/    runs matches over WebSockets; owns the real game state
netclient/ connects to the server and reconnects if the line drops (shared by all clients)
cmd/hotseat/  the terminal hotseat game (two players, one keyboard)
cmd/server/   the game server
cmd/client/   the terminal client for online play
cmd/holo/     the graphical client (the holo-table)
scripts/      setup-dev.sh (install build tools), build.sh (make player packages in dist/)
packaging/    what goes into the player packages: install.sh, uninstall.sh, icon, PLAYERS.txt
client/    the holo-table client, built on Ebitengine (see client/doc.go for a file map)
version/   the game's version number (version/VERSION), shown everywhere and sent to the server
```

Run the tests with `go test ./...`. The `client` tests need a display (they load Ebitengine); on a headless machine use `xvfb-run go test ./...`.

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

When a card asks for a choice (like which enemy ship Torpedo Salvo hits), the game lists numbered options; type the number.
Hand cards marked `x` cost more Command than you have right now.

## Play online (server + terminal clients)

One person runs the server; both players run a client.

```
go run ./cmd/server                                 # listens on port 8080
go run ./cmd/client -name Skye                      # on the same machine
go run ./cmd/client -server mypc:8080 -name Sam     # from another machine (e.g. Tailscale name or 100.x.y.z)
```

The first two clients in a room play each other (`-room` picks the room, default `main`); the first to join is Player 1 and goes first. Commands are the same as in the hotseat. Your own fleet is always drawn at the bottom. When it's not your turn you can still use `info`, `targets` and `board`.

If a connection drops, the client reconnects by itself and carries on. The other player sees a notice; the seat is kept for 10 minutes after both players are gone.

Server flags: `-addr :9000` (port), `-seed 42` (same shuffle every game), `-deck1`/`-deck2`. Client flags: `-server`, `-room`, `-name`, plus the hotseat's `-colors`, `-nocolor`, `-noclear`.

## The holo-table client (graphical)

```
go run ./cmd/holo                                   # connect screen; type the server, room and your callsign
go run ./cmd/holo -server wss://game.example.com/play # prefill the server (a TLS address through Caddy)
go run ./cmd/holo -practice                         # no server: you play both fleets on one screen
go run ./cmd/holo -demo                             # practice game that starts mid-battle, ships already out
```

The battle sits on a tilted holo-table: the enemy fleet on the left, yours on the right, rows as columns (enemy Rear | Mid | Close || your Close | Mid | Rear). Your fleet, the selected ship, your hand and End Turn are down the right edge.

- **Fire:** click one of your ships, pick a weapon on the right (or press 1-4). The enemy columns it can reach light up amber with their distance; click a lit ship to fire, or the enemy's box once they have no ships left and the weapon reaches their Admiral. Click any ship (either side) for a close-up of its stats. OPTIONS at the top opens How to play and the Card encyclopedia; the guide also shows while you wait for an opponent.
- **Play a card:** click it in your hand. Ships then ask for a row: your columns with room say DEPLOY HERE. Orders play straight away; if they need a target, the options glow and you click one.
- **Move:** select a ship, press MOVE, click an adjacent row.
- **Cancel:** right-click or Esc (first leaves deploy/move, then clears the selection).

Building it needs Go, a C compiler and the X11/OpenGL headers, because Ebitengine compiles against them. One command installs all of that on Fedora, Ubuntu/Debian, Arch or openSUSE (it asks for your password once):

```
./scripts/setup-dev.sh
```

### Sharing the game (one script for players)

Those packages are only needed to *build*. The finished game needs nothing but libX11, which every Linux desktop has (OpenGL is loaded at runtime from the graphics driver), so players never need Go or the headers:

```
./scripts/build.sh                                          # makes dist/
FLEET_SERVER=wss://game.example.com/play ./scripts/build.sh # same, with your server filled in for players
```

- `dist/fleet-commander-v0.3.0-linux-amd64.tar.gz`: unpack and run `./fleet-commander/install.sh`. That one script installs any missing system libraries (libX11, OpenGL and a few X11 extensions; it uses dnf, apt, pacman or zypper and only asks for a password when something is missing), installs the game into a `fleet-commander-linux` folder next to the unpacked one, deletes the unpacked folder and any `fleet-commander-v*-linux-amd64.tar.gz` next to it, then starts the game. Everything stays in `fleet-commander-linux`, saved settings included, so deleting it removes the game; start it later with `fleet-commander-linux/fleet-commander`. Running a newer `install.sh` updates it and keeps the settings. Options: `--menu` also adds an app-menu entry and icon (in `~/.local/share`; `fleet-commander-linux/uninstall.sh` then removes those too), `--keep` skips the clean-up, `--no-launch` installs without starting the game.
- `dist/fleet-commander-v0.3.0-linux-amd64`: the same Linux game as a bare binary, for testing. Run it straight from `dist/` (`./dist/fleet-commander-v0.3.0-linux-amd64 -practice`), nothing to unpack or install.
- `dist/fleet-commander-v0.3.0-windows-amd64.zip`: one `.exe`, no installer needed (Windows SmartScreen may ask "Run anyway" since it isn't signed). Built without cgo, so it cross-compiles from Linux.
- `dist/fleet-commander-server-v0.3.0-linux-amd64`: the server as a single file with no dependencies, for the home server.

The connect screen remembers the last server, room and callsign in `settings.json`: next to the game if a `settings.json` is already there (the installed copy has one, which keeps it self-contained), otherwise in `~/.config/fleet-commander/`. Command-line flags still win.

How it draws: the table is drawn flat into an off-screen image (twice the size, so text stays crisp), then a Kage shader (`client/holo.kage`) draws that image onto the screen as if tipped back 25° and seen in perspective, adding the edge glow, scanlines and a slow light sweep. Mouse clicks go through the same maths backwards (`Projection.Unproject`), so all hit-testing happens on the flat table where every slot is a plain rectangle. The window is laid out at 1440×900 and scales to whatever size the window is.

Animations (`client/anim.go`): each update from the server is played as a short timeline built from its events. Shots fly (lasers flash, cannons fire tracers, missiles and torpedoes arc), then shields ring, armor sparks, hulls flash red and damage numbers rise; destroyed ships stay as wrecks until they explode, and big hits make the hologram glitch and the table shake. The board switches to the new view at the moment the first hit lands, and ships slide into their new slots. Clicks wait until the result has landed. Effects are drawn on a separate transparent layer that the shader adds on top of the table, so they tilt with it. Set `HOLO_DEBUG=1` to print every effect as it starts.

Fonts: Rajdhani and IBM Plex Mono, both under the SIL Open Font License (licence texts in `client/assets/fonts/`).

### How online play works

- **The server is the only real game.** Clients send *requests* (`{"kind":"fire","ship":7,"weapon":1,"target":...}`); the server checks them with the same `Game.Apply` the hotseat uses. A client can't cheat by editing its copy, because its copy is only for drawing.
- **The server decides who is acting.** An action message has no player number in it: the server uses the seat the connection belongs to.
- **Each player gets their own View** (`protocol.NewView`): the opponent's hand and both decks are sent only as counts. The opponent's draws arrive as "drew a card" with no card id, because ids are handed out in deck-list order and an id could give the card away.
- **One goroutine per room** owns that room's `Game`, so no locks are needed: connections send it messages on a channel and it handles them one at a time.
- The client rebuilds a read-only `engine.Game` from each View (`View.Game`), so the same `textui` drawing and command parsing work for both hotseat and online play.

Messages (one JSON object per WebSocket message, see `protocol/`): the client sends `join` then `action`s; the server sends `welcome` (your seat and a rejoin token), `waiting`, `update` (a View plus the events you may see), `error` and `notice`.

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

**Attacking the Admiral.** The enemy player (their Admiral) can only be attacked once they have no ships on the field (`AdmiralExposed`), and counts as being in their Rear row for range purposes (`PlayerRow` in `combat.go`, provisional).

**Closing the gap.** Ships in your Close row get +1 max range while the enemy's Close row is empty (`RangeBonus`).

**Interception.** Weapons marked `"interceptable": true` (the Missile Rack) can be shot down: every defending ship with an `"intercept"` chance (Picket Corvette, 25%) rolls on its own, so they stack as 1-(0.75^n). An intercepted shot does no damage (`Intercepted` event).

**Ranged effects.** A `DealDamage` effect can take `"range": N` to only hit enemy ships within N of its own ship (measured from where it died, for "when destroyed"). The Fireship uses `"range": 1`.

**Temporary effects.** Some orders put a timed effect on a ship (Shield Overcharge, EMP, Anti-Armor Torpedo). It lasts while the turn number is at most its `...Until` value, which for "1 turn" means the rest of your turn and the enemy's next one, and `expireEffects` clears it at the start of the turn after. Disabled ships can't fire, move or intercept; an overcharged ship drops back to max shields before regenerating. Order targets can be narrowed with `"chooseIf"` (`minSupplies`, `noShields`, `hasShields`), and a card with no legal target can't be played.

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

Filters (all effects in that trigger share the one answer):

| Filter          | Can pick                          | Use for                                  |
|-----------------|-----------------------------------|------------------------------------------|
| `enemy_ship`    | an enemy ship                     | attack cards (Torpedo Salvo)             |
| `enemy`         | an enemy ship or the enemy player | attacks that may also hit the player     |
| `friendly_ship` | one of your ships                 | ship-only repair (Emergency Resupply)    |
| `friendly`      | one of your ships or yourself     | repair that can also heal you            |
| `ship`          | any ship                          |                                          |
| `any`           | any ship or either player         |                                          |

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

## Versions

The current version is in `version/VERSION` (now **0.3.0**), and what changed in each one is in [CHANGELOG.md](CHANGELOG.md). It's semantic versioning: while the game is 0.x, bump the middle number for new features or rule changes and the last one for fixes.

- Every program prints it with `-version`; the graphical client shows it on the connect screen, in the window title and under OPTIONS.
- `scripts/build.sh` puts it in the package names and stamps each binary with the git commit (`v0.2.0 (3f2a1bc)`, with `-dirty` if there were uncommitted changes).
- Clients send their version when they join. If the server's MAJOR.MINOR differs, both the server's notice and the graphical client warn that the rules may differ. Nobody is refused.
- To release: edit `version/VERSION`, add a CHANGELOG section, commit, then `git tag v0.4.0` and `git push --tags`.

## Milestones

1. ~~Engine + sample cards + tests~~ (now with rows, range bands, layered defenses, supplies, delayed movement)
2. ~~Terminal hotseat to play-test the rules~~ (with pause-and-ask choices)
3. ~~WebSocket server + terminal clients, per-player views (hide the opponent's hand)~~
4. Ebitengine client: holo-table board, connect screen, fire/deploy/move/choose by clicking (in progress: animations, combat log panel, polish)
5. Grow the card pool
