import XCTest
@testable import Clearlook

final class HangTests: XCTestCase {
    /// A clock, a main thread that answers when told, and a fake stack sampler.
    final class Rig {
        var ms = 100_000 // whole milliseconds: no floating-point drift at the 2 s boundary
        var pending: [() -> Void] = []
        var hangs: [HangDetector.Hang] = []
        var starts = 0
        lazy var detector: HangDetector = {
            let d = HangDetector(threshold: 2, interval: 0.1, clock: { [unowned self] in TimeInterval(self.ms) / 1000 },
                                 ping: { [unowned self] in self.pending.append($0) }, sample: { [0x10, 0x20] })
            d.onHang = { [unowned self] in self.hangs.append($0) }
            d.onStart = { [unowned self] _ in self.starts += 1 }
            return d
        }()

        /// The main thread is blocked for `seconds`, the watchdog ticking every 100 ms.
        func block(_ seconds: TimeInterval) {
            detector.tick() // ping sent
            let end = ms + Int(seconds * 1000)
            while ms + 100 <= end {
                ms += 100
                detector.tick()
            }
            ms = end
            let p = pending
            pending = []
            p.forEach { $0() } // main thread answers
        }
    }

    func testTwoSecondsIsAHang() {
        let r = Rig()
        r.block(2.0)
        XCTAssertEqual(r.hangs.count, 1)
        XCTAssertEqual(r.starts, 1)
        XCTAssertEqual(r.hangs[0].duration, 2.0, accuracy: 0.01)
        XCTAssertEqual(r.hangs[0].frames, [0x10, 0x20])
    }

    func testThreeSecondsIsOneHangNotMany() {
        let r = Rig()
        r.block(3.0)
        XCTAssertEqual(r.hangs.count, 1)
        XCTAssertEqual(r.starts, 1)
        XCTAssertEqual(r.hangs[0].duration, 3.0, accuracy: 0.01)
    }

    func testOneSecondIsNot() {
        let r = Rig()
        r.block(1.0)
        XCTAssertEqual(r.hangs.count, 0)
        XCTAssertEqual(r.starts, 0)
    }

    func testResponsiveMainThreadNeverHangs() {
        let r = Rig()
        for _ in 0..<100 { r.block(0.05) }
        XCTAssertEqual(r.hangs.count, 0)
    }

    func testThresholdIsConfigurable() {
        var got: [HangDetector.Hang] = []
        var now: TimeInterval = 0
        var pending: [() -> Void] = []
        let d = HangDetector(threshold: 0.5, interval: 0.1, clock: { now }, ping: { pending.append($0) }, sample: { [] })
        d.onHang = { got.append($0) }
        d.tick()
        now = 0.6
        d.tick()
        pending.forEach { $0() }
        XCTAssertEqual(got.count, 1)
    }

    /// The real watchdog thread against the real main thread.
    func testRealMainThreadBlock() {
        let d = HangDetector(threshold: 0.5)
        var hangs: [HangDetector.Hang] = []
        d.onHang = { hangs.append($0) }
        d.start()
        let warm = expectation(description: "warm")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { warm.fulfill() }
        wait(for: [warm], timeout: 2)
        Thread.sleep(forTimeInterval: 1.0) // block the main thread (tests run on it)
        let after = expectation(description: "after")
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { after.fulfill() }
        wait(for: [after], timeout: 2)
        d.stop()
        XCTAssertEqual(hangs.count, 1)
        XCTAssertGreaterThanOrEqual(hangs.first?.duration ?? 0, 0.5)
    }
}
