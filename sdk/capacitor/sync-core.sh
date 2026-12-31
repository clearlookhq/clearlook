#!/bin/sh
# Copies what this plugin shares with the other Clearlook SDKs into it, so the npm package ships on
# its own (npm can't reach the rest of sdk/). Run it after changing sdk/android, sdk/ios or the
# link helpers in sdk/react-native/src, then commit both.
#   src/core            the link helpers, the same file as React Native's (long links, Firebase and Branch shapes)
#   android/core        the Android SDK's sources (Kotlin and the NDK crash catcher)
#   ios/Sources         the iOS SDK's sources (Swift and the C crash catcher)
set -eu
here=$(cd "$(dirname "$0")" && pwd)
sdk="$here/.."

rm -rf "$here/src/core"
mkdir -p "$here/src/core"
for f in links stack; do
  { echo "// Copied from sdk/react-native/src/$f.ts by sync-core.sh. Change it there, then run sync-core.sh."; cat "$sdk/react-native/src/$f.ts"; } > "$here/src/core/$f.ts"
done

rm -rf "$here/android/core"
mkdir -p "$here/android/core"
cp -R "$sdk/android/clearlook/src/main/kotlin" "$here/android/core/kotlin"
cp -R "$sdk/android/clearlook/src/main/cpp" "$here/android/core/cpp"

ios="$sdk/ios/Sources"
dst="$here/ios/Sources"
rm -rf "$dst/ClearlookPlugin/Core" "$dst/ClearlookCrashC"
mkdir -p "$dst/ClearlookPlugin/Core" "$dst/ClearlookCrashC/include"
cp "$ios"/Clearlook/*.swift "$dst/ClearlookPlugin/Core/"
cp "$ios/Clearlook/PrivacyInfo.xcprivacy" "$dst/ClearlookPlugin/PrivacyInfo.xcprivacy"
cp "$ios/ClearlookCrashC/clearlook_crash.c" "$ios/ClearlookCrashC/clearlook_core.c" "$dst/ClearlookCrashC/"
cp "$ios/ClearlookCrashC/include/clearlook_crash.h" "$ios/ClearlookCrashC/include/clearlook_core.h" "$ios/ClearlookCrashC/include/ClearlookCrashC.h" "$dst/ClearlookCrashC/include/"
echo "Copied the shared link helpers and the Android and iOS SDKs into $here"
