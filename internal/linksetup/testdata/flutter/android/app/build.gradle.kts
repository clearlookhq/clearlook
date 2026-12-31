plugins {
    id("com.android.application")
    id("kotlin-android")
    id("dev.flutter.flutter-gradle-plugin")
}

android {
    namespace = "com.tandem.app"
    compileSdk = flutter.compileSdkVersion

    defaultConfig {
        applicationId = "com.tandem.app"
        minSdk = flutter.minSdkVersion
    }
}
