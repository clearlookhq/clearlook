import Foundation

/* ─────────────────────────────────────────────────────────
 * CLEARLOOK LINKS ON iOS (Deep Links PRD DL-10)
 *   The same API as every Clearlook SDK, named as in Firebase
 *   Dynamic Links:
 *     ClearlookLinks.shared.getInitialLink { link in … }
 *     let sub = ClearlookLinks.shared.onLink { link in … }
 *     ClearlookLinks.shared.handle(url)   ← from onOpenURL /
 *        scene(_:continue:) / application(_:continue:…)
 *     ClearlookLinks.shared.createLink(LinkParams(…)) { url in … }
 *   The referral kit (DL-21), after Clearlook.setUserId:
 *     ClearlookLinks.shared.createInviteLink(LinkParams(…)) { url in … }
 *     ClearlookLinks.shared.qualifyReferral("signup")
 *   Callbacks run on the main thread and never throw.
 * ───────────────────────────────────────────────────────── */

/// A Clearlook link that opened the app: right away, or on the first launch after the person
/// installed the app from it ([deferred], iPhone one-tap installs only).
public struct ClearlookLink: Equatable {
    /// The page the link points to, like https://shop.example/product/42.
    public let url: String
    /// Its path and query, ready for a router: /product/42.
    public let path: String
    public let linkId: String
    /// The link's tags: source, medium, campaign.
    public let utm: [String: String]
    public let campaign: String
    /// True when the app was installed from this link and is opening for the first time.
    public let deferred: Bool

    static func from(_ m: [String: Any], deferred: Bool) -> ClearlookLink? {
        guard let id = m["link_id"] as? String, !id.isEmpty else { return nil }
        var utm: [String: String] = [:]
        (m["utm"] as? [String: Any])?.forEach { utm[$0.key] = "\($0.value)" }
        return ClearlookLink(url: m["url"] as? String ?? "", path: m["path"] as? String ?? "/", linkId: id,
                             utm: utm, campaign: m["campaign"] as? String ?? "", deferred: deferred)
    }
}

/// What `createLink` makes: the Firebase Dynamic Links parameters, by name.
public struct LinkParams {
    public var domain: String
    public var link: String
    public var androidPackage: String?
    public var androidFallback: String?
    public var androidMinVersion: Int?
    public var iosBundleId: String?
    public var iosFallback: String?
    public var iosMinVersion: String?
    public var iosScheme: String?
    public var appStoreId: String?
    public var desktopFallback: String?
    public var skipPreview: Bool
    public var title: String?
    public var description: String?
    public var image: String?
    /// source, medium, campaign… (utm_ is added)
    public var utm: [String: String]

    public init(domain: String, link: String, androidPackage: String? = nil, androidFallback: String? = nil, androidMinVersion: Int? = nil,
                iosBundleId: String? = nil, iosFallback: String? = nil, iosMinVersion: String? = nil, iosScheme: String? = nil,
                appStoreId: String? = nil, desktopFallback: String? = nil, skipPreview: Bool = false,
                title: String? = nil, description: String? = nil, image: String? = nil, utm: [String: String] = [:]) {
        self.domain = domain; self.link = link
        self.androidPackage = androidPackage; self.androidFallback = androidFallback; self.androidMinVersion = androidMinVersion
        self.iosBundleId = iosBundleId; self.iosFallback = iosFallback; self.iosMinVersion = iosMinVersion; self.iosScheme = iosScheme
        self.appStoreId = appStoreId; self.desktopFallback = desktopFallback; self.skipPreview = skipPreview
        self.title = title; self.description = description; self.image = image; self.utm = utm
    }
}

public final class ClearlookLinks {
    public static let shared = ClearlookLinks()
    /// How long `getInitialLink` waits after start for the opening link.
    public static let launchWindow: TimeInterval = 6

    /// A listener added with `onLink`; `cancel()` stops it.
    public final class Subscription {
        private let stop: () -> Void
        init(_ stop: @escaping () -> Void) { self.stop = stop }
        public func cancel() { stop() }
    }

    typealias Fetch = (_ method: String, _ url: URL, _ headers: [String: String], _ body: Data?, _ done: @escaping ([String: Any]?) -> Void) -> Void

    private let q = DispatchQueue(label: "dev.clearlook.links")
    private var host = URL(string: "https://app.clearlook.dev")!
    private var headers: [String: String] = [:]
    private var domains: [String] = []
    private var started = false
    private var initial: ClearlookLink?
    private var initialDone = false
    private var waiters: [(ClearlookLink?) -> Void] = []
    private var listeners: [UUID: (ClearlookLink) -> Void] = [:]
    private var lastURL: URL?
    private var lastAt = Date.distantPast
    private var lastLink: ClearlookLink?
    // DL-24: a link handed over twice within 2 s reaches the app once; where the install came from
    let dedupe = Dedupe()
    var defaults: UserDefaults = .standard
    private var installResult: InstallResult?
    private var installWaiters: [(InstallResult) -> Void] = []
    /// Flutter reads the copied link in Dart and reports what it found with `wrapperInstall`
    var wrapperOwnsInstall = false
    var fetch: Fetch = ClearlookLinks.urlSession
    /// a request whose status matters (the copied link): calls back with it, 0 when not reached, and the answer
    var fetchCode: (_ method: String, _ url: URL, _ headers: [String: String], _ body: Data?, _ done: @escaping (Int, [String: Any]?) -> Void) -> Void = ClearlookLinks.urlSessionCode
    /// a POST whose status matters (referrals): calls back with it, 0 when not reached
    var status: (_ url: URL, _ headers: [String: String], _ body: Data, _ done: @escaping (Int) -> Void) -> Void = ClearlookLinks.urlSessionStatus
    lazy var referrals = Referrals(defaults: .standard) { [weak self] link, click, user, event, done in
        guard let self = self else { return done(0) }
        var b: [String: Any] = ["link_id": link, "user_id": user]
        if let click = click { b["click_id"] = click }
        if let event = event { b["event"] = event }
        self.q.async {
            guard self.started, let body = JSON.data(b) else { return done(0) }
            self.status(self.host.appendingPathComponent("api/mobile/v1/referrals"), self.headers, body, done)
        }
    }

    init() {}

    /* ── the API ── */

    /// The link that opened the app (or that it was installed from), or nil after `launchWindow`.
    /// The same answer every time.
    public func getInitialLink(_ completion: @escaping (ClearlookLink?) -> Void) {
        q.async {
            if self.initialDone { let l = self.initial; Self.main { completion(l) } } else { self.waiters.append(completion) }
        }
    }

    /// Where this install came from (DL-24): `.attributed` with its link, `.organic`, or
    /// `.unavailable` with the reason and what to do. Decided on the first launch, the same after.
    public func getInstallResult(_ completion: @escaping (InstallResult) -> Void) {
        q.async {
            guard self.started else { return Self.main { completion(Installs.notStarted) } }
            if let r = self.installResult { Self.main { completion(r) } } else { self.installWaiters.append(completion) }
        }
    }

    /// Every Clearlook link that opens the app while it runs, including the first one.
    @discardableResult
    public func onLink(_ handler: @escaping (ClearlookLink) -> Void) -> Subscription {
        let id = UUID()
        q.async { self.listeners[id] = handler }
        return Subscription { [weak self] in self?.q.async { self?.listeners[id] = nil } }
    }

    /// A link that opened the app. Returns false at once when it isn't a Clearlook link (not https,
    /// a Firebase Auth link, another domain), so the app can handle it itself.
    @discardableResult
    public func handle(_ url: URL, completion: ((ClearlookLink?) -> Void)? = nil) -> Bool {
        handle(url, assistant: nil, completion: completion)
    }

    /// A Universal Link from scene(_:continue:) or application(_:continue:restorationHandler:).
    /// When iOS passes the page it was tapped on and that is an AI assistant (ChatGPT, Claude,
    /// Gemini, Perplexity), the open is counted as theirs (DL-45). Returns false when it isn't ours.
    @discardableResult
    public func handle(_ activity: NSUserActivity, completion: ((ClearlookLink?) -> Void)? = nil) -> Bool {
        guard activity.activityType == NSUserActivityTypeBrowsingWeb, let url = activity.webpageURL else { return false }
        return handle(url, assistant: Self.assistantOf(host: activity.referrerURL?.host), completion: completion)
    }

    /// DL-45: the assistant a referring page belongs to, from a fixed list, or nil
    static func assistantOf(host: String?) -> String? {
        guard var h = host?.lowercased() else { return nil }
        if h.hasPrefix("www.") { h.removeFirst(4) }
        let known: [(String, String)] = [("chatgpt.com", "chatgpt"), ("chat.openai.com", "chatgpt"), ("claude.ai", "claude"),
                                         ("gemini.google.com", "gemini"), ("perplexity.ai", "perplexity"), ("copilot.microsoft.com", "copilot"), ("meta.ai", "meta_ai")]
        for (domain, name) in known where h == domain || h.hasSuffix("." + domain) { return name }
        return nil
    }

    func handle(_ url: URL, assistant: String?, completion: ((ClearlookLink?) -> Void)?) -> Bool {
        guard Self.candidate(url, domains: q.sync { domains }) else { return false }
        q.async {
            if url == self.lastURL, Date().timeIntervalSince(self.lastAt) < 2 {
                let l = self.lastLink
                Self.main { completion?(l) }
                return
            }
            self.lastURL = url
            self.lastAt = Date()
            var c = URLComponents(url: self.host.appendingPathComponent("api/mobile/v1/link"), resolvingAgainstBaseURL: false)!
            c.queryItems = [URLQueryItem(name: "url", value: url.absoluteString)]
            guard let u = c.url else { return Self.main { completion?(nil) } }
            self.fetch("GET", u, self.headers, nil) { m in
                if let m = m { self.referrals.opened(m, click: nil) }
                self.q.async { self.deliver(m.flatMap { ClearlookLink.from($0, deferred: false) }, opened: url, click: nil, assistant: assistant, completion) }
            }
        }
        return true
    }

    /// A link to a page of your app: short (https://go.yourapp.com/~…) unless `short` is false or the
    /// server can't be reached, then the long form, which works the same.
    public func createLink(_ params: LinkParams, short: Bool = true, completion: @escaping (String) -> Void) {
        let long = Self.buildLongLink(params)
        guard short else { return Self.main { completion(long) } }
        shorten(long, completion: completion)
    }

    /// The referral kit (DL-21): a link that invites someone on behalf of the person signed in
    /// (`Clearlook.setUserId` first). The same person and page always get the same link. Nil when
    /// there's no user id yet or the server can't be reached: don't share a plain link then, or the
    /// invite won't be credited.
    public func createInviteLink(_ params: LinkParams, completion: @escaping (String?) -> Void) {
        invite(Self.buildLongLink(params), completion: completion)
    }

    /// For wrappers (Flutter, React Native): `createInviteLink` from a long link.
    public func invite(_ long: String, completion: @escaping (String?) -> Void) {
        guard let user = referrals.userId else {
            NSLog("Clearlook: createInviteLink: call Clearlook.setUserId first, so the link knows whose invite it is")
            return Self.main { completion(nil) }
        }
        q.async {
            guard self.started, let body = JSON.data(["user_id": user, "long_link": long]) else { return Self.main { completion(nil) } }
            self.fetch("POST", self.host.appendingPathComponent("api/mobile/v1/links/invite"), self.headers, body) { m in
                let s = (m?["short_url"] as? String).flatMap { $0.hasPrefix("https://") ? $0 : nil }
                Self.main { completion(s) }
            }
        }
    }

    /// The invitee did the thing you reward (default "signup"): their inviter is credited, once.
    /// Call it after `Clearlook.setUserId`. It waits and retries when offline. For rewards worth
    /// money, confirm from your server too (POST /api/v1/referrals/qualify with a secret key).
    public func qualifyReferral(_ event: String = "signup") {
        guard !Clearlook.isOptedOut() else { return }
        referrals.qualify(event)
        referrals.sync()
    }

    /// For wrappers that resolve links themselves (Flutter on iOS): an invite link opened the app.
    public func rememberInvite(linkId: String, clickId: String?) {
        referrals.opened(["link_id": linkId, "invite": true], click: clickId)
    }

    func setUser(_ id: String) {
        guard !Clearlook.isOptedOut() else { return }
        referrals.user(id)
        referrals.sync()
    }

    /// For wrappers (React Native): a long link made short on the server, or the long link itself.
    public func shorten(_ long: String, completion: @escaping (String) -> Void) {
        q.async {
            guard self.started, let body = JSON.data(["long_link": long]) else { return Self.main { completion(long) } }
            self.fetch("POST", self.host.appendingPathComponent("api/mobile/v1/links"), self.headers, body) { m in
                let s = (m?["short_url"] as? String).flatMap { $0.hasPrefix("https://") ? $0 : nil }
                Self.main { completion(s ?? long) }
            }
        }
    }

    /// A wa.me address that opens WhatsApp with the message and link ready to send; the person
    /// picks the chat, or `to` (a number with its country code) names one. Open it with
    /// UIApplication.shared.open. Taps count as WhatsApp in Clearlook and open your app on the
    /// right screen. Put {link} in the message to place the link inside it.
    public static func whatsAppShareUrl(_ link: String, message: String = "", to: String = "") -> URL? {
        let marked = link.contains("?") ? link + "&wa=1" : link + "?wa=1"
        let m = message.trimmingCharacters(in: .whitespacesAndNewlines)
        var text = marked
        if !m.isEmpty {
            if let r = m.range(of: "{link}") { text = m.replacingCharacters(in: r, with: marked) } else { text = m + "\n" + marked }
        }
        var number = String(to.filter { $0.isASCII && $0.isNumber })
        while number.hasPrefix("0") { number.removeFirst() }
        var allowed = CharacterSet.alphanumerics
        allowed.insert(charactersIn: "-._~")
        let q = text.addingPercentEncoding(withAllowedCharacters: allowed) ?? ""
        return URL(string: "https://wa.me/\(number)?text=\(q)")
    }

    /// The long form, built on the phone: the parameters Firebase Dynamic Links used.
    public static func buildLongLink(_ p: LinkParams) -> String {
        var q: [(String, String)] = [("link", p.link)]
        func put(_ k: String, _ v: Any?) {
            if let v = v { let s = "\(v)"; if !s.isEmpty { q.append((k, s)) } }
        }
        put("apn", p.androidPackage); put("afl", p.androidFallback); put("amv", p.androidMinVersion)
        put("ibi", p.iosBundleId); put("ifl", p.iosFallback); put("imv", p.iosMinVersion); put("ius", p.iosScheme)
        put("isi", p.appStoreId); put("ofl", p.desktopFallback)
        if p.skipPreview { q.append(("efr", "1")) }
        put("st", p.title); put("sd", p.description); put("si", p.image)
        for (k, v) in p.utm.sorted(by: { $0.key < $1.key }) { put(k.hasPrefix("utm_") ? k : "utm_" + k, v) }
        var host = p.domain
        for pre in ["https://", "http://"] where host.hasPrefix(pre) { host.removeFirst(pre.count) }
        host = String(host.split(separator: "/").first ?? "")
        return "https://\(host)/?" + q.map { enc($0.0) + "=" + enc($0.1) }.joined(separator: "&")
    }

    /// Firebase Auth's email links (/__/auth/…) stay with Firebase Auth.
    public static func isAuthLink(_ url: URL) -> Bool { url.path == "/__/auth" || url.path.hasPrefix("/__/auth/") }

    /* ── inside ── */

    static func candidate(_ url: URL, domains: [String]) -> Bool {
        guard url.scheme == "https", let h = url.host?.lowercased(), !isAuthLink(url) else { return false }
        return domains.isEmpty || domains.map { $0.lowercased() }.contains(h)
    }

    private static let unreserved = CharacterSet(charactersIn: "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~")
    static func enc(_ s: String) -> String {
        (s.addingPercentEncoding(withAllowedCharacters: unreserved) ?? s).replacingOccurrences(of: "%20", with: "+")
    }

    func start(key: String, host: URL, sdk: String, app: String, domains: [String], deferral: Bool) {
        q.async {
            guard !self.started else { return }
            self.started = true
            self.host = host
            self.headers = ["X-Clearlook-Key": key, "X-Clearlook-App": app.isEmpty ? "unknown.app" : app, "X-Clearlook-Sdk": sdk]
            self.domains = domains
            self.q.asyncAfter(deadline: .now() + Self.launchWindow) { self.settle(nil) }
            // DL-24: kept from the first launch; an app that had Clearlook before has no answer kept
            if let kept = Installs.load(self.defaults) {
                self.settleInstall(kept, save: false)
            } else if let day = self.defaults.string(forKey: Keys.installDay), day != Time.day(Date()) {
                self.settleInstall(Installs.notFirstLaunch)
            } else if self.wrapperOwnsInstall {
                // Flutter tells us what it found (wrapperInstall)
            } else if !deferral {
                self.settleInstall(Installs.decide(deferral: false, copied: false, status: 0, link: nil, simulator: Installs.simulator))
            }
            self.q.asyncAfter(deadline: .now() + 30) {
                self.settleInstall(.unavailable(reason: "network", message: "No answer about this install within 30 seconds."), save: false)
            }
            if deferral { self.fromPasteboard() }
            // a referral call made offline last time goes out now
            if !Clearlook.isOptedOut() { self.q.asyncAfter(deadline: .now() + 2) { self.referrals.sync() } }
        }
    }

    /// DL-9, opt in: the link copied on its iPhone page, read once on the first launch
    private func fromPasteboard() {
        PasteLink.read(domains: domains, defaults: defaults) { u in
            guard let u = u, let token = URLComponents(url: u, resolvingAgainstBaseURL: false)?.queryItems?.first(where: { $0.name == "cl_link" })?.value,
                  let body = JSON.data(["referrer": u.absoluteString]) else {
                // nothing of ours copied (or not the first launch: then the answer was kept already)
                self.q.async { self.settleInstall(Installs.decide(deferral: true, copied: false, status: 0, link: nil, simulator: Installs.simulator)) }
                return
            }
            self.q.async {
                self.fetchCode("POST", self.host.appendingPathComponent("api/mobile/v1/links/resolve-install"), self.headers, body) { code, answer in
                    let m = (200...299).contains(code) ? answer : nil
                    let click = String(token.split(separator: ".").last ?? "")
                    if let m = m { self.referrals.opened(m, click: click) }
                    let link = m.flatMap { ClearlookLink.from($0, deferred: true) }
                    self.q.async {
                        self.settleInstall(Installs.decide(deferral: true, copied: true, status: code, link: link, simulator: Installs.simulator))
                        self.deliver(link, opened: u, click: click, nil)
                    }
                }
            }
        }
    }

    /// on q: record it, settle the first link, tell everyone
    private func deliver(_ link: ClearlookLink?, opened: URL, click: String?, assistant: String? = nil, _ completion: ((ClearlookLink?) -> Void)?) {
        guard let link = link else { return Self.main { completion?(nil) } }
        // the same link again within 2 s (a router and the SDK both firing): handed over once, recorded once
        guard dedupe.first("\(link.linkId)|\(click ?? "")|\(link.path)") else {
            let same = lastLink ?? link
            return Self.main { completion?(same) }
        }
        if !link.deferred { lastLink = link }
        if var c = URLComponents(url: opened, resolvingAgainstBaseURL: false) {
            c.query = nil
            c.queryItems = [URLQueryItem(name: "clearlook_link", value: link.linkId)]
            if link.deferred { c.queryItems?.append(URLQueryItem(name: "clearlook_deferred", value: click ?? "")) }
            if let a = assistant { c.queryItems?.append(URLQueryItem(name: "clearlook_assistant", value: a)) }
            if let u = c.url { Clearlook.handleLink(u) }
        }
        settle(link)
        let all = Array(listeners.values)
        Self.main {
            all.forEach { $0(link) }
            completion?(link)
        }
    }

    /// Flutter on iPhone: what Dart found on the first launch (a copied link and the server's answer)
    func wrapperInstall(deferral: Bool, copied: Bool, status: Int, link: [String: Any]?) {
        q.async {
            let l = link.flatMap { InstallResult.from(["status": "attributed", "link": $0]) }
            if case .attributed(let found)? = l {
                self.settleInstall(.attributed(found))
            } else {
                self.settleInstall(Installs.decide(deferral: deferral, copied: copied, status: status, link: nil, simulator: Installs.simulator))
            }
        }
    }

    /// on q: the first answer wins and, unless it was read back, is kept for later launches
    func settleInstall(_ r: InstallResult, save: Bool = true) {
        guard installResult == nil else { return }
        installResult = r
        if save { Installs.save(r, defaults) }
        let w = installWaiters
        installWaiters = []
        Self.main { w.forEach { $0(r) } }
    }

    private func settle(_ l: ClearlookLink?) {
        guard !initialDone else { return }
        initialDone = true
        initial = l
        let w = waiters
        waiters = []
        Self.main { w.forEach { $0(l) } }
    }

    private static func main(_ f: @escaping () -> Void) { DispatchQueue.main.async(execute: f) }

    static let urlSession: Fetch = { method, url, headers, body, done in
        var r = URLRequest(url: url, timeoutInterval: 10)
        r.httpMethod = method
        headers.forEach { r.setValue($0.value, forHTTPHeaderField: $0.key) }
        if let b = body { r.httpBody = b; r.setValue("application/json", forHTTPHeaderField: "Content-Type") }
        URLSession(configuration: .ephemeral).dataTask(with: r) { d, resp, _ in
            // any 2xx: an older server answered 201 to shorten
            guard let code = (resp as? HTTPURLResponse)?.statusCode, (200...299).contains(code), let d = d else { return done(nil) }
            done(JSON.object(d))
        }.resume()
    }

    static let urlSessionCode: (_ method: String, _ url: URL, _ headers: [String: String], _ body: Data?, _ done: @escaping (Int, [String: Any]?) -> Void) -> Void = { method, url, headers, body, done in
        var r = URLRequest(url: url, timeoutInterval: 10)
        r.httpMethod = method
        headers.forEach { r.setValue($0.value, forHTTPHeaderField: $0.key) }
        if let b = body { r.httpBody = b; r.setValue("application/json", forHTTPHeaderField: "Content-Type") }
        URLSession(configuration: .ephemeral).dataTask(with: r) { d, resp, _ in
            done((resp as? HTTPURLResponse)?.statusCode ?? 0, d.flatMap { JSON.object($0) })
        }.resume()
    }

    static func urlSessionStatus(_ url: URL, _ headers: [String: String], _ body: Data, _ done: @escaping (Int) -> Void) {
        var r = URLRequest(url: url, timeoutInterval: 10)
        r.httpMethod = "POST"
        headers.forEach { r.setValue($0.value, forHTTPHeaderField: $0.key) }
        r.httpBody = body
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        URLSession(configuration: .ephemeral).dataTask(with: r) { _, resp, _ in
            done((resp as? HTTPURLResponse)?.statusCode ?? 0)
        }.resume()
    }
}
