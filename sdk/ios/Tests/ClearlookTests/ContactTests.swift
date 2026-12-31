import XCTest
@testable import Clearlook

final class ContactTests: XCTestCase {
    func testChannels() {
        let cases: [(String, String?)] = [
            ("https://wa.me/2348012345678?text=hi", "whatsapp"),
            ("https://api.whatsapp.com/send?phone=234801", "whatsapp"),
            ("whatsapp://send?phone=234801", "whatsapp"),
            ("tel:+2348012345678", "phone"),
            ("telprompt:+234801", "phone"),
            ("sms:+234801", "sms"),
            ("smsto:+234801", "sms"),
            ("mailto:ada@example.com?subject=Hi", "email"),
            ("https://t.me/acmeshop", "telegram"),
            ("tg://resolve?domain=acme", "telegram"),
            ("https://m.me/acmeshop", "messenger"),
            ("fb-messenger://user-thread/123", "messenger"),
            ("HTTPS://WWW.WA.ME/234", "whatsapp"),
            ("https://example.com/wa.me", nil),
            ("https://notwa.me/x", nil),
            ("myapp://checkout", nil),
        ]
        for (s, want) in cases {
            XCTAssertEqual(ContactChannel.of(URL(string: s)!), want, s)
        }
    }

    func testContactEventKeepsOnlyChannelAndScreen() {
        let e = makeEngine()
        e.queue.sync {
            e.setup()
            e.screen("Checkout", nil, auto: true)
            e.contact(URL(string: "https://wa.me/2348012345678?text=my%20order")!)
        }
        let events = e.queue.sync { e.events!.peek(100).compactMap(JSON.object) }
        let c = events.first { $0["event"] as? String == "$contact" }!
        let props = c["props"] as! [String: Any]
        XCTAssertEqual(props["channel"] as? String, "whatsapp")
        XCTAssertEqual(props["screen"] as? String, "Checkout")
        XCTAssertEqual(props.count, 2)
        let raw = String(data: JSON.data(c)!, encoding: .utf8)!
        XCTAssertFalse(raw.contains("2348012345678"))
        XCTAssertFalse(raw.contains("order"))
    }
}
