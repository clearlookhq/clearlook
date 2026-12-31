package dev.clearlook

import dev.clearlook.internal.Links
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class LinksTest {
    // DL-45: the app that opened a link names the assistant; anything else names nothing
    @Test fun assistantFromReferrer() {
        assertEquals("chatgpt", Links.assistantOf("android-app://com.openai.chatgpt"))
        assertEquals("gemini", Links.assistantOf("android-app://com.google.android.apps.bard/"))
        assertEquals("claude", Links.assistantOf("com.anthropic.claude"))
        assertEquals("perplexity", Links.assistantOf("android-app://ai.perplexity.app.android"))
        assertEquals("google_assistant", Links.assistantOf("android-app://com.google.android.googlequicksearchbox"))
        assertNull(Links.assistantOf("android-app://com.android.chrome"))
        assertNull(Links.assistantOf("https://www.google.com/"))
        assertNull(Links.assistantOf(null))
    }

    @Test fun referrerToken() {
        assertEquals("lnk_abc.xyz", Links.tokenOf("cl_link=lnk_abc.xyz&utm_source=instagram"))
        assertEquals("lnk_abc.xyz", Links.tokenOf("utm_source=instagram&cl_link=lnk_abc.xyz"))
        assertEquals("lnk_abc.xyz", Links.tokenOf("cl_link=lnk_abc%2Exyz"))
        assertNull(Links.tokenOf("utm_source=google-play&utm_medium=organic"))
        assertNull(Links.tokenOf("cl_link=../../etc"))
        assertNull(Links.tokenOf(null))
    }

    @Test fun minimumVersion() {
        assertTrue(Links.tooOld("41", "42"))
        assertFalse(Links.tooOld("42", "42"))
        assertFalse(Links.tooOld("100", "42")) // numbers, not text
        assertTrue(Links.tooOld("1.9.0", "1.10"))
        assertFalse(Links.tooOld("1.10.1", "1.10"))
        assertFalse(Links.tooOld("1", null))
        assertFalse(Links.tooOld("1", ""))
    }

    @Test fun whichLinksToAsk() {
        assertTrue(Links.candidate("https://go.shop.example/shoes", emptyList()))
        assertTrue(Links.candidate("https://Go.Shop.example:443/shoes?x=1", listOf("go.shop.example")))
        assertFalse(Links.candidate("https://shop.example/shoes", listOf("go.shop.example")))
        assertFalse(Links.candidate("http://go.shop.example/shoes", emptyList()))
        assertFalse(Links.candidate("myapp://shoes", emptyList()))
    }

    @Test fun fingerprintForm() {
        val fp = Links.fingerprint("hello".toByteArray())
        assertEquals(95, fp.length)
        assertTrue(fp.matches(Regex("^([0-9A-F]{2}:){31}[0-9A-F]{2}$")))
        assertEquals("2C:F2:4D:BA", fp.take(11))
    }

    @Test fun answerAndAddress() {
        val m = Links.parse("""{"link_id":"lnk_a","path":"/p/42","utm":{"source":"ig"},"min_version":"3"}""")!!
        assertEquals("/p/42", m["path"]); assertEquals(mapOf("source" to "ig"), m["utm"])
        assertNull(Links.parse("<html>"))
        assertEquals("https://x.example/api/mobile/v1/link?url=https%3A%2F%2Fgo.example%2Fa%3Fb%3D1", Links.url("https://x.example/", "url" to "https://go.example/a?b=1"))
    }

    @Test fun authLinksAreLeftAlone() {
        assertFalse(Links.candidate("https://go.shop.example/__/auth/links?oobCode=1", emptyList()))
        assertFalse(Links.candidate("https://go.shop.example/__/auth", listOf("go.shop.example")))
        assertTrue(Links.candidate("https://go.shop.example/product/__/auth", listOf("go.shop.example")))
    }

    @Test fun installBodyCarriesOnlyTheToken() {
        assertEquals("{\"referrer\":\"lnk_ab.cd12\",\"click_ts\":5}", Links.installBody("lnk_ab.cd12", 5))
        assertEquals("{\"referrer\":\"lnk_ab.cd12x\",\"click_ts\":0}", Links.installBody("lnk_ab.cd12\"x", -3))
    }

    @Test fun longLinksMatchEverySdk() {
        val p = LinkParams("go.shop.example", "https://shop.example/product/42?size=9", androidPackage = "com.shop.app",
            appStoreId = "1234567890", skipPreview = true, title = "New shoes", utm = mapOf("source" to "app", "utm_medium" to "share"))
        assertEquals("https://go.shop.example/?link=https%3A%2F%2Fshop.example%2Fproduct%2F42%3Fsize%3D9&apn=com.shop.app&isi=1234567890&efr=1&st=New+shoes&utm_source=app&utm_medium=share",
            ClearlookLinks.buildLongLink(p))
        assertEquals("https://go.shop.example/?link=x", ClearlookLinks.buildLongLink(LinkParams("https://go.shop.example/", "x")))
    }

    @Test fun authLinksAreFirebases() {
        assertTrue(ClearlookLinks.isAuthLink("https://go.shop.example/__/auth/action?mode=signIn"))
        assertTrue(ClearlookLinks.isAuthLink("https://go.shop.example/__/auth"))
        assertFalse(ClearlookLinks.isAuthLink("https://go.shop.example/shoes"))
    }

    @Test fun whatsAppShare() {
        assertEquals("https://wa.me/2348012345678?text=New%20shoes%0Ahttps%3A%2F%2Fgo.shop.example%2Fshoes%3Fwa%3D1",
            ClearlookLinks.whatsAppShareUrl("https://go.shop.example/shoes", "New shoes", "+234 801 234 5678"))
        assertEquals("https://wa.me/?text=https%3A%2F%2Fgo.shop.example%2Fs%3Fwa%3D1", ClearlookLinks.whatsAppShareUrl("https://go.shop.example/s"))
    }
}
