package dev.clearlook.internal

import dev.clearlook.ClearlookLink
import dev.clearlook.InstallResult
import dev.clearlook.InstallResult.Companion.NETWORK
import dev.clearlook.InstallResult.Companion.NOT_FIRST_LAUNCH
import dev.clearlook.InstallResult.Companion.NOT_PLAY_INSTALL
import dev.clearlook.InstallResult.Companion.NO_PLAY_SERVICES
import dev.clearlook.InstallResult.Companion.SIMULATOR

/* ─────────────────────────────────────────────────────────
 * THE INSTALL RESULT (Deep Links PRD DL-24)
 *   decided once, on the first launch, from what Play's install
 *   referrer and the server said; kept, so every later launch
 *   gets the same answer. Nothing about the phone is matched (P1):
 *   the emulator check only explains a missing referrer.
 * ───────────────────────────────────────────────────────── */

internal object Installs {
    /** the Play referrer's own failure: not_supported, unavailable, timeout or error */
    fun decide(missing: String?, hasToken: Boolean, serverStatus: Int, link: ClearlookLink?, emulator: Boolean, fromPlay: Boolean): InstallResult {
        if (link != null) return InstallResult.Attributed(link)
        if (hasToken) {
            return when (serverStatus) {
                // the link is gone, paused or another app's: an install with no link we can name
                404, 410 -> InstallResult.Organic
                else -> InstallResult.Unavailable(NETWORK, "The app was installed from a Clearlook link, but the server couldn't be reached to read it (${if (serverStatus == 0) "no connection" else "it answered $serverStatus"}). The link is not opened.")
            }
        }
        if (missing != null) {
            if (emulator) return InstallResult.Unavailable(SIMULATOR, "This is an emulator without Google Play, so there is no install referrer. Test installs from a link on a real phone, or an emulator image with Google Play.")
            return InstallResult.Unavailable(NO_PLAY_SERVICES, when (missing) {
                "not_supported" -> "This phone has no Google Play Store, so there is no install referrer (Huawei, Amazon, or a phone without Google)."
                "timeout" -> "Google Play's install referrer didn't answer within 5 seconds."
                else -> "Google Play's install referrer couldn't be read on this phone ($missing)."
            })
        }
        if (!fromPlay) {
            if (emulator) return InstallResult.Unavailable(SIMULATOR, "This is an emulator and the app wasn't installed from Google Play, so no link can be credited. Test installs from a link on a real phone through a Play testing track.")
            return InstallResult.Unavailable(NOT_PLAY_INSTALL, "The app wasn't installed from Google Play (Android Studio, adb, or another store), so no link can be credited. Use a Play internal testing track to test installs from a link.")
        }
        return InstallResult.Organic
    }

    /** the phone is an emulator: Android's own build values, nothing else */
    fun isEmulator(fingerprint: String, model: String, manufacturer: String, hardware: String, product: String, brand: String, device: String): Boolean {
        val f = fingerprint.lowercase()
        return f.startsWith("generic") || f.contains("emulator") || f.contains("/sdk_gphone") ||
            model.contains("Emulator") || model.contains("Android SDK built for") || model.startsWith("sdk_gphone") ||
            manufacturer.contains("Genymotion") || hardware == "goldfish" || hardware == "ranchu" || hardware.contains("vbox") ||
            product.startsWith("sdk") || product.contains("emulator") || product.contains("simulator") ||
            (brand.startsWith("generic") && device.startsWith("generic"))
    }

    /* ── kept between launches, as JSON ── */

    private const val KEY = "install_result"

    fun save(store: Store, r: InstallResult) = store.put(KEY, Json.write(toMap(r)))

    fun load(store: Store): InstallResult? = try {
        store.get(KEY)?.let { fromMap(Links.parse(it)) }
    } catch (_: Throwable) { null }

    fun toMap(r: InstallResult): Map<String, Any?> = when (r) {
        is InstallResult.Attributed -> mapOf("status" to "attributed", "link" to mapOf("url" to r.link.url, "path" to r.link.path, "linkId" to r.link.linkId, "utm" to r.link.utm, "campaign" to r.link.campaign, "deferred" to r.link.deferred))
        InstallResult.Organic -> mapOf("status" to "organic")
        is InstallResult.Unavailable -> mapOf("status" to "unavailable", "reason" to r.reason, "message" to r.message)
    }

    @Suppress("UNCHECKED_CAST")
    fun fromMap(m: Map<String, Any?>?): InstallResult? = when (m?.get("status")) {
        "attributed" -> (m["link"] as? Map<String, Any?>)?.let { l ->
            val id = l["linkId"] as? String ?: return null
            InstallResult.Attributed(ClearlookLink(l["url"] as? String ?: "", l["path"] as? String ?: "/", id,
                (l["utm"] as? Map<String, Any?>)?.mapValues { it.value?.toString() ?: "" } ?: emptyMap(), l["campaign"] as? String ?: "", l["deferred"] as? Boolean ?: true))
        }
        "organic" -> InstallResult.Organic
        "unavailable" -> InstallResult.Unavailable(m["reason"] as? String ?: NETWORK, m["message"] as? String ?: "")
        else -> null
    }

    /** an app that had this SDK before DL-24: its first launch has passed, so nothing was kept */
    val notFirstLaunch = InstallResult.Unavailable(NOT_FIRST_LAUNCH, "Where this install came from is only known on its first launch, and that was before this version of Clearlook.")
}

/**
 * The same link handed over twice within [windowMs] (a router and the SDK both firing, or an
 * intent seen again) goes to the app once. Keyed by the link and the tap.
 */
internal class Dedupe(private val windowMs: Long = 2_000, private val clock: () -> Long) {
    private var lastKey: String? = null
    private var lastAt = 0L

    /** true the first time; false for the same key again within the window */
    @Synchronized fun first(key: String): Boolean {
        val t = clock()
        val again = key == lastKey && t - lastAt < windowMs
        lastKey = key
        lastAt = t
        return !again
    }
}
