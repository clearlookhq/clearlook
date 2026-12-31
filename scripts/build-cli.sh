#!/bin/sh
# Builds the command line for every computer into $1 (default dist-cli). VERSION and COMMIT are stamped in.
set -eu
out="${1:-dist-cli}"; v="${VERSION:-0.1.0-dev}"; v="${v#v}"
c="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo unknown)}"
mkdir -p "$out"; out=$(cd "$out" && pwd)
for t in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
  os=${t%/*}; arch=${t#*/}; tmp=$(mktemp -d); exe=platform; [ "$os" = windows ] && exe=platform.exe
  GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.version=$v -X main.commit=$c -X main.built=$(date -u +%Y-%m-%dT%H:%M:%SZ)" -o "$tmp/$exe" ./cmd/clearlook-cli
  cp LICENSE "$tmp/"
  if [ "$os" = windows ]; then (cd "$tmp" && zip -q "$out/clearlook-cli_${v}_${os}_${arch}.zip" "$exe" LICENSE)
  else tar -C "$tmp" -czf "$out/clearlook-cli_${v}_${os}_${arch}.tar.gz" "$exe" LICENSE; fi
  rm -rf "$tmp"
done
ls -la "$out"
