#!/bin/sh
# Runs the benchmark end to end on one machine (used by .github/workflows/bench.yml; works on any Linux):
# a fresh server, an owner made through the setup link, a 1M burst, then steady load with questions
# at each event store budget. Results: $OUT/*.json and a table in $OUT/summary.md.
#   EVENTS=1000000 BUDGETS="128 256" OUT=bench-out bench/run.sh ./platform
set -eu
BIN=${1:-./platform}
EVENTS=${EVENTS:-1000000}
BUDGETS=${BUDGETS:-"64 128"}
STEADY=${STEADY:-3m}
OUT=${OUT:-bench-out}
DATA=$(mktemp -d)
mkdir -p "$OUT"
PORT=8310

start() { # $1 duck memory
  "$BIN" serve --addr=127.0.0.1:$PORT --base-url=http://localhost:$PORT --geo-header=X-Country \
    --data-dir="$DATA" --duck-memory="$1" > "$OUT/server-$1.log" 2>&1 &
  PID=$!
  i=0; until "$BIN" health --addr=127.0.0.1:$PORT >/dev/null 2>&1; do i=$((i+1)); [ $i -lt 60 ] || { cat "$OUT/server-$1.log"; exit 1; }; sleep 0.5; done
}
stop() { kill "$PID"; wait "$PID" 2>/dev/null || true; }

start 256
TOKEN=$(grep -o 'setup=[A-Za-z0-9_-]*' "$OUT/server-256.log" | head -n1 | cut -d= -f2)
RES=$(curl -fsS -c "$DATA/jar" -H 'Content-Type: application/json' \
  -d "{\"org\":\"Bench\",\"project\":\"bench.test\",\"timezone\":\"UTC\",\"email\":\"bench@example.test\",\"name\":\"Bench\",\"password\":\"bench-password-$(date +%s)\",\"setup_token\":\"$TOKEN\"}" \
  http://127.0.0.1:$PORT/api/setup)
KEY=$(printf '%s' "$RES" | sed -n 's/.*"writeKey":"\([^"]*\)".*/\1/p')
SESSION=$(awk '$6=="pp_session"{print $7}' "$DATA/jar")
B="go run ./bench -url http://127.0.0.1:$PORT -key $KEY -session $SESSION"

echo "## burst: $EVENTS events" | tee "$OUT/summary.md"
$B -pid "$PID" -events "$EVENTS" -workers 4 -runs 10 -idle 10s > "$OUT/burst.json" 2> "$OUT/burst.txt"
cat "$OUT/burst.txt" | tee -a "$OUT/summary.md"
stop
echo "events store on disk: $(du -sh "$DATA/events" | cut -f1)" | tee -a "$OUT/summary.md"

for m in $BUDGETS; do
  start "$m"
  printf '\n## steady 100 events/s for %s, then questions (--duck-memory %s)\n' "$STEADY" "$m" | tee -a "$OUT/summary.md"
  $B -pid "$PID" -rate 100 -for "$STEADY" -workers 1 -batch 20 -runs 10 -idle 30s -seed 7 > "$OUT/steady-$m.json" 2> "$OUT/steady-$m.txt"
  cat "$OUT/steady-$m.txt" | tee -a "$OUT/summary.md"
  stop
done
printf '\n%s, %s CPUs, %s\n' "$(uname -sm)" "$(nproc 2>/dev/null || sysctl -n hw.ncpu)" "$("$BIN" version | head -n1)" | tee -a "$OUT/summary.md"
rm -rf "$DATA"
