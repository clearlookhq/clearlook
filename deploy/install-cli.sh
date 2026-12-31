#!/bin/sh
# Installs Clearlook's command line, `platform`, on a Mac or Linux computer. No server, no sudo.
#
#   curl -fsSL https://github.com/clearlookhq/clearlook/releases/latest/download/install-cli.sh | sh
#
# Settings: CLEARLOOK_VERSION (default: latest), CLEARLOOK_BIN (default: ~/.local/bin),
# CLEARLOOK_FROM (a folder or address holding the release files, for testing).
# Windows: install-cli.ps1. To run your own server: https://get.clearlook.dev
set -eu
REPO=clearlookhq/clearlook
VERSION="${CLEARLOOK_VERSION:-latest}"
BIN="${CLEARLOOK_BIN:-$HOME/.local/bin}"
fail() { echo "Not installed: $*" >&2; exit 1; }

case "$(uname -s)" in Darwin) OS=darwin ;; Linux) OS=linux ;; *) fail "this script is for Mac and Linux. On Windows use install-cli.ps1." ;; esac
case "$(uname -m)" in x86_64 | amd64) ARCH=amd64 ;; arm64 | aarch64) ARCH=arm64 ;; *) fail "there is no build for $(uname -m)." ;; esac
command -v curl >/dev/null || fail "curl is needed."

if [ "$VERSION" = latest ]; then
  VERSION=$(curl -fsSIL -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest" | sed -n 's#.*/releases/tag/v\{0,1\}\([^/]*\)$#\1#p')
  [ -n "$VERSION" ] || fail "could not find the latest version. Check your connection."
fi
VERSION=${VERSION#v}
FROM="${CLEARLOOK_FROM:-https://github.com/$REPO/releases/download/v$VERSION}"
NAME="clearlook-cli_${VERSION}_${OS}_${ARCH}.tar.gz"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
curl -fsSL "$FROM/$NAME" -o "$TMP/$NAME" || fail "could not download $NAME."
curl -fsSL "$FROM/SHA256SUMS" -o "$TMP/SHA256SUMS" || fail "could not download SHA256SUMS."
grep " $NAME\$" "$TMP/SHA256SUMS" > "$TMP/want" || fail "SHA256SUMS does not list $NAME."
if command -v sha256sum >/dev/null; then (cd "$TMP" && sha256sum -c want >/dev/null 2>&1) || fail "the download does not match its checksum."
else (cd "$TMP" && shasum -a 256 -c want >/dev/null 2>&1) || fail "the download does not match its checksum."; fi
tar -xzf "$TMP/$NAME" -C "$TMP"

mkdir -p "$BIN"
mv -f "$TMP/platform" "$BIN/platform"
chmod 755 "$BIN/platform"
"$BIN/platform" version >/dev/null || fail "$BIN/platform does not start on this computer."
echo "Installed platform $VERSION in $BIN"
case ":$PATH:" in
  *":$BIN:"*) echo "Next: platform login" ;;
  *)
    rc="$HOME/.profile"; case "${SHELL:-}" in */zsh) rc="$HOME/.zshrc" ;; */bash) [ "$OS" = darwin ] && rc="$HOME/.bash_profile" || rc="$HOME/.bashrc" ;; esac
    echo "Your terminal doesn't look in $BIN yet. Run this once, then open a new terminal:"
    echo "  echo 'export PATH=\"$BIN:\$PATH\"' >> $rc"
    echo "Next: platform login" ;;
esac
