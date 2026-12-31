import XCTest
@testable import Clearlook

final class PasteLinkTests: XCTestCase {
    func testOnlyOurLinksAreTaken() {
        let ours = "https://go.shop.example/shoes?cl_link=lnk_ab12.cd34ef56"
        XCTAssertEqual(PasteLink.match(ours, domains: ["go.shop.example"])?.absoluteString, ours)
        XCTAssertNotNil(PasteLink.match(" \(ours)\n", domains: []))
        XCTAssertNil(PasteLink.match(ours, domains: ["go.other.example"]))
        XCTAssertNil(PasteLink.match("https://go.shop.example/shoes", domains: []))
        XCTAssertNil(PasteLink.match("http://go.shop.example/shoes?cl_link=lnk_ab12.cd34ef56", domains: []))
        XCTAssertNil(PasteLink.match("my password is hunter2", domains: []))
    }

    func testOnlyTheFirstLaunchLooks() {
        let d = UserDefaults(suiteName: "paste-\(UUID())")!
        XCTAssertTrue(PasteLink.firstLook(d, today: "2026-12-16"))
        XCTAssertFalse(PasteLink.firstLook(d, today: "2026-12-16"))
        let old = UserDefaults(suiteName: "paste-\(UUID())")!
        old.set("2026-11-01", forKey: Keys.installDay) // installed before: an update, not a first launch
        XCTAssertFalse(PasteLink.firstLook(old, today: "2026-12-16"))
    }
}
