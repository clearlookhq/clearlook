package dev.clearlook

import dev.clearlook.internal.Dedupe
import dev.clearlook.internal.Installs
import dev.clearlook.internal.MemoryStore
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** DL-24: the install result, the emulator answer and the 2 second de-duplication */
class InstallsTest {
    private val link = ClearlookLink("https://shop.example/p/42", "/p/42", "lnk_a", mapOf("source" to "x"), "launch", true)

    private fun reason(r: InstallResult) = (r as InstallResult.Unavailable).reason

    @Test fun everyCase() {
        assertEquals(InstallResult.Attributed(link), Installs.decide(null, true, 200, link, emulator = false, fromPlay = true))
        assertEquals(InstallResult.Organic, Installs.decide(null, false, 0, null, emulator = false, fromPlay = true))
        // a link that is gone: an install with no link we can name
        assertEquals(InstallResult.Organic, Installs.decide(null, true, 404, null, emulator = false, fromPlay = true))
        assertEquals("network", reason(Installs.decide(null, true, 0, null, emulator = false, fromPlay = true)))
        assertEquals("network", reason(Installs.decide(null, true, 503, null, emulator = false, fromPlay = true)))
        assertEquals("simulator", reason(Installs.decide("not_supported", false, 0, null, emulator = true, fromPlay = false)))
        assertEquals("simulator", reason(Installs.decide(null, false, 0, null, emulator = true, fromPlay = false)))
        assertEquals("no_play_services", reason(Installs.decide("not_supported", false, 0, null, emulator = false, fromPlay = false)))
        assertEquals("no_play_services", reason(Installs.decide("timeout", false, 0, null, emulator = false, fromPlay = true)))
        assertEquals("not_play_install", reason(Installs.decide(null, false, 0, null, emulator = false, fromPlay = false)))
        // every Unavailable says what happened in words
        for (m in listOf("not_supported", "timeout", "unavailable", null)) for (e in listOf(true, false)) {
            val r = Installs.decide(m, false, 0, null, e, fromPlay = false)
            if (r is InstallResult.Unavailable) assertTrue(r.message.length > 40)
        }
    }

    @Test fun emulators() {
        assertTrue(Installs.isEmulator("google/sdk_gphone64_arm64/emu64a:14/UE1A/1:userdebug/dev-keys", "sdk_gphone64_arm64", "Google", "ranchu", "sdk_gphone64_arm64", "google", "emu64a"))
        assertTrue(Installs.isEmulator("generic/sdk/generic:8.0", "Android SDK built for x86", "unknown", "goldfish", "sdk", "generic", "generic"))
        assertTrue(Installs.isEmulator("x", "Custom", "Genymotion", "vbox86", "vbox86p", "generic", "vbox86p"))
        assertFalse(Installs.isEmulator("google/oriole/oriole:14/AP1A/1:user/release-keys", "Pixel 6", "Google", "oriole", "oriole", "google", "oriole"))
        assertFalse(Installs.isEmulator("samsung/a54xnsxx/a54x:14/UP1A/1:user/release-keys", "SM-A546B", "samsung", "s5e8835", "a54xnsxx", "samsung", "a54x"))
    }

    @Test fun keptBetweenLaunches() {
        val s = MemoryStore()
        assertEquals(null, Installs.load(s))
        for (r in listOf(InstallResult.Attributed(link), InstallResult.Organic, InstallResult.Unavailable("simulator", "an emulator"))) {
            Installs.save(s, r)
            assertEquals(r, Installs.load(s))
        }
        s.put("install_result", "{not json")
        assertEquals(null, Installs.load(s)) // never throws
    }

    @Test fun sameLinkTwiceWithinTwoSeconds() {
        var now = 1_000L
        val d = Dedupe { now }
        assertTrue(d.first("lnk_a|c1|/p/42")) // the SDK
        now += 300
        assertFalse(d.first("lnk_a|c1|/p/42")) // the Flutter router, the same link: once
        now += 1_600
        assertFalse(d.first("lnk_a|c1|/p/42")) // still inside 2 s of the last one
        now += 2_000
        assertTrue(d.first("lnk_a|c1|/p/42")) // tapped again later: a new open
        assertTrue(d.first("lnk_b|c2|/p/7")) // another link at once
        assertTrue(d.first("lnk_a|c1|/p/42"))
    }

    @Test fun beforeInitNeverThrows() {
        var got: InstallResult? = null
        try { ClearlookLinks.getInstallResult { got = it } } catch (e: Throwable) { throw AssertionError("threw", e) }
        // with no Looper in unit tests the answer is posted, not thrown; either way nothing escapes
        got?.let { assertEquals("not_started", reason(it)) }
    }
}
