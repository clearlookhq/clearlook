package dev.clearlook

/**
 * Clearlook links (Deep Links PRD DL-10), named as in Firebase Dynamic Links, the same on every
 * Clearlook SDK. Call after [Clearlook.init]. Callbacks run on the main thread and never throw
 * into the app.
 *
 *   ClearlookLinks.getInitialLink { link -> link?.let { router.go(it.path) } }
 *   val sub = ClearlookLinks.onLink { link -> router.go(link.path) }
 *   ClearlookLinks.createLink(LinkParams("go.yourapp.com", "https://yourapp.com/product/42")) { url -> share(url) }
 */
object ClearlookLinks {
    /** how long [getInitialLink] waits after start for the opening link (Play's referrer can take a moment) */
    const val LAUNCH_WINDOW_MS = 6_000L

    /** a listener added with [onLink]; [remove] stops it */
    fun interface Subscription { fun remove() }

    /** the link that opened the app (or that it was installed from), or null after [LAUNCH_WINDOW_MS]; the same answer every time */
    @JvmStatic fun getInitialLink(callback: (ClearlookLink?) -> Unit) {
        val e = Clearlook.engineNow() ?: return Clearlook.onMain { callback(null) }
        e.initialLink(callback)
    }

    /**
     * Where this install came from (DL-24): [InstallResult.Attributed] with its link,
     * [InstallResult.Organic], or [InstallResult.Unavailable] with the reason and what to do.
     * Decided on the first launch (up to a few seconds) and the same after; never throws.
     */
    @JvmStatic fun getInstallResult(callback: (InstallResult) -> Unit) {
        try {
            val e = Clearlook.engineNow() ?: return Clearlook.onMain {
                callback(InstallResult.Unavailable(InstallResult.NOT_STARTED, "Clearlook.init hasn't run yet. Call it in Application.onCreate, then ask again."))
            }
            e.getInstallResult(callback)
        } catch (_: Throwable) {}
    }

    /** every Clearlook link that opens the app while it runs, including the first one */
    @JvmStatic fun onLink(listener: (ClearlookLink) -> Unit): Subscription {
        val e = Clearlook.engineNow() ?: return Subscription {}
        e.addLinkListener(listener)
        return Subscription { e.removeLinkListener(listener) }
    }

    /**
     * A link the app was opened with that the SDK didn't see itself (wrappers, onNewIntent): asks
     * the server which link it is, records it once, and calls back with it (null: not ours).
     */
    @JvmStatic @JvmOverloads fun handle(url: String, callback: ((ClearlookLink?) -> Unit)? = null) {
        val e = Clearlook.engineNow() ?: return Clearlook.onMain { callback?.invoke(null) }
        e.handleUrl(url, callback)
    }

    /** a link to a page of your app: short (https://go.yourapp.com/~…) unless [short] is false or the server can't be reached, then the long form, which works the same */
    @JvmStatic @JvmOverloads fun createLink(params: LinkParams, short: Boolean = true, callback: (String) -> Unit) {
        val e = Clearlook.engineNow()
        if (e == null || !short) return Clearlook.onMain { callback(buildLongLink(params)) }
        e.createLink(params, callback)
    }

    /**
     * The referral kit (DL-21): a link that invites someone on behalf of the person signed in
     * ([Clearlook.setUserId] first). The same person and page always get the same link. Null
     * when there's no user id yet or the server can't be reached: don't share a plain link then,
     * or the invite won't be credited.
     *
     *   ClearlookLinks.createInviteLink(LinkParams("go.yourapp.com", "https://yourapp.com/invite")) { url -> url?.let(::share) }
     */
    @JvmStatic fun createInviteLink(params: LinkParams, callback: (String?) -> Unit) {
        val e = Clearlook.engineNow() ?: return Clearlook.onMain { callback(null) }
        e.createInviteLink(params, callback)
    }

    /**
     * The invitee did the thing you reward (default "signup"): their inviter is credited, once.
     * Call it after [Clearlook.setUserId]. It waits and retries when offline. For rewards worth
     * money, confirm from your server too (POST /api/v1/referrals/qualify with a secret key).
     */
    @JvmStatic @JvmOverloads fun qualifyReferral(event: String = "signup") {
        try { Clearlook.engineNow()?.qualifyReferral(event) } catch (_: Throwable) {}
    }

    /** for wrappers (Flutter, React Native): [createInviteLink] from a long link */
    @JvmStatic fun invite(longLink: String, callback: (String?) -> Unit) {
        val e = Clearlook.engineNow() ?: return Clearlook.onMain { callback(null) }
        e.invite(longLink, callback)
    }

    /** for wrappers (React Native): a long link made short on the server, or the long link itself */
    @JvmStatic fun shorten(longLink: String, callback: (String) -> Unit) {
        val e = Clearlook.engineNow() ?: return Clearlook.onMain { callback(longLink) }
        e.shorten(longLink, callback)
    }

    /**
     * A wa.me address that opens WhatsApp with the message and link ready to send; the person
     * picks the chat, or [to] (a number with its country code) names one. Start it with an
     * ACTION_VIEW intent. Taps count as WhatsApp in Clearlook and open your app on the right
     * screen. Put {link} in the message to place the link inside it.
     */
    @JvmStatic @JvmOverloads fun whatsAppShareUrl(link: String, message: String = "", to: String = ""): String {
        val marked = if (link.contains('?')) "$link&wa=1" else "$link?wa=1"
        val m = message.trim()
        val text = when {
            m.isEmpty() -> marked
            m.contains("{link}") -> m.replaceFirst("{link}", marked)
            else -> "$m\n$marked"
        }
        val number = to.filter { it in '0'..'9' }.trimStart('0')
        return "https://wa.me/$number?text=" + java.net.URLEncoder.encode(text, "UTF-8").replace("+", "%20")
    }

    /** the long form, built on the phone: the parameters Firebase Dynamic Links used */
    @JvmStatic fun buildLongLink(params: LinkParams): String = dev.clearlook.internal.Links.buildLongLink(params)

    /** Firebase Auth's email links (/__/auth/…) stay with Firebase Auth */
    @JvmStatic fun isAuthLink(url: String): Boolean = dev.clearlook.internal.Links.isAuth(url)
}

/** what [ClearlookLinks.createLink] makes: the Firebase Dynamic Links parameters, by name */
data class LinkParams @JvmOverloads constructor(
    /** your link domain: go.yourapp.com */
    val domain: String,
    /** the page the link opens: https://yourapp.com/product/42 */
    val link: String,
    val androidPackage: String? = null,
    val androidFallback: String? = null,
    val androidMinVersion: Int? = null,
    val iosBundleId: String? = null,
    val iosFallback: String? = null,
    val iosMinVersion: String? = null,
    val iosScheme: String? = null,
    val appStoreId: String? = null,
    val desktopFallback: String? = null,
    val skipPreview: Boolean = false,
    val title: String? = null,
    val description: String? = null,
    val image: String? = null,
    /** source, medium, campaign… (utm_ is added) */
    val utm: Map<String, String> = emptyMap(),
)
