package dev.clearlook

import dev.clearlook.internal.MemoryStore
import dev.clearlook.internal.Referrals
import org.junit.Assert.assertEquals
import org.junit.Test

/** DL-21: what the phone sends for the referral kit, and when it stops */
class ReferralsTest {
    private data class Sent(val link: String, val click: String?, val user: String, val event: String?)

    private fun kit(answer: () -> Int): Pair<Referrals, MutableList<Sent>> {
        val sent = mutableListOf<Sent>()
        return Referrals(MemoryStore()) { l, c, u, e -> sent.add(Sent(l, c, u, e)); answer() } to sent
    }

    @Test fun signUpFromAnInvite() {
        val (r, sent) = kit { 200 }
        r.sync() // nothing yet: no invite, no user
        r.opened(mapOf("link_id" to "lnk_a", "invite" to true), "abcdefgh12")
        r.opened(mapOf("link_id" to "lnk_b", "invite" to true), "zzzzzzzz99") // the first invite counts
        r.sync() // no user yet
        assertEquals(0, sent.size)
        r.user("u_bo")
        r.sync()
        r.sync() // once
        r.qualify("signup")
        r.sync()
        r.sync()
        assertEquals(listOf(Sent("lnk_a", "abcdefgh12", "u_bo", null), Sent("lnk_a", "abcdefgh12", "u_bo", "signup")), sent)
        // someone else logs in on this phone later: not a second invitee
        r.forgetUser()
        r.user("u_cy")
        r.sync()
        assertEquals(2, sent.size)
    }

    @Test fun plainLinksAreNotInvites() {
        val (r, sent) = kit { 200 }
        r.opened(mapOf("link_id" to "lnk_a"), null)
        r.user("u_bo")
        r.qualify("")
        r.sync()
        assertEquals(0, sent.size)
    }

    @Test fun offlineTriesAgainAndARefusalIsFinal() {
        var code = 0
        val (r, sent) = kit { code }
        r.opened(mapOf("link_id" to "lnk_a", "invite" to true), null)
        r.user("u_bo")
        r.qualify("signup")
        r.sync() // offline
        r.sync() // still offline: tried again
        code = 409 // the server says no (the inviter themselves): never again
        r.sync()
        r.sync()
        assertEquals(3, sent.size)
    }
}
