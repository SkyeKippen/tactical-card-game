# Changelog

Versions follow [semantic versioning](https://semver.org): MAJOR.MINOR.PATCH.
While the game is 0.x, MINOR goes up for new features and rule changes, and
PATCH for fixes. A client and server with the same MAJOR.MINOR can play
together; otherwise both sides are warned that the rules may differ.

The number lives in `version/VERSION`. To release: change it, add a section
here, commit, and tag the commit (`git tag v0.3.0`, then `git push --tags`).

## v0.2.0 (2026-12-14)

The holo-table client (milestone 4) and the first round of rule changes.

### Game client
- New graphical client (`cmd/holo`): the battle on a tilted holo-table, range
  highlighting, deploy, move, fire and choose flows, combat log, practice mode.
- Animations for shots, shield, armor and hull hits, damage numbers,
  explosions and ship movement.
- Click any ship, yours or the enemy's, for a large close-up of its stats.
- OPTIONS dropdown with How to play and a Card encyclopedia. The guide also
  shows while you wait for an opponent.
- Window opens at 1920×1080 and resizes up to 2560×1440, drawn sharp at any size.
- Remembers server, room and callsign.

### Rules
- The Admiral (enemy player) can only be attacked once their side has no ships
  on the field.
- Closing the gap: ships in your Close row get +1 max range while the enemy's
  Close row is empty.
- Fireship: its blast only hits enemy ships within range 1 of where it died.
- Interception: missiles (Missile Rack) can be shot down. Each defending Picket
  Corvette rolls its own 25% chance.

### Packaging
- `scripts/setup-dev.sh` installs build tools; `scripts/build.sh` makes the
  Linux, Windows and server packages, named with the version.
- Self-contained Linux install into a `fleet-commander-linux` folder (app-menu
  entry only with `--menu`).
- Version shown on the connect screen, in the window title and the OPTIONS
  menu; `-version` on every command; server and client warn on a mismatch.

## v0.1.0 (2026-12-14)

Milestones 1 to 3, before version numbers existed (commit `ae76e79`).

- Rules engine: rows and range bands, shields, armor and hull, supplies,
  delayed movement, data-driven card effects, mid-resolution choices.
- Hotseat terminal game.
- Authoritative WebSocket server with per-player hidden information and
  rejoining, plus the terminal network client.
