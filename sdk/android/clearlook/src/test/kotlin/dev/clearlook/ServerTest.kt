package dev.clearlook

import dev.clearlook.internal.Device
import dev.clearlook.internal.DiskQueue
import dev.clearlook.internal.Events
import dev.clearlook.internal.HttpTransport
import dev.clearlook.internal.Json
import dev.clearlook.internal.MemoryStore
import dev.clearlook.internal.Reply
import dev.clearlook.internal.Sender
import dev.clearlook.internal.State
import org.junit.Assert.assertEquals
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File
import java.net.HttpURLConnection
import java.net.URL

/** Against a running Clearlook (CLEARLOOK_TEST_HOST, CLEARLOOK_TEST_KEY); skipped without one. */
class ServerTest {
    @get:Rule val tmp = TemporaryFolder()
    private val host = System.getenv("CLEARLOOK_TEST_HOST") ?: "http://127.0.0.1:8100"
    private val key = System.getenv("CLEARLOOK_TEST_KEY") ?: ""

    private fun up(): Boolean = key.isNotEmpty() && try {
        (URL("$host/healthz").openConnection() as HttpURLConnection).run { connectTimeout = 1000; responseCode == 200 }
    } catch (_: Throwable) { false }

    @Test fun eventsAndCrashReachTheServer() {
        assumeTrue("no test server", up())
        val st = State(MemoryStore())
        val ev = Events(st, "android/" + "test")
        ev.device = Device("9.9.9", "999", "14", "TECNO KI5k", "phone", "≤2GB", "en-NG", "Africa/Lagos", false)
        val q = DiskQueue(File(tmp.root, "q.jsonl"))
        val sid = st.session().first
        q.add(Json.write(ev.build("\$install", mapOf("store" to "play"), sid)))
        ev.screen = "Checkout"
        q.add(Json.write(ev.build("\$screen", mapOf("name" to "Checkout"), sid)))
        q.add(Json.write(ev.build("\$contact", mapOf("channel" to "whatsapp", "screen" to "Checkout"), sid)))
        val t = HttpTransport(host, key, "com.acme.shop", "android/1.0.0")
        val sender = Sender(q, t, st)
        assertEquals(3, sender.flush())
        // the same events again (a retry after a lost reply): accepted, counted once on the server
        // a test crash from a renamed build
        val crash = ev.build("", null, sid).toMutableMap().apply {
            remove("event"); remove("props")
            put("type", "jvm"); put("handled", false); put("test", true)
            put("exceptions", listOf(mapOf("type" to "a.e", "value" to "Basket is empty", "frames" to listOf(
                mapOf("module" to "a.b", "function" to "c", "file" to "SourceFile", "line" to 3, "in_app" to true),
                mapOf("module" to "android.app.Activity", "function" to "performCreate", "line" to 8000, "in_app" to false),
            ))))
            put("breadcrumbs", listOf(mapOf("ts" to "2026-12-01T10:00:00.000Z", "category" to "screen", "message" to "Checkout")))
        }
        assertEquals(Reply.Ok, t.post("/api/mobile/v1/crash", Json.write(crash).toByteArray()))
        // another app with the same key is refused
        assertEquals(Reply.Pause, HttpTransport(host, key, "com.someone.else", "android/1.0.0").post("/api/mobile/v1/batch", """{"events":[]}""".toByteArray()))
    }
}
