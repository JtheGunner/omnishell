#!/bin/sh
# Records the demo and renders it. Runs inside the container started by
# record.sh, which copies /demo/out to the host only if this script succeeds.
set -eu

export DEMO_COLS=80 DEMO_ROWS=24
min_seconds=15
max_seconds=20
cast=/demo/out/omnishell-demo.cast
svg=/demo/out/omnishell-demo.svg

mkdir -p /demo/out
# omnishell asks apk whether fzf is available, which needs a package index.
apk update --quiet

# asciinema does not pass on the exit status of the recorded command, so the
# driver's success is recorded in a file.
asciinema rec --quiet --idle-time-limit 2 --cols "$DEMO_COLS" --rows "$DEMO_ROWS" \
    --command 'expect -f /demo/driver.exp && touch /tmp/driver-ok' "$cast"
if [ ! -e /tmp/driver-ok ]; then
    echo "demo session failed: $(cat /tmp/driver-error 2>/dev/null || echo 'unknown error')" >&2
    exit 1
fi

tail -n 1 "$cast" | awk -F '[[,]' -v min="$min_seconds" -v max="$max_seconds" '
    { printf "cast length: %.1f s\n", $2; if ($2 < min || $2 > max) exit 1 }
' || {
    echo "the cast must last $min_seconds to $max_seconds seconds; run the script again or adjust the pauses in driver.exp" >&2
    exit 1
}

svg-term --in "$cast" --out "$svg" --window
test -s "$svg" || {
    echo "svg-term wrote no SVG" >&2
    exit 1
}
