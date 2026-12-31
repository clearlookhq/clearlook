package dev.clearlook

import android.app.Activity
import android.app.ActivityManager
import android.app.Application
import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import dev.clearlook.internal.Breadcrumbs
import dev.clearlook.internal.Contact
import dev.clearlook.internal.CrashFiles
import dev.clearlook.internal.Crashes
import dev.clearlook.internal.Device
import dev.clearlook.internal.DiskQueue
import dev.clearlook.internal.Events
import dev.clearlook.internal.Dedupe
import dev.clearlook.internal.HttpTransport
import dev.clearlook.internal.Installs
import dev.clearlook.internal.Json
import dev.clearlook.internal.LinkClient
import dev.clearlook.internal.Referrals
import dev.clearlook.internal.Links
import dev.clearlook.internal.Ndk
import dev.clearlook.internal.Sender
import dev.clearlook.internal.State
import dev.clearlook.internal.Store
import dev.clearlook.internal.Watchdog
import com.android.installreferrer.api.InstallReferrerClient
import com.android.installreferrer.api.InstallReferrerStateListener
import java.io.File
import java.security.MessageDigest
import java.util.Locale
import java.util.TimeZone
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledExecutorService
import java.util.concurrent.TimeUnit

/**
 * Clearlook for Android: who uses the app, where it breaks, and who taps to contact you.
 *
 *   Clearlook.init(this, "pk_live_...")           in Application.onCreate
 *   Clearlook.track("order_placed", mapOf("value" to 5000, "currency" to "NGN"))
 *
 * No advertising ID, no device ID: a random install id that changes every day. Nothing here can
 * crash or slow the app: every call is wrapped, and all the work runs on one background thread.
 */
object Clearlook {
    const val VERSION = "0.0.3"
    private const val TAG = "Clearlook"

    @Volatile private var engine: Engine? = null
    private val mainHandler by lazy { Handler(Looper.getMainLooper()) }

    internal fun engineNow(): Engine? = engine

    /** a callback for the app, on the main thread, never throwing into it */
    internal fun onMain(f: () -> Unit) { mainHandler.post { try { f() } catch (t: Throwable) { Log.w(TAG, "a link callback threw", t) } } }

    @JvmStatic @JvmOverloads
    fun init(context: Context, key: String, options: ClearlookOptions = ClearlookOptions()) = safe {
        if (engine != null) return@safe // later calls are ignored
        val start = SystemClock.elapsedRealtime()
        engine = Engine(context.applicationContext as Application, key, options).also { it.start() }
        if (engine?.debug == true) Log.d(TAG, "started in ${SystemClock.elapsedRealtime() - start} ms")
    }

    @JvmStatic @JvmOverloads
    fun track(name: String, props: Map<String, Any?>? = null) = safe { engine?.track(name, props) }

    @JvmStatic @JvmOverloads
    fun screen(name: String, props: Map<String, Any?>? = null) = safe { engine?.screen(name, props) }

    /** link events to your own user id (after login); off unless you call it */
    @JvmStatic fun identify(userId: String) = safe { engine?.identify(userId) }

    @JvmStatic fun reset() = safe { engine?.reset() }

    /**
     * The person using the app, by your app's own id (never an email or phone number), after
     * sign-up or log-in. It links analytics to them (as [identify] does, hashed) and, when an
     * invite link opened the app, records who invited them (the referral kit).
     */
    @JvmStatic fun setUserId(userId: String) = safe { engine?.setUserId(userId) }

    @JvmStatic @JvmOverloads
    fun setConsent(analytics: Boolean = true, replay: Boolean = false, identify: Boolean = false) = safe { engine?.consent(analytics, identify) }

    @JvmStatic fun optOut() = safe { engine?.optOut(true) }
    @JvmStatic fun optIn() = safe { engine?.optOut(false) }
    @JvmStatic fun isOptedOut(): Boolean = engine?.state?.optedOut ?: false

    @JvmStatic @JvmOverloads
    fun captureError(error: Throwable, props: Map<String, Any?>? = null) = safe { engine?.captureError(error, props) }

    @JvmStatic @JvmOverloads
    fun addBreadcrumb(message: String, props: Map<String, Any?>? = null) = safe { engine?.crumbs?.add("custom", message, props) }

    @JvmStatic
    fun purchase(amount: Double, currency: String, productId: String) =
        safe { engine?.track("\$purchase", mapOf("amount" to amount, "currency" to currency, "product_id" to productId, "store" to "app")) }

    @JvmStatic fun flush() = safe { engine?.flushSoon() }

    /** a deliberate crash, to check setup; only in debug builds */
    @JvmStatic fun testCrash() {
        val e = engine ?: return
        if (!e.debug) { Log.w(TAG, "testCrash() works in debug builds only"); return }
        e.testCrashNext = true
        throw RuntimeException("Clearlook test crash: this is supposed to happen")
    }

    /**
     * Clearlook links that open the app: right away, or after the person installed the app from
     * one (Google Play's install referrer). A link that arrives before this is set waits for it.
     */
    @JvmStatic fun onLink(listener: (ClearlookLink) -> Unit) = safe { engine?.onLink(listener) }

    /** for activities that get new links while running (launchMode singleTop or singleTask): call from onNewIntent */
    @JvmStatic fun handleIntent(intent: Intent?) = safe { engine?.handleIntent(intent, null) }

    /**
     * The same, with the app that opened it (Activity.getReferrer()), so an open an AI assistant
     * handed over (Gemini, ChatGPT, Claude, Perplexity, Google Assistant) is counted as theirs.
     */
    @JvmStatic fun handleIntent(intent: Intent?, referrer: Uri?) = safe { engine?.handleIntent(intent, referrer?.toString()) }

    /**
     * An AI assistant opened the app without a link, and the platform said so: an App Action
     * (Google Assistant, Gemini) or another app's hand-off. source is one of siri, chatgpt, claude,
     * gemini, perplexity, copilot, google_assistant, alexa, meta_ai, other; action names what it asked
     * for, OpenOrder. Recorded as an open from that assistant; the person's words are never sent.
     */
    @JvmStatic @JvmOverloads fun assistantOpen(source: String, action: String? = null, path: String? = null, via: String = "app_action") =
        safe { engine?.assistantOpen(source, action, path, via) }

    /** a link the app opened itself: a contact link records its channel */
    @JvmStatic fun contactTapped(url: String) = safe { engine?.contact(url) }

    /** opens a contact link (WhatsApp, call, SMS, email, Telegram) and records the channel only */
    @JvmStatic fun openContact(context: Context, url: String) {
        contactTapped(url)
        val i = Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        context.startActivity(i)
    }

    /** for wrappers (Flutter, React Native): a non-JVM error, already split into frames */
    @JvmStatic
    fun captureForeign(type: String, exceptionType: String, message: String, frames: List<Map<String, Any?>>, fatal: Boolean, props: Map<String, Any?>?) =
        safe { engine?.captureForeign(type, exceptionType, message, frames, fatal, props) }

    private inline fun safe(f: () -> Unit) {
        try { f() } catch (t: Throwable) { try { Log.w(TAG, "ignored: ${t.message}") } catch (_: Throwable) {} }
    }
}

private class Prefs(context: Context) : Store {
    private val p = context.getSharedPreferences("dev.clearlook", Context.MODE_PRIVATE)
    override fun get(key: String): String? = p.getString(key, null)
    override fun put(key: String, value: String?) { p.edit().apply { if (value == null) remove(key) else putString(key, value) }.apply() }
}

internal class Engine(private val app: Application, key: String, private val o: ClearlookOptions) {
    companion object { const val HANDLED = "dev.clearlook.link_handled" }
    private val io: ScheduledExecutorService = Executors.newSingleThreadScheduledExecutor { r -> Thread(r, "clearlook").apply { isDaemon = true; priority = Thread.MIN_PRIORITY } }
    val state = State(Prefs(app))
    val debug = o.debug ?: ((app.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE) != 0)
    private val sdk = (o.wrapper?.let { "$it+" } ?: "") + "android/" + Clearlook.VERSION
    private val events = Events(state, sdk)
    val crumbs = Breadcrumbs()
    private val dir = File(app.noBackupFilesDir, "clearlook")
    private val queue = DiskQueue(File(dir, "queue.jsonl"))
    private val crashFiles = CrashFiles(File(dir, "crashes"))
    private val sender = Sender(queue, HttpTransport(o.host, key, app.packageName, sdk), state)
    private val links = LinkClient(o.host, key, app.packageName, sdk)
    // DL-21: the referral kit's memory; its calls go out on the background thread
    private val referrals = Referrals(Prefs(app)) { link, click, user, event -> links.referral(link, click, user, event) }
    private var linkListener: ((ClearlookLink) -> Unit)? = null
    private var pendingLink: ClearlookLink? = null
    // DL-10, all on the main thread: the opening link, who waits for it, and every listener
    private val listeners = mutableListOf<(ClearlookLink) -> Unit>()
    private var initial: ClearlookLink? = null
    private var initialDone = false
    private val initialWaiters = mutableListOf<(ClearlookLink?) -> Unit>()
    // the same link handed over twice (the SDK and a wrapper both saw it): resolved and recorded once
    private var lastUrl: String? = null
    private var lastAt = 0L
    @Volatile private var lastLink: ClearlookLink? = null
    // DL-24: a link handed over twice within 2 s reaches the app once; the install result, kept
    private val dedupe = Dedupe { SystemClock.elapsedRealtime() }
    private val prefs = Prefs(app)
    private var installResult: InstallResult? = null
    private val installWaiters = mutableListOf<(InstallResult) -> Unit>()
    private val main = Handler(Looper.getMainLooper())
    private var started = 0
    private var foregroundAt = 0L
    private var analytics = true
    private var identifyOk = true
    @Volatile var testCrashNext = false
    private var watchdog: Watchdog? = null

    fun start() {
        // what costs time runs on the background thread; init only registers callbacks
        app.registerActivityLifecycleCallbacks(Lifecycle())
        if (o.crashes) {
            installCrashHandler()
            // native crashes: last launch's report first, then a fresh empty file for this one
            val ndk = File(dir, "ndk-crash.txt")
            dir.mkdirs()
            val last = try { if (ndk.exists() && ndk.length() > 0) ndk.readText() else null } catch (_: Throwable) { null }
            last?.let { text -> Ndk.read(text)?.let { ex -> crashFiles.write(report("ndk", listOf(ex), false, false)) } }
            Ndk.start(ndk)
        }
        io.execute {
            events.device = device()
            events.network = network()
            if (state.firstOpen()) installReferrer { ref -> io.execute { firstInstall(ref) } }
            else settleInstall(Installs.load(prefs) ?: Installs.notFirstLaunch, save = false)
            state.updatedFrom(events.device.appVersion, events.device.appBuild)?.let { (v, b) ->
                record("\$app_update", mapOf("previous_version" to v, "previous_build" to b))
            }
            sendCrashes()
        }
        main.postDelayed({ settleInitial(null) }, ClearlookLinks.LAUNCH_WINDOW_MS)
        // the referrer gives up after 5 s and the server after 10 s; this only guards against a hang
        main.postDelayed({ settleInstall(InstallResult.Unavailable(InstallResult.NETWORK, "No answer about this install within 30 seconds."), save = false) }, 30_000)
        io.scheduleWithFixedDelay({ tick() }, o.flushIntervalSec.toLong(), o.flushIntervalSec.toLong(), TimeUnit.SECONDS)
        if (o.crashes) {
            watchdog = Watchdog({ main.post(it) }, { Looper.getMainLooper().thread.stackTrace }, { ms, stack -> freeze(ms, stack) }, o.anrThresholdMs)
            Thread(watchdog, "clearlook-watchdog").apply { isDaemon = true; priority = Thread.MIN_PRIORITY }.start()
        }
    }

    private fun tick() { try { sender.flush(); sendCrashes(); if (!state.optedOut) referrals.sync() } catch (_: Throwable) {} }
    fun flushSoon() { io.execute { tick() } }

    /** every event goes through here, on the background thread */
    private fun record(name: String, props: Map<String, Any?>?) {
        if (state.optedOut || !analytics) return
        val (sid, fresh) = state.session()
        if (fresh && name != "\$session_start") queue.add(Json.write(events.build("\$session_start", null, sid)))
        queue.add(Json.write(events.build(name, props, sid)))
        if (queue.count() >= Sender.BATCH) sender.flush()
    }

    fun track(name: String, props: Map<String, Any?>?) {
        if (!Events.validName(name)) { if (debug) Log.w("Clearlook", "event name \"$name\" is not allowed"); return }
        if (debug && (props?.size ?: 0) > Events.MAX_PROPS) Log.w("Clearlook", "\"$name\" has over ${Events.MAX_PROPS} properties; the rest are dropped")
        io.execute { record(name, props) }
    }

    fun screen(name: String, props: Map<String, Any?>?) {
        val n = name.take(128)
        if (n.isEmpty() || n == events.screen) return // rotation or a rebuild shows the same screen: once only
        val previous = events.screen
        events.screen = n
        crumbs.add("screen", n)
        state.countScreen()
        io.execute { record("\$screen", (props ?: emptyMap()) + mapOf("name" to n, "previous" to previous)) }
    }

    fun identify(id: String) {
        if (o.kidsMode || !identifyOk) return
        val v = sha256(id)
        events.userId = v
        io.execute { record("\$identify", mapOf("user_id" to v)) }
    }

    fun reset() { events.userId = null; referrals.forgetUser() }

    /* ── DL-21: the referral kit ── */

    fun setUserId(id: String) {
        identify(id)
        if (id.isBlank() || state.optedOut) return
        io.execute { referrals.user(id); referrals.sync() }
    }

    fun createInviteLink(p: LinkParams, cb: (String?) -> Unit) = invite(Links.buildLongLink(p), cb)

    fun invite(long: String, cb: (String?) -> Unit) {
        io.execute {
            val user = referrals.userId
            val url = if (user == null) {
                Log.w("Clearlook", "createInviteLink: call Clearlook.setUserId first, so the link knows whose invite it is")
                null
            } else try { links.invite(user, long) } catch (_: Throwable) { null }
            Clearlook.onMain { cb(url) }
        }
    }

    fun qualifyReferral(event: String) {
        if (state.optedOut) return
        io.execute { referrals.qualify(event); referrals.sync() }
    }
    fun consent(analytics: Boolean, identify: Boolean) { this.analytics = analytics; this.identifyOk = identify; if (!identify) events.userId = null }
    fun optOut(out: Boolean) { state.optedOut = out; if (out) io.execute { queue.clear() } }

    fun contact(url: String) {
        if (!o.contactTaps) return
        val ch = Contact.channel(url) ?: return
        crumbs.add("contact", ch)
        io.execute { record("\$contact", mapOf("channel" to ch, "screen" to events.screen)) }
    }

    /* ── links (Master Plan MP-4) ── */

    fun onLink(l: (ClearlookLink) -> Unit) {
        main.post {
            linkListener = l
            pendingLink?.let { pendingLink = null; l(it) }
        }
    }

    fun handleIntent(i: Intent?, referrer: String?) {
        if (i == null || i.action != Intent.ACTION_VIEW) return
        val data = i.data?.toString() ?: return
        // once per intent: the extra survives the activity being recreated
        if (i.getBooleanExtra(HANDLED, false) || !Links.candidate(data, o.linkDomains)) return
        i.putExtra(HANDLED, true)
        // DL-45: the app that opened this link, when Android passes it (the referrer, or the extra)
        val from = referrer ?: (try { i.getStringExtra(Intent.EXTRA_REFERRER_NAME) } catch (_: Throwable) { null })
        handleUrl(data, null, Links.assistantOf(from))
    }

    fun assistantOpen(source: String, action: String?, path: String?, via: String) {
        val s = source.trim().lowercase()
        record("\$deep_link", mapOf("assistant" to s, "assistant_via" to via, "assistant_action" to action?.take(80), "path" to (path ?: "/").take(200), "deferred" to false))
    }

    /* ── DL-10: the shared links API ── */

    fun handleUrl(url: String, cb: ((ClearlookLink?) -> Unit)?, assistant: String? = null) {
        if (!Links.candidate(url, o.linkDomains)) { Clearlook.onMain { cb?.invoke(null) }; return }
        val again = synchronized(this) {
            val t = SystemClock.elapsedRealtime()
            val seen = url == lastUrl && t - lastAt < 2_000
            lastUrl = url; lastAt = t
            seen
        }
        if (again) {
            // already resolved (or on its way): hand over the same link, recorded once
            io.execute { Clearlook.onMain { cb?.invoke(lastLink) } }
            return
        }
        io.execute {
            val m = links.resolve("url" to url)
            if (m == null) Clearlook.onMain { cb?.invoke(null) } else deliver(m, false, null, cb, assistant)
        }
    }

    fun initialLink(cb: (ClearlookLink?) -> Unit) {
        main.post { if (initialDone) Clearlook.onMain { cb(initial) } else initialWaiters.add(cb) }
    }

    /** DL-24: where this install came from; waits for the first launch to find out */
    fun getInstallResult(cb: (InstallResult) -> Unit) {
        main.post { val r = installResult; if (r != null) Clearlook.onMain { cb(r) } else installWaiters.add(cb) }
    }

    /** any thread: the first answer wins and, unless it was read back, is kept for later launches */
    private fun settleInstall(r: InstallResult, save: Boolean = true) {
        main.post {
            if (installResult != null) return@post
            installResult = r
            if (save) io.execute { try { Installs.save(prefs, r) } catch (_: Throwable) {} }
            val w = installWaiters.toList()
            installWaiters.clear()
            w.forEach { f -> Clearlook.onMain { f(r) } }
        }
    }

    fun addLinkListener(l: (ClearlookLink) -> Unit) {
        main.post {
            listeners.add(l)
            pendingLink?.let { p -> pendingLink = null; Clearlook.onMain { l(p) } }
        }
    }

    fun removeLinkListener(l: (ClearlookLink) -> Unit) { main.post { listeners.remove(l) } }

    fun createLink(p: LinkParams, cb: (String) -> Unit) = shorten(Links.buildLongLink(p), cb)

    fun shorten(long: String, cb: (String) -> Unit) {
        io.execute {
            val s = try { links.shorten(long) } catch (_: Throwable) { null }
            Clearlook.onMain { cb(s ?: long) }
        }
    }

    /** main thread: the first link (or none, after the launch window) settles getInitialLink */
    private fun settleInitial(l: ClearlookLink?) {
        if (initialDone) return
        initialDone = true
        initial = l
        val w = initialWaiters.toList()
        initialWaiters.clear()
        w.forEach { f -> Clearlook.onMain { f(l) } }
    }

    /** what Play's install referrer said: the referrer, when the link was clicked, or why there's none */
    private class Referrer(val value: String?, val clickSeconds: Long, val missing: String?)

    /** Play's install referrer, read once on first launch; never more than 5 seconds */
    private fun installReferrer(done: (Referrer) -> Unit) {
        val once = java.util.concurrent.atomic.AtomicBoolean(false)
        val finish = { r: Referrer -> if (once.compareAndSet(false, true)) done(r) }
        try {
            val c = InstallReferrerClient.newBuilder(app).build()
            c.startConnection(object : InstallReferrerStateListener {
                override fun onInstallReferrerSetupFinished(code: Int) {
                    val r = when (code) {
                        InstallReferrerClient.InstallReferrerResponse.OK -> try {
                            val d = c.installReferrer
                            Referrer(d.installReferrer, d.referrerClickTimestampSeconds, null)
                        } catch (_: Throwable) { Referrer(null, 0, "error") }
                        InstallReferrerClient.InstallReferrerResponse.FEATURE_NOT_SUPPORTED -> Referrer(null, 0, "not_supported")
                        InstallReferrerClient.InstallReferrerResponse.SERVICE_UNAVAILABLE -> Referrer(null, 0, "unavailable")
                        else -> Referrer(null, 0, "error")
                    }
                    try { c.endConnection() } catch (_: Throwable) {}
                    finish(r)
                }
                override fun onInstallReferrerServiceDisconnected() { finish(Referrer(null, 0, "unavailable")) }
            })
            io.schedule({ finish(Referrer(null, 0, "timeout")) }, 5, TimeUnit.SECONDS)
        } catch (_: Throwable) {
            finish(Referrer(null, 0, "not_supported")) // no Play Store on this phone
        }
    }

    /** $install carries the link it came from (checked by the server first) and the signing key
     *  (so "Test my setup" can spot a missing one) */
    private fun firstInstall(ref: Referrer) {
        val token = Links.tokenOf(ref.value)
        val props = mutableMapOf<String, Any?>("store" to installer())
        signing()?.let { props["signing_sha256"] = it }
        ref.missing?.let { props["referrer"] = it }
        var m: Map<String, Any?>? = null
        var code = 0
        if (token != null) {
            val (c, answer) = links.resolveInstallStatus(token, ref.clickSeconds)
            code = c
            m = if (c in 200..299) answer else null
            props["link_id"] = token.substringBefore('.')
            props["click_id"] = token.substringAfter('.', "")
            if (m?.get("first") == false) props["link_replay"] = true
        }
        record("\$install", props)
        settleInstall(Installs.decide(ref.missing, token != null, code, m?.let { linkOf(it, true) }, emulator(), installer() == "play"))
        if (token != null && m != null) deliver(m, true, token.substringAfter('.', ""))
    }

    private fun emulator(): Boolean = try {
        Installs.isEmulator(Build.FINGERPRINT ?: "", Build.MODEL ?: "", Build.MANUFACTURER ?: "", Build.HARDWARE ?: "", Build.PRODUCT ?: "", Build.BRAND ?: "", Build.DEVICE ?: "")
    } catch (_: Throwable) { false }

    @Suppress("UNCHECKED_CAST")
    private fun linkOf(m: Map<String, Any?>, deferred: Boolean): ClearlookLink? {
        val id = m["link_id"] as? String ?: return null
        val utm = (m["utm"] as? Map<String, Any?>)?.mapValues { it.value?.toString() ?: "" } ?: emptyMap()
        return ClearlookLink(m["url"] as? String ?: "", m["path"] as? String ?: "/", id, utm, m["campaign"] as? String ?: "", deferred)
    }

    private fun deliver(m: Map<String, Any?>, deferred: Boolean, click: String?, cb: ((ClearlookLink?) -> Unit)? = null, assistant: String? = null) {
        val id = m["link_id"] as? String ?: return Clearlook.onMain { cb?.invoke(null) }
        val path = m["path"] as? String ?: "/"
        // the same link again within 2 s (a router and the SDK both firing): handed over once, recorded once
        if (!dedupe.first(id + "|" + (click ?: m["click_id"] as? String ?: "") + "|" + path)) {
            val same = lastLink
            Clearlook.onMain { cb?.invoke(same) }
            return
        }
        referrals.opened(m, click ?: m["click_id"] as? String)
        val old = Links.tooOld(events.device.appBuild, m["min_version"] as? String)
        val props = mutableMapOf<String, Any?>("link_id" to id, "click_id" to click, "deferred" to deferred, "path" to path.take(200), "update_needed" to old)
        if (assistant != null) { props["assistant"] = assistant; props["assistant_via"] = "handoff" }
        record("\$deep_link", props)
        if (old) { main.post { openStore() }; Clearlook.onMain { cb?.invoke(null) }; return }
        val link = linkOf(m, deferred) ?: return Clearlook.onMain { cb?.invoke(null) }
        lastLink = link
        main.post {
            settleInitial(link)
            val l = linkListener
            if (l == null && listeners.isEmpty()) pendingLink = link
            l?.let { f -> Clearlook.onMain { f(link) } }
            listeners.toList().forEach { f -> Clearlook.onMain { f(link) } }
            cb?.let { f -> Clearlook.onMain { f(link) } }
        }
    }

    private fun openStore() {
        val pkg = app.packageName
        for (u in listOf("market://details?id=$pkg", "https://play.google.com/store/apps/details?id=$pkg")) {
            try { app.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(u)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)); return } catch (_: Throwable) {}
        }
    }

    private fun signing(): String? = try {
        val pm = app.packageManager
        val der = if (Build.VERSION.SDK_INT >= 28) {
            val si = pm.getPackageInfo(app.packageName, PackageManager.GET_SIGNING_CERTIFICATES).signingInfo
            if (si == null) null else (if (si.hasMultipleSigners()) si.apkContentsSigners else si.signingCertificateHistory)?.lastOrNull()?.toByteArray()
        } else {
            @Suppress("DEPRECATION") pm.getPackageInfo(app.packageName, PackageManager.GET_SIGNATURES).signatures?.firstOrNull()?.toByteArray()
        }
        der?.let { Links.fingerprint(it) }
    } catch (_: Throwable) { null }

    /* ── crashes ── */

    private fun report(type: String, exceptions: List<Map<String, Any?>>, handled: Boolean, test: Boolean, durationMs: Long = 0): String {
        val sid = state.session().first
        val base = events.build("", null, sid).toMutableMap()
        base.remove("event"); base.remove("props")
        base["type"] = type
        base["handled"] = handled
        base["test"] = test
        if (durationMs > 0) base["duration_ms"] = durationMs
        base["exceptions"] = exceptions
        base["breadcrumbs"] = if (o.kidsMode) emptyList() else crumbs.all()
        base["free_memory_bucket"] = Crashes.memoryBucket(Runtime.getRuntime().let { it.maxMemory() - (it.totalMemory() - it.freeMemory()) })
        return Json.write(base)
    }

    private fun installCrashHandler() {
        val previous = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { t, e ->
            try {
                if (!state.optedOut) crashFiles.write(report(if (e is OutOfMemoryError) "oom" else "jvm", Crashes.exceptions(e, app.packageName), false, testCrashNext))
            } catch (_: Throwable) {}
            previous?.uncaughtException(t, e)
        }
    }

    fun captureError(e: Throwable, props: Map<String, Any?>?) {
        if (state.optedOut) return
        val json = report("error", Crashes.exceptions(e, app.packageName), true, false)
        io.execute { crashFiles.write(json); sendCrashes() }
    }

    fun captureForeign(type: String, exceptionType: String, message: String, frames: List<Map<String, Any?>>, fatal: Boolean, props: Map<String, Any?>?) {
        if (state.optedOut) return
        val ex = listOf(mapOf("type" to exceptionType.take(200), "value" to message.take(512), "frames" to frames.take(200)))
        val json = report(type, ex, !fatal, false)
        io.execute { crashFiles.write(json); sendCrashes() }
    }

    private fun freeze(ms: Long, stack: Array<StackTraceElement>) {
        if (state.optedOut || debugger()) return
        val ex = listOf(mapOf("type" to "ApplicationNotResponding", "value" to "The main thread was blocked for ${ms / 1000} seconds", "frames" to Crashes.frames(stack, app.packageName)))
        val json = report("anr", ex, false, false, ms)
        io.execute { crashFiles.write(json); sendCrashes() }
    }

    private fun debugger() = android.os.Debug.isDebuggerConnected()

    private fun sendCrashes() {
        for (f in crashFiles.pending()) {
            val ok = try { sender.crash(f.readText()) } catch (_: Throwable) { false }
            if (ok) f.delete() else break
        }
    }

    /* ── the phone and the app ── */

    private fun device(): Device {
        val pm = app.packageManager
        val info = try { pm.getPackageInfo(app.packageName, 0) } catch (_: Throwable) { null }
        val build = if (info == null) "" else if (Build.VERSION.SDK_INT >= 28) info.longVersionCode.toString() else @Suppress("DEPRECATION") info.versionCode.toString()
        val mem = ActivityManager.MemoryInfo().also { (app.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager).getMemoryInfo(it) }.totalMem
        val gb = mem / (1024.0 * 1024 * 1024)
        val ram = when { gb <= 2.1 -> "≤2GB"; gb <= 4.1 -> "2-4"; gb <= 8.1 -> "4-8"; else -> ">8" }
        val tablet = app.resources.configuration.smallestScreenWidthDp >= 600
        val loc = Locale.getDefault()
        return Device(
            appVersion = info?.versionName ?: "", appBuild = build, osVersion = Build.VERSION.RELEASE ?: "",
            model = "${Build.MANUFACTURER} ${Build.MODEL}".trim().take(64), deviceClass = if (tablet) "tablet" else "phone", ramBucket = ram,
            locale = if (loc.country.isNotEmpty()) "${loc.language}-${loc.country}" else loc.language, tz = TimeZone.getDefault().id, debug = debug,
        )
    }

    private fun network(): String = try {
        val cm = app.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        val caps = if (Build.VERSION.SDK_INT >= 23) cm.getNetworkCapabilities(cm.activeNetwork) else null
        when {
            caps == null -> "offline"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "wifi"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
            else -> "other"
        }
    } catch (_: Throwable) { "" }

    private fun installer(): String = try {
        val p = if (Build.VERSION.SDK_INT >= 30) app.packageManager.getInstallSourceInfo(app.packageName).installingPackageName
        else @Suppress("DEPRECATION") app.packageManager.getInstallerPackageName(app.packageName)
        if (p == "com.android.vending") "play" else "other"
    } catch (_: Throwable) { "other" }

    private fun sha256(s: String): String = MessageDigest.getInstance("SHA-256").digest(s.toByteArray()).joinToString("") { String.format("%02x", it) }

    /* ── foreground, background and screens ── */

    private inner class Lifecycle : Application.ActivityLifecycleCallbacks {
        private var cold = true

        override fun onActivityStarted(a: Activity) {
            if (started++ == 0) {
                state.foreground()
                foregroundAt = SystemClock.elapsedRealtime()
                val coldNow = cold
                cold = false
                val startMs = if (coldNow && Build.VERSION.SDK_INT >= 24) SystemClock.elapsedRealtime() - android.os.Process.getStartElapsedRealtime() else 0
                io.execute {
                    events.network = network()
                    state.endedSession()?.let { (sid, dur, screens) ->
                        queue.add(Json.write(events.build("\$session_end", mapOf("duration_ms" to dur, "screens" to screens), sid)))
                    }
                    record("\$app_open", if (coldNow) mapOf("cold" to true, "start_ms" to startMs) else mapOf("cold" to false))
                }
            }
        }

        override fun onActivityResumed(a: Activity) {
            if (o.autoScreens) Clearlook.screen(name(a))
            if (o.autoScreens) fragments(a)
        }

        override fun onActivityStopped(a: Activity) {
            if (--started == 0) {
                val fg = SystemClock.elapsedRealtime() - foregroundAt
                state.background()
                io.execute { record("\$app_background", mapOf("foreground_ms" to fg)); sender.flush() }
            }
        }

        override fun onActivityCreated(a: Activity, b: Bundle?) { if (b == null) handleIntent(a.intent, try { a.referrer?.toString() } catch (_: Throwable) { null }) }
        override fun onActivityPaused(a: Activity) {}
        override fun onActivitySaveInstanceState(a: Activity, b: Bundle) {}
        override fun onActivityDestroyed(a: Activity) {}
    }

    private val watched = java.util.WeakHashMap<Activity, Boolean>()

    /** Fragments, when the app uses AndroidX Fragments (seen at run time; nothing is added to the app) */
    private fun fragments(a: Activity) {
        if (watched.containsKey(a)) return
        watched[a] = true
        try {
            val fa = a as? androidx.fragment.app.FragmentActivity ?: return
            fa.supportFragmentManager.registerFragmentLifecycleCallbacks(object : androidx.fragment.app.FragmentManager.FragmentLifecycleCallbacks() {
                override fun onFragmentResumed(fm: androidx.fragment.app.FragmentManager, f: androidx.fragment.app.Fragment) {
                    if (f.isVisible && f.javaClass.simpleName.isNotEmpty() && !f.javaClass.name.startsWith("androidx.")) Clearlook.screen(clean(f.javaClass.simpleName, "Fragment"))
                }
            }, true)
        } catch (_: Throwable) {} // no AndroidX Fragments in this app
    }

    private fun name(a: Activity) = clean(a.javaClass.simpleName, "Activity")
    private fun clean(n: String, suffix: String) = n.removeSuffix(suffix).ifEmpty { n }
}
