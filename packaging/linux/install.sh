#!/bin/sh
# Installs Agent Desk for this user, with no root: ./install.sh   Or takes it away, and leaves ~/.agent-desk: ./install.sh --uninstall
set -eu

from="$(cd "$(dirname "$0")" && pwd)"
share="${XDG_DATA_HOME:-$HOME/.local/share}"
at="$HOME/.local/lib/agent-desk"
command="$HOME/.local/bin/agent-desk"
entry="$share/applications/agent-desk.desktop"
icon="$share/icons/hicolor/512x512/apps/agent-desk.png"

# The menu reads them by itself sooner or later: this is so that it is now.
refresh() {
  update-desktop-database "$share/applications" 2> /dev/null || true
  gtk-update-icon-cache -q -f -t "$share/icons/hicolor" 2> /dev/null || true
}

if [ "${1:-}" = --uninstall ]; then
  rm -rf "$at"
  rm -f "$command" "$entry" "$icon"
  refresh
  echo "Agent Desk is not installed any more. If it is running, stop it from the board. Its data is still in ~/.agent-desk."
  exit 0
fi

"$from/agent-desk" --help 2>&1 | grep -q "Start it" || {
  echo "This Agent Desk is not for this computer ($(uname -m)): download the other one." >&2
  exit 1
}
mkdir -p "$at" "$(dirname "$command")" "$(dirname "$entry")" "$(dirname "$icon")"
# The one that is running goes on with its own file until it is started again.
for file in agent-desk start.sh; do
  cp "$from/$file" "$at/.$file"
  chmod 755 "$at/.$file"
  mv -f "$at/.$file" "$at/$file"
done
ln -sf "$at/agent-desk" "$command"
cp "$from/agent-desk.png" "$icon"
# In quotes, as the menu wants a path with a space or a sign in it.
quoted="$(printf %s "$at" | sed 's/[\\"$`]/\\\\&/g; s/%/%%/g; s/[&|\\]/\\&/g')"
sed "s|__AT__|$quoted|" "$from/agent-desk.desktop" > "$entry"
refresh
xdg-mime default agent-desk.desktop x-scheme-handler/agent-desk 2> /dev/null || true

echo "Agent Desk is installed. Open it from the menu, or with: $at/start.sh open"
missing=""
for program in git gh claude bwrap socat curl; do
  command -v "$program" > /dev/null 2>&1 || [ -x "$HOME/.local/bin/$program" ] || missing="$missing $program"
done
if [ -n "$missing" ]; then
  echo "It still needs:$missing. The README says where each one comes from (bwrap is in the package bubblewrap)."
fi
