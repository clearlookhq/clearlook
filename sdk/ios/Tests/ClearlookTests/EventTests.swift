import XCTest
@testable import Clearlook

final class EventTests: XCTestCase {
    func context() -> Context {
        Context(sdk: "ios/1.0.0", appVersion: "2.3.0", appBuild: "230", osVersion: "26.4", deviceClass: "phone", ramBucket: "4-8",
                model: "iPhone17,1", locale: "en-NG", tz: "Africa/Lagos", network: "wifi", debug: false, sessionID: IDs.v7(),
                installID: IDs.v4(), installDay: "2026-11-30", daysSinceInstall: 1, screen: "Checkout", userID: nil)
    }

    func testCommonFields() throws {
        let date = Date(timeIntervalSince1970: 1_796_151_063.123)
        let e = context().event("order_placed", props: ["value": 5000], at: date)
        for k in ["event", "ts", "event_id", "session_id", "install_id", "install_day", "days_since_install", "platform", "sdk",
                  "app_version", "app_build", "os", "os_version", "device_class", "ram_bucket", "model", "locale", "tz", "network",
                  "screen", "debug", "props"] {
            XCTAssertNotNil(e[k], k)
        }
        XCTAssertNil(e["user_id"])
        XCTAssertEqual(e["platform"] as? String, "ios")
        XCTAssertEqual(e["os"] as? String, "ios")
        XCTAssertEqual(e["ts"] as? String, "2026-12-01T18:51:03.123Z")
        XCTAssertNotNil(JSON.data(e))
        let id = e["event_id"] as! String
        XCTAssertEqual(id.count, 36)
        XCTAssertEqual(Array(id)[14], "7") // version 7
        XCTAssertTrue("89ab".contains(Array(id)[19]))
    }

    func testUUIDv7SortsByTime() {
        let a = IDs.v7(Date(timeIntervalSince1970: 1000))
        let b = IDs.v7(Date(timeIntervalSince1970: 1001))
        XCTAssertLessThan(a, b)
    }

    func testTwentyPropsCap() {
        var props: [String: Any] = [:]
        for i in 0..<21 { props[String(format: "k%02d", i)] = i }
        var warnings: [String] = []
        let out = Props.clean(props, warn: { warnings.append($0) })
        XCTAssertEqual(out.count, 20)
        XCTAssertNil(out["k20"]) // sorted: the 21st is always the same one
        XCTAssertEqual(warnings.count, 1)
        XCTAssertTrue(warnings[0].contains("k20"))
    }

    func testStringAndKeyCaps() {
        let long = String(repeating: "a", count: 600)
        let key = String(repeating: "k", count: 65)
        let out = Props.clean(["s": long, key: 1, "$x": 1, "ok": true])
        XCTAssertEqual((out["s"] as? String)?.count, 512)
        XCTAssertNil(out[key])
        XCTAssertNil(out["$x"])
        XCTAssertEqual(out["ok"] as? Bool, true)
    }

    func testNestingOneLevel() {
        let out = Props.clean(["obj": ["a": 1, "deep": ["b": 2]], "arr": [1, "x", [3]], "bad": NSObject()])
        let obj = out["obj"] as? [String: Any]
        XCTAssertEqual(obj?["a"] as? Int, 1)
        XCTAssertNil(obj?["deep"])
        XCTAssertEqual((out["arr"] as? [Any])?.count, 2)
        XCTAssertNil(out["bad"])
    }

    func testTypes() {
        let opt: String? = "v"
        let none: Int? = nil
        let out = Props.clean(["d": 1.5, "b": false, "i": 7, "opt": opt as Any, "none": none as Any, "nan": Double.nan])
        XCTAssertEqual(out["d"] as? Double, 1.5)
        XCTAssertEqual(out["b"] as? Bool, false)
        XCTAssertEqual(out["i"] as? Int, 7)
        XCTAssertEqual(out["opt"] as? String, "v")
        XCTAssertTrue(out["none"] is NSNull)
        XCTAssertNil(out["nan"])
        let json = String(data: JSON.data(out)!, encoding: .utf8)!
        XCTAssertTrue(json.contains("\"b\":false"))
    }

    func testEventNames() {
        XCTAssertEqual(EventName.custom("order placed"), "order_placed")
        XCTAssertEqual(EventName.custom("checkout:step-2.done"), "checkout:step-2.done")
        XCTAssertNil(EventName.custom("$install"))
        XCTAssertNil(EventName.custom("  "))
        XCTAssertEqual(EventName.custom(String(repeating: "e", count: 80))?.count, 64)
    }

    func testDays() {
        XCTAssertEqual(Time.daysBetween("2026-11-30", "2026-12-01"), 1)
        XCTAssertEqual(Time.daysBetween("2024-02-28", "2024-03-01"), 2)
        XCTAssertEqual(Time.daysBetween("2026-01-01", "2027-01-01"), 365)
    }

    func testRAMBuckets() {
        let gb: UInt64 = 1 << 30
        XCTAssertEqual(Device.ramBucket(2 * gb), "≤2GB")
        XCTAssertEqual(Device.ramBucket(3 * gb), "2-4")
        XCTAssertEqual(Device.ramBucket(6 * gb), "4-8")
        XCTAssertEqual(Device.ramBucket(12 * gb), ">8")
    }
}
