import XCTest
@testable import Clearlook

final class EngineTests: XCTestCase {
    func queued(_ e: Engine) -> [[String: Any]] {
        e.queue.sync { e.events!.peek(1000).compactMap(JSON.object) }
    }

    func names(_ e: Engine) -> [String] { queued(e).compactMap { $0["event"] as? String } }

    func testFirstOpenThenUpdate() {
        let d = freshDefaults()
        let e = makeEngine(defaults: d)
        e.queue.sync { e.setup(); e.opened(cold: true) }
        XCTAssertEqual(names(e), ["$session_start", "$install", "$app_open"])
        let open = queued(e)[2]
        XCTAssertEqual((open["props"] as? [String: Any])?["cold"] as? Bool, true)
        XCTAssertEqual(open["install_day"] as? String, Time.day(Date()))
        XCTAssertEqual(open["days_since_install"] as? Int, 0)
        // the same version again: no $install, no $app_update
        let again = makeEngine(defaults: d)
        again.queue.sync { again.setup() }
        XCTAssertFalse(names(again).contains("$install"))
        XCTAssertFalse(names(again).contains("$app_update"))
        // a new version: one $app_update with the previous version
        var dev = testDevice()
        dev.appVersion = "1.1"
        dev.appBuild = "11"
        let updated = Engine(key: "pk_test_1", options: ClearlookOptions(debug: false), dir: tempDir(), defaults: d, transport: { let t = FakeTransport(); t.answer = { _ in nil }; return t }(), device: dev)
        updated.sandboxed = true
        updated.queue.sync { updated.setup() }
        let upd = queued(updated).filter { $0["event"] as? String == "$app_update" }
        XCTAssertEqual(upd.count, 1)
        XCTAssertEqual((upd[0]["props"] as? [String: Any])?["previous_version"] as? String, "1.0")
        XCTAssertEqual((upd[0]["props"] as? [String: Any])?["previous_build"] as? String, "10")
    }

    func testTrackAndScreens() {
        let e = makeEngine()
        e.queue.sync {
            e.setup()
            for n in ["Home", "Home", "Products", "Product", "Cart", "Checkout"] { e.screen(n, nil, auto: true) } // "Home" twice: a rebuild
            e.track("order_placed", ["value": 5000, "currency": "NGN"])
        }
        let screens = queued(e).filter { $0["event"] as? String == "$screen" }
        XCTAssertEqual(screens.compactMap { ($0["props"] as? [String: Any])?["name"] as? String }, ["Home", "Products", "Product", "Cart", "Checkout"])
        XCTAssertEqual((screens[1]["props"] as? [String: Any])?["previous"] as? String, "Home")
        let order = queued(e).last!
        XCTAssertEqual(order["event"] as? String, "order_placed")
        XCTAssertEqual(order["screen"] as? String, "Checkout")
        XCTAssertEqual((order["props"] as? [String: Any])?["value"] as? Int, 5000)
        XCTAssertEqual(order["sdk"] as? String, "ios/\(ClearlookSDKVersion)")
        XCTAssertEqual(e.breadcrumbs.last?["message"] as? String, "order_placed")
    }

    func testSessionEndAfter31MinutesInBackground() {
        var clock = Date(timeIntervalSince1970: 1_800_000_000)
        let e = makeEngine()
        e.now = { clock }
        e.queue.sync { e.setup(); e.opened(cold: true); e.screen("Home", nil, auto: true); e.backgrounded() }
        let first = queued(e).first!["session_id"] as! String
        clock = clock.addingTimeInterval(31 * 60)
        e.queue.sync { e.opened(cold: false) }
        let q = queued(e)
        let end = q.first { $0["event"] as? String == "$session_end" }!
        XCTAssertEqual(end["session_id"] as? String, first)
        XCTAssertEqual((end["props"] as? [String: Any])?["screens"] as? Int, 1)
        XCTAssertNotEqual(q.last!["session_id"] as? String, first)
        XCTAssertEqual(q.last!["event"] as? String, "$app_open")
    }

    func testOptOutClearsAndStops() {
        let e = makeEngine()
        e.queue.sync { e.setup(); e.track("a", nil); e.optOut(); e.track("b", nil) }
        XCTAssertTrue(e.optedOut.get())
        XCTAssertEqual(queued(e).count, 0)
        e.queue.sync { e.optIn(); e.track("c", nil) }
        XCTAssertEqual(names(e), ["c"])
    }

    func testConsentAndIdentify() {
        let e = makeEngine()
        e.queue.sync { e.setup(); e.identify("user-42") }
        let id = queued(e).last!
        XCTAssertEqual(id["event"] as? String, "$identify")
        XCTAssertEqual(id["user_id"] as? String, Engine.hash("user-42"))
        XCTAssertNotEqual(id["user_id"] as? String, "user-42")
        e.queue.sync { e.setConsent(analytics: false, replay: false, identify: false); e.track("x", nil) }
        XCTAssertEqual(queued(e).count, 0)
        XCTAssertNil(e.userID)
        let kids = makeEngine(options: ClearlookOptions(kidsMode: true, debug: false))
        kids.queue.sync { kids.setup(); kids.identify("child") }
        XCTAssertNil(kids.userID)
    }

    func testFiftyEventsTriggerAFlush() {
        let t = FakeTransport()
        let e = makeEngine(transport: t)
        e.queue.sync { e.setup() }
        e.queue.sync {} // the first flush sends $session_start and $install
        XCTAssertEqual(e.queue.sync { e.events!.count }, 0)
        t.sent = []
        e.queue.sync { for i in 0..<49 { e.track("e\(i)", nil) } }
        XCTAssertTrue(t.sent.isEmpty)
        e.queue.sync { e.track("e49", nil) }
        e.queue.sync {}
        XCTAssertEqual(t.sent.count, 1)
        XCTAssertEqual((t.sent[0].json?["events"] as? [Any])?.count, 50)
    }

    func testPurchaseAndDeepLink() {
        let e = makeEngine()
        e.queue.sync {
            e.setup()
            e.purchase(amount: 4.99, currency: "usd", productId: "pro_monthly")
            e.handleLink(URL(string: "https://go.acme.shop/promo/summer?clearlook_link=lk_123&email=a@b.co")!)
        }
        let q = queued(e)
        let p = q.first { $0["event"] as? String == "$purchase" }!["props"] as! [String: Any]
        XCTAssertEqual(p["currency"] as? String, "USD")
        XCTAssertEqual(p["store"] as? String, "app_store")
        let l = q.last!["props"] as! [String: Any]
        XCTAssertEqual(l["path"] as? String, "/promo/summer")
        XCTAssertEqual(l["link_id"] as? String, "lk_123")
        XCTAssertFalse(String(data: JSON.data(l)!, encoding: .utf8)!.contains("a@b.co"))
    }

    func testWrapperTag() {
        XCTAssertEqual(Engine.sdkTag("flutter/1.0.0"), "flutter/1.0.0+ios/\(ClearlookSDKVersion)")
        XCTAssertEqual(Engine.sdkTag(nil), "ios/\(ClearlookSDKVersion)")
    }
}

/// Start time budget: start() must return in well under 10 ms (the PRD budget).
final class StartTimeTests: XCTestCase {
    func testStartIsFast() {
        let t0 = Date()
        Clearlook.start(key: "pk_test_start", options: ClearlookOptions(host: "http://127.0.0.1:1", debug: false))
        let ms = Date().timeIntervalSince(t0) * 1000
        print("Clearlook.start() took \(String(format: "%.3f", ms)) ms on the calling thread")
        XCTAssertLessThan(ms, 10)
        // and the background setup that follows
        let e = Clearlook.current!
        let s0 = Date()
        e.queue.sync {}
        print("Clearlook background setup finished \(String(format: "%.3f", Date().timeIntervalSince(s0) * 1000)) ms later")
        Clearlook.optOut() // leave no handlers or files behind
        e.queue.sync {}
        for k in UserDefaults.standard.dictionaryRepresentation().keys where k.hasPrefix("dev.clearlook.") {
            UserDefaults.standard.removeObject(forKey: k)
        }
    }

    func testSetupTime() {
        let e = makeEngine()
        let t0 = Date()
        e.queue.sync { e.setup() }
        print("Engine.setup() took \(String(format: "%.3f", Date().timeIntervalSince(t0) * 1000)) ms off the main thread")
    }
}
