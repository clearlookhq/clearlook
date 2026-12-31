import XCTest
@testable import Clearlook

/// DL-24: the install result, the Simulator answer and the 2 second de-duplication (the same cases as Android)
final class InstallResultTests: XCTestCase {
    let link = ClearlookLink(url: "https://shop.example/p/42", path: "/p/42", linkId: "lnk_a", utm: ["source": "x"], campaign: "launch", deferred: true)

    func testEveryCase() {
        XCTAssertEqual(Installs.decide(deferral: true, copied: true, status: 200, link: link, simulator: false), .attributed(link))
        XCTAssertEqual(Installs.decide(deferral: true, copied: true, status: 200, link: link, simulator: true), .attributed(link)) // the copy flow works in the Simulator
        XCTAssertEqual(Installs.decide(deferral: true, copied: false, status: 0, link: nil, simulator: false), .organic)
        XCTAssertEqual(Installs.decide(deferral: true, copied: true, status: 404, link: nil, simulator: false), .organic)
        XCTAssertEqual(Installs.decide(deferral: true, copied: true, status: 0, link: nil, simulator: false).reason, "network")
        XCTAssertEqual(Installs.decide(deferral: true, copied: true, status: 503, link: nil, simulator: false).reason, "network")
        XCTAssertEqual(Installs.decide(deferral: true, copied: false, status: 0, link: nil, simulator: true).reason, "simulator")
        XCTAssertEqual(Installs.decide(deferral: false, copied: false, status: 0, link: nil, simulator: true).reason, "simulator")
        XCTAssertEqual(Installs.decide(deferral: false, copied: false, status: 0, link: nil, simulator: false).reason, "ios_deferral_off")
    }

    func testKeptBetweenLaunches() {
        let suite = "dev.clearlook.test.\(UUID().uuidString)"
        let d = UserDefaults(suiteName: suite)!
        addTeardownBlock { d.removePersistentDomain(forName: suite) }
        XCTAssertNil(Installs.load(d))
        for r in [InstallResult.attributed(link), .organic, .unavailable(reason: "simulator", message: "the Simulator")] {
            Installs.save(r, d)
            XCTAssertEqual(Installs.load(d), r)
        }
        d.set("{not json", forKey: Installs.key)
        XCTAssertNil(Installs.load(d)) // never throws
    }

    func testSameLinkTwiceWithinTwoSeconds() {
        var now = Date(timeIntervalSince1970: 1000)
        let d = Dedupe(clock: { now })
        XCTAssertTrue(d.first("lnk_a||/p/42")) // the SDK
        now += 0.3
        XCTAssertFalse(d.first("lnk_a||/p/42")) // the router, the same link: once
        now += 1.6
        XCTAssertFalse(d.first("lnk_a||/p/42"))
        now += 2
        XCTAssertTrue(d.first("lnk_a||/p/42")) // tapped again later
        XCTAssertTrue(d.first("lnk_b||/p/7"))
    }

    func testBeforeStartNeverThrows() {
        let done = expectation(description: "answered")
        ClearlookLinks().getInstallResult { r in
            XCTAssertEqual(r.reason, "not_started")
            done.fulfill()
        }
        wait(for: [done], timeout: 2)
    }
}
