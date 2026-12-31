import Foundation
import XCTest
@testable import Clearlook

func tempDir(_ name: String = #function) -> URL {
    let u = URL(fileURLWithPath: NSTemporaryDirectory()).appendingPathComponent("clearlook-tests-\(UUID().uuidString)", isDirectory: true)
    try? FileManager.default.createDirectory(at: u, withIntermediateDirectories: true)
    return u
}

/// A throwaway defaults domain, removed when the test bundle finishes.
func freshDefaults() -> UserDefaults {
    let name = "dev.clearlook.tests.\(UUID().uuidString)"
    let d = UserDefaults(suiteName: name)!
    d.removePersistentDomain(forName: name)
    DefaultsCleanup.shared.names.append(name)
    return d
}

final class DefaultsCleanup: NSObject, XCTestObservation {
    static let shared: DefaultsCleanup = {
        let c = DefaultsCleanup()
        XCTestObservationCenter.shared.addTestObserver(c)
        return c
    }()
    var names: [String] = []

    func testBundleDidFinish(_ testBundle: Bundle) {
        for n in names { UserDefaults.standard.removePersistentDomain(forName: n) }
    }
}

func line(_ i: Int, pad: Int = 0) -> Data {
    Data("{\"i\":\(i),\"p\":\"\(String(repeating: "x", count: pad))\"}".utf8)
}

func lineIndex(_ d: Data) -> Int { (JSON.object(d)?["i"] as? Int) ?? -1 }

/// A transport that records requests and answers with whatever `answer` says (nil: never answers).
final class FakeTransport: Transport {
    struct Sent {
        let url: URL
        let headers: [String: String]
        let body: Data
        var json: [String: Any]? { Gzip.decompress(body).flatMap(JSON.object) }
    }

    var sent: [Sent] = []
    var answer: (Sent) -> Response? = { _ in Response(status: 202, headers: [:]) }
    var configAnswer: Response = Response(status: 404, headers: [:])
    private let lock = NSLock()

    func post(_ url: URL, headers: [String: String], body: Data, completion: @escaping (Response) -> Void) {
        let s = Sent(url: url, headers: headers, body: body)
        lock.lock()
        sent.append(s)
        lock.unlock()
        if let r = answer(s) { completion(r) }
    }

    func get(_ url: URL, headers: [String: String], completion: @escaping (Response, Data?) -> Void) {
        completion(configAnswer, nil)
    }
}

func testDevice() -> Device {
    var d = Device()
    d.appVersion = "1.0"
    d.appBuild = "10"
    d.bundleID = "com.acme.shop"
    d.osVersion = "26.4"
    d.deviceClass = "phone"
    d.ramBucket = "4-8"
    d.model = "iPhone17,1"
    d.locale = "en-NG"
    d.tz = "Africa/Lagos"
    return d
}

func makeEngine(transport: FakeTransport = { let t = FakeTransport(); t.answer = { _ in nil }; return t }(),
                defaults: UserDefaults = freshDefaults(), dir: URL = tempDir(), options: ClearlookOptions = ClearlookOptions(host: "http://127.0.0.1:1", debug: false),
                now: Date? = nil) -> Engine {
    let e = Engine(key: "pk_test_1", options: options, dir: dir, defaults: defaults, transport: transport, device: testDevice())
    e.sandboxed = true
    if let n = now { e.now = { n } }
    return e
}
