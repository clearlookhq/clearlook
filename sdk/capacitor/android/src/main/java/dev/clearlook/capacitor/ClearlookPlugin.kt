package dev.clearlook.capacitor

import android.content.Intent
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.util.Log
import com.getcapacitor.JSArray
import com.getcapacitor.JSObject
import com.getcapacitor.Plugin
import com.getcapacitor.PluginCall
import com.getcapacitor.PluginMethod
import com.getcapacitor.annotation.CapacitorPlugin
import dev.clearlook.Clearlook
import dev.clearlook.ClearlookLink
import dev.clearlook.ClearlookLinks
import dev.clearlook.ClearlookOptions
import dev.clearlook.InstallResult
import org.json.JSONArray
import org.json.JSONObject

/**
 * The Capacitor plugin "Clearlook": the JavaScript API onto the Clearlook Android SDK
 * (sdk/CONTRACT.md, the React Native section). Every method resolves; nothing throws into the app.
 * Links that open the app come from the Activity's intent (the first one) and onNewIntent (the
 * rest), so @capacitor/app is not needed.
 */
@CapacitorPlugin(name = "Clearlook")
class ClearlookPlugin : Plugin() {
    @Volatile private var started = false

    /** runs [f] and resolves the call; a failure is logged and the call still resolves */
    private fun safe(call: PluginCall, what: String, f: () -> Unit) {
        try { f() } catch (t: Throwable) { Log.w(TAG, "$what ignored", t) }
        call.resolve()
    }

    @PluginMethod
    fun start(call: PluginCall) = safe(call, "init") {
        val key = call.getString("key") ?: ""
        if (key.isBlank()) {
            Log.w(TAG, "init: the project key is empty. Pass the key from the App page: Clearlook.init('pk_live_...')")
            return@safe
        }
        val o = call.getObject("options") ?: JSObject()
        Clearlook.init(
            context.applicationContext, key,
            ClearlookOptions(
                host = o.optString("host").ifBlank { "https://app.clearlook.dev" },
                autoScreens = false, // Capacitor draws every screen in one web view: the router names them
                crashes = o.optBoolean("crashes", true),
                contactTaps = o.optBoolean("contactTaps", true),
                kidsMode = o.optBoolean("kidsMode", false),
                flushIntervalSec = o.optInt("flushIntervalSec", 30),
                debug = if (o.has("debug") && !o.isNull("debug")) o.optBoolean("debug") else null,
                wrapper = o.optString("wrapper").ifBlank { null },
                linkDomains = strings(o.optJSONArray("linkDomains")),
            ),
        )
        if (!started) {
            started = true
            // every link the SDK resolves reaches JavaScript, kept until a listener is there
            ClearlookLinks.onLink { l -> notifyListeners("link", linkObject(l), true) }
            // the link the app was opened with: the Activity was made before JavaScript called init
            activity?.let { a -> Clearlook.handleIntent(a.intent, referrerOf(a)) }
        }
    }

    /** a link while the app runs (launchMode singleTask, as Capacitor's template has it) */
    override fun handleOnNewIntent(intent: Intent?) {
        super.handleOnNewIntent(intent)
        try {
            if (started && intent != null) Clearlook.handleIntent(intent, activity?.let { referrerOf(it) })
        } catch (t: Throwable) {
            Log.w(TAG, "a link ignored", t)
        }
    }

    @PluginMethod fun track(call: PluginCall) = safe(call, "track") { Clearlook.track(call.getString("name") ?: return@safe, map(call.getObject("props"))) }
    @PluginMethod fun screen(call: PluginCall) = safe(call, "screen") { Clearlook.screen(call.getString("name") ?: return@safe, map(call.getObject("props"))) }
    // DL-45: an AI assistant opened the app and the platform said so (an App Action, a hand-off)
    @PluginMethod fun assistantOpen(call: PluginCall) = safe(call, "assistantOpen") {
        Clearlook.assistantOpen(call.getString("source") ?: "other", call.getString("action"), call.getString("path"), "app_action")
    }
    @PluginMethod fun identify(call: PluginCall) = safe(call, "identify") { Clearlook.identify(call.getString("userId") ?: return@safe) }
    // DL-21, the referral kit
    @PluginMethod fun setUserId(call: PluginCall) = safe(call, "setUserId") { Clearlook.setUserId(call.getString("userId") ?: return@safe) }
    @PluginMethod fun reset(call: PluginCall) = safe(call, "reset") { Clearlook.reset() }
    @PluginMethod fun setConsent(call: PluginCall) = safe(call, "setConsent") {
        Clearlook.setConsent(call.getBoolean("analytics", true) ?: true, call.getBoolean("replay", false) ?: false, call.getBoolean("identify", false) ?: false)
    }
    @PluginMethod fun optOut(call: PluginCall) = safe(call, "optOut") { Clearlook.optOut() }
    @PluginMethod fun optIn(call: PluginCall) = safe(call, "optIn") { Clearlook.optIn() }
    @PluginMethod fun isOptedOut(call: PluginCall) {
        val v = try { Clearlook.isOptedOut() } catch (_: Throwable) { false }
        call.resolve(JSObject().put("value", v))
    }
    @PluginMethod fun addBreadcrumb(call: PluginCall) = safe(call, "addBreadcrumb") { Clearlook.addBreadcrumb(call.getString("message") ?: return@safe, map(call.getObject("props"))) }
    @PluginMethod fun flush(call: PluginCall) = safe(call, "flush") { Clearlook.flush() }
    @PluginMethod fun contact(call: PluginCall) = safe(call, "contact") { Clearlook.contactTapped(call.getString("url") ?: return@safe) }
    @PluginMethod fun qualifyReferral(call: PluginCall) = safe(call, "qualifyReferral") { ClearlookLinks.qualifyReferral(call.getString("event") ?: "signup") }

    @PluginMethod fun captureError(call: PluginCall) = safe(call, "captureError") {
        @Suppress("UNCHECKED_CAST")
        val frames = (fromJson(call.getArray("frames")) as? List<Map<String, Any?>>) ?: emptyList()
        Clearlook.captureForeign(
            call.getString("type") ?: "js", call.getString("exceptionType") ?: "Error", call.getString("message") ?: "",
            frames, call.getBoolean("fatal", false) ?: false, map(call.getObject("props")),
        )
    }

    @PluginMethod fun testCrash(call: PluginCall) {
        call.resolve()
        Handler(Looper.getMainLooper()).post { Clearlook.testCrash() }
    }

    /* ── links (Deep Links PRD DL-10) ── */

    @PluginMethod fun getInitialLink(call: PluginCall) = answer(call) {
        ClearlookLinks.getInitialLink { l -> call.resolve(JSObject().apply { if (l != null) put("link", linkObject(l)) }) }
    }

    // DL-24: where this install came from
    @PluginMethod fun installResult(call: PluginCall) = answer(call) {
        ClearlookLinks.getInstallResult { r -> call.resolve(installObject(r)) }
    }

    @PluginMethod fun createLink(call: PluginCall) = answer(call) {
        val long = call.getString("longLink") ?: ""
        ClearlookLinks.shorten(long) { url -> call.resolve(JSObject().put("url", url)) }
    }

    @PluginMethod fun inviteLink(call: PluginCall) = answer(call) {
        ClearlookLinks.invite(call.getString("longLink") ?: "") { url -> call.resolve(JSObject().apply { if (url != null) put("url", url) }) }
    }

    /** a call that answers later: if starting it fails, it answers { } now, so JavaScript never waits forever */
    private fun answer(call: PluginCall, f: () -> Unit) {
        try { f() } catch (t: Throwable) {
            Log.w(TAG, "${call.methodName} answered empty", t)
            call.resolve(JSObject())
        }
    }

    /* ── shapes ── */

    private fun linkObject(l: ClearlookLink): JSObject = JSObject().apply {
        put("url", l.url)
        put("path", l.path)
        put("linkId", l.linkId)
        put("utm", JSObject().apply { l.utm.forEach { (k, v) -> put(k, v) } })
        put("campaign", l.campaign)
        put("deferred", l.deferred)
    }

    private fun installObject(r: InstallResult): JSObject = JSObject().apply {
        when (r) {
            is InstallResult.Attributed -> { put("status", "attributed"); put("link", linkObject(r.link)) }
            is InstallResult.Unavailable -> { put("status", "unavailable"); put("reason", r.reason); put("message", r.message) }
            else -> put("status", "organic")
        }
    }

    private fun referrerOf(a: android.app.Activity): Uri? = try { a.referrer } catch (_: Throwable) { null }

    private fun strings(a: JSONArray?): List<String> =
        if (a == null) emptyList() else (0 until a.length()).mapNotNull { a.optString(it).takeIf { s -> s.isNotBlank() } }

    @Suppress("UNCHECKED_CAST")
    private fun map(o: JSONObject?): Map<String, Any?>? = try { fromJson(o) as? Map<String, Any?> } catch (_: Throwable) { null }

    private fun fromJson(v: Any?): Any? = when (v) {
        null, JSONObject.NULL -> null
        is JSONObject -> v.keys().asSequence().associateWith { fromJson(v.opt(it)) }
        is JSArray, is JSONArray -> (v as JSONArray).let { a -> (0 until a.length()).map { fromJson(a.opt(it)) } }
        else -> v
    }

    private companion object { const val TAG = "Clearlook" }
}
