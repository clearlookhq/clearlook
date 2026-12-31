package dev.clearlook.flutter

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.os.Handler
import android.os.Looper
import dev.clearlook.Clearlook
import dev.clearlook.ClearlookLinks
import dev.clearlook.internal.Installs
import dev.clearlook.ClearlookOptions
import io.flutter.embedding.engine.plugins.FlutterPlugin
import io.flutter.embedding.engine.plugins.activity.ActivityAware
import io.flutter.embedding.engine.plugins.activity.ActivityPluginBinding
import io.flutter.plugin.common.PluginRegistry
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel

/** The Flutter side of Clearlook on Android: the method channel in sdk/CONTRACT.md, onto the SDK. */
class ClearlookPlugin : FlutterPlugin, MethodChannel.MethodCallHandler, ActivityAware, PluginRegistry.NewIntentListener {
    private var channel: MethodChannel? = null
    private var context: Context? = null
    private var activity: Activity? = null
    private var binding: ActivityPluginBinding? = null

    // links: the activity that opened the app (Dart starts Clearlook after it was created), and
    // new links while the app runs
    override fun onAttachedToActivity(b: ActivityPluginBinding) { binding = b; activity = b.activity; b.addOnNewIntentListener(this) }
    override fun onDetachedFromActivityForConfigChanges() { binding?.removeOnNewIntentListener(this); binding = null; activity = null }
    override fun onReattachedToActivityForConfigChanges(b: ActivityPluginBinding) = onAttachedToActivity(b)
    override fun onDetachedFromActivity() = onDetachedFromActivityForConfigChanges()
    override fun onNewIntent(intent: Intent): Boolean { Clearlook.handleIntent(intent, activity?.referrer); return false }

    override fun onAttachedToEngine(b: FlutterPlugin.FlutterPluginBinding) {
        context = b.applicationContext
        channel = MethodChannel(b.binaryMessenger, "dev.clearlook/sdk").also { it.setMethodCallHandler(this) }
    }

    override fun onDetachedFromEngine(b: FlutterPlugin.FlutterPluginBinding) {
        channel?.setMethodCallHandler(null)
        channel = null
    }

    @Suppress("UNCHECKED_CAST")
    private fun props(c: MethodCall): Map<String, Any?>? = c.argument<Map<String, Any?>>("props")

    override fun onMethodCall(c: MethodCall, r: MethodChannel.Result) {
        try {
            when (c.method) {
                "init" -> {
                    val o = c.argument<Map<String, Any?>>("options") ?: emptyMap()
                    Clearlook.init(
                        context!!, c.argument<String>("key") ?: "",
                        ClearlookOptions(
                            host = o["host"] as? String ?: "https://app.clearlook.dev",
                            autoScreens = false, // Flutter draws in one Activity: the navigator observer names screens
                            crashes = o["crashes"] as? Boolean ?: true,
                            contactTaps = o["contactTaps"] as? Boolean ?: true,
                            kidsMode = o["kidsMode"] as? Boolean ?: false,
                            flushIntervalSec = (o["flushIntervalSec"] as? Number)?.toInt() ?: 30,
                            debug = o["debug"] as? Boolean,
                            wrapper = c.argument<String>("wrapper"),
                            linkDomains = (o["linkDomains"] as? List<*>)?.mapNotNull { it as? String } ?: emptyList(),
                        ),
                    )
                    Clearlook.onLink { l ->
                        channel?.invokeMethod("link", mapOf("url" to l.url, "path" to l.path, "linkId" to l.linkId, "utm" to l.utm, "campaign" to l.campaign, "deferred" to l.deferred))
                    }
                    Clearlook.handleIntent(activity?.intent, activity?.referrer)
                }
                "track" -> Clearlook.track(c.argument<String>("name") ?: "", props(c))
                // DL-45: an AI assistant opened the app and the platform said so
                "assistantOpen" -> Clearlook.assistantOpen(c.argument<String>("source") ?: "other", c.argument<String>("action"), c.argument<String>("path"), c.argument<String>("via") ?: "app_action")
                "screen" -> Clearlook.screen(c.argument<String>("name") ?: "", props(c))
                "identify" -> Clearlook.identify(c.argument<String>("userId") ?: "")
                // DL-21, the referral kit (on Android the native core sees every opening link itself)
                "setUserId" -> Clearlook.setUserId(c.argument<String>("userId") ?: "")
                "qualifyReferral" -> ClearlookLinks.qualifyReferral(c.argument<String>("event") ?: "signup")
                "referralOpened" -> {}
                // DL-24: where this install came from (Play's install referrer, read by the native core)
                "installResult" -> { ClearlookLinks.getInstallResult { res -> r.success(Installs.toMap(res)) }; return }
                "installSeen" -> {} // iPhone only: on Android the native core reads the referrer itself
                "inviteLink" -> { ClearlookLinks.invite(c.argument<String>("longLink") ?: "") { u -> r.success(u) }; return }
                "reset" -> Clearlook.reset()
                "setConsent" -> Clearlook.setConsent(c.argument<Boolean>("analytics") ?: true, c.argument<Boolean>("replay") ?: false, c.argument<Boolean>("identify") ?: false)
                "optOut" -> Clearlook.optOut()
                "optIn" -> Clearlook.optIn()
                "isOptedOut" -> { r.success(Clearlook.isOptedOut()); return }
                "captureError" -> {
                    @Suppress("UNCHECKED_CAST")
                    val frames = (c.argument<List<Map<String, Any?>>>("frames") ?: emptyList())
                    Clearlook.captureForeign(
                        c.argument<String>("type") ?: "dart", c.argument<String>("exceptionType") ?: "Error",
                        c.argument<String>("message") ?: "", frames, c.argument<Boolean>("fatal") ?: false, props(c),
                    )
                }
                "addBreadcrumb" -> Clearlook.addBreadcrumb(c.argument<String>("message") ?: "", props(c))
                "flush" -> Clearlook.flush()
                "contact" -> Clearlook.contactTapped(c.argument<String>("url") ?: "")
                "testCrash" -> {
                    r.success(null)
                    // off the channel's call, so the crash is a real uncaught one on the main thread
                    Handler(Looper.getMainLooper()).post { Clearlook.testCrash() }
                    return
                }
                else -> { r.notImplemented(); return }
            }
            r.success(null)
        } catch (t: Throwable) {
            r.success(null) // never an error into the app
        }
    }
}
