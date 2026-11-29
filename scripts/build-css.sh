#!/bin/sh
# Builds web/style.css (the owner page, the web chat and the public chat all use it) from
# css/app.css with the Tailwind CSS standalone CLI and daisyUI. No node: the CLI is one binary.
# Both are MIT licensed and downloaded once, pinned, into third_party/css/ (not committed).
# The generated web/style.css is committed, so a plain go build needs none of this.
#   sh scripts/build-css.sh          build once (minified)
#   sh scripts/build-css.sh --watch  rebuild on every template change
set -eu
TW_VERSION=${TW_VERSION:-v4.3.5}
DAISY_VERSION=${DAISY_VERSION:-v5.8.3}
cd "$(dirname "$0")/.."
dir=third_party/css
mkdir -p "$dir"
case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) asset=tailwindcss-macos-arm64 ;;
  Darwin-x86_64) asset=tailwindcss-macos-x64 ;;
  Linux-aarch64|Linux-arm64) asset=tailwindcss-linux-arm64 ;;
  Linux-x86_64) asset=tailwindcss-linux-x64 ;;
  MINGW*|MSYS*|CYGWIN*) asset=tailwindcss-windows-x64.exe ;;
  *) echo "no Tailwind CLI for $(uname -s)-$(uname -m)" >&2; exit 1 ;;
esac
tw=$dir/tailwindcss-$TW_VERSION
if [ ! -x "$tw" ]; then
  curl -fsSL -o "$tw" "https://github.com/tailwindlabs/tailwindcss/releases/download/$TW_VERSION/$asset"
  chmod +x "$tw"
fi
for f in daisyui.mjs daisyui-theme.mjs; do
  if [ ! -f "$dir/$DAISY_VERSION-$f" ]; then
    curl -fsSL -o "$dir/$DAISY_VERSION-$f" "https://github.com/saadeghi/daisyui/releases/download/$DAISY_VERSION/$f"
  fi
  cp "$dir/$DAISY_VERSION-$f" "css/$f.local"
done
# app.css loads ./daisyui.mjs.local next to it; the copies are gitignored
if [ "${1:-}" = "--watch" ]; then
  exec "$tw" -i css/app.css -o web/style.css --watch
fi
"$tw" -i css/app.css -o web/style.css --minify
echo "web/style.css: $(wc -c < web/style.css | tr -d ' ') bytes"
