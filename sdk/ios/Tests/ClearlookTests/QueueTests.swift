import XCTest
@testable import Clearlook

final class QueueTests: XCTestCase {
    func testOrderAcrossSegments() {
        let dir = tempDir()
        let q = DiskQueue(dir: dir, perSegment: 3)
        for i in 0..<10 { q.append(line(i)) }
        XCTAssertEqual(q.count, 10)
        XCTAssertEqual(q.segments.count, 4)
        XCTAssertEqual(q.peek(100).map(lineIndex), Array(0..<10))
        q.remove(4)
        XCTAssertEqual(q.peek(3).map(lineIndex), [4, 5, 6])
        // survives a restart, same order
        let again = DiskQueue(dir: dir, perSegment: 3)
        XCTAssertEqual(again.peek(100).map(lineIndex), Array(4..<10))
    }

    func testCountCapDropsOldest() {
        let q = DiskQueue(dir: tempDir(), maxEvents: 5, perSegment: 2)
        for i in 0..<8 { q.append(line(i)) }
        XCTAssertEqual(q.count, 5)
        XCTAssertEqual(q.peek(100).map(lineIndex), [3, 4, 5, 6, 7])
        XCTAssertEqual(q.dropped, 3)
    }

    func testByteCapDropsOldest() {
        // 1 KB cap is the floor; each line is ~210 bytes
        let q = DiskQueue(dir: tempDir(), maxEvents: 10_000, maxBytes: 1024, perSegment: 50)
        for i in 0..<20 { q.append(line(i, pad: 200)) }
        XCTAssertLessThanOrEqual(q.bytes, 1024)
        let left = q.peek(100).map(lineIndex)
        XCTAssertEqual(left.last, 19)
        XCTAssertEqual(left, Array((20 - left.count)..<20))
    }

    func testDefaultCapsAre10000And5MB() {
        let q = DiskQueue(dir: tempDir())
        XCTAssertEqual(q.maxEvents, 10_000)
        XCTAssertEqual(q.maxBytes, 5 * 1024 * 1024)
        let small = DiskQueue(dir: tempDir(), maxEvents: 10_000, perSegment: 500)
        for i in 0..<10_050 { small.append(line(i)) }
        XCTAssertEqual(small.count, 10_000)
        XCTAssertEqual(small.peek(1).map(lineIndex), [50])
    }

    func testTornWriteIsDroppedOnLoad() throws {
        let dir = tempDir()
        let q = DiskQueue(dir: dir, perSegment: 50)
        for i in 0..<3 { q.append(line(i)) }
        // the app died in the middle of a write: half a line, no newline
        let file = dir.appendingPathComponent(String(format: "%012d.q", q.segments[0].id))
        let h = try FileHandle(forWritingTo: file)
        try h.seekToEnd()
        try h.write(contentsOf: Data("{\"i\":3,\"p\":\"xx".utf8))
        try h.close()
        let again = DiskQueue(dir: dir, perSegment: 50)
        XCTAssertEqual(again.peek(10).map(lineIndex), [0, 1, 2])
        again.append(line(4))
        XCTAssertEqual(DiskQueue(dir: dir, perSegment: 50).peek(10).map(lineIndex), [0, 1, 2, 4])
    }

    func testGarbageLinesSkipped() throws {
        let dir = tempDir()
        try Data("{\"i\":0}\nnot json\n{\"i\":1}\n".utf8).write(to: dir.appendingPathComponent("000000000001.q"))
        let q = DiskQueue(dir: dir)
        XCTAssertEqual(q.peek(10).map(lineIndex), [0, 1])
    }

    func testClear() {
        let dir = tempDir()
        let q = DiskQueue(dir: dir)
        for i in 0..<5 { q.append(line(i)) }
        q.clear()
        XCTAssertEqual(q.count, 0)
        XCTAssertEqual(DiskQueue(dir: dir).count, 0)
    }
}
