import Capacitor
import Foundation

/// The Capacitor plugin "Clearlook" on iOS: the JavaScript API onto the Clearlook iOS SDK (copied
/// into Core/ by sync-core.sh; sdk/CONTRACT.md, the React Native section). Every method resolves;
/// nothing throws into the app. Links that open the app come from Capacitor's own app delegate
/// proxy (Universal Links and URL opens), so @capacitor/app is not needed.
@objc(ClearlookPlugin)
public class ClearlookPlugin: CAPPlugin, CAPBridgedPlugin {
    public let identifier = "ClearlookPlugin"
    public let jsName = "Clearlook"
    public let pluginMethods: [CAPPluginMethod] = [
        CAPPluginMethod(name: "start", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "track", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "screen", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "assistantOpen", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "identify", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "setUserId", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "reset", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "setConsent", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "optOut", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "optIn", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "isOptedOut", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "addBreadcrumb", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "flush", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "contact", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "captureError", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "testCrash", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "getInitialLink", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "installResult", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "createLink", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "inviteLink", returnType: CAPPluginReturnPromise),
        CAPPluginMethod(name: "qualifyReferral", returnType: CAPPluginReturnPromise),
    ]

    private var started = false
    /// links that arrived before JavaScript called init; handed to the SDK once it starts
    private var waiting: [URL] = []
    private var subscription: ClearlookLinks.Subscription?

    override public func load() {
        let nc = NotificationCenter.default
        nc.addObserver(self, selector: #selector(opened(_:)), name: .capacitorOpenUniversalLink, object: nil)
        nc.addObserver(self, selector: #selector(opened(_:)), name: .capacitorOpenURL, object: nil)
        // the link the app was launched with, if Capacitor saw it before this plugin loaded
        if let u = ApplicationDelegateProxy.shared.lastURL { waiting.append(u) }
    }

    @objc private func opened(_ n: Notification) {
        guard let u = n.userInfo?["url"] as? URL else { return }
        DispatchQueue.main.async { self.take(u) }
    }

    /// main thread: a URL that opened the app goes to the SDK, which ignores what isn't a Clearlook
    /// link (not https, another domain, a Firebase Auth /__/auth/ link)
    private func take(_ u: URL) {
        guard u.scheme == "https", !ClearlookLinks.isAuthLink(u) else { return }
        if started { ClearlookLinks.shared.handle(u) } else if !waiting.contains(u) { waiting.append(u) }
    }

    @objc func start(_ call: CAPPluginCall) {
        let key = (call.getString("key") ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !key.isEmpty else {
            NSLog("[Clearlook] init: the project key is empty. Pass the key from the App page: Clearlook.init('pk_live_...')")
            return call.resolve()
        }
        let o = call.getObject("options") ?? [:]
        func b(_ k: String, _ d: Bool) -> Bool { (o[k] as? Bool) ?? (o[k] as? NSNumber)?.boolValue ?? d }
        func n(_ k: String) -> NSNumber? { o[k] as? NSNumber }
        let options = ClearlookOptions(
            host: (o["host"] as? String).flatMap { $0.isEmpty ? nil : $0 } ?? "https://app.clearlook.dev",
            autoScreens: false, // Capacitor draws every screen in one web view: the router names them
            crashes: b("crashes", true),
            contactTaps: b("contactTaps", true),
            kidsMode: b("kidsMode", false),
            flushIntervalSec: n("flushIntervalSec")?.doubleValue ?? 30,
            debug: (o["debug"] as? Bool) ?? n("debug")?.boolValue,
            hangThresholdMs: n("hangThresholdMs")?.intValue ?? 2000,
            linkDomains: (o["linkDomains"] as? [Any])?.compactMap { $0 as? String } ?? [],
            iosDeferral: b("iosDeferral", false)
        )
        Clearlook.start(key: key, options: options, wrapper: o["wrapper"] as? String)
        DispatchQueue.main.async {
            if !self.started {
                self.started = true
                // every link the SDK resolves reaches JavaScript, kept until a listener is there
                self.subscription = ClearlookLinks.shared.onLink { [weak self] l in
                    self?.notifyListeners("link", data: Self.linkObject(l), retainUntilConsumed: true)
                }
                let w = self.waiting
                self.waiting = []
                w.forEach { self.take($0) }
            }
            call.resolve()
        }
    }

    @objc func track(_ call: CAPPluginCall) {
        if let name = call.getString("name") {
            let props = call.getObject("props") as [String: Any]?
            if name == "$purchase", let p = props {
                Clearlook.purchase(amount: (p["amount"] as? NSNumber)?.doubleValue ?? 0, currency: p["currency"] as? String ?? "", productId: p["product_id"] as? String)
            } else {
                Clearlook.track(name, props)
            }
        }
        call.resolve()
    }

    @objc func screen(_ call: CAPPluginCall) {
        if let name = call.getString("name") { Clearlook.screen(name, call.getObject("props") as [String: Any]?) }
        call.resolve()
    }

    // DL-45: an AI assistant opened the app and the platform said so (an App Intent)
    @objc func assistantOpen(_ call: CAPPluginCall) {
        Clearlook.assistantOpen(source: call.getString("source") ?? "other", action: call.getString("action"), path: call.getString("path"), via: "app_intent")
        call.resolve()
    }

    @objc func identify(_ call: CAPPluginCall) {
        if let id = call.getString("userId") { Clearlook.identify(id) }
        call.resolve()
    }

    // DL-21, the referral kit
    @objc func setUserId(_ call: CAPPluginCall) {
        if let id = call.getString("userId") { Clearlook.setUserId(id) }
        call.resolve()
    }

    @objc func reset(_ call: CAPPluginCall) { Clearlook.reset(); call.resolve() }
    @objc func setConsent(_ call: CAPPluginCall) {
        Clearlook.setConsent(analytics: call.getBool("analytics") ?? true, replay: call.getBool("replay") ?? false, identify: call.getBool("identify") ?? false)
        call.resolve()
    }
    @objc func optOut(_ call: CAPPluginCall) { Clearlook.optOut(); call.resolve() }
    @objc func optIn(_ call: CAPPluginCall) { Clearlook.optIn(); call.resolve() }
    @objc func isOptedOut(_ call: CAPPluginCall) { call.resolve(["value": Clearlook.isOptedOut()]) }
    @objc func addBreadcrumb(_ call: CAPPluginCall) {
        if let m = call.getString("message") { Clearlook.addBreadcrumb(m, call.getObject("props") as [String: Any]?) }
        call.resolve()
    }
    @objc func flush(_ call: CAPPluginCall) { Clearlook.flush(); call.resolve() }
    @objc func contact(_ call: CAPPluginCall) {
        if let s = call.getString("url"), let u = URL(string: s) { Clearlook.recordContact(u) }
        call.resolve()
    }
    @objc func qualifyReferral(_ call: CAPPluginCall) {
        ClearlookLinks.shared.qualifyReferral(call.getString("event") ?? "signup")
        call.resolve()
    }

    @objc func captureError(_ call: CAPPluginCall) {
        let frames = (call.getArray("frames") as [Any]?)?.compactMap { $0 as? [String: Any] } ?? []
        Clearlook.captureWrapperError(type: call.getString("type") ?? "js", exceptionType: call.getString("exceptionType") ?? "Error",
                                      message: call.getString("message") ?? "", frames: frames,
                                      fatal: call.getBool("fatal") ?? false, props: call.getObject("props") as [String: Any]?)
        call.resolve()
    }

    @objc func testCrash(_ call: CAPPluginCall) {
        call.resolve()
        DispatchQueue.main.async { Clearlook.testCrash() }
    }

    /* ── links (Deep Links PRD DL-10) ── */

    @objc func getInitialLink(_ call: CAPPluginCall) {
        guard started else { return call.resolve([:]) } // init first: JavaScript asks after it
        ClearlookLinks.shared.getInitialLink { l in
            call.resolve(l.map { ["link": Self.linkObject($0)] } ?? [:])
        }
    }

    // DL-24: where this install came from
    @objc func installResult(_ call: CAPPluginCall) {
        ClearlookLinks.shared.getInstallResult { r in
            switch r {
            case .attributed(let l): call.resolve(["status": "attributed", "link": Self.linkObject(l)])
            case .organic: call.resolve(["status": "organic"])
            case .unavailable(let reason, let message): call.resolve(["status": "unavailable", "reason": reason, "message": message])
            }
        }
    }

    @objc func createLink(_ call: CAPPluginCall) {
        ClearlookLinks.shared.shorten(call.getString("longLink") ?? "") { call.resolve(["url": $0]) }
    }

    @objc func inviteLink(_ call: CAPPluginCall) {
        ClearlookLinks.shared.invite(call.getString("longLink") ?? "") { url in
            call.resolve(url.map { ["url": $0] } ?? [:])
        }
    }

    private static func linkObject(_ l: ClearlookLink) -> [String: Any] {
        ["url": l.url, "path": l.path, "linkId": l.linkId, "utm": l.utm, "campaign": l.campaign, "deferred": l.deferred]
    }
}
