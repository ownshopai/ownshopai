#!/bin/sh
# Write dist/update.json, the update manifest the app reads (ownshop update, Settings > Updates), from the
# installers in dist/. Does NOT upload anything: the owner uploads dist/update.json LAST, after the three
# installers are in R2, because uploading it is what tells every shop an update exists.
#   url:  https://downloads.deemwar.com/ownshopai/update.json  (same host as the installers)
# VERSION and NOTES come from the environment (task package sets VERSION); NOTES defaults to docs/RELEASE-NOTES.txt if present.
set -eu
cd "$(dirname "$0")/.."
VERSION=${VERSION:?VERSION is not set}
BASE=${DOWNLOAD_BASE:-https://downloads.deemwar.com/ownshopai}
NOTES=${NOTES:-$(cat docs/RELEASE-NOTES.txt 2>/dev/null || true)}
sum() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }
entry() { # key file
  test -f "dist/$2" || { echo "dist/$2 missing" >&2; exit 1; }
  printf '"%s":{"url":"%s/%s","sha256":"%s"}' "$1" "$BASE" "$2" "$(sum "dist/$2")"
}
NOTES_JSON=$(printf '%s' "$NOTES" | sed 's/\\/\\\\/g; s/"/\\"/g' | tr '\n' ' ')
FILES="$(entry windows-amd64 ownshop-setup-windows-amd64.exe),$(entry windows-arm64 ownshop-setup-windows-arm64.exe),$(entry macos-arm64 ownshop-macos-arm64.dmg)"
# Android (scripts/android-build.sh): the engine the app swaps in without a reinstall, when this version has one
FILEV=$(printf %s "$VERSION" | tr '+' '-')
if [ -f "dist/android/libownshop-$FILEV.so" ]; then
  FILES="$FILES,$(entry android-arm64-engine "android/libownshop-$FILEV.so" | sed 's/}$//'),\"version\":\"$VERSION\"}"
fi
printf '{"version":"%s","notes":"%s","files":{%s}}\n' "$VERSION" "$NOTES_JSON" "$FILES" > dist/update.json
cat dist/update.json
echo "wrote dist/update.json (not uploaded). Upload the installers first, then update.json, to $BASE/"
