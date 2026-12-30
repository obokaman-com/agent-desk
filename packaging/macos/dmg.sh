#!/usr/bin/env bash
# Makes the DMG that installs the app, made anew: packaging/macos/dmg.sh [folder]   (without one, build/)
# Signed as the app (see app.sh). Apple notarizes it with what `xcrun notarytool store-credentials` kept in the keychain, if its name is in
# APPLE_KEYCHAIN_PROFILE, or with a key of App Store Connect in APPLE_API_KEY_PATH, APPLE_API_KEY_ID and APPLE_API_ISSUER_ID. Without
# either, another Mac refuses to open what it has downloaded.
set -euo pipefail

FROM="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
OUT="${1:-$(cd "$FROM/../.." && pwd)/build}"
export VERSION="${VERSION:-$(cat "$FROM/../version")}"
"$FROM/app.sh" "$OUT"
APP="$OUT/Agent Desk.app"
DMG="$OUT/Agent-Desk-$VERSION.dmg"
TMP="$(mktemp -d "$OUT/.dmg.XXXXXX")"
DEVICE=""
trap 'if [ -n "$DEVICE" ]; then hdiutil detach -quiet -force "$DEVICE" || true; fi; rm -rf "$TMP"' EXIT

mkdir -p "$TMP/all/.background"
swift "$FROM/dmg-window.swift" "$FROM/../../web/mascot" "v$VERSION" "$TMP/all/.background/window.tiff" "$TMP/volume.iconset"
ditto "$APP" "$TMP/all/Agent Desk.app"
ln -s /Applications "$TMP/all/Applications"
hdiutil create -quiet -srcfolder "$TMP/all" -volname "Agent Desk Installer" -fs HFS+ -format UDRW "$TMP/open.dmg"
MOUNTED="$(hdiutil attach -readwrite -noverify -noautoopen "$TMP/open.dmg" 2> /dev/null)"
DEVICE="$(sed -n 's/^\(\/dev\/disk[0-9]*\)[[:space:]].*/\1/p' <<< "$MOUNTED" | head -1)"
VOLUME="$(sed -n 's/.*\(\/Volumes\/.*\)/\1/p' <<< "$MOUNTED")" # with a number, if there is another one open
# How the window looks is only the Finder's to write, in the .DS_Store of the volume: the first time, macOS asks whether this may tell it to.
osascript "$FROM/dmg-window.applescript" "$VOLUME" > /dev/null
for _ in $(seq 20); do if [ -s "$VOLUME/.DS_Store" ]; then break; fi; sleep 0.5; done
if [ ! -s "$VOLUME/.DS_Store" ]; then
  echo "warning: the Finder has not kept how the window looks: it opens as any other one" >&2
fi
# The icon of the volume, and the mark that says that it has one. Once the Finder is done, which takes them off.
iconutil -c icns -o "$VOLUME/.VolumeIcon.icns" "$TMP/volume.iconset"
xattr -wx com.apple.FinderInfo "0000000000000000040000000000000000000000000000000000000000000000" "$VOLUME"
rm -rf "$VOLUME/.fseventsd" "$VOLUME/.Trashes"
sync
hdiutil detach -quiet "$DEVICE"
DEVICE=""
hdiutil convert -quiet "$TMP/open.dmg" -format UDZO -o "$TMP/desk.dmg"

IDENTITY="$(codesign -dvv "$APP" 2>&1 | sed -n 's/^Authority=\(Developer ID Application: .*\)$/\1/p' | head -1)"
if [ -n "$IDENTITY" ]; then
  codesign --force --timestamp --sign "$IDENTITY" "$TMP/desk.dmg"
  WHO=()
  if [ -n "${APPLE_KEYCHAIN_PROFILE:-}" ]; then
    WHO=(--keychain-profile "$APPLE_KEYCHAIN_PROFILE")
  elif [ -n "${APPLE_API_KEY_PATH:-}" ] && [ -n "${APPLE_API_KEY_ID:-}" ] && [ -n "${APPLE_API_ISSUER_ID:-}" ]; then
    WHO=(--key "$APPLE_API_KEY_PATH" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER_ID")
  fi
  if [ ${#WHO[@]} -gt 0 ]; then
    echo "Apple is notarizing it, a few minutes..."
    xcrun notarytool submit "$TMP/desk.dmg" --wait --timeout 30m "${WHO[@]}"
    xcrun stapler staple "$TMP/desk.dmg"
    spctl --assess --type open --context context:primary-signature --verbose=2 "$TMP/desk.dmg"
  elif [ -n "${MACOS_REQUIRE_SIGNING:-}" ]; then
    echo "error: there is nothing to notarize it with" >&2
    exit 1
  else
    echo "not notarized: APPLE_KEYCHAIN_PROFILE is not set, nor a key of App Store Connect"
  fi
fi
mv -f "$TMP/desk.dmg" "$DMG"
echo "created $DMG"
