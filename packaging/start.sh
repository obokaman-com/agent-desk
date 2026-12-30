#!/bin/sh
# What the app does: starts the engine that comes with it, loose from the app, if none answers. With “open”, it waits until the board answers and
# opens it, or says why it did not start and fails; a key after it is what the board is to show. The variables AGENT_DESK_* are for the tests.
# It is the same on a Mac, where the engine is in Contents/MacOS of the app, and on Linux, where it is next to this.
given="$PATH"
PATH="/usr/bin:/bin:/usr/sbin:/sbin:$PATH"
wants="${1:-}" key="${2:-}"
case "$key" in agent-desk:*) wants="" ;; esac # a link of a page, from the menu of Linux: it only starts the engine
here="$(cd "$(dirname "$0")" && pwd)"
url="http://127.0.0.1:${AGENT_DESK_PORT:-4747}"
USER="${USER:-$(id -un)}"
if [ "$(uname)" = Darwin ]; then
  engine_at="$(dirname "$here")/MacOS/agent-desk"
  HOME="${HOME:-$(id -P | cut -d: -f9)}"
  SHELL="${SHELL:-/bin/zsh}"
  TMPDIR="${TMPDIR:-$(getconf DARWIN_USER_TEMP_DIR)}"
  LANG="${LANG:-en_US.UTF-8}"
  agent="${SSH_AUTH_SOCK:-$(launchctl getenv SSH_AUTH_SOCK)}"
  usual="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
else
  engine_at="$here/agent-desk"
  HOME="${HOME:-$(getent passwd "$USER" | cut -d: -f6)}"
  SHELL="${SHELL:-/bin/bash}"
  TMPDIR="${TMPDIR:-/tmp}"
  LANG="${LANG:-C.UTF-8}"
  agent="${SSH_AUTH_SOCK:-}"
  usual="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
fi
data="$HOME/.agent-desk"
log="$data/engine.log"
answers() { curl -sf --max-time 1 -o /dev/null "$url/favicon.ico"; }

# An app does not get the PATH of a terminal, and the engine and its sessions need it: the shell of the user says it, with 5 seconds to do so.
path_of_terminal() {
  said="$(mktemp)" || return
  PATH="$given" "$SHELL" -ilc 'printf "\n%s\n" "$PATH"' < /dev/null > "$said" 2> /dev/null &
  shell=$!
  { sleep "${AGENT_DESK_PATIENCE:-5}" && kill -9 "$shell"; } > /dev/null 2>&1 &
  watch=$!
  wait "$shell" 2> /dev/null && tail -n 1 "$said"
  kill "$watch" 2> /dev/null
  rm -f "$said"
}

if ! answers; then
  (umask 077; mkdir -p "$data"; : >> "$log") && chmod 700 "$data" && chmod 600 "$log"
  path="$(path_of_terminal)"
  case "$path" in /*) ;; *) path="$HOME/.local/bin:$usual" ;; esac
  cd "$data" || exit 1
  # What an engine started by hand gets, and nothing else. On Linux, also what it needs to open a window or to show a notice.
  set --
  for name in DISPLAY WAYLAND_DISPLAY XAUTHORITY XDG_RUNTIME_DIR XDG_CURRENT_DESKTOP XDG_SESSION_TYPE XDG_DATA_DIRS DBUS_SESSION_BUS_ADDRESS; do
    eval "value=\${$name:-}"
    [ "$(uname)" = Darwin ] || [ -z "$value" ] || set -- "$@" "$name=$value"
  done
  env -i HOME="$HOME" USER="$USER" LOGNAME="${LOGNAME:-$USER}" SHELL="$SHELL" PATH="$path" TMPDIR="$TMPDIR" LANG="$LANG" \
    TERM="${TERM:-xterm-256color}" ${agent:+SSH_AUTH_SOCK="$agent"} "$@" "$engine_at" < /dev/null >> "$log" 2>&1 &
  engine=$!
fi

[ "$wants" = open ] || exit 0
tries="${AGENT_DESK_TRIES:-90}" # of half a second
until answers; do
  tries=$((tries - 1))
  # It has ended, and no other one answers: there is nothing to wait for.
  if [ -n "${engine:-}" ] && ! kill -0 "$engine" 2> /dev/null && ! answers; then tries=0; fi
  if [ "$tries" -le 0 ]; then
    last="$(tail -n 1 "$log" 2> /dev/null | cut -c 1-300)"
    if [ -n "$last" ]; then why="Last message from the engine: $last"; else why="The reason, if any, is in ~/.agent-desk/engine.log."; fi
    printf 'Agent Desk did not start.\n%s\n' "$why" >&2
    # The app of a Mac shows what this says. From the menu of Linux nobody reads it.
    if [ "$(uname)" != Darwin ] && [ ! -t 2 ]; then
      zenity --error --no-markup --title="Agent Desk" --text="Agent Desk did not start. $why" 2> /dev/null ||
        notify-send --app-name="Agent Desk" --icon=agent-desk "Agent Desk did not start" "See ~/.agent-desk/engine.log" 2> /dev/null
    fi
    exit 1
  fi
  sleep 0.5
done
if [ -n "$key" ]; then curl -sf --max-time 2 -o /dev/null -X POST -G --data-urlencode "key=$key" "$url/show" || true; fi
# If Chrome, or a browser made from it, has the board installed as an app, it is that one. On a Mac each keeps its own in a folder of ~/Applications; on
# Linux, among those of the user, by the name of the board.
if [ "$(uname)" = Darwin ]; then
  opens="${AGENT_DESK_OPEN:-open}"
  for app in "$HOME/Applications"/*/*.app; do
    if [ "$(plutil -extract CrAppModeShortcutURL raw -o - "$app/Contents/Info.plist" 2> /dev/null)" = "$url/" ]; then
      "$opens" "$app" && exit 0
    fi
  done
else
  opens="${AGENT_DESK_OPEN:-xdg-open}"
  for app in "$HOME/.local/share/applications"/*-*-*.desktop; do
    if grep -qx 'Name=Agent Desk' "$app" 2> /dev/null && grep -q -- '--app-id=' "$app"; then
      "${AGENT_DESK_OPEN:-gtk-launch}" "$(basename "$app" .desktop)" 2> /dev/null && exit 0
    fi
  done
fi
"$opens" "$url"
