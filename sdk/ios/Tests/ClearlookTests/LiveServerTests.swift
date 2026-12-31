import XCTest
@testable import Clearlook

/// Against a running Clearlook server; skipped unless CLEARLOOK_E2E_HOST and CLEARLOOK_E2E_KEY are set.
final class LiveServerTests: XCTestCase {
    func testBatchReachesServer() throws {
        let env = ProcessInfo.processInfo.environment
        guard let host = env["CLEARLOOK_E2E_HOST"], let key = env["CLEARLOOK_E2E_KEY"] else { throw XCTSkip("no live server") }
        var dev = testDevice()
        dev.bundleID = "dev.clearlook.example"
        let e = Engine(key: key, options: ClearlookOptions(host: host, debug: true), dir: tempDir(), defaults: freshDefaults(), transport: URLSessionTransport(), device: dev)
        e.sandboxed = true
        e.queue.sync { e.setup(); e.track("live_test", ["n": 1]) }
        XCTAssertGreaterThan(e.queue.sync { e.events!.count }, 0)
        let done = expectation(description: "sent")
        e.queue.async { e.flush { done.fulfill() } }
        wait(for: [done], timeout: 15)
        XCTAssertEqual(e.queue.sync { e.events!.count }, 0)
    }
}
