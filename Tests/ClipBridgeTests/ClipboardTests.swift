import AppKit
#if canImport(XCTest) && !STANDALONE
import XCTest
@testable import ClipBridge
final class ClipboardTests: XCTestCase {
    func testPrivateBoard() { checkBoard { XCTAssertTrue($0) } }
}
#else
@main enum Check {
    static func main() {
        var index = 0
        checkBoard { ok in
            index += 1
            if !ok { print("FAILED: item \(index)"); exit(1) }
        }
        print("PASS: isolated pasteboard, sensitive types, echo suppression, size limit")
    }
}
#endif

private func checkBoard(_ check: (Bool) -> Void) {
    let board = NSPasteboard.withUniqueName()
    defer { board.releaseGlobally() }
    board.setString("일반 텍스트 🔗",forType:.string)
    check(Clipboard.text(board) == "일반 텍스트 🔗")
    board.setString("",forType:.init("org.nspasteboard.ConcealedType"))
    check(Clipboard.text(board) == nil)
    check(Clipboard.write("들어온 내용",to:board))
    check(board.string(forType:.string) == "들어온 내용")
    check(Clipboard.text(board) == nil)
    board.clearContents()
    board.setString(String(repeating:"한",count:22000),forType:.string)
    check(Clipboard.text(board) == nil)
}
