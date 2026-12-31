import Foundation

/* ─────────────────────────────────────────────────────────
 * THE INSTALL RESULT (Deep Links PRD DL-24)
 *   Where this install came from, decided once on the first
 *   launch and the same answer after:
 *     ClearlookLinks.shared.getInstallResult { r in
 *       switch r {
 *       case .attributed(let link): router.go(link.path)
 *       case .organic: showWelcome()
 *       case .unavailable(let reason, let message): print(reason, message)
 *       }
 *     }
 *   On iPhone a link is only known when iOS deferral is on and
 *   the person tapped "Copy and open the App Store" (P1: nothing
 *   about the phone is matched). Never throws.
 * ───────────────────────────────────────────────────────── */

public enum InstallResult: Equatable {
    /// Installed from a Clearlook link.
    case attributed(ClearlookLink)
    /// Installed from the store with no link.
    case organic
    /// Not known: `reason` is simulator, ios_deferral_off, network, not_first_launch or not_started;
    /// `message` says it in words, with what to do.
    case unavailable(reason: String, message: String)

    public var reason: String? { if case .unavailable(let r, _) = self { return r }; return nil }

    /// For the Flutter and React Native bridges: status, link, reason, message.
    public var map: [String: Any] {
        switch self {
        case .attributed(let l):
            return ["status": "attributed", "link": ["url": l.url, "path": l.path, "linkId": l.linkId, "utm": l.utm, "campaign": l.campaign, "deferred": l.deferred]]
        case .organic: return ["status": "organic"]
        case .unavailable(let r, let m): return ["status": "unavailable", "reason": r, "message": m]
        }
    }

    static func from(_ m: [String: Any]?) -> InstallResult? {
        switch m?["status"] as? String {
        case "attributed":
            guard let l = m?["link"] as? [String: Any], let id = l["linkId"] as? String else { return nil }
            let url: String = l["url"] as? String ?? ""
            let path: String = l["path"] as? String ?? "/"
            let utm: [String: String] = l["utm"] as? [String: String] ?? [:]
            let campaign: String = l["campaign"] as? String ?? ""
            let deferred: Bool = l["deferred"] as? Bool ?? true
            return .attributed(ClearlookLink(url: url, path: path, linkId: id, utm: utm, campaign: campaign, deferred: deferred))
        case "organic": return .organic
        case "unavailable": return .unavailable(reason: m?["reason"] as? String ?? "network", message: m?["message"] as? String ?? "")
        default: return nil
        }
    }
}

enum Installs {
    static let key = "dev.clearlook.install_result"

    static let notStarted = InstallResult.unavailable(reason: "not_started", message: "Clearlook.start hasn't run yet. Call it in your app's init, then ask again.")
    static let notFirstLaunch = InstallResult.unavailable(reason: "not_first_launch", message: "Where this install came from is only known on its first launch, and that was before this version of Clearlook.")

    /// copied: a link of ours was on the clipboard; status: the server's answer to it (0: not reached)
    static func decide(deferral: Bool, copied: Bool, status: Int, link: ClearlookLink?, simulator: Bool) -> InstallResult {
        if let link = link { return .attributed(link) }
        if copied {
            if status == 404 || status == 410 { return .organic } // the link is gone: no link we can name
            return .unavailable(reason: "network", message: "The app was installed from a Clearlook link, but the server couldn't be reached to read it (\(status == 0 ? "no connection" : "it answered \(status)")). The link is not opened.")
        }
        if simulator {
            return .unavailable(reason: "simulator", message: "This is the iOS Simulator: apps here never come from the App Store, so no link can be credited. Test installs from a link on a real iPhone with TestFlight.")
        }
        if !deferral {
            return .unavailable(reason: "ios_deferral_off", message: "On iPhone a link survives the App Store only when iOS deferral is on (ClearlookOptions iosDeferral: true, and on in the app's Clearlook settings). It is off, so this install can't be told apart from one with no link.")
        }
        return .organic
    }

    static func load(_ d: UserDefaults) -> InstallResult? {
        guard let s = d.string(forKey: key), let data = s.data(using: .utf8) else { return nil }
        return InstallResult.from(JSON.object(data))
    }

    static func save(_ r: InstallResult, _ d: UserDefaults) {
        if let data = JSON.data(r.map), let s = String(data: data, encoding: .utf8) { d.set(s, forKey: key) }
    }

    static var simulator: Bool {
        #if targetEnvironment(simulator)
        return true
        #else
        return false
        #endif
    }
}

/// The same link handed over twice within `window` seconds (a router and the SDK both firing)
/// goes to the app once.
final class Dedupe {
    private let window: TimeInterval
    private let clock: () -> Date
    private var lastKey: String?
    private var lastAt = Date.distantPast
    private let lock = NSLock()

    init(window: TimeInterval = 2, clock: @escaping () -> Date = Date.init) { self.window = window; self.clock = clock }

    /// true the first time; false for the same key again within the window
    func first(_ key: String) -> Bool {
        lock.lock(); defer { lock.unlock() }
        let t = clock()
        let again = key == lastKey && t.timeIntervalSince(lastAt) < window
        lastKey = key
        lastAt = t
        return !again
    }
}
