#!/bin/sh
# Builds each public SDK repo from this folder (a fresh snapshot, no history) and pushes it to
# github.com/clearlookhq/<repo>. Usage: sdk/export.sh [repo ...]   (all of them when none are named)
# Build output, caches and local paths are left out; repo-kit/<repo> adds the README and workflows.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
work=${TMPDIR:-/tmp}/clearlook-export
all="clearlook-android clearlook-ios clearlook-flutter clearlook-react-native clearlook-capacitor clearlook-unity clearlook-mobile-spec links-guard"
src() {
  case $1 in
    clearlook-android) echo android ;; clearlook-ios) echo ios ;; clearlook-flutter) echo flutter ;;
    clearlook-react-native) echo react-native ;; clearlook-mobile-spec) echo spec ;; links-guard) echo links-guard ;;
    clearlook-capacitor) echo capacitor ;; clearlook-unity) echo unity ;;
  esac
}
for repo in ${*:-$all}; do
  d="$work/$repo"
  rm -rf "$d"
  # an existing repo keeps its history: clone it and replace the files; a new one starts empty
  if [ "${DRY:-0}" != 1 ] && git clone -q "https://github.com/clearlookhq/$repo.git" "$d" 2>/dev/null; then
    find "$d" -mindepth 1 -maxdepth 1 ! -name .git -exec rm -rf {} +
  else
    mkdir -p "$d"; (cd "$d" && git init -q -b main && git remote add origin "https://github.com/clearlookhq/$repo.git")
  fi
  extra=""
  [ "$repo" = clearlook-react-native ] && extra="--exclude /lib/"
  [ "$repo" = clearlook-capacitor ] && extra="--exclude /dist/"
  rsync -a $extra --exclude build/ --exclude .gradle/ --exclude .cxx/ --exclude local.properties --exclude .dart_tool/ \
    --exclude .build/ --exclude .swiftpm/ --exclude DerivedData/ --exclude xcuserdata/ --exclude node_modules/ \
    --exclude pubspec.lock --exclude '.flutter-plugins*' --exclude '*.iml' --exclude .idea/ "$here/$(src "$repo")/" "$d/"
  [ -d "$here/repo-kit/$repo" ] && rsync -a "$here/repo-kit/$repo/" "$d/"
  # Unity ships LICENSE.md (with its .meta file): a second LICENSE without one would warn in Unity
  [ -f "$d/LICENSE" ] || [ -f "$d/LICENSE.md" ] || cp "$here/flutter/LICENSE" "$d/LICENSE"
  if [ "$repo" = clearlook-android ]; then
    # the React Native bridge is built in its own repo
    sed -i '' '/rn-bridge/d;/compiles the React Native bridge/d' "$d/settings.gradle.kts"
  fi
  if grep -rqE 'pk_live_[A-Za-z0-9]{12,}|cl_up_[a-f0-9]{8,}|/Users/' "$d"; then echo "refusing: a key or a local path in $repo"; exit 1; fi
  (cd "$d" && git add -A && if git diff --cached --quiet; then echo "$repo: no changes"; else
    git commit -q -m "${MESSAGE:-Clearlook ${repo#clearlook-} from the platform repo}" && if [ "${DRY:-0}" = 1 ]; then echo "built $repo in $d (not pushed)"; else git push -q origin main && echo "pushed $repo"; fi; fi)
done
