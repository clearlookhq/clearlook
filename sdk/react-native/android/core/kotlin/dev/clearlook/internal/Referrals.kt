package dev.clearlook.internal

/**
 * The referral kit's memory on the phone (Deep Links PRD DL-21):
 *   invite    the first invite link that opened the app (and its tap), kept until a referral is
 *             recorded; a later invite link never replaces it (the first one counts)
 *   user      the app's own id for the person, from setUserId; sent only with referral calls,
 *             never with analytics (identify sends a hash)
 *   event     the rewarded action from qualifyReferral, waiting to be sent
 *   sent      what the server already has ("user|event"), so nothing is sent twice
 *   for       the person the referral was recorded for: someone else logging in on this phone
 *             later is never a second invitee
 *
 * [sync] runs on the background thread: after setUserId, after qualifyReferral and on every flush,
 * so a call made offline goes out later. A 4xx answer is final (the inviter themselves, a tap
 * already used, a link that isn't an invite); anything else is tried again.
 */
internal class Referrals(
    private val store: Store,
    /** POST /api/mobile/v1/referrals; returns the HTTP status, 0 when the server wasn't reached */
    private val send: (linkId: String, clickId: String?, userId: String, event: String?) -> Int,
) {
    /** a link the app was opened with; the server says "invite": true for invite links */
    @Synchronized fun opened(answer: Map<String, Any?>, clickId: String?) {
        if (answer["invite"] != true || store.get("ref_link") != null) return
        val id = answer["link_id"] as? String ?: return
        store.put("ref_link", id)
        store.put("ref_click", clickId?.takeIf { it.isNotEmpty() })
    }

    @Synchronized fun user(id: String) { store.put("ref_user", id.trim().take(128).ifEmpty { null }) }

    /** the app's own id, for createInviteLink */
    val userId: String? get() = store.get("ref_user")

    @Synchronized fun qualify(event: String) {
        val e = event.trim().take(64).ifEmpty { "signup" }
        store.put("ref_event", e)
    }

    fun sync() {
        val link: String
        val user: String
        val event: String?
        val want: String
        synchronized(this) {
            link = store.get("ref_link") ?: return
            user = store.get("ref_user") ?: return
            event = store.get("ref_event")
            want = user + "|" + (event ?: "")
            if (store.get("ref_sent") == want) return
            val owner = store.get("ref_for")
            if (owner != null && owner != user) return
        }
        val code = try { send(link, store.get("ref_click"), user, event) } catch (_: Throwable) { 0 }
        if (code in 200..499 && code != 408 && code != 429) synchronized(this) {
            store.put("ref_sent", want)
            if (code in 200..299) store.put("ref_for", user)
        }
    }

    /** reset() on log-out: the next person on this phone isn't the invitee */
    @Synchronized fun forgetUser() { store.put("ref_user", null) }
}
