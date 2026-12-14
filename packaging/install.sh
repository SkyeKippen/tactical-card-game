#!/usr/bin/env bash
# Installs Fleet Commander next to where you unpacked it, so it needs no
# password and no extra packages. If you unpacked into ~/Games, you get:
#
#   ~/Games/fleet-commander/          what you unpacked (safe to delete afterwards)
#   ~/Games/fleet-commander-linux/    the installed game: run ./fleet-commander
#
# Everything stays inside that folder, saved settings included: to remove
# the game, delete the folder. Run this again to update.
#
#   ./install.sh --menu    also add "Fleet Commander" to your app menu (a
#                          menu entry and icon in ~/.local/share; then use
#                          fleet-commander-linux/uninstall.sh to remove it all)
set -euo pipefail
menu=false
for arg in "$@"; do
	case "$arg" in
	--menu) menu=true ;;
	-h | --help)
		sed -n '2,15p' "$0" | sed 's/^# \{0,1\}//'
		exit 0
		;;
	*)
		echo "unknown option: $arg (try --help)" >&2
		exit 2
		;;
	esac
done
here="$(cd "$(dirname "$0")" && pwd)"
dest="$(dirname "$here")/fleet-commander-linux"

if [[ "$here" == "$dest" ]]; then
	echo "This is already the installed copy (in $dest)." >&2
	exit 1
fi

mkdir -p "$dest"
install -m 755 "$here/fleet-commander" "$dest/fleet-commander"
install -m 755 "$here/uninstall.sh" "$dest/uninstall.sh"
install -m 644 "$here/fleet-commander.svg" "$here/PLAYERS.txt" "$here/VERSION" "$dest/"
# A settings.json next to the game tells it to keep its settings here
# instead of in ~/.config. Keep the old one when updating.
[[ -f "$dest/settings.json" ]] || echo '{}' > "$dest/settings.json"

if $menu; then
	# App menu entry: the only files outside the folder.
	data="${XDG_DATA_HOME:-$HOME/.local/share}"
	apps="$data/applications"
	icons="$data/icons/hicolor/scalable/apps"
	mkdir -p "$apps" "$icons"
	install -m 644 "$here/fleet-commander.svg" "$icons/fleet-commander.svg"
	cat > "$apps/fleet-commander.desktop" <<-DESKTOP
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
	command -v update-desktop-database >/dev/null && update-desktop-database "$apps" >/dev/null 2>&1 || true
fi

# The only library it needs that isn't part of every Linux is libX11, and
# every desktop has that. Warn just in case (e.g. a bare server).
if command -v ldd >/dev/null && ldd "$dest/fleet-commander" | grep -q "not found"; then
	echo "warning: some libraries are missing:" >&2
	ldd "$dest/fleet-commander" | grep "not found" >&2
fi

echo "Installed in $dest"
if $menu; then
	echo "Start \"Fleet Commander\" from your app menu, or run: $dest/fleet-commander"
else
	echo "Run it with: $dest/fleet-commander"
fi
