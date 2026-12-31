import Foundation

/// NativeModules.Clearlook on iOS: the JavaScript API onto the Clearlook iOS SDK (sdk/CONTRACT.md).
@objc(Clearlook)
final class ClearlookModule: NSObject {
    @objc static func requiresMainQueueSetup() -> Bool { false }

    @objc(init:options:)
    func start(_ key: String, options o: NSDictionary?) {
        let o = o as? [String: Any] ?? [:]
        func b(_ k: String, _ d: Bool) -> Bool { (o[k] as? NSNumber)?.boolValue ?? d }
        let options = ClearlookOptions(
            host: o["host"] as? String ?? "https://app.clearlook.dev",
            autoScreens: false, // React Native draws in one view controller: navigation names the screens
            crashes: b("crashes", true),
            contactTaps: b("contactTaps", true),
            kidsMode: b("kidsMode", false),
            flushIntervalSec: (o["flushIntervalSec"] as? NSNumber)?.doubleValue ?? 30,
            debug: (o["debug"] as? NSNumber)?.boolValue,
            hangThresholdMs: (o["hangThresholdMs"] as? NSNumber)?.intValue ?? 2000,
            linkDomains: (o["linkDomains"] as? [String]) ?? [],
            iosDeferral: b("iosDeferral", false)
        )
        Clearlook.start(key: key, options: options, wrapper: o["wrapper"] as? String)
    }

    // DL-45: an AI assistant opened the app and the platform said so (an App Intent)
    @objc func assistantOpen(_ source: String, action: String?, path: String?, via: String?) {
        Clearlook.assistantOpen(source: source, action: action, path: path, via: via ?? "app_intent")
    }

    @objc func track(_ name: String, props: NSDictionary?) {
        if name == "$purchase", let p = props as? [String: Any] {
            Clearlook.purchase(amount: (p["amount"] as? NSNumber)?.doubleValue ?? 0, currency: p["currency"] as? String ?? "", productId: p["product_id"] as? String)
        } else {
            Clearlook.track(name, props as? [String: Any])
        }
    }
    @objc func screen(_ name: String, props: NSDictionary?) { Clearlook.screen(name, props as? [String: Any]) }
    @objc func identify(_ userId: String) { Clearlook.identify(userId) }
    @objc func reset() { Clearlook.reset() }
    @objc func setConsent(_ analytics: Bool, replay: Bool, identify: Bool) { Clearlook.setConsent(analytics: analytics, replay: replay, identify: identify) }
    @objc func optOut() { Clearlook.optOut() }
    @objc func optIn() { Clearlook.optIn() }
    @objc func isOptedOut(_ resolve: (Any?) -> Void, reject: (String?, String?, Error?) -> Void) { resolve(Clearlook.isOptedOut()) }
    @objc func addBreadcrumb(_ message: String, props: NSDictionary?) { Clearlook.addBreadcrumb(message, props as? [String: Any]) }
    @objc func flush() { Clearlook.flush() }
    @objc func contact(_ url: String) { if let u = URL(string: url) { Clearlook.recordContact(u) } }

    /* ── links (Deep Links PRD DL-10): React Native's Linking hands them over ── */

    private func linkMap(_ l: ClearlookLink?) -> Any? {
        guard let l = l else { return nil }
        return ["url": l.url, "path": l.path, "linkId": l.linkId, "utm": l.utm, "campaign": l.campaign, "deferred": l.deferred] as [String: Any]
    }

    @objc func handleLink(_ url: String, resolve: @escaping (Any?) -> Void, reject: @escaping (String?, String?, Error?) -> Void) {
        guard let u = URL(string: url), ClearlookLinks.shared.handle(u, completion: { [weak self] in resolve(self?.linkMap($0)) }) else { return resolve(nil) }
    }

    @objc func getInitialLink(_ resolve: @escaping (Any?) -> Void, reject: @escaping (String?, String?, Error?) -> Void) {
        ClearlookLinks.shared.getInitialLink { [weak self] in resolve(self?.linkMap($0)) }
    }

    @objc func createLink(_ longLink: String, resolve: @escaping (Any?) -> Void, reject: @escaping (String?, String?, Error?) -> Void) {
        ClearlookLinks.shared.shorten(longLink) { resolve($0) }
    }

    // DL-21, the referral kit
    @objc func setUserId(_ userId: String) { Clearlook.setUserId(userId) }
    // DL-24: where this install came from
    @objc func installResult(_ resolve: @escaping (Any?) -> Void, reject: @escaping (String?, String?, Error?) -> Void) {
        ClearlookLinks.shared.getInstallResult { resolve($0.map) }
    }
    @objc func qualifyReferral(_ event: String) { ClearlookLinks.shared.qualifyReferral(event) }
    @objc func inviteLink(_ longLink: String, resolve: @escaping (Any?) -> Void, reject: @escaping (String?, String?, Error?) -> Void) {
        ClearlookLinks.shared.invite(longLink) { resolve($0) }
    }

    @objc func captureError(_ e: NSDictionary) {
        let m = e as? [String: Any] ?? [:]
        Clearlook.captureWrapperError(type: m["type"] as? String ?? "js", exceptionType: m["exceptionType"] as? String ?? "Error",
                                      message: m["message"] as? String ?? "", frames: m["frames"] as? [[String: Any]] ?? [],
                                      fatal: (m["fatal"] as? NSNumber)?.boolValue ?? false, props: m["props"] as? [String: Any])
    }

    @objc func testCrash() {
        DispatchQueue.main.async { Clearlook.testCrash() }
    }
}
