#!/usr/bin/env bash
# setup-dev.sh: install everything needed to BUILD the game (Go, a C
# compiler, and the X11/OpenGL headers Ebitengine compiles against).
#
#   ./scripts/setup-dev.sh
#
# Players don't need this: they get a ready-made package from
# scripts/build.sh and run its install.sh instead.
#
# It works out which Linux it's on and asks for your password once
# (sudo) to install the packages with that system's package manager.
set -euo pipefail

if [[ "$(uname -s)" != "Linux" ]]; then
	echo "This script is for Linux. On Windows and macOS, install Go from https://go.dev/dl/ (and on macOS, Xcode's command line tools: xcode-select --install)." >&2
	exit 1
fi

if command -v dnf >/dev/null; then # Fedora, RHEL, Nobara...
	pkgs=(golang gcc pkgconf-pkg-config mesa-libGL-devel libXrandr-devel libXcursor-devel libXinerama-devel libXi-devel libXxf86vm-devel)
	install=(sudo dnf install -y)
elif command -v apt-get >/dev/null; then # Debian, Ubuntu, Mint, Pop!_OS...
	pkgs=(golang gcc pkg-config libgl1-mesa-dev libxrandr-dev libxcursor-dev libxinerama-dev libxi-dev libxxf86vm-dev)
	install=(sudo apt-get install -y)
elif command -v pacman >/dev/null; then # Arch, Manjaro, SteamOS desktop...
	pkgs=(go gcc pkgconf mesa libxrandr libxcursor libxinerama libxi libxxf86vm)
	install=(sudo pacman -S --needed --noconfirm)
elif command -v zypper >/dev/null; then # openSUSE
	pkgs=(go gcc pkg-config Mesa-libGL-devel libXrandr-devel libXcursor-devel libXinerama-devel libXi-devel libXxf86vm-devel)
	install=(sudo zypper install -y)
else
	echo "Couldn't find dnf, apt-get, pacman or zypper. Install Go, gcc and the X11/OpenGL development headers by hand (see README.md)." >&2
	exit 1
fi

echo "Installing: ${pkgs[*]}"
"${install[@]}" "${pkgs[@]}"

# The project needs Go 1.23 or newer.
ver=$(go env GOVERSION 2>/dev/null | sed 's/^go//')
if [[ -z "$ver" ]] || ! printf '1.23\n%s\n' "$ver" | sort -V -C; then
	echo "warning: this system's Go is ${ver:-missing}, but the game needs 1.23 or newer. Get a newer one from https://go.dev/dl/" >&2
	exit 1
fi
echo
echo "Done (Go $ver). Try:  go run ./cmd/holo -demo"
