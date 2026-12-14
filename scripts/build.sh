#!/usr/bin/env bash
# build.sh: make ready-to-play packages in dist/.
#
#   ./scripts/build.sh            # Linux + Windows game, and the Linux server
#   FLEET_SERVER=wss://game.example.com/play ./scripts/build.sh
#                                 # the same, with your server filled in on the connect screen
#
# Output:
#   dist/fleet-commander-vX.Y.Z-linux-amd64.tar.gz   the game + install.sh (no sudo, no packages)
#   dist/fleet-commander-vX.Y.Z-linux-amd64          the same game as a bare binary, for testing:
#                                                    run it straight from dist/, nothing to unpack
#   dist/fleet-commander-vX.Y.Z-windows-amd64.zip    the game as a single .exe
#   dist/fleet-commander-server-vX.Y.Z-linux-amd64   the game server, one file, no dependencies
#
# X.Y.Z comes from version/VERSION; every binary also records the git
# commit it was built from (shown as "v0.2.0 (3f2a1bc)").
#
# Building the Linux game needs the headers from setup-dev.sh. The Windows
# game and the server are pure Go, so they build anywhere Go does.
set -euo pipefail
cd "$(dirname "$0")/.."

version=v$(tr -d '[:space:]' < version/VERSION)
commit=${FLEET_COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo unknown)}
if [[ -n "$(git status --porcelain 2>/dev/null)" ]]; then
	commit="$commit-dirty" # built with uncommitted changes
fi
echo "Version $version ($commit)"
out=dist
rm -rf "$out"
mkdir -p "$out"
ld="-s -w -X cardgame/version.Commit=$commit"
if [[ -n "${FLEET_SERVER:-}" ]]; then
	ld="$ld -X main.defaultServer=$FLEET_SERVER"
	echo "Default server: $FLEET_SERVER"
fi
flags=(-trimpath -ldflags "$ld")

echo "Building Linux game..."
stage="$out/fleet-commander"
mkdir -p "$stage"
GOOS=linux GOARCH=amd64 CGO_ENABLED=1 go build "${flags[@]}" -o "$stage/fleet-commander" ./cmd/holo
cp packaging/install.sh packaging/uninstall.sh packaging/fleet-commander.svg packaging/PLAYERS.txt "$stage/"
chmod +x "$stage/install.sh" "$stage/uninstall.sh"
echo "$version ($commit)" > "$stage/VERSION"
tar -C "$out" -czf "$out/fleet-commander-$version-linux-amd64.tar.gz" fleet-commander
cp "$stage/fleet-commander" "$out/fleet-commander-$version-linux-amd64" # bare binary for quick testing
rm -rf "$stage"

echo "Building Windows game..."
wstage="$out/fleet-commander-windows"
mkdir -p "$wstage"
# -H windowsgui: no black console window behind the game.
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$ld -H windowsgui" -o "$wstage/Fleet Commander.exe" ./cmd/holo
cp packaging/PLAYERS.txt "$wstage/"
if command -v zip >/dev/null; then
	(cd "$wstage" && zip -q -r "../fleet-commander-$version-windows-amd64.zip" .)
else
	python3 - "$wstage" "$out/fleet-commander-$version-windows-amd64.zip" <<'PY'
import os, sys, zipfile
src, dst = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(dst, "w", zipfile.ZIP_DEFLATED) as z:
    for name in os.listdir(src):
        z.write(os.path.join(src, name), name)
PY
fi
rm -rf "$wstage"

echo "Building server..."
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X cardgame/version.Commit=$commit" -o "$out/fleet-commander-server-$version-linux-amd64" ./cmd/server

echo
ls -lh "$out"
