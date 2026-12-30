#!/usr/bin/env bash
# Render the faces from assets/sasek/grimasy.py into 512 px WEBP stickers.
#
#   CHROME=<chromium or chrome-headless-shell> internal/sasek/stickers/render.sh
#
# Needs a Chromium (transparent screenshots) and ImageMagick.
set -euo pipefail
: "${CHROME:?set CHROME to a Chromium binary}"
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
assets=$(cd "$here/../../../assets/sasek" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# grimasy.py writes its sheet to the working directory.
(cd "$tmp" && PYTHONDONTWRITEBYTECODE=1 PYTHONPATH="$assets" python3 - <<'PY'
import sys
sys.argv = ["grimasy.py"]
import grimasy
for state in grimasy.S:
    # The drawing is 360 wide and 400 high; the "zzz" and the tilt need air around it.
    svg = (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="-40 -20 440 440" width="512" height="512">'
           f'{grimasy.char(state, 0)}</svg>')
    open(state + ".html", "w", encoding="utf8").write(f'<!doctype html><style>body{{margin:0}}</style>{svg}')
PY
)
for page in "$tmp"/*.html; do
    state=$(basename "$page" .html)
    "$CHROME" --headless --hide-scrollbars --default-background-color=00000000 --window-size=512,512 \
        --screenshot="$tmp/$state.png" "file://$page" >/dev/null 2>&1
    magick "$tmp/$state.png" -define webp:method=6 -quality 90 "$here/$state.webp"
done
ls -l "$here"/*.webp
