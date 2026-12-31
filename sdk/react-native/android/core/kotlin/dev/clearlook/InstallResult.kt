package dev.clearlook

/**
 * Where this install came from (Deep Links PRD DL-24), decided once on the first launch and the
 * same answer after that. [ClearlookLinks.getInstallResult] never throws.
 *
 *   ClearlookLinks.getInstallResult { r ->
 *       when (r) {
 *           is InstallResult.Attributed -> router.go(r.link.path)
 *           InstallResult.Organic -> showWelcome()
 *           is InstallResult.Unavailable -> Log.i("app", r.message)
 *       }
 *   }
 */
sealed class InstallResult {
    /** installed from a Clearlook link: Play's install referrer named it */
    data class Attributed(val link: ClearlookLink) : InstallResult()

    /** installed from the store with no link */
    object Organic : InstallResult() { override fun toString() = "Organic" }

    /**
     * Not known, and why: [reason] is one of [SIMULATOR], [NO_PLAY_SERVICES], [NOT_PLAY_INSTALL],
     * [NETWORK], [NOT_FIRST_LAUNCH] or [NOT_STARTED]; [message] says it in words, with what to do.
     */
    data class Unavailable(val reason: String, val message: String) : InstallResult()

    companion object {
        const val SIMULATOR = "simulator"
        const val NO_PLAY_SERVICES = "no_play_services"
        const val NOT_PLAY_INSTALL = "not_play_install"
        const val IOS_DEFERRAL_OFF = "ios_deferral_off"
        const val NETWORK = "network"
        const val NOT_FIRST_LAUNCH = "not_first_launch"
        const val NOT_STARTED = "not_started"
    }
}
