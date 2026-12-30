#!/usr/bin/env bash
# Makes “Agent Desk.app”, with the engine inside: packaging/macos/app.sh [folder]   (without one, build/)
# Signed with the first Developer ID Application of the keychain, or with the one in MACOS_SIGN_IDENTITY (“-”: with none).
# MACOS_REQUIRE_SIGNING: it fails without one. VERSION: that of the app. AGENT_DESK_ENGINE: an engine already built, for the tests.
set -euo pipefail

FROM="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$FROM/../.." && pwd)"
OUT="${1:-$REPO/build}"
VERSION="${VERSION:-$(cat "$REPO/packaging/version")}"
NAME="Agent Desk.app"
mkdir -p "$OUT"
# It takes the place of the one before only when it is whole.
TMP="$(mktemp -d "$OUT/.app.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT
APP="$TMP/$NAME"
ENGINE="$APP/Contents/MacOS/agent-desk"
PLIST="$APP/Contents/Info.plist"

mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
for arch in arm64 x86_64; do
  swiftc -O -swift-version 5 -target "$arch-apple-macos13.0" -o "$TMP/launcher-$arch" "$FROM/launcher.swift" &
  building="${building:-} $!"
done
for one in $building; do wait "$one"; done
lipo -create -output "$APP/Contents/MacOS/launcher" "$TMP/launcher-arm64" "$TMP/launcher-x86_64"
cp "$REPO/packaging/start.sh" "$APP/Contents/Resources/start.sh"
if [ -n "${AGENT_DESK_ENGINE:-}" ]; then
  cp "$AGENT_DESK_ENGINE" "$ENGINE"
else
  for arch in arm64 amd64; do
    (cd "$REPO" && CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags="-s -w -X agent-desk/internal/board.Version=$VERSION" -o "$TMP/$arch" ./cmd/agent-desk)
  done
  lipo -create -output "$ENGINE" "$TMP/arm64" "$TMP/amd64"
fi
chmod 755 "$ENGINE"

node "$REPO/scripts/make-icons.ts" --iconset "$TMP/desk.iconset"
iconutil -c icns -o "$APP/Contents/Resources/desk.icns" "$TMP/desk.iconset"
# Not in the Dock. The engine opens tabs of a terminal, and macOS says that this app does, because it started it.
cat > "$PLIST" << EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleIdentifier</key><string>app.agent-desk</string>
	<key>CFBundleName</key><string>Agent Desk</string>
	<key>CFBundleExecutable</key><string>launcher</string>
	<key>CFBundleIconFile</key><string>desk</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
	<key>CFBundleShortVersionString</key><string>$VERSION</string>
	<key>CFBundleVersion</key><string>$VERSION</string>
	<key>LSMinimumSystemVersion</key><string>13.0</string>
	<key>LSUIElement</key><true/>
	<key>NSHighResolutionCapable</key><true/>
	<key>CFBundleURLTypes</key>
	<array><dict>
		<key>CFBundleURLName</key><string>app.agent-desk</string>
		<key>CFBundleTypeRole</key><string>Viewer</string>
		<key>CFBundleURLSchemes</key><array><string>agent-desk</string></array>
	</dict></array>
	<key>NSAppleEventsUsageDescription</key><string>Agent Desk opens terminal tabs to take you into the Claude sessions, and macOS attributes it to this app because it starts the engine.</string>
</dict>
</plist>
EOF

IDENTITY="${MACOS_SIGN_IDENTITY:-$(security find-identity -v -p codesigning | sed -n 's/.*"\(Developer ID Application: [^"]*\)".*/\1/p' | head -1)}"
if [ -z "$IDENTITY" ] && [ -n "${MACOS_REQUIRE_SIGNING:-}" ]; then
  echo "error: there is no Developer ID Application identity in the keychain" >&2
  exit 1
fi
SIGN=(codesign --force --options runtime --entitlements "$FROM/app.entitlements" --sign "${IDENTITY:--}")
if [ "${IDENTITY:--}" != - ]; then SIGN+=(--timestamp); fi
# The engine first: signing the app does not reach it.
"${SIGN[@]}" --identifier app.agent-desk.engine "$ENGINE"
"${SIGN[@]}" "$APP"
codesign --verify --strict --deep "$APP"

rm -rf "${OUT:?}/$NAME"
mv "$APP" "$OUT/$NAME"
echo "created $OUT/$NAME ($VERSION, signed by: ${IDENTITY:--})"
