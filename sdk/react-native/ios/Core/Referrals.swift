import Foundation

/* ─────────────────────────────────────────────────────────
 * THE REFERRAL KIT ON THE PHONE (Deep Links PRD DL-21), the same rules as Android
 *   invite   the first invite link that opened the app (and its tap); a later one never
 *            replaces it (the first one counts)
 *   user     the app's own id for the person, from setUserId; sent only with referral calls,
 *            never with analytics (identify hashes it)
 *   event    the rewarded action from qualifyReferral, waiting to be sent
 *   sent     what the server already has ("user|event"), so nothing is sent twice
 *   for      the person it was recorded for: someone else logging in later is never a
 *            second invitee
 *   sync     after setUserId, after qualifyReferral and on start, so a call made offline goes
 *            out later; a 4xx is final, anything else is tried again
 * ───────────────────────────────────────────────────────── */

final class Referrals {
    /// POST /api/mobile/v1/referrals; calls back with the HTTP status (0: not reached)
    typealias Send = (_ linkId: String, _ clickId: String?, _ userId: String, _ event: String?, _ done: @escaping (Int) -> Void) -> Void

    private let defaults: UserDefaults
    private let send: Send
    private let lock = NSLock()
    private var busy = false

    init(defaults: UserDefaults, send: @escaping Send) {
        self.defaults = defaults
        self.send = send
    }

    private func get(_ k: String) -> String? { defaults.string(forKey: "dev.clearlook.ref_" + k) }
    private func put(_ k: String, _ v: String?) {
        if let v = v { defaults.set(v, forKey: "dev.clearlook.ref_" + k) } else { defaults.removeObject(forKey: "dev.clearlook.ref_" + k) }
    }

    /// a link the app was opened with; the server says "invite": true for invite links
    func opened(_ answer: [String: Any], click: String?) {
        lock.lock(); defer { lock.unlock() }
        guard answer["invite"] as? Bool == true, get("link") == nil, let id = answer["link_id"] as? String, !id.isEmpty else { return }
        put("link", id)
        put("click", (click ?? answer["click_id"] as? String).flatMap { $0.isEmpty ? nil : $0 })
    }

    func user(_ id: String) {
        lock.lock(); defer { lock.unlock() }
        let v = String(id.trimmingCharacters(in: .whitespacesAndNewlines).prefix(128))
        put("user", v.isEmpty ? nil : v)
    }

    var userId: String? { lock.lock(); defer { lock.unlock() }; return get("user") }

    func qualify(_ event: String) {
        lock.lock(); defer { lock.unlock() }
        let e = String(event.trimmingCharacters(in: .whitespacesAndNewlines).prefix(64))
        put("event", e.isEmpty ? "signup" : e)
    }

    /// log-out: the next person on this phone isn't the invitee
    func forgetUser() {
        lock.lock(); defer { lock.unlock() }
        put("user", nil)
    }

    func sync(_ done: (() -> Void)? = nil) {
        lock.lock()
        guard !busy, let link = get("link"), let user = get("user") else { lock.unlock(); done?(); return }
        let event = get("event")
        let want = user + "|" + (event ?? "")
        if get("sent") == want { lock.unlock(); done?(); return }
        if let owner = get("for"), owner != user { lock.unlock(); done?(); return }
        busy = true
        let click = get("click")
        lock.unlock()
        send(link, click, user, event) { code in
            self.lock.lock()
            self.busy = false
            if (200...499).contains(code) && code != 408 && code != 429 {
                self.put("sent", want)
                if (200...299).contains(code) { self.put("for", user) }
            }
            self.lock.unlock()
            done?()
        }
    }
}
