#!/bin/sh
# Builds the public repos from this one (decided 29 Nov 2026: fresh repos, one first commit, no
# history) and, with --push, pushes them:
#   github.com/clearlookhq/clearlook   everything except the collector and internal-only files
#   github.com/clearlookhq/collector  the Cloudflare collector (the Deploy to Cloudflare button)
#
#   sh scripts/publish-public.sh            build into $OUT and show what is in each
#   sh scripts/publish-public.sh --push     the same, then push (first time: creates the repos)
#   sh scripts/publish-public.sh --replace  the same, but each public repo becomes this one commit
#                                           (force push; the private repo keeps all the history)
#
# Author: PUBLIC_AUTHOR_NAME / PUBLIC_AUTHOR_EMAIL (decided 29 Nov 2026: the owner's GitHub
# noreply address, so no private address is ever in a public commit).
#
# Never published: internal plans (docs/prd), screenshots of other products (docs/refs), the
# server access runbook, the internal to-do list. Later pushes add one commit on top.
set -eu
ROOT=$(git rev-parse --show-toplevel)
OUT="${OUT:-$(mktemp -d)}"
ORG=clearlookhq
AUTHOR_NAME="${PUBLIC_AUTHOR_NAME:-johntony1}"
AUTHOR_EMAIL="${PUBLIC_AUTHOR_EMAIL:-80322463+johntony1@users.noreply.github.com}"
PRIVATE="docs/prd docs/refs docs/security/server-access.md docs/v0.1-outstanding.md collector"

cd "$ROOT"
[ -z "$(git status --porcelain -- . ':!web/dist' ':!.claude')" ] || { echo "Commit or stash changes first: only committed code is published."; exit 1; }
REV=$(git rev-parse --short HEAD)

build() { # name, then the git archive arguments
  name=$1; shift
  dir="$OUT/$name"
  rm -rf "$dir"; mkdir -p "$dir"
  git archive "$@" | tar -x -C "$dir"
  echo "$dir"
}

APP=$(build clearlook HEAD)
for p in $PRIVATE; do rm -rf "$APP/$p"; done
cp "$APP/deploy/render/render.yaml" "$APP/render.yaml"   # Render's button reads the repo root

COL=$(build collector HEAD:collector)
cp LICENSE "$COL/LICENSE"

for dir in "$APP" "$COL"; do
  name=$(basename "$dir")
  # anything that slipped in: stop rather than publish it (a real key has a body; this script
  # names the patterns, so it is left out of the search)
  hits=$(grep -rIl --exclude=publish-public.sh -E "AGE-SECRET-KEY-1[A-Z0-9]{50}|/Users/orevbajohn|35\.209\.13\.243|13\.61\.97\.1" "$dir" || true)
  pem=$(grep -rIlz --exclude=publish-public.sh -E "PRIVATE KEY-----.[A-Za-z0-9+/=]{60}" "$dir" 2>/dev/null || true)
  if [ -n "$hits$pem" ]; then
    echo "Stopped: $name has a private key, a local path or a server address:"; echo "$hits$pem"; exit 1
  fi
  (
    cd "$dir"
    git init -q -b main
    git add -A
    GIT_AUTHOR_NAME="$AUTHOR_NAME" GIT_AUTHOR_EMAIL="$AUTHOR_EMAIL" GIT_COMMITTER_NAME="$AUTHOR_NAME" GIT_COMMITTER_EMAIL="$AUTHOR_EMAIL" \
      git commit -q -m "Clearlook ($name), from $REV"
    printf '%-10s %5s files  %s\n' "$name" "$(git ls-files | wc -l | tr -d ' ')" "$dir"
  )
done

MODE="${1:-}"
[ "$MODE" = "--push" ] || [ "$MODE" = "--replace" ] || { echo "Built. Run again with --push or --replace to publish."; exit 0; }

if [ "$MODE" = "--replace" ]; then
  for dir in "$APP" "$COL"; do
    name=$(basename "$dir")
    gh repo view "$ORG/$name" >/dev/null 2>&1 || { echo "$ORG/$name does not exist; use --push first."; exit 1; }
    (cd "$dir" && git push -q --force "https://github.com/$ORG/$name.git" main:main)
    echo "Replaced https://github.com/$ORG/$name with one commit"
  done
  exit 0
fi

for dir in "$APP" "$COL"; do
  name=$(basename "$dir")
  if gh repo view "$ORG/$name" >/dev/null 2>&1; then
    # an update: one new commit on top of what is public
    tmp=$(mktemp -d)
    git clone -q "https://github.com/$ORG/$name.git" "$tmp"
    # copy the files only: the built folder has its own .git, which must not replace the clone's
    (cd "$tmp" && git rm -rq . && (cd "$dir" && git archive HEAD) | tar -x -C . && git add -A &&
      GIT_AUTHOR_NAME="$AUTHOR_NAME" GIT_AUTHOR_EMAIL="$AUTHOR_EMAIL" GIT_COMMITTER_NAME="$AUTHOR_NAME" GIT_COMMITTER_EMAIL="$AUTHOR_EMAIL" \
      git commit -q -m "Update from $REV" && git push -q origin main) || echo "$name: nothing new"
  else
    desc="Open source product analytics: web analytics, product analytics, replays, flags, errors, uptime."
    [ "$name" = collector ] && desc="Clearlook's collector: web analytics in your own Cloudflare account."
    gh repo create "$ORG/$name" --public --description "$desc" --source "$dir" --push >/dev/null
  fi
  echo "Published https://github.com/$ORG/$name"
done
