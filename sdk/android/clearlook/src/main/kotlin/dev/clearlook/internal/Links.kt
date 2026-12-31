package dev.clearlook.internal

import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder

/**
 * Clearlook links in the app (Master Plan MP-4): what a link is, asked of the server, and the
 * small rules around it. Kept free of Android types so it runs in plain JVM tests.
 */
internal object Links {
    /**
     * DL-45: the AI assistant that handed the app this open, from the app that opened it
     * ("android-app://com.openai.chatgpt" or a package name), or null. Only names from this list.
     */
    fun assistantOf(referrer: String?): String? {
        if (referrer.isNullOrBlank()) return null
        val pkg = referrer.removePrefix("android-app://").substringBefore('/').lowercase()
        return when (pkg) {
            "com.openai.chatgpt" -> "chatgpt"
            "com.anthropic.claude" -> "claude"
            "com.google.android.apps.bard" -> "gemini"
            "ai.perplexity.app.android" -> "perplexity"
            "com.microsoft.copilot" -> "copilot"
            "com.google.android.googlequicksearchbox", "com.google.android.apps.googleassistant" -> "google_assistant"
            "com.amazon.dee.app" -> "alexa"
            else -> null
        }
    }

    /** the link token in a Google Play install referrer ("cl_link=lnk_….click&utm_source=…"), or null */
    fun tokenOf(referrer: String?): String? {
        if (referrer.isNullOrBlank()) return null
        for (part in referrer.split('&')) {
            val (k, v) = part.split('=', limit = 2).let { it[0] to it.getOrElse(1) { "" } }
            if (k == "cl_link") {
                val t = java.net.URLDecoder.decode(v, "UTF-8")
                return if (t.startsWith("lnk_")) t else null
            }
        }
        return null
    }

    /** true when the app's own version is below the link's minimum (numbers are compared as numbers, part by part) */
    fun tooOld(have: String, min: String?): Boolean {
        if (min.isNullOrBlank()) return false
        val a = have.split('.', '-', '+').map { it.toLongOrNull() ?: 0 }
        val b = min.split('.', '-', '+').map { it.toLongOrNull() ?: 0 }
        for (i in 0 until maxOf(a.size, b.size)) {
            val x = a.getOrElse(i) { 0 }
            val y = b.getOrElse(i) { 0 }
            if (x != y) return x < y
        }
        return false
    }

    /** Firebase Auth's email links (/__/auth/…) stay with Firebase Auth */
    fun isAuth(url: String?): Boolean {
        if (url == null) return false
        val path = url.substringAfter("://", url).substringAfter('/', "").substringBefore('?').substringBefore('#')
        return path == "__/auth" || path.startsWith("__/auth/")
    }

    /** DL-10: the long link, the same parameters and order as every Clearlook SDK */
    fun buildLongLink(p: dev.clearlook.LinkParams): String {
        val q = LinkedHashMap<String, String>()
        q["link"] = p.link
        fun put(k: String, v: Any?) { if (v != null && v.toString().isNotEmpty()) q[k] = v.toString() }
        put("apn", p.androidPackage); put("afl", p.androidFallback); put("amv", p.androidMinVersion)
        put("ibi", p.iosBundleId); put("ifl", p.iosFallback); put("imv", p.iosMinVersion); put("ius", p.iosScheme)
        put("isi", p.appStoreId); put("ofl", p.desktopFallback)
        if (p.skipPreview) q["efr"] = "1"
        put("st", p.title); put("sd", p.description); put("si", p.image)
        for ((k, v) in p.utm.toSortedMap()) put(if (k.startsWith("utm_")) k else "utm_$k", v)
        val host = p.domain.removePrefix("https://").removePrefix("http://").substringBefore('/')
        return "https://$host/?" + q.entries.joinToString("&") { URLEncoder.encode(it.key, "UTF-8") + "=" + URLEncoder.encode(it.value, "UTF-8") }
    }

    /** an https link the app was opened with, and whether it's worth asking the server about */
    fun candidate(url: String?, domains: List<String>): Boolean {
        if (url == null || !url.startsWith("https://")) return false
        if (isAuth(url)) return false
        if (domains.isEmpty()) return true
        val host = url.removePrefix("https://").substringBefore('/').substringBefore('?').substringBefore(':').lowercase()
        return domains.any { it.lowercase() == host }
    }

    /** the colon form Android lists in assetlinks.json: 14:6D:E9:… */
    fun fingerprint(der: ByteArray): String =
        java.security.MessageDigest.getInstance("SHA-256").digest(der).joinToString(":") { String.format("%02X", it) }

    /** the server's answer, read into the fields the app gets */
    @Suppress("UNCHECKED_CAST")
    fun parse(body: String): Map<String, Any?>? = try { Json.read(body) as? Map<String, Any?> } catch (_: Throwable) { null }

    /** {"referrer":"lnk_….click","click_ts":123}; the token is checked to be ours before it's sent */
    fun installBody(token: String, clickSeconds: Long): String {
        val safe = token.filter { it.isLetterOrDigit() || it == '_' || it == '.' }
        return "{\"referrer\":\"" + safe + "\",\"click_ts\":" + clickSeconds.coerceAtLeast(0) + "}"
    }

    fun url(host: String, query: Pair<String, String>): String =
        host.trimEnd('/') + "/api/mobile/v1/link?" + query.first + "=" + URLEncoder.encode(query.second, "UTF-8")
}

/** GET with the same headers the uploader sends; null when there's no answer worth using */
internal class LinkClient(private val host: String, private val key: String, private val app: String, private val sdk: String) {
    /** DL-8: the install referrer's link, checked by the server (the click exists, its age, reuse) */
    fun resolveInstall(token: String, clickSeconds: Long): Map<String, Any?>? =
        resolveInstallStatus(token, clickSeconds).let { (code, m) -> if (code in 200..299) m else null }

    /** DL-24: the same, with the HTTP status (0 when the server wasn't reached), so a missing link can say why */
    fun resolveInstallStatus(token: String, clickSeconds: Long): Pair<Int, Map<String, Any?>?> =
        call("/api/mobile/v1/links/resolve-install", Links.installBody(token, clickSeconds))

    /** DL-10: the long link made short on the server (kept once); null keeps the long form */
    fun shorten(long: String): String? =
        (post("/api/mobile/v1/links", dev.clearlook.internal.Json.write(mapOf("long_link" to long)))?.get("short_url") as? String)
            ?.takeIf { it.startsWith("https://") }

    /** DL-21: an invite link for this person (their own id), the same one every time; null offline */
    fun invite(userId: String, long: String): String? =
        (post("/api/mobile/v1/links/invite", dev.clearlook.internal.Json.write(mapOf("user_id" to userId, "long_link" to long)))?.get("short_url") as? String)
            ?.takeIf { it.startsWith("https://") }

    /** DL-21: the invitee's id (and the rewarded action); the HTTP status, 0 when unreachable */
    fun referral(linkId: String, clickId: String?, userId: String, event: String?): Int =
        call("/api/mobile/v1/referrals", dev.clearlook.internal.Json.write(mapOf("link_id" to linkId, "click_id" to clickId, "user_id" to userId, "event" to event))).first

    private fun post(path: String, body: String): Map<String, Any?>? = call(path, body).let { (code, m) -> if (code in 200..299) m else null }

    /** a POST: its status (0 when the server wasn't reached) and the answer */
    private fun call(path: String, body: String): Pair<Int, Map<String, Any?>?> {
        var c: HttpURLConnection? = null
        return try {
            c = (URL(host.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
                requestMethod = "POST"
                doOutput = true
                connectTimeout = 10_000
                readTimeout = 10_000
                setRequestProperty("Content-Type", "application/json")
                setRequestProperty("X-Clearlook-Key", key)
                setRequestProperty("X-Clearlook-App", app)
                setRequestProperty("X-Clearlook-Sdk", sdk)
            }
            c.outputStream.use { it.write(body.toByteArray()) }
            // any 2xx: a 201 is a success too (an older server answered 201 to shorten)
            val code = c.responseCode
            code to (if (code in 200..299) Links.parse(c.inputStream.bufferedReader().readText()) else null)
        } catch (_: Throwable) {
            0 to null
        } finally {
            try { c?.disconnect() } catch (_: Throwable) {}
        }
    }

    fun resolve(query: Pair<String, String>): Map<String, Any?>? {
        var c: HttpURLConnection? = null
        return try {
            c = (URL(Links.url(host, query)).openConnection() as HttpURLConnection).apply {
                requestMethod = "GET"
                connectTimeout = 10_000
                readTimeout = 10_000
                setRequestProperty("X-Clearlook-Key", key)
                setRequestProperty("X-Clearlook-App", app)
                setRequestProperty("X-Clearlook-Sdk", sdk)
            }
            if (c.responseCode !in 200..299) null else Links.parse(c.inputStream.bufferedReader().readText())
        } catch (_: Throwable) {
            null
        } finally {
            try { c?.disconnect() } catch (_: Throwable) {}
        }
    }
}
