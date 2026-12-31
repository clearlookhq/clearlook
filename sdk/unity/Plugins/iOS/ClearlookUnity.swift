import Foundation

/*
 * com.clearlook.links on iOS: the C functions the C# API calls (DllImport "__Internal") onto the
 * Clearlook iOS SDK, copied into Clearlook/ by sync-core.sh. Values cross as JSON text. Answers come
 * back through a C callback, on the main thread (Unity's thread on iOS), with the request's id.
 * Nothing here throws: bad input is ignored and the answer is "null".
 */

public typealias ClearlookUnityCallback = @convention(c) (Int32, UnsafePointer<CChar>?) -> Void

private enum Bridge {
    static var started = false
    static var subscription: ClearlookLinks.Subscription?

    static func text(_ p: UnsafePointer<CChar>?) -> String? {
        guard let p = p else { return nil }
        let s = String(cString: p)
        return s.isEmpty ? nil : s
    }

    static func object(_ p: UnsafePointer<CChar>?) -> [String: Any]? {
        guard let s = text(p), let d = s.data(using: .utf8) else { return nil }
        return (try? JSONSerialization.jsonObject(with: d)) as? [String: Any]
    }

    static func json(_ v: Any?) -> String {
        guard let v = v else { return "null" }
        if let s = v as? String {
            // a bare string, as JSON
            guard let d = try? JSONSerialization.data(withJSONObject: [s]), let a = String(data: d, encoding: .utf8) else { return "null" }
            return String(a.dropFirst().dropLast())
        }
        guard JSONSerialization.isValidJSONObject(v), let d = try? JSONSerialization.data(withJSONObject: v) else { return "null" }
        return String(data: d, encoding: .utf8) ?? "null"
    }

    static func give(_ cb: ClearlookUnityCallback?, _ id: Int32, _ v: Any?) {
        guard let cb = cb else { return }
        let s = json(v)
        DispatchQueue.main.async { s.withCString { cb(id, $0) } }
    }

    static func link(_ l: ClearlookLink?) -> Any? {
        guard let l = l else { return nil }
        return ["url": l.url, "path": l.path, "linkId": l.linkId, "utm": l.utm, "campaign": l.campaign, "deferred": l.deferred] as [String: Any]
    }
}

@_cdecl("clearlook_start")
public func clearlook_start(_ key: UnsafePointer<CChar>?, _ optionsJson: UnsafePointer<CChar>?) {
    guard let key = Bridge.text(key)?.trimmingCharacters(in: .whitespacesAndNewlines), !key.isEmpty else {
        return NSLog("[Clearlook] Init: the project key is empty. Pass the key from the App page: Clearlook.Init(\"pk_live_...\")")
    }
    let o = Bridge.object(optionsJson) ?? [:]
    func b(_ k: String, _ d: Bool) -> Bool { (o[k] as? NSNumber)?.boolValue ?? d }
    let options = ClearlookOptions(
        host: (o["host"] as? String).flatMap { $0.isEmpty ? nil : $0 } ?? "https://app.clearlook.dev",
        autoScreens: false, // a game draws in one view: Clearlook.Screen names the scenes
        crashes: b("crashes", true),
        contactTaps: b("contactTaps", true),
        kidsMode: b("kidsMode", false),
        flushIntervalSec: (o["flushIntervalSec"] as? NSNumber)?.doubleValue ?? 30,
        debug: (o["debug"] as? NSNumber)?.boolValue,
        hangThresholdMs: (o["hangThresholdMs"] as? NSNumber)?.intValue ?? 2000,
        linkDomains: (o["linkDomains"] as? [Any])?.compactMap { $0 as? String } ?? [],
        iosDeferral: b("iosDeferral", false)
    )
    Clearlook.start(key: key, options: options, wrapper: o["wrapper"] as? String)
    Bridge.started = true
}

@_cdecl("clearlook_track")
public func clearlook_track(_ name: UnsafePointer<CChar>?, _ propsJson: UnsafePointer<CChar>?) {
    guard let name = Bridge.text(name) else { return }
    let props = Bridge.object(propsJson)
    if name == "$purchase", let p = props {
        Clearlook.purchase(amount: (p["amount"] as? NSNumber)?.doubleValue ?? 0, currency: p["currency"] as? String ?? "", productId: p["product_id"] as? String)
    } else {
        Clearlook.track(name, props)
    }
}

@_cdecl("clearlook_screen")
public func clearlook_screen(_ name: UnsafePointer<CChar>?, _ propsJson: UnsafePointer<CChar>?) {
    guard let name = Bridge.text(name) else { return }
    Clearlook.screen(name, Bridge.object(propsJson))
}

// DL-45: an AI assistant opened the app and the platform said so (an App Intent)
@_cdecl("clearlook_assistant_open")
public func clearlook_assistant_open(_ source: UnsafePointer<CChar>?, _ action: UnsafePointer<CChar>?, _ path: UnsafePointer<CChar>?) {
    Clearlook.assistantOpen(source: Bridge.text(source) ?? "other", action: Bridge.text(action), path: Bridge.text(path), via: "app_intent")
}

@_cdecl("clearlook_identify")
public func clearlook_identify(_ userId: UnsafePointer<CChar>?) {
    if let id = Bridge.text(userId) { Clearlook.identify(id) }
}

// DL-21, the referral kit
@_cdecl("clearlook_set_user_id")
public func clearlook_set_user_id(_ userId: UnsafePointer<CChar>?) {
    if let id = Bridge.text(userId) { Clearlook.setUserId(id) }
}

@_cdecl("clearlook_reset")
public func clearlook_reset() { Clearlook.reset() }

@_cdecl("clearlook_set_consent")
public func clearlook_set_consent(_ analytics: Bool, _ replay: Bool, _ identify: Bool) {
    Clearlook.setConsent(analytics: analytics, replay: replay, identify: identify)
}

@_cdecl("clearlook_opt_out")
public func clearlook_opt_out() { Clearlook.optOut() }

@_cdecl("clearlook_opt_in")
public func clearlook_opt_in() { Clearlook.optIn() }

@_cdecl("clearlook_is_opted_out")
public func clearlook_is_opted_out() -> Bool { Clearlook.isOptedOut() }

@_cdecl("clearlook_add_breadcrumb")
public func clearlook_add_breadcrumb(_ message: UnsafePointer<CChar>?, _ propsJson: UnsafePointer<CChar>?) {
    if let m = Bridge.text(message) { Clearlook.addBreadcrumb(m, Bridge.object(propsJson)) }
}

@_cdecl("clearlook_flush")
public func clearlook_flush() { Clearlook.flush() }

@_cdecl("clearlook_contact")
public func clearlook_contact(_ url: UnsafePointer<CChar>?) {
    if let s = Bridge.text(url), let u = URL(string: s) { Clearlook.recordContact(u) }
}

/* ── links (Deep Links PRD DL-10) ── */

/// every link the SDK resolves, from now on, with id 0 (the opening one, later ones, an install's link)
@_cdecl("clearlook_on_link")
public func clearlook_on_link(_ cb: ClearlookUnityCallback?) {
    guard Bridge.subscription == nil else { return }
    Bridge.subscription = ClearlookLinks.shared.onLink { l in Bridge.give(cb, 0, Bridge.link(l)) }
}

/// a link Unity handed over (Application.absoluteURL, deepLinkActivated); answers "null" when it isn't
/// a Clearlook link (not https, another domain, a Firebase Auth /__/auth/ link)
@_cdecl("clearlook_handle_link")
public func clearlook_handle_link(_ id: Int32, _ url: UnsafePointer<CChar>?, _ cb: ClearlookUnityCallback?) {
    guard Bridge.started, let s = Bridge.text(url), let u = URL(string: s), !ClearlookLinks.isAuthLink(u) else { return Bridge.give(cb, id, nil) }
    if !ClearlookLinks.shared.handle(u, completion: { Bridge.give(cb, id, Bridge.link($0)) }) { Bridge.give(cb, id, nil) }
}

@_cdecl("clearlook_get_initial_link")
public func clearlook_get_initial_link(_ id: Int32, _ cb: ClearlookUnityCallback?) {
    guard Bridge.started else { return Bridge.give(cb, id, nil) }
    ClearlookLinks.shared.getInitialLink { Bridge.give(cb, id, Bridge.link($0)) }
}

// DL-24: where this install came from
@_cdecl("clearlook_install_result")
public func clearlook_install_result(_ id: Int32, _ cb: ClearlookUnityCallback?) {
    ClearlookLinks.shared.getInstallResult { r in
        switch r {
        case .attributed(let l): Bridge.give(cb, id, ["status": "attributed", "link": Bridge.link(l) ?? [:]] as [String: Any])
        case .organic: Bridge.give(cb, id, ["status": "organic"])
        case .unavailable(let reason, let message): Bridge.give(cb, id, ["status": "unavailable", "reason": reason, "message": message])
        }
    }
}

@_cdecl("clearlook_create_link")
public func clearlook_create_link(_ id: Int32, _ longLink: UnsafePointer<CChar>?, _ cb: ClearlookUnityCallback?) {
    let long = Bridge.text(longLink) ?? ""
    ClearlookLinks.shared.shorten(long) { Bridge.give(cb, id, $0) }
}

@_cdecl("clearlook_invite_link")
public func clearlook_invite_link(_ id: Int32, _ longLink: UnsafePointer<CChar>?, _ cb: ClearlookUnityCallback?) {
    ClearlookLinks.shared.invite(Bridge.text(longLink) ?? "") { Bridge.give(cb, id, $0) }
}

@_cdecl("clearlook_qualify_referral")
public func clearlook_qualify_referral(_ event: UnsafePointer<CChar>?) {
    ClearlookLinks.shared.qualifyReferral(Bridge.text(event) ?? "signup")
}
