#!/usr/bin/env bash
# Installs and starts Fleet Commander. One step: unpack, then run
#
#   ./fleet-commander/install.sh
#
# It does four things:
#   1. Installs any system libraries the game needs that are missing (asks
#      for your password only then; most desktops already have them all).
#   2. Installs the game into a fleet-commander-linux folder next to the
#      unpacked one. If you unpacked into ~/Games you end up with just:
#        ~/Games/fleet-commander-linux/    run ./fleet-commander to play
#      Everything stays in that folder, saved settings included. Run a newer
#      install.sh to update: your settings are kept.
#   3. Cleans up: deletes the unpacked fleet-commander folder and any
#      fleet-commander-v*-linux-amd64.tar.gz downloads next to it.
#   4. Starts the game.
#
#   --menu        also add "Fleet Commander" to your app menu (menu entry and
#                 icon in ~/.local/share; fleet-commander-linux/uninstall.sh
#                 removes it all)
#   --keep        don't delete the unpacked folder or the .tar.gz
#   --no-launch   install only, don't start the game
set -euo pipefail
menu=false keep=false launch=true
for arg in "$@"; do
	case "$arg" in
	--menu) menu=true ;;
	--keep) keep=true ;;
	--no-launch) launch=false ;;
	-h | --help)
		sed -n '2,22p' "$0" | sed 's/^# \{0,1\}//'
		exit 0
		;;
	*)
		echo "unknown option: $arg (try --help)" >&2
		exit 2
		;;
	esac
done
here="$(cd "$(dirname "$0")" && pwd)"
parent="$(dirname "$here")"
dest="$parent/fleet-commander-linux"

if [[ "$here" == "$dest" ]]; then
	echo "This is already the installed copy (in $dest)." >&2
	exit 1
fi
if [[ ! -f "$here/fleet-commander" ]]; then
	echo "fleet-commander is missing from $here: unpack the whole .tar.gz again." >&2
	exit 1
fi

# --- 1. System libraries --------------------------------------------------
# The game links libX11 and loads OpenGL and a few X11 extension libraries
# when its window opens. Each entry: library, then the package that has it on
# dnf (Fedora), apt (Debian/Ubuntu/Mint), pacman (Arch) and zypper (openSUSE).
libs=(
	"libX11.so.6       libX11       libx11-6      libx11       libX11-6"
	"libGL.so.1        mesa-libGL   libgl1        libglvnd     Mesa-libGL1"
	"libXcursor.so.1   libXcursor   libxcursor1   libxcursor   libXcursor1"
	"libXrandr.so.2    libXrandr    libxrandr2    libxrandr    libXrandr2"
	"libXinerama.so.1  libXinerama  libxinerama1  libxinerama  libXinerama1"
	"libXi.so.6        libXi        libxi6        libxi        libXi6"
	"libXxf86vm.so.1   libXxf86vm   libxxf86vm1   libxxf86vm   libXxf86vm1"
)

have_lib() {
	local ldc d
	for ldc in ldconfig /sbin/ldconfig /usr/sbin/ldconfig; do
		if command -v "$ldc" >/dev/null 2>&1; then
			if "$ldc" -p 2>/dev/null | grep -q "[[:space:]]$1 "; then
				return 0
			fi
			break
		fi
	done
	# Not in the ldconfig cache (or no ldconfig): look in the usual places.
	for d in /usr/lib64 /lib64 /usr/lib/x86_64-linux-gnu /lib/x86_64-linux-gnu /usr/lib /lib; do
		if [[ -e "$d/$1" ]]; then
			return 0
		fi
	done
	return 1
}

pm="" col=0
if command -v dnf >/dev/null 2>&1; then
	pm=dnf col=1
elif command -v apt-get >/dev/null 2>&1; then
	pm=apt-get col=2
elif command -v pacman >/dev/null 2>&1; then
	pm=pacman col=3
elif command -v zypper >/dev/null 2>&1; then
	pm=zypper col=4
fi

missing=() pkgs=()
for row in "${libs[@]}"; do
	read -r -a f <<<"$row"
	if ! have_lib "${f[0]}"; then
		missing+=("${f[0]}")
		if ((col > 0)); then
			pkgs+=("${f[$col]}")
		fi
	fi
done
# On Arch, libglvnd needs mesa for the actual graphics drivers.
if [[ $pm == pacman && " ${pkgs[*]-} " == *" libglvnd "* ]]; then
	pkgs+=(mesa)
fi

if ((${#missing[@]} > 0)); then
	echo "Fleet Commander needs some libraries this system doesn't have: ${missing[*]}"
	if [[ -z $pm ]]; then
		echo "Couldn't find dnf, apt, pacman or zypper to install them. Install the" >&2
		echo "packages that provide them, then run this script again." >&2
		exit 1
	fi
	case $pm in
	dnf) cmd=(dnf install -y "${pkgs[@]}") ;;
	apt-get) cmd=(sh -c 'apt-get update && apt-get install -y "$@"' sh "${pkgs[@]}") ;;
	pacman) cmd=(pacman -S --needed --noconfirm "${pkgs[@]}") ;;
	zypper) cmd=(zypper --non-interactive install "${pkgs[@]}") ;;
	esac
	echo "Installing: ${pkgs[*]}"
	if ((EUID == 0)); then
		"${cmd[@]}"
	elif [[ -t 0 ]] && command -v sudo >/dev/null 2>&1; then
		echo "(sudo will ask for your password)"
		sudo "${cmd[@]}"
	elif command -v pkexec >/dev/null 2>&1; then
		pkexec "${cmd[@]}"
	else
		echo "Run this script from a terminal so it can ask for your password," >&2
		echo "or install these packages yourself: ${pkgs[*]}" >&2
		exit 1
	fi
	echo
fi

# --- 2. Install the game -----------------------------------------------------
mkdir -p "$dest"
install -m 755 "$here/fleet-commander" "$dest/fleet-commander"
install -m 755 "$here/uninstall.sh" "$dest/uninstall.sh"
install -m 644 "$here/fleet-commander.svg" "$here/PLAYERS.txt" "$here/VERSION" "$dest/"
# A settings.json next to the game tells it to keep its settings here
# instead of in ~/.config. Keep the old one when updating.
if [[ ! -f "$dest/settings.json" ]]; then
	echo '{}' >"$dest/settings.json"
fi

if $menu; then
	# App menu entry: the only files outside the folder.
	data="${XDG_DATA_HOME:-$HOME/.local/share}"
	apps="$data/applications"
	icons="$data/icons/hicolor/scalable/apps"
	mkdir -p "$apps" "$icons"
	install -m 644 "$here/fleet-commander.svg" "$icons/fleet-commander.svg"
	cat >"$apps/fleet-commander.desktop" <<-DESKTOP
	[Desktop Entry]
	Type=Application
	Name=Fleet Commander
	Comment=Sci-fi fleet battle card game on a holo-table
	Exec="$dest/fleet-commander"
	Path=$dest
	Icon=fleet-commander
	Terminal=false
	Categories=Game;CardGame;StrategyGame;
	DESKTOP
	if command -v update-desktop-database >/dev/null 2>&1; then
		update-desktop-database "$apps" >/dev/null 2>&1 || true
	fi
fi
echo "Installed Fleet Commander $(cat "$dest/VERSION") in $dest"

# --- 3. Clean up ---------------------------------------------------------------
if ! $keep; then
	# The unpacked folder: only the files the .tar.gz put there, so anything
	# else someone saved in it survives (and then the folder stays too).
	for f in fleet-commander install.sh uninstall.sh fleet-commander.svg PLAYERS.txt VERSION; do
		rm -f "$here/$f"
	done
	rmdir "$here" 2>/dev/null || echo "(left $here in place: it has other files in it)"
	# Downloaded archives of any version, this one included.
	for t in "$parent"/fleet-commander-v*-linux-amd64.tar.gz; do
		if [[ -f "$t" ]]; then
			rm -f "$t"
		fi
	done
	echo "Removed the unpacked files and the downloaded .tar.gz."
fi

# --- 4. Play ---------------------------------------------------------------------
echo "Next time, start it with: $dest/fleet-commander"
if $menu; then
	echo "(or from \"Fleet Commander\" in your app menu)"
fi
if $launch; then
	if [[ -z "${DISPLAY:-}" && -z "${WAYLAND_DISPLAY:-}" ]]; then
		echo "No desktop session found, so the game isn't starting now."
		exit 0
	fi
	echo "Starting Fleet Commander..."
	cd "$dest"
	exec ./fleet-commander
fi
