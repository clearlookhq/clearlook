import XCTest
@testable import Clearlook

// DL-45: the page a Universal Link was tapped on names the AI assistant; anything else names nothing
final class AssistantTests: XCTestCase {
    func testAssistantFromReferrer() {
        XCTAssertEqual(ClearlookLinks.assistantOf(host: "chatgpt.com"), "chatgpt")
        XCTAssertEqual(ClearlookLinks.assistantOf(host: "www.chatgpt.com"), "chatgpt")
        XCTAssertEqual(ClearlookLinks.assistantOf(host: "claude.ai"), "claude")
        XCTAssertEqual(ClearlookLinks.assistantOf(host: "gemini.google.com"), "gemini")
        XCTAssertEqual(ClearlookLinks.assistantOf(host: "www.perplexity.ai"), "perplexity")
        XCTAssertNil(ClearlookLinks.assistantOf(host: "google.com"))
        XCTAssertNil(ClearlookLinks.assistantOf(host: "notchatgpt.com"))
        XCTAssertNil(ClearlookLinks.assistantOf(host: nil))
    }
}
