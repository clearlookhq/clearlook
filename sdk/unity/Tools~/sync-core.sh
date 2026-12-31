#!/bin/sh
# Copies the Clearlook iOS SDK (sdk/ios) into this Unity package, so it ships on its own (a Unity
# package can't reach sdk/ios). Run it after changing sdk/ios, then commit both. Android needs no
# copy: the editor script adds dev.clearlook:android from Maven Central to the Gradle build.
# New files need a .meta file next to them (Unity ignores files without one in a package):
# run Tools~/gen-meta.sh after this.
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
core="$here/../ios/Sources"
dst="$here/Plugins/iOS/Clearlook"
rm -rf "$dst/Core" "$dst/ClearlookCrashC"
mkdir -p "$dst/Core" "$dst/ClearlookCrashC/include"
cp "$core"/Clearlook/*.swift "$dst/Core/"
cp "$core/Clearlook/PrivacyInfo.xcprivacy" "$dst/PrivacyInfo.xcprivacy"
cp "$core/ClearlookCrashC/clearlook_crash.c" "$core/ClearlookCrashC/clearlook_core.c" "$dst/ClearlookCrashC/"
cp "$core/ClearlookCrashC/include/clearlook_crash.h" "$core/ClearlookCrashC/include/clearlook_core.h" "$core/ClearlookCrashC/include/ClearlookCrashC.h" "$dst/ClearlookCrashC/include/"
echo "Copied the iOS SDK into $dst"
