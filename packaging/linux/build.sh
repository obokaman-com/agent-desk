#!/usr/bin/env bash
# Makes what installs Agent Desk on Linux, for each kind of computer: packaging/linux/build.sh [folder]   (without one, build/)
# A .tar.gz with the engine and install.sh, which needs no root. VERSION: that of the app. ARCHS: only those (amd64 arm64).
# It is not a .deb: it is of one user, and is not in any list of packages.
set -euo pipefail

FROM="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$FROM/../.." && pwd)"
OUT="${1:-$REPO/build}"
VERSION="${VERSION:-$(cat "$REPO/packaging/version")}"
NAME="agent-desk-$VERSION"
mkdir -p "$OUT"
TMP="$(mktemp -d "$OUT/.linux.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT
# The files are of nobody: neither the name of who makes it nor what macOS keeps beside each file.
if tar --version | grep -q GNU; then OF_NOBODY=(--owner=0 --group=0 --numeric-owner); else OF_NOBODY=(--uid 0 --gid 0 --uname '' --gname '' --no-xattrs --no-mac-metadata); fi

for arch in ${ARCHS:-amd64 arm64}; do
  IN="$TMP/$arch/$NAME"
  mkdir -p "$IN"
  (cd "$REPO" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags="-s -w -X agent-desk/internal/board.Version=$VERSION" -o "$IN/agent-desk" ./cmd/agent-desk)
  cp "$REPO/packaging/start.sh" "$FROM/install.sh" "$FROM/agent-desk.desktop" "$IN/"
  cp "$REPO/web/icons/icon-512.png" "$IN/agent-desk.png"
  chmod 755 "$IN/agent-desk" "$IN/start.sh" "$IN/install.sh"
  tar -C "$TMP/$arch" "${OF_NOBODY[@]}" -czf "$TMP/$arch.tar.gz" "$NAME"
  mv "$TMP/$arch.tar.gz" "$OUT/agent-desk-linux-$arch.tar.gz"
  echo "created $OUT/agent-desk-linux-$arch.tar.gz ($VERSION)"
done
