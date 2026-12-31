import XCTest
@testable import Clearlook

final class SessionTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    func testThirtyOneMinutesStartsANewSession() {
        let s = SessionTracker(defaults: freshDefaults())
        let first = s.touch(t0).started
        XCTAssertNotNil(first)
        let r = s.touch(t0.addingTimeInterval(31 * 60))
        XCTAssertEqual(r.ended?.id, first?.id)
        XCTAssertNotNil(r.started)
        XCTAssertNotEqual(r.started?.id, first?.id)
    }

    func testTwentyNineMinutesKeepsTheSession() {
        let s = SessionTracker(defaults: freshDefaults())
        let first = s.touch(t0).started
        let r = s.touch(t0.addingTimeInterval(29 * 60))
        XCTAssertNil(r.ended)
        XCTAssertNil(r.started)
        XCTAssertEqual(s.state?.id, first?.id)
        // activity moves the idle window along
        XCTAssertNil(s.touch(t0.addingTimeInterval(58 * 60)).started)
    }

    func testSessionSurvivesRelaunchWithinWindow() {
        let d = freshDefaults()
        let s = SessionTracker(defaults: d)
        let first = s.touch(t0).started
        s.save()
        let again = SessionTracker(defaults: d)
        XCTAssertNil(again.touch(t0.addingTimeInterval(10 * 60)).started)
        XCTAssertEqual(again.state?.id, first?.id)
    }
}

final class IdentityTests: XCTestCase {
    let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    func testInstallIDRotatesEvery24Hours() {
        let id = Identity(defaults: freshDefaults())
        let a = id.installID(t0)
        XCTAssertEqual(id.installID(t0.addingTimeInterval(23 * 3600)), a)
        let b = id.installID(t0.addingTimeInterval(24 * 3600))
        XCTAssertNotEqual(a, b)
        XCTAssertEqual(id.installID(t0.addingTimeInterval(25 * 3600)), b)
    }

    func testClockMovedBackRotates() {
        let id = Identity(defaults: freshDefaults())
        let a = id.installID(t0)
        XCTAssertNotEqual(id.installID(t0.addingTimeInterval(-3600)), a)
    }

    func testInstallDayIsKept() {
        let id = Identity(defaults: freshDefaults())
        let first = id.installDay(t0)
        XCTAssertTrue(first.isNew)
        let later = id.installDay(t0.addingTimeInterval(3 * 86400))
        XCTAssertFalse(later.isNew)
        XCTAssertEqual(later.day, first.day)
        XCTAssertEqual(id.daysSinceInstall(first.day, now: t0.addingTimeInterval(3 * 86400)), 3)
    }
}
