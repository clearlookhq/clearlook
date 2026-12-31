package dev.clearlook.gradle

import com.android.build.api.artifact.SingleArtifact
import com.android.build.api.variant.ApplicationAndroidComponentsExtension
import org.gradle.api.DefaultTask
import org.gradle.api.Plugin
import org.gradle.api.Project
import org.gradle.api.file.RegularFileProperty
import org.gradle.api.provider.Property
import org.gradle.api.tasks.Input
import org.gradle.api.tasks.InputFile
import org.gradle.api.tasks.Optional
import org.gradle.api.tasks.PathSensitive
import org.gradle.api.tasks.PathSensitivity
import org.gradle.api.tasks.TaskAction
import java.io.DataOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.util.UUID

/**
 * plugins { id("dev.clearlook.gradle") }
 *
 * After every release build with R8 on, sends its mapping.txt to Clearlook with the upload token
 * from CLEARLOOK_UPLOAD_TOKEN (an environment variable or a Gradle property; never in the app).
 * Without a token the task says so and does nothing, so local builds never fail because of it.
 */
abstract class ClearlookExtension {
    abstract val host: Property<String>
}

class ClearlookPlugin : Plugin<Project> {
    override fun apply(project: Project) {
        val ext = project.extensions.create("clearlook", ClearlookExtension::class.java)
        ext.host.convention("https://app.clearlook.dev")
        project.plugins.withId("com.android.application") {
            val android = project.extensions.getByType(ApplicationAndroidComponentsExtension::class.java)
            android.onVariants { v ->
                val name = v.name.replaceFirstChar { it.uppercase() }
                val task = project.tasks.register("clearlookUploadMapping$name", UploadMapping::class.java) { t ->
                    t.mapping.set(v.artifacts.get(SingleArtifact.OBFUSCATION_MAPPING_FILE))
                    t.app.set(v.applicationId)
                    t.version.set(v.outputs.firstOrNull()?.versionName?.orElse("") ?: project.provider { "" })
                    t.build.set(v.outputs.firstOrNull()?.versionCode?.map { it.toString() }?.orElse("") ?: project.provider { "" })
                    t.host.set(ext.host)
                    t.token.set(project.providers.environmentVariable("CLEARLOOK_UPLOAD_TOKEN").orElse(project.providers.gradleProperty("CLEARLOOK_UPLOAD_TOKEN")).orElse(""))
                }
                project.afterEvaluate {
                    project.tasks.findByName("assemble$name")?.finalizedBy(task)
                    project.tasks.findByName("bundle$name")?.finalizedBy(task)
                }
            }
        }
    }
}

abstract class UploadMapping : DefaultTask() {
    @get:InputFile @get:Optional @get:PathSensitive(PathSensitivity.NONE) abstract val mapping: RegularFileProperty
    @get:Input abstract val app: Property<String>
    @get:Input abstract val version: Property<String>
    @get:Input abstract val build: Property<String>
    @get:Input abstract val host: Property<String>
    @get:Input abstract val token: Property<String>

    @TaskAction
    fun upload() {
        val file = mapping.orNull?.asFile
        if (file == null || !file.exists()) { logger.info("Clearlook: no mapping file (R8 is off for this build)"); return }
        val tok = token.get()
        if (tok.isEmpty()) { logger.lifecycle("Clearlook: set CLEARLOOK_UPLOAD_TOKEN to send ${file.name}, so crashes read as your code"); return }
        val boundary = "clearlook-" + UUID.randomUUID()
        val c = URL(host.get().trimEnd('/') + "/api/mobile/v1/symbols").openConnection() as HttpURLConnection
        c.requestMethod = "POST"
        c.doOutput = true
        c.connectTimeout = 30_000
        c.readTimeout = 120_000
        c.setRequestProperty("Authorization", "Bearer $tok")
        c.setRequestProperty("Content-Type", "multipart/form-data; boundary=$boundary")
        DataOutputStream(c.outputStream).use { out ->
            fun field(k: String, v: String) = out.writeBytes("--$boundary\r\nContent-Disposition: form-data; name=\"$k\"\r\n\r\n$v\r\n")
            field("kind", "proguard"); field("app", app.get()); field("version", version.get()); field("build", build.get())
            out.writeBytes("--$boundary\r\nContent-Disposition: form-data; name=\"file\"; filename=\"mapping.txt\"\r\nContent-Type: text/plain\r\n\r\n")
            file.inputStream().use { it.copyTo(out) }
            out.writeBytes("\r\n--$boundary--\r\n")
        }
        val code = c.responseCode
        if (code in 200..299) logger.lifecycle("Clearlook: mapping for ${version.get()} (${build.get()}) sent")
        else logger.warn("Clearlook: mapping upload failed with $code: ${c.errorStream?.bufferedReader()?.readText()?.take(300)}")
    }
}
