#!/usr/bin/env bash
# Removes Fleet Commander: the fleet-commander-linux folder this script is
# in (saved settings included), and the app menu entry if install.sh --menu
# added one. (Deleting the folder by hand does the same, minus the menu entry.)
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
if [[ "$(basename "$here")" != "fleet-commander-linux" ]]; then
	echo "Run this from the installed fleet-commander-linux folder." >&2
	exit 1
fi
data="${XDG_DATA_HOME:-$HOME/.local/share}"
rm -f "$data/applications/fleet-commander.desktop" \
	"$data/icons/hicolor/scalable/apps/fleet-commander.svg"
rm -f "$here/fleet-commander" "$here/fleet-commander.svg" "$here/PLAYERS.txt" "$here/VERSION" "$here/settings.json" "$here/uninstall.sh"
rmdir "$here" 2>/dev/null || echo "(left $here in place: it has other files in it)"
echo "Fleet Commander removed."
