#!/bin/sh
# Writes a .meta file for every file and folder of the package that has none. Unity ignores files
# without one in a package, and the plugin files' metas say which platform builds them (Java:
# Android, Swift/C under Plugins/iOS: iOS). GUIDs come from the path, so running it again changes
# nothing. Folders ending in ~ (like this one) are not part of the package.
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
cd "$here"

guid() { printf 'com.clearlook.links/%s' "$1" | md5 -q 2>/dev/null || printf 'com.clearlook.links/%s' "$1" | md5sum | cut -c1-32; }

plugin() { # $1 = the platform block
  cat <<META
PluginImporter:
  externalObjects: {}
  serializedVersion: 2
  iconMap: {}
  executionOrder: {}
  defineConstraints: []
  isPreloaded: 0
  isOverridable: 0
  isExplicitlyReferenced: 0
  validateReferences: 1
  platformData:
  - first:
      Any: 
    second:
      enabled: 0
      settings: {}
  - first:
      Editor: Editor
    second:
      enabled: 0
      settings:
        DefaultValueInitialized: true
$1
  userData: 
  assetBundleName: 
  assetBundleVariant: 
META
}

ios='  - first:
      iPhone: iOS
    second:
      enabled: 1
      settings:
        AddToEmbeddedBinaries: false'
android='  - first:
      Android: Android
    second:
      enabled: 1
      settings: {}'

simple() { # $1 = importer
  cat <<META
$1:
  externalObjects: {}
  userData: 
  assetBundleName: 
  assetBundleVariant: 
META
}

find . -mindepth 1 \( -name '*~' -prune \) -o \( -name '.*' -prune \) -o -print | sed 's#^\./##' | while read -r p; do
  case "$p" in *.meta) continue ;; esac
  m="$p.meta"
  [ -f "$m" ] && continue
  {
    echo "fileFormatVersion: 2"
    echo "guid: $(guid "$p")"
    if [ -d "$p" ]; then
      echo "folderAsset: yes"
      simple DefaultImporter
    else
      case "$p" in
        *.cs) printf 'MonoImporter:\n  externalObjects: {}\n  serializedVersion: 2\n  defaultReferences: []\n  executionOrder: 0\n  icon: {instanceID: 0}\n  userData: \n  assetBundleName: \n  assetBundleVariant: \n' ;;
        *.asmdef) simple AssemblyDefinitionImporter ;;
        Plugins/Android/*.java) plugin "$android" ;;
        Plugins/iOS/*.swift|Plugins/iOS/*.c|Plugins/iOS/*.h|Plugins/iOS/*.m|Plugins/iOS/*.mm) plugin "$ios" ;;
        *.md|*.json|*.xml|*.txt) simple TextScriptImporter ;;
        *) simple DefaultImporter ;;
      esac
    fi
  } > "$m"
  echo "wrote $m"
done
