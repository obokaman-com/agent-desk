#!/bin/sh
# Installs Agent Desk, or updates it, from its last release: curl -fsSL <release>/install.sh | sh
# The first time on a Mac it opens the window to drag the app. If the app is there, it stops it, puts the new one and starts it again.
# The release writes its address here. The variables AGENT_DESK_* are for the tests.
set -eu

from="${AGENT_DESK_FROM:-__FROM__}"
apps="${AGENT_DESK_APPS:-/Applications}"
opens="${AGENT_DESK_OPEN:-open}"

fail() { echo "Agent Desk was not installed: $*" >&2; exit 1; }
get() { curl -fsSL --retry 2 -o "$2" "$from/$1" || fail "could not download $1."; }

# The file of this computer: the line of the sums that has it says its name, and with it the version.
download() {
  get SHA256SUMS "$tmp/sums"
  line="$(grep -E "  $1\$" "$tmp/sums" | head -n 1)" || true
  [ -n "$line" ] || fail "the last release has nothing for this computer."
  file="${line##* }"
}

checked() {
  get "$file" "$tmp/$file"
  if command -v sha256sum > /dev/null 2>&1; then sum="$(sha256sum "$tmp/$file")"; else sum="$(shasum -a 256 "$tmp/$file")"; fi
  [ "${sum%% *}" = "${line%% *}" ] || fail "$file is not the one of the release. Try again."
}

# Tells the engine to stop, and waits for it to end what it is doing. The sessions of Claude go on without it, and the next engine picks them up.
stopped() {
  was=""
  pgrep -xf "$1" > /dev/null || return 0
  was=yes
  echo "Stopping the one that is running..."
  pkill -TERM -xf "$1" || true
  tries=180
  while pgrep -xf "$1" > /dev/null; do
    tries=$((tries - 1))
    [ "$tries" -gt 0 ] || fail "the one that is running does not stop. Stop it from the board (··· › Stop engine) and try again."
    sleep 0.5
  done
}

on_mac() {
  [ "$(sw_vers -productVersion | cut -d. -f1)" -ge 13 ] || fail "it needs macOS 13 or later."
  download 'Agent-Desk-[0-9.]+\.dmg'
  version="${file#Agent-Desk-}" version="${version%.dmg}"
  app="$apps/Agent Desk.app"
  [ -d "$app" ] || [ ! -d "$HOME/Applications/Agent Desk.app" ] || app="$HOME/Applications/Agent Desk.app"
  have="$(plutil -extract CFBundleShortVersionString raw -o - "$app/Contents/Info.plist" 2> /dev/null)" || have=""
  if [ "$have" = "$version" ]; then
    echo "You already have Agent Desk $version, the last one."
    return
  fi
  echo "Downloading Agent Desk $version..."
  checked
  where="$(dirname "$app")"
  if [ -z "$have" ] || [ ! -w "$where" ] || [ ! -w "$app" ]; then
    keep=yes # it is open
    "$opens" "$tmp/$file"
    echo "In the window that opens, drag Agent Desk to Applications. Then open it from there."
    return
  fi
  mkdir "$tmp/disk"
  hdiutil attach -quiet -nobrowse -readonly -mountpoint "$tmp/disk" "$tmp/$file"
  disk="$tmp/disk"
  new="$where/.Agent Desk.new" old="$where/.Agent Desk.old"
  rm -rf "$new" "$old"
  ditto "$disk/Agent Desk.app" "$new"
  codesign --verify --strict --deep "$new" 2> /dev/null || fail "the app is broken. Try again."
  stopped "$app/Contents/MacOS/agent-desk"
  pkill -xf "$app/Contents/MacOS/launcher" || true
  mv "$app" "$old"
  mv "$new" "$app" || { mv "$old" "$app"; fail "could not write in $where."; }
  rm -rf "$old"
  echo "Agent Desk is updated, from $have to $version."
  [ -z "$was" ] || "$opens" "$app"
}

on_linux() {
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) fail "there is none for a $(uname -m)." ;;
  esac
  download "agent-desk-linux-$arch\\.tar\\.gz"
  echo "Downloading Agent Desk..."
  checked
  mkdir "$tmp/in"
  tar -C "$tmp/in" -xzf "$tmp/$file"
  at="$HOME/.local/lib/agent-desk"
  stopped "$at/agent-desk"
  "$tmp/in"/*/install.sh
  [ -z "$was" ] || "$at/start.sh"
}

clean() {
  [ -z "${disk:-}" ] || hdiutil detach -quiet "$disk" 2> /dev/null || hdiutil detach -quiet -force "$disk" 2> /dev/null || true
  [ -z "${new:-}" ] || rm -rf "$new"
  [ -n "${keep:-}" ] || rm -rf "$tmp"
}

# All of it is read before anything is done: a download that is cut does nothing.
main() {
  command -v curl > /dev/null 2>&1 || fail "it needs curl."
  tmp="$(mktemp -d)"
  trap clean EXIT
  trap 'exit 130' INT TERM HUP
  case "$(uname)" in
    Darwin) on_mac ;;
    Linux) on_linux ;;
    *) fail "it is for a Mac or for Linux." ;;
  esac
}

main < /dev/null
