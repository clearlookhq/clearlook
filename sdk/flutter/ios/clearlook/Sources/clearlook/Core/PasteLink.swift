import Foundation
#if canImport(UIKit) && !os(watchOS)
import UIKit
#endif

/* ─────────────────────────────────────────────────────────
 * IPHONE INSTALLS FROM A LINK, OPT IN (Deep Links PRD DL-9)
 *   Off unless the app asks, and the app's Clearlook settings
 *   turn it on too. The link's iPhone page copies the link
 *   only when the person taps "Copy and open the App Store".
 *   On the app's first launch, once, the SDK looks for it:
 *     1. no prompt: is there text that looks like a web address?
 *     2. only then read it (iOS may ask "Allow Paste"; No is fine)
 *     3. ours (a link domain + cl_link) → hand it over, clear it
 *   Nothing about the phone is matched, ever (P1).
 * ───────────────────────────────────────────────────────── */

enum PasteLink {
    static let checkedKey = "dev.clearlook.paste_checked"

    /// The copied link, when it is one of ours: https, one of the domains (any, when empty), with cl_link.
    static func match(_ text: String, domains: [String]) -> URL? {
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard t.count < 2048, let c = URLComponents(string: t), c.scheme == "https", let host = c.host?.lowercased(),
              let token = c.queryItems?.first(where: { $0.name == "cl_link" })?.value,
              token.hasPrefix("lnk_"), token.contains(".") else { return nil }
        let d = domains.map { $0.lowercased() }
        if !d.isEmpty && !d.contains(host) { return nil }
        return c.url
    }

    /// First launch only: the first time this is asked, on the day the app was installed.
    static func firstLook(_ defaults: UserDefaults, today: String) -> Bool {
        if defaults.bool(forKey: checkedKey) { return false }
        defaults.set(true, forKey: checkedKey)
        let installed = defaults.string(forKey: Keys.installDay)
        return installed == nil || installed == today
    }

    static func read(domains: [String], defaults: UserDefaults = .standard, done: @escaping (URL?) -> Void) {
        #if canImport(UIKit) && !os(watchOS) && !os(tvOS)
        guard firstLook(defaults, today: Time.day(Date())) else { return done(nil) }
        let pb = UIPasteboard.general
        guard pb.hasStrings else { return done(nil) }
        pb.detectPatterns(for: [.probableWebURL]) { r in
            guard case .success(let found) = r, found.contains(.probableWebURL) else { return done(nil) }
            DispatchQueue.main.async {
                // the read iOS may ask about; declined, string is nil
                guard let s = pb.string, let u = match(s, domains: domains) else { return done(nil) }
                if pb.string == s { pb.items = [] }
                done(u)
            }
        }
        #else
        done(nil)
        #endif
    }
}

extension Clearlook {
    /// iPhone installs from a link, opt in: on the app's first launch only, the Clearlook link the
    /// person copied on the link's page (Copy and open the App Store), or nil. iOS may ask the person
    /// to allow the paste; if they don't, this is nil and nothing else happens. Turn it on for the app
    /// in Clearlook (Links › App links) too. Calls back on the main thread.
    public static func linkFromPasteboard(domains: [String], completion: @escaping (URL?) -> Void) {
        PasteLink.read(domains: domains) { u in
            DispatchQueue.main.async { completion(u) }
        }
    }
}
