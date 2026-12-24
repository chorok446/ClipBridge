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
    let pixel = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 4, pixelsHigh: 3,
        bitsPerSample: 8, samplesPerPixel: 3, hasAlpha: false, isPlanar: false,
        colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    for kind in [NSBitmapImageRep.FileType.png, .jpeg] {
        let data = pixel.representation(using: kind, properties: [:])!
        check(Clipboard.write("", image: data, to: board))
        check(board.data(forType: kind == .png ? .png : .init("public.jpeg")) == data)
        check(NSImage(pasteboard: board)?.representations.first?.pixelsWide == 4)
        check(board.data(forType: .tiff) != nil && Clipboard.text(board) == nil)
        // Echo suppression: received image must not be re-read for upload.
        check(Clipboard.image(board) == nil)
        let old = board.changeCount
        check(!Clipboard.write("", image: Data([0,1,2]), to: board))
        check(board.changeCount == old)
    }
    // Outgoing image copy on Mac should be readable and stripped/encoded cleanly.
    board.clearContents()
    let outgoingPNG = pixel.representation(using: .png, properties: [:])!
    board.setData(outgoingPNG, forType: .png)
    if let readImg = Clipboard.image(board) {
        check(NSImage(data: readImg)?.representations.first?.pixelsWide == 4)
    } else {
        check(false)
    }
    // File URL copy in Finder must not be misdetected as an image pixel copy.
    board.setString("file:///tmp/photo.png", forType: .init("public.file-url"))
    check(Clipboard.image(board) == nil)
    // A photo copied in Finder: sent upright, without location, and never as its icon or name.
    let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
    try! FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let photo = dir.appendingPathComponent("photo.jpg"), note = dir.appendingPathComponent("note.txt")
    let out = CGImageDestinationCreateWithURL(photo as CFURL, "public.jpeg" as CFString, 1, nil)!
    let camera: [CFString: Any] = [
        kCGImagePropertyOrientation: 6,
        kCGImagePropertyGPSDictionary: [kCGImagePropertyGPSLatitude: 37.5, kCGImagePropertyGPSLatitudeRef: "N"]
    ]
    CGImageDestinationAddImage(out, pixel.cgImage!, camera as CFDictionary)
    check(CGImageDestinationFinalize(out))
    try! Data("text".utf8).write(to: note)
    board.clearContents()
    board.writeObjects([photo as NSURL])
    let sent = Clipboard.image(board).flatMap { CGImageSourceCreateWithData($0 as CFData, nil) }
    let info = sent.flatMap { CGImageSourceCopyPropertiesAtIndex($0, 0, nil) as? [CFString: Any] }
    check(info?[kCGImagePropertyPixelWidth] as? Int == 3 && info?[kCGImagePropertyPixelHeight] as? Int == 4)
    check(info?[kCGImagePropertyGPSDictionary] == nil && Clipboard.text(board) == nil)
    board.clearContents()
    board.writeObjects([note as NSURL])
    check(Clipboard.image(board) == nil && Clipboard.text(board) == nil)
    board.clearContents()
    board.writeObjects([photo as NSURL, note as NSURL])
    check(Clipboard.image(board) == nil)
}
