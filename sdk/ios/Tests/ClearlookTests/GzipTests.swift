import Compression
import XCTest
@testable import Clearlook

final class GzipTests: XCTestCase {
    func testCRC32KnownValue() {
        XCTAssertEqual(CRC32.checksum(Data("123456789".utf8)), 0xCBF43926)
    }

    func testRoundTripAndHeader() {
        let input = Data(String(repeating: "{\"event\":\"$screen\",\"props\":{\"name\":\"Checkout\"}},", count: 300).utf8)
        let gz = Gzip.compress(input)!
        XCTAssertEqual(Array(gz.prefix(3)), [0x1f, 0x8b, 0x08])
        XCTAssertLessThan(gz.count, input.count / 5)
        XCTAssertEqual(Gzip.decompress(gz), input)
        // the trailer: CRC-32 and size, little-endian
        let b = [UInt8](gz)
        let size = UInt32(b[b.count - 4]) | UInt32(b[b.count - 3]) << 8 | UInt32(b[b.count - 2]) << 16 | UInt32(b[b.count - 1]) << 24
        XCTAssertEqual(Int(size), input.count)
    }

    func testDeflateBodyIsStandard() {
        // decode the body with the system decoder directly, independent of our own decompress
        let input = Data((0..<5000).map { UInt8($0 % 251) })
        let gz = Gzip.compress(input)!
        let body = [UInt8](gz)[10..<(gz.count - 8)]
        var out = [UInt8](repeating: 0, count: input.count)
        let n = Array(body).withUnsafeBufferPointer { src in
            compression_decode_buffer(&out, out.count, src.baseAddress!, src.count, nil, COMPRESSION_ZLIB)
        }
        XCTAssertEqual(n, input.count)
        XCTAssertEqual(Data(out), input)
    }

    func testEmpty() {
        let gz = Gzip.compress(Data())!
        XCTAssertEqual(gz.count, 20)
        XCTAssertEqual(Gzip.decompress(gz), Data())
    }
}
