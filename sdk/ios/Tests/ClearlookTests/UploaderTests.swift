import XCTest
@testable import Clearlook

final class UploaderTests: XCTestCase {
    var queue: DispatchQueue!
    var events: DiskQueue!
    var transport: FakeTransport!
    var up: Uploader!
    var clock = Date(timeIntervalSince1970: 1_800_000_000)

    override func setUp() {
        queue = DispatchQueue(label: "test.uploader")
        events = DiskQueue(dir: tempDir())
        transport = FakeTransport()
        up = Uploader(queue: queue, events: events, crashes: CrashStore(dir: tempDir()), transport: transport,
                      host: URL(string: "https://app.clearlook.dev")!, headers: ["X-Clearlook-Key": "pk_x", "X-Clearlook-App": "com.acme.shop", "X-Clearlook-Sdk": "ios/1.0.0"],
                      defaults: freshDefaults())
        up.now = { [unowned self] in self.clock }
        up.jitter = { 1 }
    }

    func fill(_ n: Int) { queue.sync { for i in 0..<n { events.append(line(i)) } } }

    func flush() {
        let done = expectation(description: "flush")
        queue.async { self.up.flush { done.fulfill() } }
        wait(for: [done], timeout: 5)
    }

    func testFlushRule() {
        XCTAssertFalse(Uploader.shouldFlush(count: 49))
        XCTAssertTrue(Uploader.shouldFlush(count: 50))
    }

    func testBatchesOf100InOrderThenEmpty() {
        fill(250)
        flush()
        XCTAssertEqual(transport.sent.map { ($0.json?["events"] as? [Any])?.count ?? 0 }, [100, 100, 50])
        let all = transport.sent.flatMap { ($0.json?["events"] as? [[String: Any]]) ?? [] }.map { $0["i"] as? Int ?? -1 }
        XCTAssertEqual(all, Array(0..<250))
        XCTAssertEqual(queue.sync { events.count }, 0)
        let first = transport.sent[0]
        XCTAssertEqual(first.url.absoluteString, "https://app.clearlook.dev/api/mobile/v1/batch")
        XCTAssertEqual(first.headers["Content-Encoding"], "gzip")
        XCTAssertEqual(first.headers["X-Clearlook-App"], "com.acme.shop")
        XCTAssertNotNil(first.json?["sent_at"] as? String)
    }

    func test400DropsTheBatch() {
        fill(3)
        transport.answer = { _ in Response(status: 400, headers: [:]) }
        flush()
        XCTAssertEqual(queue.sync { events.count }, 0)
    }

    func test401And403Stop24Hours() {
        for code in [401, 403] {
            setUp()
            fill(3)
            transport.answer = { _ in Response(status: code, headers: [:]) }
            flush()
            XCTAssertEqual(queue.sync { events.count }, 3)
            XCTAssertEqual(up.pausedUntil, clock.addingTimeInterval(24 * 3600))
            transport.sent = []
            flush()
            XCTAssertTrue(transport.sent.isEmpty, "paused")
            clock = clock.addingTimeInterval(24 * 3600 + 1)
            transport.answer = { _ in Response(status: 202, headers: [:]) }
            flush()
            XCTAssertEqual(queue.sync { events.count }, 0)
            clock = Date(timeIntervalSince1970: 1_800_000_000)
        }
    }

    func testDisableHeaderStops24Hours() {
        fill(3)
        transport.answer = { _ in Response(status: 202, headers: ["x-clearlook-disable": "true"]) }
        flush()
        XCTAssertNotNil(up.pausedUntil)
        XCTAssertTrue(up.blocked)
    }

    func test413Splits() {
        fill(80)
        transport.answer = { s in
            let n = (s.json?["events"] as? [Any])?.count ?? 0
            return Response(status: n > 20 ? 413 : 202, headers: [:])
        }
        flush()
        XCTAssertEqual(queue.sync { events.count }, 0)
        let sizes = transport.sent.map { ($0.json?["events"] as? [Any])?.count ?? 0 }
        XCTAssertEqual(sizes.prefix(3), [80, 40, 20])
    }

    func test429HonoursRetryAfter() {
        fill(3)
        transport.answer = { _ in Response(status: 429, headers: ["retry-after": "120"]) }
        flush()
        XCTAssertEqual(up.waitUntil, clock.addingTimeInterval(120))
        transport.sent = []
        flush()
        XCTAssertTrue(transport.sent.isEmpty)
        clock = clock.addingTimeInterval(121)
        transport.answer = { _ in Response(status: 202, headers: [:]) }
        flush()
        XCTAssertEqual(queue.sync { events.count }, 0)
    }

    func testServerErrorsBackOffExponentially() {
        fill(3)
        transport.answer = { _ in Response(status: 503, headers: [:]) }
        var waits: [TimeInterval] = []
        for _ in 0..<12 {
            flush()
            waits.append(up.waitUntil!.timeIntervalSince(clock))
            clock = up.waitUntil!
        }
        XCTAssertEqual(Array(waits.prefix(5)), [2, 4, 8, 16, 32])
        XCTAssertEqual(waits.last, 600)
        XCTAssertEqual(queue.sync { events.count }, 3, "kept for later")
        XCTAssertEqual(Uploader.backoff(1, jitter: 0.5), 1)
    }

    func testOfflineCatchUp() {
        // 500 events made offline arrive in order, once, as soon as the network is back
        fill(500)
        transport.answer = { _ in Response(status: 0, headers: [:]) }
        flush()
        XCTAssertEqual(queue.sync { events.count }, 500)
        transport.sent = []
        transport.answer = { _ in Response(status: 202, headers: [:]) }
        queue.sync { up.networkBack() }
        flush()
        let all = transport.sent.flatMap { ($0.json?["events"] as? [[String: Any]]) ?? [] }.map { $0["i"] as? Int ?? -1 }
        XCTAssertEqual(all, Array(0..<500))
    }

    func testBigBatchIsCutUnder500KB() {
        // incompressible events: 100 of them would be ~1 MB gzip
        queue.sync {
            for i in 0..<100 {
                let noise = (0..<12000).map { _ in String(UnicodeScalar(UInt8.random(in: 97...122))) }.joined()
                events.append(Data("{\"i\":\(i),\"n\":\"\(noise)\"}".utf8))
            }
        }
        flush()
        XCTAssertTrue(transport.sent.allSatisfy { $0.body.count <= Uploader.maxCompressed })
        XCTAssertGreaterThan(transport.sent.count, 1)
        XCTAssertEqual(queue.sync { events.count }, 0)
    }
}
