plugins {
    id("com.vanniktech.maven.publish")
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

group = "dev.clearlook"
version = "0.0.3"

android {
    namespace = "dev.clearlook"
    compileSdk = 35
    ndkVersion = "27.2.12479018"
    externalNativeBuild { cmake { path = file("src/main/cpp/CMakeLists.txt"); version = "3.22.1" } }
    defaultConfig {
        minSdk = 24
        consumerProguardFiles("consumer-rules.pro")
    }
    buildTypes {
        release { isMinifyEnabled = false }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_1_8
        targetCompatibility = JavaVersion.VERSION_1_8
    }
    kotlinOptions { jvmTarget = "1.8" }
    testOptions { unitTests.isReturnDefaultValues = true }
}

dependencies {
    // only seen when the app already has them: no dependency is added to the app
    compileOnly("androidx.fragment:fragment:1.8.5")
    compileOnly("androidx.navigation:navigation-runtime:2.8.5")
    // Google Play's install referrer: carries the link to the first launch after an install
    implementation("com.android.installreferrer:installreferrer:2.2")
    testImplementation("junit:junit:4.13.2")
}

mavenPublishing {
    publishToMavenCentral(com.vanniktech.maven.publish.SonatypeHost.CENTRAL_PORTAL, automaticRelease = true)
    // signed in CI (Maven Central requires it); local builds and publishToMavenLocal skip it
    if (providers.gradleProperty("signingInMemoryKey").isPresent) signAllPublications()
    coordinates("dev.clearlook", "android", version.toString())
    pom {
        name.set("Clearlook for Android")
        description.set("Privacy-first app analytics, crashes and contact taps for Android. No advertising ID, no device ID.")
        url.set("https://clearlook.dev")
        licenses { license { name.set("MIT"); url.set("https://opensource.org/licenses/MIT") } }
        developers { developer { id.set("clearlook"); name.set("Clearlook"); url.set("https://clearlook.dev") } }
        scm { url.set("https://github.com/clearlookhq/clearlook-android"); connection.set("scm:git:https://github.com/clearlookhq/clearlook-android.git") }
    }
}
