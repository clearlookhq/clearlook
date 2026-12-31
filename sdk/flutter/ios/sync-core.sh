#!/bin/sh
# Copies the Clearlook iOS SDK (sdk/ios) into this plugin, so the Flutter package ships on its own
# (pub.dev has no access to sdk/ios). Run it after changing sdk/ios, then commit both.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
core="$here/../../ios/Sources"
dst="$here/clearlook/Sources"
rm -rf "$dst/clearlook/Core" "$dst/ClearlookCrashC"
mkdir -p "$dst/clearlook/Core" "$dst/ClearlookCrashC/include"
cp "$core"/Clearlook/*.swift "$dst/clearlook/Core/"
cp "$core/Clearlook/PrivacyInfo.xcprivacy" "$dst/clearlook/PrivacyInfo.xcprivacy"
cp "$core/ClearlookCrashC/clearlook_crash.c" "$dst/ClearlookCrashC/"
cp "$core/ClearlookCrashC/clearlook_core.c" "$dst/ClearlookCrashC/"
cp "$core/ClearlookCrashC/include/clearlook_crash.h" "$dst/ClearlookCrashC/include/"
cp "$core/ClearlookCrashC/include/clearlook_core.h" "$dst/ClearlookCrashC/include/"
cp "$core/ClearlookCrashC/include/ClearlookCrashC.h" "$dst/ClearlookCrashC/include/"
echo "Copied the iOS SDK into $dst"
