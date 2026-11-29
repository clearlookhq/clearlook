#!/bin/sh
# Starts or stops the four data services for local development, with
# all data under ./.data (git-ignored). Production uses deploy/compose.
#   scripts/services.sh start | stop | status
set -eu
cd "$(dirname "$0")/.."
DATA="$PWD/.data"
PG=/opt/homebrew/opt/postgresql@17/bin
mkdir -p "$DATA"

start() {
  if [ ! -d "$DATA/postgres" ]; then
    "$PG/initdb" -D "$DATA/postgres" -U "$(whoami)" --auth=trust >/dev/null
  fi
  "$PG/pg_ctl" -D "$DATA/postgres" -l "$DATA/postgres.log" -o "-p 5432 -k /tmp" status >/dev/null 2>&1 ||
    "$PG/pg_ctl" -D "$DATA/postgres" -l "$DATA/postgres.log" -o "-p 5432 -k /tmp" -w start >/dev/null
  "$PG/psql" -h localhost -p 5432 -d postgres -tc "SELECT 1 FROM pg_database WHERE datname='platform'" | grep -q 1 ||
    "$PG/createdb" -h localhost -p 5432 platform
  echo "postgres    :5432"

  mkdir -p "$DATA/valkey"
  /opt/homebrew/opt/valkey/bin/valkey-cli -p 6379 ping >/dev/null 2>&1 ||
    /opt/homebrew/opt/valkey/bin/valkey-server --port 6379 --dir "$DATA/valkey" --appendonly yes \
      --maxmemory-policy noeviction --daemonize yes --logfile "$DATA/valkey.log" >/dev/null
  echo "valkey      :6379"

  if command -v clickhouse >/dev/null 2>&1; then
    mkdir -p "$DATA/clickhouse"
    if ! curl -sf http://localhost:8123/ping >/dev/null; then
      (cd "$DATA/clickhouse" && nohup clickhouse server -- --http_port=8123 --tcp_port=9000 \
        --max_server_memory_usage_to_ram_ratio=0.25 --logger.level=warning --mark_cache_size=268435456 \
        > "$DATA/clickhouse.log" 2>&1 &)
      for _ in $(seq 1 60); do curl -sf http://localhost:8123/ping >/dev/null && break; sleep 0.5; done
    fi
    echo "clickhouse  :8123"
  else
    echo "clickhouse  not installed (brew install --cask clickhouse)"
  fi
}

stop() {
  "$PG/pg_ctl" -D "$DATA/postgres" stop >/dev/null 2>&1 || true
  /opt/homebrew/opt/valkey/bin/valkey-cli -p 6379 shutdown >/dev/null 2>&1 || true
  pkill -f "clickhouse server" >/dev/null 2>&1 || true
  echo stopped
}

status() {
  "$PG/pg_isready" -h localhost -p 5432 >/dev/null && echo "postgres    up" || echo "postgres    down"
  /opt/homebrew/opt/valkey/bin/valkey-cli -p 6379 ping >/dev/null 2>&1 && echo "valkey      up" || echo "valkey      down"
  curl -sf http://localhost:8123/ping >/dev/null && echo "clickhouse  up" || echo "clickhouse  down"
}

"${1:-start}"
