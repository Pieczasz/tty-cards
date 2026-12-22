#!/usr/bin/env bash
# Renders every TUI screen in every state, both themes and four terminal sizes, to PNGs
# plus an index.html contact sheet. Needs go, freeze (charm.sh) and google-chrome.
#
#   scripts/tui-gallery.sh [OUT_DIR] [PATTERN]
#
# OUT_DIR defaults to bin/tui-gallery. PATTERN filters frames by path (grep -E), e.g. 'poker|uno'.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
OUT=$(mkdir -p "${1:-$ROOT/bin/tui-gallery}" && cd "${1:-$ROOT/bin/tui-gallery}" && pwd)
PATTERN=${2:-.}
FREEZE=${FREEZE:-freeze}
CHROME=${CHROME:-google-chrome}
JOBS=${JOBS:-$(nproc)}

for tool in go "$FREEZE" "$CHROME"; do
	command -v "$tool" >/dev/null || { echo "missing $tool (set FREEZE or CHROME to its path)" >&2; exit 1; }
done

rm -rf "$OUT/frames" "$OUT/png"
mkdir -p "$OUT/frames" "$OUT/png"
(cd "$ROOT" && TUI_GALLERY_DIR="$OUT/frames" go test ./internal/tui/... -run '^TestGallery$' -count=1) ||
	echo "some gallery tests failed (above): rendering the frames they wrote" >&2

shoot() {
	local ansi=$1 rel png svg html bg profile
	rel=${ansi#"$OUT/frames/"}
	png="$OUT/png/${rel%.ansi}.png"
	svg="${png%.png}.svg"
	html="${png%.png}.html"
	mkdir -p "$(dirname "$png")"
	bg='#1E1E1E'
	[[ $rel == */light-* ]] && bg='#FFFFFF'
	sed 's/\x1b\[49m/\x1b[0m/g' "$ansi" >"${png%.png}.ansi"
	for _ in 1 2 3; do
		timeout 30 "$FREEZE" "${png%.png}.ansi" -o "$svg" --language ansi --padding 16 --margin 0 \
			--border.radius 0 --font.size 14 --font.ligatures=false --line-height 1.0 --background "$bg" >/dev/null 2>&1 && break
	done
	[[ -s $svg ]] || { echo "freeze failed: $rel" >&2; return 0; }
	fg='#C4C4C4'
	[[ $bg == '#FFFFFF' ]] && fg='#1A1A1A'
	sed -i -E "s/(<g font-family=[^>]* fill=\")#[0-9A-Fa-f]{6}\"/\1$fg\"/" "$svg"
	read -r w h < <(grep -o '<svg width="[0-9.]*" height="[0-9.]*"' "$svg" | head -1 |
		sed -E 's/.*width="([0-9.]+)" height="([0-9.]+)"/\1 \2/' | awk '{printf "%d %d\n", $1+0.99, $2+0.99}')
	printf '<html><body style="margin:0;background:%s"><img src="%s" style="display:block"></body></html>' \
		"$bg" "$(basename "$svg")" >"$html"
	profile=$(mktemp -d)
	timeout 60 "$CHROME" --headless=new --no-sandbox --disable-gpu --hide-scrollbars --user-data-dir="$profile" \
		--force-device-scale-factor=1 --window-size="$w,$h" --screenshot="$png" "file://$html" >/dev/null 2>&1 || true
	rm -rf "$profile" "$html" "${png%.png}.ansi"
	[[ -s $png ]] || echo "chrome failed: $rel" >&2
}
export -f shoot
export OUT FREEZE CHROME

# shellcheck disable=SC2016 # the inner bash expands $1
find "$OUT/frames" -name '*.ansi' | grep -E "$PATTERN" | sort | xargs -P "$JOBS" -I{} bash -c 'shoot "$1"' _ {}

{
	echo '<!doctype html><meta charset="utf-8"><title>tty-cards TUI gallery</title>'
	echo '<style>body{font:14px system-ui;background:#2a2a2a;color:#eee;margin:24px}h2{margin:40px 0 8px}'
	echo 'h3{margin:24px 0 8px;font-weight:500;color:#ccc}.row{display:flex;gap:12px;flex-wrap:wrap;align-items:flex-start}'
	echo 'figure{margin:0}figcaption{color:#999;font-size:12px}img{display:block;max-width:420px;border:1px solid #444}</style>'
	echo '<h1>tty-cards TUI gallery</h1>'
	for group in $(cd "$OUT/png" && find . -mindepth 1 -maxdepth 1 -type d | sed 's|^\./||' | sort); do
		echo "<h2 id=\"$group\">$group</h2>"
		for state in $(cd "$OUT/png/$group" && find . -mindepth 1 -maxdepth 1 -type d | sed 's|^\./||' | sort); do
			echo "<h3>$state</h3><div class=\"row\">"
			for png in $(find "$OUT/png/$group/$state" -name '*.png' -printf '%f\n' | sort -t- -k1,1 -k2,2V); do
				echo "<figure><a href=\"png/$group/$state/$png\"><img loading=\"lazy\" src=\"png/$group/$state/$png\"></a><figcaption>${png%.png}</figcaption></figure>"
			done
			echo '</div>'
		done
	done
} >"$OUT/index.html"

echo "$(find "$OUT/png" -name '*.png' | wc -l) screens: $OUT/index.html"
