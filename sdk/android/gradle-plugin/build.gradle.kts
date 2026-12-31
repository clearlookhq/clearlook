plugins {
    id("com.vanniktech.maven.publish")
    `java-gradle-plugin`
    id("org.jetbrains.kotlin.jvm")
}

group = "dev.clearlook"
version = "0.0.1"

kotlin { jvmToolchain(17) }

dependencies {
    compileOnly("com.android.tools.build:gradle-api:8.9.1")
}

gradlePlugin {
    plugins {
        create("clearlook") {
            id = "dev.clearlook.gradle"
            implementationClass = "dev.clearlook.gradle.ClearlookPlugin"
            displayName = "Clearlook mapping upload"
            description = "Sends each release build's R8/ProGuard mapping file to Clearlook so crashes read as your code."
        }
    }
}

mavenPublishing {
    publishToMavenCentral(com.vanniktech.maven.publish.SonatypeHost.CENTRAL_PORTAL, automaticRelease = true)
    // signed in CI (Maven Central requires it); local builds and publishToMavenLocal skip it
    if (providers.gradleProperty("signingInMemoryKey").isPresent) signAllPublications()
    coordinates("dev.clearlook", "gradle-plugin", version.toString())
    pom {
        name.set("Clearlook Gradle plugin")
        description.set("Sends each release build's R8 or ProGuard mapping file to Clearlook.")
        url.set("https://clearlook.dev")
        licenses { license { name.set("MIT"); url.set("https://opensource.org/licenses/MIT") } }
        developers { developer { id.set("clearlook"); name.set("Clearlook"); url.set("https://clearlook.dev") } }
        scm { url.set("https://github.com/clearlookhq/clearlook-android"); connection.set("scm:git:https://github.com/clearlookhq/clearlook-android.git") }
    }
}
