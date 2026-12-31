import XCTest
@testable import Clearlook

/// DL-21: what the phone sends for the referral kit, and when it stops (the same cases as Android)
final class ReferralsTests: XCTestCase {
    struct Sent: Equatable { let link: String; let click: String?; let user: String; let event: String? }

    private func kit(_ code: @escaping () -> Int) -> (Referrals, () -> [Sent]) {
        let suite = "dev.clearlook.test.\(UUID().uuidString)"
        let d = UserDefaults(suiteName: suite)!
        addTeardownBlock { d.removePersistentDomain(forName: suite) }
        var sent: [Sent] = []
        let r = Referrals(defaults: d) { l, c, u, e, done in sent.append(Sent(link: l, click: c, user: u, event: e)); done(code()) }
        return (r, { sent })
    }

    func testSignUpFromAnInvite() {
        let (r, sent) = kit { 200 }
        r.sync()
        r.opened(["link_id": "lnk_a", "invite": true], click: "abcdefgh12")
        r.opened(["link_id": "lnk_b", "invite": true], click: "zzzzzzzz99") // the first invite counts
        r.sync()
        XCTAssertEqual(sent().count, 0)
        r.user("u_bo"); r.sync(); r.sync()
        r.qualify("signup"); r.sync(); r.sync()
        XCTAssertEqual(sent(), [Sent(link: "lnk_a", click: "abcdefgh12", user: "u_bo", event: nil), Sent(link: "lnk_a", click: "abcdefgh12", user: "u_bo", event: "signup")])
        r.forgetUser(); r.user("u_cy"); r.sync() // someone else on this phone later
        XCTAssertEqual(sent().count, 2)
    }

    func testPlainLinksAreNotInvites() {
        let (r, sent) = kit { 200 }
        r.opened(["link_id": "lnk_a"], click: nil)
        r.user("u_bo"); r.qualify(""); r.sync()
        XCTAssertEqual(sent().count, 0)
    }

    func testOfflineTriesAgainAndARefusalIsFinal() {
        var code = 0
        let (r, sent) = kit { code }
        r.opened(["link_id": "lnk_a", "invite": true], click: nil)
        r.user("u_bo"); r.qualify("signup")
        r.sync(); r.sync()
        code = 409
        r.sync(); r.sync()
        XCTAssertEqual(sent().count, 3)
    }
}
