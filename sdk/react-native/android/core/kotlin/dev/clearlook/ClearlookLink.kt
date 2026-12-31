package dev.clearlook

/**
 * A Clearlook link that opened the app: right away (the app was installed), or on the first
 * launch after the person installed it from the link ([deferred]).
 *
 *   Clearlook.onLink { link -> router.go(link.path) }
 */
data class ClearlookLink(
    /** the page the link points to, like https://shop.example/product/42 */
    val url: String,
    /** its path and query, ready for a router: /product/42 */
    val path: String,
    val linkId: String,
    /** the link's tags: source, medium, campaign */
    val utm: Map<String, String>,
    val campaign: String,
    /** true when the app was installed from this link and is opening for the first time */
    val deferred: Boolean,
)
