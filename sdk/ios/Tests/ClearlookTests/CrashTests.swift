import XCTest
import ClearlookCrashC
@testable import Clearlook

final class CrashTests: XCTestCase {
    func testParseSignalReport() {
        let ctx = #"{"session_id":"s1","app_version":"2.3.0","app_build":"230","screen":"Checkout","breadcrumbs":[{"ts":"x","category":"navigation","message":"Checkout"}],"free_memory_bucket":"<128M"}"#
        let text = """
        clearlook-crash 1
        kind signal
        time 1800000000000
        signal 11 SIGSEGV
        code 1
        fault 0x0
        frame 0x104001234
        frame 0x104000100
        frame 0x18a000010
        image 0x104000000 0x8000 0AB1C2D3-0000-4000-8000-000000000001 /private/var/containers/Bundle/Application/X/Shop.app/Shop
        image 0x18a000000 0x100000 0AB1C2D3-0000-4000-8000-000000000002 /usr/lib/system/libsystem_c.dylib
        reason Clearlook test crash.
        test 1
        context \(ctx.utf8.count)
        \(ctx)
        end

        """
        let body = CrashReport.report(from: Data(text.utf8), appName: "Shop.app", kidsMode: false)!
        XCTAssertEqual(body["type"] as? String, "native")
        XCTAssertEqual(body["event"] as? String, "$crash")
        XCTAssertEqual(body["handled"] as? Bool, false)
        XCTAssertEqual(body["test"] as? Bool, true)
        XCTAssertEqual(body["screen"] as? String, "Checkout")
        XCTAssertEqual(body["free_memory_bucket"] as? String, "<128M")
        XCTAssertEqual(body["ts"] as? String, "2027-01-15T08:00:00.000Z")
        XCTAssertEqual((body["breadcrumbs"] as? [Any])?.count, 1)
        let ex = (body["exceptions"] as! [[String: Any]])[0]
        XCTAssertEqual(ex["type"] as? String, "SIGSEGV")
        XCTAssertEqual(ex["value"] as? String, "Clearlook test crash.")
        let frames = ex["frames"] as! [[String: Any]]
        XCTAssertEqual(frames.map { $0["address"] as? String }, ["0x104001234", "0x104000100", "0x18a000010"])
        XCTAssertEqual(frames[0]["address"] as? String, "0x104001234")
        XCTAssertEqual(frames[0]["function"] as? String, "0x1234") // offset in the image: stable per build
        XCTAssertEqual(frames[0]["module"] as? String, "Shop")
        XCTAssertEqual(frames[0]["image_uuid"] as? String, "0AB1C2D3-0000-4000-8000-000000000001")
        XCTAssertEqual(frames[0]["image_addr"] as? String, "0x104000000")
        XCTAssertEqual(frames[0]["in_app"] as? Bool, true)
        XCTAssertEqual(frames[2]["module"] as? String, "libsystem_c.dylib")
        XCTAssertEqual(frames[2]["in_app"] as? Bool, false)
        XCTAssertNotNil(JSON.data(body))
    }

    func testEmptyOrTornFileIsNoCrash() {
        XCTAssertNil(CrashReport.report(from: Data(), appName: "A.app", kidsMode: false))
        XCTAssertNil(CrashReport.report(from: Data("clearlook-crash 1\nkind signal\n".utf8), appName: "A.app", kidsMode: false))
        // torn after the frames: still a report
        let torn = CrashReport.report(from: Data("clearlook-crash 1\nkind signal\nsignal 6 SIGABRT\nframe 0x10\nframe 0x20\nimage 0x0 0x100 - /x/A.app/A\ncontext 500\n{\"a\":".utf8), appName: "A.app", kidsMode: false)
        let ex = (torn?["exceptions"] as? [[String: Any]])?.first
        XCTAssertEqual((ex?["frames"] as? [Any])?.count, 2)
        XCTAssertEqual(ex?["type"] as? String, "SIGABRT")
    }

    /// The real C writer, without crashing: an uncaught-exception report into a temp file.
    func testCWriterRoundTrip() throws {
        let dir = tempDir()
        let file = dir.appendingPathComponent("crash.txt")
        cl_images_start()
        XCTAssertEqual(file.withUnsafeFileSystemRepresentation { cl_crash_install($0, 0) }, 0)
        let ctx = #"{"session_id":"abc","screen":"Home"}"#
        ctx.withCString { cl_crash_set_context($0, strlen($0)) }
        let addrs = Thread.callStackReturnAddresses.map { UInt(truncating: $0) }
        addrs.withUnsafeBufferPointer { _ = cl_crash_write_exception("NSRangeException", "index 5 beyond\nbounds", $0.baseAddress, Int32($0.count)) }
        let body = CrashReport.report(from: try Data(contentsOf: file), appName: "x.app", kidsMode: true)!
        let ex = (body["exceptions"] as! [[String: Any]])[0]
        XCTAssertEqual(ex["type"] as? String, "NSRangeException")
        XCTAssertEqual(ex["value"] as? String, "index 5 beyond bounds")
        XCTAssertEqual(body["screen"] as? String, "Home")
        let frames = ex["frames"] as! [[String: Any]]
        XCTAssertEqual(frames.count, min(addrs.count, 128))
        // every frame found its image, with a real UUID
        let found = frames.compactMap { $0["image_uuid"] as? String }
        XCTAssertFalse(found.isEmpty)
        XCTAssertTrue(found.allSatisfy { $0.count == 36 })
        XCTAssertEqual((body["breadcrumbs"] as? [Any])?.count, 0) // kids mode
    }

    func testLiveFramesFindImages() {
        cl_images_start()
        let addrs = Thread.callStackReturnAddresses.map { UInt(truncating: $0) }
        let frames = CrashReport.liveFrames(addrs, appName: "none")
        XCTAssertGreaterThan(frames.filter { $0["image_uuid"] != nil }.count, 0)
    }

    func testOOMRule() {
        let base = Lifecycle(foreground: true, clean: false, version: "1.0", build: "1", os: "26.4", debugger: false)
        XCTAssertTrue(Lifecycle.wasOOM(previous: base, now: base, crashed: false, hung: false))
        XCTAssertFalse(Lifecycle.wasOOM(previous: nil, now: base, crashed: false, hung: false))
        XCTAssertFalse(Lifecycle.wasOOM(previous: base, now: base, crashed: true, hung: false))
        XCTAssertFalse(Lifecycle.wasOOM(previous: base, now: base, crashed: false, hung: true))
        var bg = base; bg.foreground = false
        XCTAssertFalse(Lifecycle.wasOOM(previous: bg, now: base, crashed: false, hung: false))
        var clean = base; clean.clean = true
        XCTAssertFalse(Lifecycle.wasOOM(previous: clean, now: base, crashed: false, hung: false))
        var updated = base; updated.build = "2"
        XCTAssertFalse(Lifecycle.wasOOM(previous: base, now: updated, crashed: false, hung: false))
        var dbg = base; dbg.debugger = true
        XCTAssertFalse(Lifecycle.wasOOM(previous: dbg, now: base, crashed: false, hung: false))
    }

    func testOOMReportOnNextLaunch() {
        let d = freshDefaults()
        let dir = tempDir()
        let first = makeEngine(defaults: d, dir: dir)
        first.detectOOM = true
        first.queue.sync {
            first.setup()
            first.opened(cold: true) // in the foreground, then killed: no background, no terminate
        }
        let second = makeEngine(defaults: d, dir: dir)
        second.detectOOM = true
        second.queue.sync { second.setup() }
        let pending = second.crashes!.pending()
        XCTAssertEqual(pending.count, 1)
        let body = JSON.object(try! Data(contentsOf: pending[0]))!
        XCTAssertEqual(body["type"] as? String, "oom")
        XCTAssertEqual(body["event"] as? String, "$crash")
        // a clean background is not an OOM
        let third = makeEngine(defaults: d, dir: tempDir())
        third.queue.sync { third.setup(); third.opened(cold: true); third.backgrounded() }
        let fourth = makeEngine(defaults: d, dir: tempDir())
        fourth.detectOOM = true
        fourth.queue.sync { fourth.setup() }
        XCTAssertEqual(fourth.crashes!.pending().count, 0)
    }

    func testCapturedErrorGoesToOutboxAndCrashEndpoint() {
        let t = FakeTransport()
        let e = makeEngine(transport: t)
        e.queue.sync { e.setup() }
        e.queue.sync {
            e.report(type: "error", exceptionType: "Shop.PaymentError", message: "card declined", frames: CrashReport.liveFrames([0x1], appName: "x"), handled: true, props: ["step": 2])
        }
        let done = expectation(description: "flushed")
        e.queue.async { e.flush { done.fulfill() } }
        wait(for: [done], timeout: 5)
        let crash = t.sent.first { $0.url.path == "/api/mobile/v1/crash" }
        XCTAssertNotNil(crash)
        let body = crash!.json!
        XCTAssertEqual(body["type"] as? String, "error")
        XCTAssertEqual(body["handled"] as? Bool, true)
        XCTAssertEqual(body["event"] as? String, "$error")
        XCTAssertEqual(crash!.headers["X-Clearlook-Sdk"], "ios/\(ClearlookSDKVersion)")
        XCTAssertEqual(e.crashes!.pending().count, 0)
    }
}
