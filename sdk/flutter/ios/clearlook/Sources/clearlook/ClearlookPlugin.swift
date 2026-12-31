import Flutter
import Foundation
import UIKit

/// The iOS side of the Flutter package: the method channel `dev.clearlook/sdk` (sdk/CONTRACT.md)
/// onto the Clearlook iOS SDK. Every call answers, none throws into the app.
public final class ClearlookPlugin: NSObject, FlutterPlugin {
    public static func register(with registrar: FlutterPluginRegistrar) {
        let channel = FlutterMethodChannel(name: "dev.clearlook/sdk", binaryMessenger: registrar.messenger())
        registrar.addMethodCallDelegate(ClearlookPlugin(), channel: channel)
    }

    public func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
        let a = call.arguments as? [String: Any] ?? [:]
        func str(_ k: String) -> String { a[k] as? String ?? "" }
        func bool(_ k: String, _ d: Bool) -> Bool { (a[k] as? NSNumber)?.boolValue ?? d }
        func props(_ k: String = "props") -> [String: Any]? { a[k] as? [String: Any] }

        switch call.method {
        case "init":
            let o = a["options"] as? [String: Any] ?? [:]
            func ob(_ k: String, _ d: Bool) -> Bool { (o[k] as? NSNumber)?.boolValue ?? d }
            let options = ClearlookOptions(
                host: o["host"] as? String ?? "https://app.clearlook.dev",
                autoScreens: false, // Flutter draws in one view controller: ClearlookObserver names the screens
                crashes: ob("crashes", true),
                contactTaps: ob("contactTaps", true),
                kidsMode: ob("kidsMode", false),
                flushIntervalSec: (o["flushIntervalSec"] as? NSNumber)?.doubleValue ?? 30,
                debug: (o["debug"] as? NSNumber)?.boolValue,
                hangThresholdMs: (o["hangThresholdMs"] as? NSNumber)?.intValue ?? 2000
            )
            // DL-24: on iPhone Dart reads the copied link and reports what it found (installSeen)
            ClearlookLinks.shared.wrapperOwnsInstall = true
            Clearlook.start(key: str("key"), options: options, wrapper: a["wrapper"] as? String)
        case "track":
            let name = str("name")
            if name == "$purchase", let p = props() {
                // the Dart purchase() goes through track; the SDK owns the $ name
                let amount = (p["amount"] as? NSNumber)?.doubleValue ?? 0
                Clearlook.purchase(amount: amount, currency: p["currency"] as? String ?? "", productId: p["product_id"] as? String)
            } else {
                Clearlook.track(name, props())
            }
        case "screen":
            Clearlook.screen(str("name"), props())
        case "assistantOpen":
            // DL-45: an AI assistant opened the app and the platform said so (an App Intent)
            Clearlook.assistantOpen(source: a["source"] as? String ?? "siri", action: a["action"] as? String, path: a["path"] as? String, via: a["via"] as? String ?? "app_intent")
        case "identify":
            Clearlook.identify(str("userId"))
        // DL-21, the referral kit; Dart resolves iPhone links, so it says when an invite opened the app
        case "setUserId":
            Clearlook.setUserId(str("userId"))
        case "qualifyReferral":
            ClearlookLinks.shared.qualifyReferral(a["event"] as? String ?? "signup")
        case "referralOpened":
            let click = str("clickId")
            ClearlookLinks.shared.rememberInvite(linkId: str("linkId"), clickId: click.isEmpty ? nil : click)
        case "inviteLink":
            ClearlookLinks.shared.invite(str("longLink")) { u in result(u) }
            return
        case "reset":
            Clearlook.reset()
        case "setConsent":
            Clearlook.setConsent(analytics: bool("analytics", true), replay: bool("replay", false), identify: bool("identify", false))
        case "optOut":
            Clearlook.optOut()
        case "optIn":
            Clearlook.optIn()
        case "isOptedOut":
            result(Clearlook.isOptedOut())
            return
        case "captureError":
            let frames = (a["frames"] as? [[String: Any]]) ?? []
            Clearlook.captureWrapperError(type: a["type"] as? String ?? "dart", exceptionType: a["exceptionType"] as? String ?? "Error",
                                          message: str("message"), frames: frames, fatal: bool("fatal", false), props: props())
        case "addBreadcrumb":
            Clearlook.addBreadcrumb(str("message"), props())
        case "flush":
            Clearlook.flush()
        case "deepLink":
            // a Clearlook link resolved in Dart: recorded as $deep_link with its link id
            if var c = URLComponents(string: str("url")) {
                c.queryItems = [URLQueryItem(name: "clearlook_link", value: str("linkId"))]
                if bool("deferred", false) {
                    c.queryItems?.append(URLQueryItem(name: "clearlook_deferred", value: str("clickId")))
                }
                if let u = c.url { Clearlook.handleLink(u) }
            }
        case "installResult":
            ClearlookLinks.shared.getInstallResult { r in result(r.map) }
            return
        case "installSeen":
            ClearlookLinks.shared.wrapperInstall(deferral: bool("deferral", false), copied: bool("copied", false),
                                                 status: (a["status"] as? NSNumber)?.intValue ?? 0, link: a["link"] as? [String: Any])
        case "pasteLink":
            // DL-9, opt in: the link copied on its iPhone page, once, on the first launch
            Clearlook.linkFromPasteboard(domains: (a["domains"] as? [String]) ?? []) { u in result(u?.absoluteString) }
            return
        case "contact":
            if let url = URL(string: str("url")) { Clearlook.recordContact(url) }
        case "testCrash":
            result(nil)
            // after the channel call returns, so it is a real crash on the main thread
            DispatchQueue.main.async { Clearlook.testCrash() }
            return
        default:
            result(FlutterMethodNotImplemented)
            return
        }
        result(nil)
    }
}
