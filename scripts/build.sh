#!/usr/bin/env bash
# build.sh: make ready-to-play packages in dist/.
#
#   ./scripts/build.sh            # Linux + Windows game, and the Linux server
#   FLEET_SERVER=wss://game.example.com/play ./scripts/build.sh
#                                 # the same, with your server filled in on the connect screen
#
# Output:
#   dist/fleet-commander-linux-amd64.tar.gz   the game + install.sh (no sudo, no packages)
#   dist/fleet-commander-windows-amd64.zip    the game as a single .exe
#   dist/fleet-commander-server-linux-amd64   the game server, one file, no dependencies
#
# Building the Linux game needs the headers from setup-dev.sh. The Windows
# game and the server are pure Go, so they build anywhere Go does.
set -euo pipefail
cd "$(dirname "$0")/.."

version=$(git describe --tags --always --dirty 2>/dev/null || echo dev)
out=dist
rm -rf "$out"
mkdir -p "$out"
ld="-s -w"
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
echo "$version" > "$stage/VERSION"
tar -C "$out" -czf "$out/fleet-commander-linux-amd64.tar.gz" fleet-commander
rm -rf "$stage"

echo "Building Windows game..."
wstage="$out/fleet-commander-windows"
mkdir -p "$wstage"
# -H windowsgui: no black console window behind the game.
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$ld -H windowsgui" -o "$wstage/Fleet Commander.exe" ./cmd/holo
cp packaging/PLAYERS.txt "$wstage/"
if command -v zip >/dev/null; then
	(cd "$wstage" && zip -q -r "../fleet-commander-windows-amd64.zip" .)
else
	python3 - "$wstage" "$out/fleet-commander-windows-amd64.zip" <<'PY'
import os, sys, zipfile
src, dst = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(dst, "w", zipfile.ZIP_DEFLATED) as z:
    for name in os.listdir(src):
        z.write(os.path.join(src, name), name)
PY
fi
rm -rf "$wstage"

echo "Building server..."
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$out/fleet-commander-server-linux-amd64" ./cmd/server

echo
ls -lh "$out"
