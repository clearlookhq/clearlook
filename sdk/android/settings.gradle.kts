pluginManagement {
    repositories { google(); mavenCentral(); gradlePluginPortal() }
}
dependencyResolutionManagement {
    repositories { google(); mavenCentral() }
}
rootProject.name = "clearlook-android"
include(":clearlook", ":gradle-plugin")
// compiles the React Native bridge as part of this build (it ships in @clearlookhq/react-native)
include(":rn-bridge")
project(":rn-bridge").projectDir = file("../react-native/android")
