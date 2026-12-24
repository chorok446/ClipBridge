import AppKit
import SwiftUI

struct Event: Decodable {
    var image: Data?
    var kind: String
    var value: String
    var host: String
    var count: Int
}

final class Model: ObservableObject {
    @Published var mode = ""
    @Published var revoke = false
    @Published var host = ""
    @Published var code = ""
    @Published var invitation = ""
    @Published var count = 0
    @Published var status = "허브를 시작하거나 다른 Mac에 연결하세요."
    @Published var sharing = 0
    var auto: Bool { sharing > 0 }
    @Published var hubChoice = true
    @Published var selectedIP = ""
    var addresses: [String] { host.components(separatedBy: ", ").filter { !$0.isEmpty } }
    var onModeChange: (() -> Void)?
    private var lastChange = 0
    private let process = Process()
    private let input = Pipe()
    private let output = Pipe()
    private let writer = DispatchQueue(label: "kr.clipbridge.control")
    private var poll: Timer?

    func start() {
        let helper = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/clipbridge-core")
        process.executableURL = helper
        process.standardInput = input
        process.standardOutput = output
        process.terminationHandler = { [weak self] _ in
            DispatchQueue.main.async {
                self?.sharing = 0
                self?.status = "연결 서비스가 종료되었습니다. 앱을 다시 실행하세요."
                self?.onModeChange?()
            }
        }
        do { try process.run() }
        catch { status = "연결 서비스를 실행할 수 없습니다."; return }
        let source = output.fileHandleForReading
        DispatchQueue.global(qos: .userInitiated).async { [weak self] in
            var partial = Data()
            while true {
                let data = source.availableData
                if data.isEmpty { break }
                var start = data.startIndex
                for end in data.indices where data[end] == 10 {
                    partial.append(data[start..<end])
                    if let e = try? JSONDecoder().decode(Event.self, from: partial) {
                        DispatchQueue.main.async { [weak self] in self?.handle(e) }
                    }
                    partial.removeAll()
                    start = end + 1
                }
                partial.append(data[start...])
            }
        }
        command("init")
        poll = Timer.scheduledTimer(withTimeInterval: 0.45, repeats: true) { [weak self] _ in
            guard let self, self.sharing == 2 else { return }
            let board = NSPasteboard.general
            guard self.lastChange != board.changeCount else { return }
            self.lastChange = board.changeCount
            if let text = Clipboard.text(board), text != self.invitation { self.command("put", ["text":text,"auto":true]) }
        }
    }
    func stop() {
        poll?.invalidate()
        if process.isRunning { process.terminate() }
    }

    func command(_ op: String, _ extra: [String:Any] = [:]) {
        var payload = extra
        payload["op"] = op
        guard var data = try? JSONSerialization.data(withJSONObject: payload) else { return }
        data.append(10)
        let bytes = data, dest = input.fileHandleForWriting
        writer.async { try? dest.write(contentsOf: bytes) }
    }
    func toggle(_ value: Int) {
        let wasOn = auto
        lastChange = NSPasteboard.general.changeCount
        sharing = value
        if wasOn != auto { command("auto",["auto":auto]) }
        onModeChange?()
    }
    func send() {
        guard let text = Clipboard.text(.general) else {
            status = "전송 가능한 일반 텍스트가 없습니다. 최대 64 KiB입니다."
            return
        }
        command("put",["text":text])
    }
    func handle(_ e: Event) {
        switch e.kind {
        case "status": status = e.value
        case "mode":
            mode = e.value; host = e.host; count = e.count; code = ""
            if !addresses.contains(selectedIP) { selectedIP = addresses.first ?? "" }
            if mode.isEmpty { sharing = 0; invitation = "" }
            onModeChange?()
        case "invite":
            invitation = e.value
            status = "코드 1회 사용 가능 · 발급 후 2분간 유효"
            DispatchQueue.main.asyncAfter(deadline: .now() + 120) { [weak self] in
                if self?.invitation == e.value { self?.invitation = ""; self?.status = "코드가 만료되었습니다." }
            }
        case "paired":
            count = e.count; invitation = ""
            if count > 0 { status = "새 기기를 연결했습니다." }
        case "clip","autoClip":
            if e.kind == "autoClip" && !auto { return }
            let board = NSPasteboard.general
            if e.kind == "autoClip", sharing == 2, board.changeCount != lastChange { return }
            if Clipboard.write(e.value, image: e.image, to: board) { status = "받기 완료 · ⌘V로 붙여넣으세요." }
            else { status = "클립보드에 쓰지 못했습니다." }
            lastChange = board.changeCount
        default: break
        }
    }
}
