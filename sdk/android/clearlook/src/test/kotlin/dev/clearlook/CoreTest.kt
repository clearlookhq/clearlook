package dev.clearlook

import dev.clearlook.internal.Breadcrumbs
import dev.clearlook.internal.Contact
import dev.clearlook.internal.Crashes
import dev.clearlook.internal.DiskQueue
import dev.clearlook.internal.Events
import dev.clearlook.internal.HttpTransport
import dev.clearlook.internal.Json
import dev.clearlook.internal.MemoryStore
import dev.clearlook.internal.Reply
import dev.clearlook.internal.Sender
import dev.clearlook.internal.State
import dev.clearlook.internal.Transport
import dev.clearlook.internal.Watchdog
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.ByteArrayInputStream
import java.io.File
import java.util.zip.GZIPInputStream

class CoreTest {
    @get:Rule val tmp = TemporaryFolder()

    @Test fun json() {
        val m = mapOf("a" to "x\"y\n", "n" to 5000.0, "f" to 1.5, "b" to true, "z" to null, "l" to listOf(1, "two"), "m" to mapOf("k" to "v"))
        val back = Json.read(Json.write(m)) as Map<*, *>
        assertEquals("x\"y\n", back["a"]); assertEquals(5000.0, back["n"]); assertEquals(1.5, back["f"]); assertEquals(true, back["b"])
        assertNull(back["z"]); assertEquals(listOf(1.0, "two"), back["l"]); assertEquals(mapOf("k" to "v"), back["m"])
        assertEquals("{\"n\":5000}", Json.write(mapOf("n" to 5000.0)))
    }

    @Test fun contactChannels() {
        val cases = mapOf(
            "https://wa.me/2348012345678?text=hi" to "whatsapp", "whatsapp://send?phone=234" to "whatsapp", "https://api.whatsapp.com/send?phone=1" to "whatsapp",
            "tel:+2348012345678" to "phone", "sms:+234801" to "sms", "smsto:123" to "sms", "mailto:ada@example.com" to "email",
            "https://t.me/clearlook" to "telegram", "tg://resolve?domain=x" to "telegram", "https://m.me/clearlook" to "messenger",
        )
        for ((url, ch) in cases) assertEquals(url, ch, Contact.channel(url))
        assertNull(Contact.channel("https://example.com/wa.me"))
        assertNull(Contact.channel("https://notwa.me/x"))
    }

    @Test fun propertiesAreCut() {
        val warned = ArrayList<String>()
        val p = (0 until 21).associate { "p$it" to it } + mapOf("long" to "x".repeat(600))
        val out = Events.clean(p) { warned.add(it) }
        assertEquals(20, out.size)
        assertTrue(warned.isNotEmpty())
        val nested = Events.clean(mapOf("a" to mapOf("b" to mapOf("c" to 1)), "s" to "y".repeat(600)))
        assertEquals(mapOf<String, Any?>(), nested["a"]) // the second level is dropped
        assertEquals(512, (nested["s"] as String).length)
        assertTrue(Events.validName("order_placed")); assertFalse(Events.validName("has space")); assertFalse(Events.validName("x".repeat(65)))
    }

    @Test fun sessionsAndInstallId() {
        var now = 1_700_000_000_000L
        val st = State(MemoryStore()) { now }
        assertTrue(st.firstOpen()); assertFalse(st.firstOpen())
        val (s1, fresh1) = st.session(); assertTrue(fresh1)
        st.background(); now += 29 * 60_000L; st.foreground()
        assertEquals(s1, st.session().first) // 29 minutes away: same session
        st.background(); now += 31 * 60_000L
        assertEquals(s1, st.endedSession()!!.first)
        st.foreground()
        val (s2, fresh2) = st.session(); assertTrue(fresh2); assertNotEquals(s1, s2) // 31 minutes: a new one
        val id = st.installId(); now += 23 * 3_600_000L
        assertEquals(id, st.installId()); now += 2 * 3_600_000L
        assertNotEquals(id, st.installId()) // replaced after 24 hours
        assertEquals(1, st.daysSinceInstall) // 26 hours after install
        assertNull(st.updatedFrom("1.0", "10")); assertEquals("1.0" to "10", st.updatedFrom("1.1", "11"))
    }

    @Test fun queueKeepsOrderAndCaps() {
        val q = DiskQueue(File(tmp.root, "q.jsonl"), maxBytes = 2_000, maxCount = 10)
        for (i in 0 until 15) q.add("{\"i\":$i}")
        assertEquals(10, q.count())
        assertEquals("{\"i\":5}", q.peek(1)[0]) // the oldest were dropped
        q.remove(3)
        assertEquals("{\"i\":8}", q.peek(1)[0])
        val big = DiskQueue(File(tmp.root, "b.jsonl"), maxBytes = 1_000, maxCount = 10_000)
        for (i in 0 until 100) big.add("{\"pad\":\"${"x".repeat(40)}\",\"i\":$i}")
        assertTrue(File(tmp.root, "b.jsonl").length() <= 1_000)
        assertTrue(big.peek(1)[0].contains("\"i\":")) // newest kept
        // a fresh queue on the same file sees what was left (survives a restart)
        assertEquals(q.count(), DiskQueue(File(tmp.root, "q.jsonl"), 2_000, 10).count())
    }

    private class Fake(val replies: ArrayDeque<Reply>) : Transport {
        val bodies = ArrayList<String>()
        override fun post(path: String, body: ByteArray): Reply { bodies.add(String(body)); return replies.removeFirstOrNull() ?: Reply.Ok }
    }

    @Test fun senderRules() {
        var now = 1_000_000L
        val st = State(MemoryStore()) { now }
        val q = DiskQueue(File(tmp.root, "s.jsonl"))
        for (i in 0 until 120) q.add("{\"i\":$i}")
        // 120 events go in batches of 50
        val ok = Fake(ArrayDeque())
        assertEquals(120, Sender(q, ok, st) { now }.flush())
        assertEquals(3, ok.bodies.size); assertEquals(0, q.count())
        // offline: kept, and the next try waits
        for (i in 0 until 5) q.add("{\"i\":$i}")
        val off = Sender(q, Fake(ArrayDeque(listOf(Reply.Retry))), st) { now }
        assertEquals(0, off.flush()); assertEquals(5, q.count())
        assertEquals(0, off.flush()) // still backing off
        now += 3_000
        assertEquals(5, off.flush())
        // 413: split until it fits; 400 on one event: that one is dropped
        for (i in 0 until 4) q.add("{\"i\":$i}")
        val split = Fake(ArrayDeque(listOf(Reply.Split, Reply.Ok, Reply.Ok)))
        assertEquals(4, Sender(q, split, st) { now }.flush())
        q.add("{\"bad\":1}")
        Sender(q, Fake(ArrayDeque(listOf(Reply.Drop))), st) { now }.flush()
        assertEquals(0, q.count())
        // 401: pause a day, then go again
        q.add("{\"i\":1}")
        assertEquals(0, Sender(q, Fake(ArrayDeque(listOf(Reply.Pause))), st) { now }.flush())
        assertEquals(0, Sender(q, Fake(ArrayDeque()), st) { now }.flush())
        now += Sender.DAY + 1
        assertEquals(1, Sender(q, Fake(ArrayDeque()), st) { now }.flush())
        // the server's codes
        assertEquals(Reply.Ok, HttpTransport.classify(202, null)); assertEquals(Reply.Pause, HttpTransport.classify(401, null))
        assertEquals(Reply.Pause, HttpTransport.classify(403, null)); assertEquals(Reply.Split, HttpTransport.classify(413, null))
        assertEquals(Reply.Later(30_000), HttpTransport.classify(429, 30)); assertEquals(Reply.Retry, HttpTransport.classify(503, null))
        assertEquals(Reply.Drop, HttpTransport.classify(400, null))
        val gz = HttpTransport.gzip("hello".toByteArray())
        assertEquals("hello", String(GZIPInputStream(ByteArrayInputStream(gz)).readBytes()))
    }

    @Test fun crashReports() {
        val e = IllegalStateException("outer", RuntimeException("inner"))
        val ex = Crashes.exceptions(e, "com.acme.shop")
        assertEquals(2, ex.size)
        assertEquals("java.lang.IllegalStateException", ex[0]["type"]); assertEquals("inner", ex[1]["value"])
        val frames = ex[0]["frames"] as List<*>
        assertTrue(frames.isNotEmpty())
        assertTrue(Crashes.inApp("com.acme.shop.Checkout", "com.acme.shop"))
        assertFalse(Crashes.inApp("android.app.Activity", "com.acme.shop"))
        assertFalse(Crashes.inApp("kotlin.collections.ArraysKt", "com.acme.shop"))
        val b = Breadcrumbs(50)
        for (i in 0 until 60) b.add("screen", "s$i")
        assertEquals(50, b.all().size); assertEquals("s10", b.all()[0]["message"])
        assertEquals("<64MB", Crashes.memoryBucket(10L shl 20))
    }

    @Test fun watchdog() {
        var now = 0L
        val frozen = ArrayList<Long>()
        val w = Watchdog({ }, { emptyArray() }, { ms, _ -> frozen.add(ms) }, 5_000, { now })
        w.tick()
        now = 3_000; w.check(); assertTrue(frozen.isEmpty()) // 3 s: not a freeze
        w.tick(); now += 6_000; w.check(); assertEquals(1, frozen.size) // 6 s: one
        now += 2_000; w.check(); assertEquals(1, frozen.size) // the same freeze is reported once
        w.tick(); now += 7_000; w.check(); assertEquals(2, frozen.size)
    }

    @Test fun nativeReport() {
        val r = dev.clearlook.internal.Ndk.read(
            "sig 11 SIGSEGV\nfault 0x0\nf 0x7a00001234 0x7a00000000 /data/app/com.acme/lib/arm64/libshop.so pay\nf 0x7b00000010 0x7b00000000 /apex/com.android.runtime/lib64/bionic/libc.so -\n",
        )!!
        assertEquals("SIGSEGV", r["type"])
        val f = r["frames"] as List<*>
        val first = f[0] as Map<*, *>
        assertEquals("libshop.so", first["module"]); assertEquals("pay", first["function"]); assertEquals("0x1234", first["address"]); assertEquals(true, first["in_app"])
        assertEquals(false, (f[1] as Map<*, *>)["in_app"])
        assertNull(dev.clearlook.internal.Ndk.read(""))
    }
}
