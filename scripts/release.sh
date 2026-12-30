#!/bin/sh
# Builds the next release on this Mac and publishes it on GitHub, with its tag. The Release workflow does the same there, and is paused.
#   scripts/release.sh
set -eu
cd "$(dirname "$0")/.."

fail() { echo "Not released: $*" >&2; exit 1; }
[ "$(uname)" = Darwin ] || fail "the app is built on a Mac."
[ -z "$(git status --porcelain)" ] || fail "there are changes with no commit."
git fetch --quiet --tags origin main
[ "$(git rev-parse HEAD)" = "$(git rev-parse FETCH_HEAD)" ] || fail "this is not the main of GitHub."

out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
repo="$(gh repo view --json nameWithOwner --jq .nameWithOwner)"
said="$(GITHUB_REPOSITORY="$repo" node scripts/release.ts --notes "$out/notes.md")"
echo "$said"
VERSION="$(echo "$said" | sed -n 's/^version=//p')"
[ -n "$VERSION" ] || { echo "Nothing to release."; exit 0; }
export VERSION MACOS_SIGN_IDENTITY=- # with no certificate: packaging/install.sh does not need it

go vet ./...
go test ./...
npm run --silent typecheck
npm test --silent > "$out/tests" 2>&1 || { cat "$out/tests"; fail "npm test."; }
packaging/macos/dmg.sh "$out/mac"
packaging/linux/build.sh "$out/linux"

mkdir "$out/all"
mv "$out"/mac/*.dmg "$out"/linux/*.tar.gz "$out/all"
sed "s|__FROM__|https://github.com/$repo/releases/latest/download|" packaging/install.sh > "$out/all/install.sh"
(cd "$out/all" && shasum -a 256 -- * > "$out/SHA256SUMS" && mv "$out/SHA256SUMS" .)
gh release create "v$VERSION" --target "$(git rev-parse HEAD)" --title "Agent Desk $VERSION" --notes-file "$out/notes.md" "$out"/all/*
