#!/bin/sh
# Installs the platform on a Linux server (PRD 19.1): one binary, one systemd service, one data folder.
#
#   curl -fsSL https://get.clearlook.dev | sudo sh
#   curl -fsSL .../install.sh | sudo PLATFORM_DOMAIN=stats.example.com sh     # HTTPS from the start
#
# What it does, and nothing else:
#   1. downloads the release for this machine (amd64 or arm64) and checks it against SHA256SUMS
#   2. puts the binary at /usr/local/bin/platform and makes a "platform" system user
#   3. writes /etc/systemd/system/platform.service (data in /var/lib/platform; may bind 80 and 443)
#   4. starts it and prints the one-time setup link
#
# Settings: PLATFORM_VERSION (default: latest), PLATFORM_DOMAIN, PLATFORM_REPO, GITHUB_TOKEN (private repos),
#           PLATFORM_BINARY (a binary already on this machine: skips the download, e.g. one built here).
set -eu

REPO="${PLATFORM_REPO:-clearlookhq/clearlook}"
VERSION="${PLATFORM_VERSION:-latest}"
DOMAIN="${PLATFORM_DOMAIN:-}"
BIN=/usr/local/bin/platform
DATA=/var/lib/platform

say() { printf '  %s\n' "$*"; }
fail() { printf '\n  %s\n\n' "$*" >&2; exit 1; }

# --help: say what it would do and stop, on any machine, without touching anything
# (curl -fsSL https://get.clearlook.dev | sh -s -- --help)
case "${1:-}" in
  -h | --help)
    cat <<HELP

  Clearlook installer

  Installs Clearlook on a Linux server with systemd: one binary, one service, one data folder.

    curl -fsSL https://get.clearlook.dev | sudo sh
    curl -fsSL https://get.clearlook.dev | sudo PLATFORM_DOMAIN=stats.example.com sh

  Settings (environment): PLATFORM_VERSION (now: $VERSION), PLATFORM_DOMAIN, PLATFORM_REPO (now: $REPO),
  PLATFORM_BINARY (a binary already on this machine).
  Releases: https://github.com/$REPO/releases

HELP
    exit 0 ;;
esac

[ "$(uname -s)" = Linux ] || fail "This installer is for Linux. On a Mac or Windows, use Docker: docker compose up -d"
[ "$(id -u)" = 0 ] || fail "Run it as root: curl -fsSL .../install.sh | sudo sh"
command -v systemctl >/dev/null 2>&1 || fail "systemd was not found. Run the binary yourself: platform serve --data-dir $DATA"
case "$(uname -m)" in
  x86_64 | amd64) ARCH=amd64 ;;
  aarch64 | arm64) ARCH=arm64 ;;
  *) fail "This machine is $(uname -m); releases exist for amd64 and arm64." ;;
esac
command -v curl >/dev/null 2>&1 || fail "curl is needed."
command -v sha256sum >/dev/null 2>&1 || fail "sha256sum is needed (coreutils)."

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

if [ -n "${PLATFORM_BINARY:-}" ]; then
  [ -x "$PLATFORM_BINARY" ] || fail "PLATFORM_BINARY=$PLATFORM_BINARY is not an executable file."
  say "Installing the local binary $PLATFORM_BINARY for linux/$ARCH"
  cp "$PLATFORM_BINARY" "$TMP/platform"
else
auth=""
[ -n "${GITHUB_TOKEN:-}" ] && auth="Authorization: Bearer $GITHUB_TOKEN"
api() { curl -fsSL ${auth:+-H "$auth"} -H "Accept: application/vnd.github+json" "$@"; }

if [ "$VERSION" = latest ]; then
  if [ -n "$auth" ]; then
    VERSION=$(api "https://api.github.com/repos/$REPO/releases/latest" | sed -n 's/.*"tag_name": *"v\{0,1\}\([^"]*\)".*/\1/p' | head -n1)
  else
    # the releases page redirects to the newest tag; unlike the API it has no hourly limit, which
    # shared addresses (CI runners, cloud NAT) run out of
    VERSION=$(curl -fsSIL -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest" | sed -n 's#.*/releases/tag/v\{0,1\}\([^/]*\)$#\1#p')
  fi
  [ -n "$VERSION" ] || fail "Could not find the latest release of $REPO."
fi
VERSION=${VERSION#v}
NAME="platform_${VERSION}_linux_${ARCH}.tar.gz"
say "Installing platform $VERSION for linux/$ARCH"
# release assets: through the API when a token is given (private repos), else the public URL
fetch() {
  if [ -n "$auth" ]; then
    id=$(api "https://api.github.com/repos/$REPO/releases/tags/v$VERSION" | tr ',' '\n' | grep -B3 "\"name\": *\"$1\"" | sed -n 's/.*"id": *\([0-9]*\).*/\1/p' | tail -n1)
    [ -n "$id" ] || fail "The release v$VERSION has no $1."
    curl -fsSL -H "$auth" -H "Accept: application/octet-stream" "https://api.github.com/repos/$REPO/releases/assets/$id" -o "$TMP/$1"
  else
    curl -fsSL "https://github.com/$REPO/releases/download/v$VERSION/$1" -o "$TMP/$1"
  fi
}
fetch "$NAME"
fetch SHA256SUMS
(cd "$TMP" && grep " $NAME\$" SHA256SUMS | sha256sum -c - >/dev/null) || fail "The download does not match SHA256SUMS. Nothing was installed."
tar -xzf "$TMP/$NAME" -C "$TMP"
fi

id platform >/dev/null 2>&1 || useradd --system --home-dir "$DATA" --shell /usr/sbin/nologin platform
install -d -o platform -g platform -m 0750 "$DATA"
was_running=0
systemctl is-active --quiet platform 2>/dev/null && was_running=1
install -m 0755 "$TMP/platform" "$BIN"

ARGS="serve --data-dir=$DATA"
if [ -n "$DOMAIN" ]; then ARGS="$ARGS --domain=$DOMAIN"; fi
cat > /etc/systemd/system/platform.service <<UNIT
[Unit]
Description=Platform (analytics, uptime, status pages, errors, short links)
After=network-online.target
Wants=network-online.target

[Service]
User=platform
Group=platform
# settings, one NAME=value a line; secrets (passwords, client secrets, storage keys,
# PLATFORM_MASTER_KEY_FILE) in secrets.env; both root-only, read by systemd before the service starts
EnvironmentFile=-/etc/platform/env
EnvironmentFile=-/etc/platform/secrets.env
ExecStart=$BIN $ARGS
Restart=on-failure
RestartSec=3
# ports 80 and 443 for built-in HTTPS, without running as root
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=$DATA
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
UNIT

systemctl daemon-reload
systemctl enable --quiet platform
started=$(date '+%Y-%m-%d %H:%M:%S')
if [ "$was_running" = 1 ]; then systemctl restart platform; else systemctl start platform; fi

# the setup link is printed at the start of an install nobody has set up yet; read only this
# start's lines, so an upgrade never shows an old (maybe used) link
link=""
i=0
while [ $i -lt 20 ] && [ -z "$link" ]; do
  sleep 1
  link=$(journalctl -u platform --no-pager --since "$started" 2>/dev/null | grep -o 'http[s]*://[^ ]*?setup=[A-Za-z0-9_-]*' | tail -n1 || true)
  i=$((i + 1))
done
echo
say "Installed. Data: $DATA. Logs: journalctl -u platform -f"
if [ -n "$link" ]; then
  # the address people reach: most cloud servers only see a private one on their own network card
  # (Google Cloud, AWS, DigitalOcean), so ask Cloudflare's trace page which address we come from
  ip=$(curl -fsS --max-time 4 https://1.1.1.1/cdn-cgi/trace 2>/dev/null | sed -n 's/^ip=//p' || true)
  case "$ip" in *:*) ip="[$ip]" ;; esac
  [ -n "$ip" ] || ip=$(hostname -I 2>/dev/null | awk '{print $1}')
  [ -z "$DOMAIN" ] && [ -n "$ip" ] && link=$(printf '%s' "$link" | sed "s#//localhost#//$ip#")
  say "Finish setup in your browser (the link works once, for 24 hours):"
  say "$link"
  [ -z "$DOMAIN" ] && say "If it does not open, let port 8000 through this server's firewall, or install with PLATFORM_DOMAIN for HTTPS."
elif [ "$was_running" = 1 ]; then
  say "Updated and restarted."
else
  say "Make a setup link with: sudo -u platform $BIN setup-link --data-dir=$DATA"
fi
echo
