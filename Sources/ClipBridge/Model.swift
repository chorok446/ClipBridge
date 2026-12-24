import AppKit
import ServiceManagement
import SwiftUI
import UniformTypeIdentifiers

struct DeviceInfo: Decodable, Identifiable, Hashable {
    var id: String
    var name: String
}

struct HistoryItem: Decodable, Identifiable {
    var id: String
    var kind: String
    var preview: String
    var url: String?
    var size: Int?
    var at: Int64

    var timeLabel: String {
        let f = DateFormatter()
        f.dateFormat = "HH:mm"
        return f.string(from: Date(timeIntervalSince1970: TimeInterval(at)))
    }

    var symbolName: String {
        switch kind {
        case "link": return "link"
        case "image": return "photo"
        case "file": return "doc.zipper"
        default: return "doc.plaintext"
        }
    }
}

struct Event: Decodable {
    var image: Data?
    var history: [HistoryItem]?
    var devices: [DeviceInfo]?
    var kind: String
    var value: String
    var host: String
    var count: Int
    var sharing: Int?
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
    @Published var history: [HistoryItem] = []
    @Published var devices: [DeviceInfo] = []
    @Published var targetDevice = ""
    @Published var lastSavedFile = ""
    // Not @State: its macro plugin ships only with Xcode, and this app builds with Command Line Tools.
    @Published var dropTargeted = false
    @Published var updateVersion = ""
    @Published var updating = false
    let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
    var updateTitle: String { updateVersion.isEmpty ? "업데이트 확인" : "새 버전 \(updateVersion) 설치" }
    @Published var launchAtLogin = SMAppService.mainApp.status == .enabled
    @Published var startHidden = UserDefaults.standard.bool(forKey: "startHidden")
    var addresses: [String] { host.components(separatedBy: ", ").filter { !$0.isEmpty } }
    var onModeChange: (() -> Void)?
    private var lastChange = 0
    private let process = Process()
    private let input = Pipe()
    private let output = Pipe()
    private let writer = DispatchQueue(label: "kr.clipbridge.control")
    private var poll: Timer?

    static func extractHTTPURL(_ raw: String) -> URL? {
        let trimChars = CharacterSet(charactersIn: ".,;)'>\"](<'[")
        for token in raw.components(separatedBy: .whitespacesAndNewlines) where !token.isEmpty {
            let clean = token.trimmingCharacters(in: trimChars)
            if let u = URL(string: clean),
               let scheme = u.scheme?.lowercased(),
               (scheme == "http" || scheme == "https"),
               let host = u.host, !host.isEmpty {
                return u
            }
        }
        return nil
    }

    func start() {
        refreshLoginStatus()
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
            if let text = Clipboard.text(board) {
                if text != self.invitation {
                    self.command("put", ["text": text, "auto": true])
                }
            } else if let img = Clipboard.image(board) {
                self.command("putImage", ["image": img.base64EncodedString(), "auto": true])
            }
        }
    }

    func stop() {
        poll?.invalidate()
        if process.isRunning { process.terminate() }
    }

    func refreshLoginStatus() {
        launchAtLogin = SMAppService.mainApp.status == .enabled
    }

    func setLaunchAtLogin(_ enabled: Bool) {
        do {
            if enabled {
                try SMAppService.mainApp.register()
            } else {
                try SMAppService.mainApp.unregister()
            }
            let st = SMAppService.mainApp.status
            launchAtLogin = st == .enabled
            if enabled && st == .requiresApproval {
                status = "시스템 설정 → 일반 → 로그인 항목에서 ClipBridge를 허용해 주세요."
            } else {
                status = enabled ? "로그인 시 자동으로 실행됩니다." : "로그인 시 자동 실행을 해제했습니다."
            }
        } catch {
            launchAtLogin = SMAppService.mainApp.status == .enabled
            status = "로그인 항목 설정 실패 · 앱을 응용 프로그램 폴더로 옮긴 뒤 시도하세요."
        }
        onModeChange?()
    }

    func setStartHidden(_ hidden: Bool) {
        startHidden = hidden
        UserDefaults.standard.set(hidden, forKey: "startHidden")
        onModeChange?()
    }

    func command(_ op: String, _ extra: [String: Any] = [:]) {
        var payload = extra
        payload["op"] = op
        guard var data = try? JSONSerialization.data(withJSONObject: payload) else { return }
        data.append(10)
        let bytes = data, dest = input.fileHandleForWriting
        writer.async { try? dest.write(contentsOf: bytes) }
    }

    func update() {
        updating = !updateVersion.isEmpty
        command(updateVersion.isEmpty ? "checkUpdate" : "installUpdate")
    }

    // Wait for this process to exit so that the new hub can bind the same port.
    private func relaunch(_ app: String) {
        let task = Process()
        task.executableURL = URL(fileURLWithPath: "/bin/sh")
        task.arguments = ["-c", "while kill -0 \"$1\" 2>/dev/null; do sleep 0.2; done; exec /usr/bin/open -n \"$2\"",
                          "relaunch", String(ProcessInfo.processInfo.processIdentifier), app]
        do { try task.run() }
        catch { status = "업데이트를 설치했습니다. 앱을 다시 실행하세요."; return }
        NSApp.terminate(nil)
    }

    func toggle(_ value: Int) {
        lastChange = NSPasteboard.general.changeCount
        sharing = value
        command("auto", ["auto": auto, "sharing": value])
        onModeChange?()
    }

    func send() {
        if let text = Clipboard.text(.general) {
            command("put", ["text": text])
        } else if let img = Clipboard.image(.general) {
            command("putImage", ["image": img.base64EncodedString()])
        } else {
            status = "전송 가능한 텍스트(64 KiB) 또는 이미지가 클립보드에 없습니다."
        }
    }

    func sendClipboardLink() {
        let raw = NSPasteboard.general.string(forType: .string) ?? ""
        guard let u = Self.extractHTTPURL(raw) else {
            status = "먼저 http:// 또는 https:// 링크를 복사하세요."
            return
        }
        sendRemoteLink(u.absoluteString)
    }

    func sendRemoteLink(_ urlString: String) {
        command("openLink", ["text": urlString, "target": targetDevice])
    }

    func chooseAndSendFiles() {
        NSApp.activate(ignoringOtherApps: true)
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = true
        panel.prompt = "파일 보내기"
        if panel.runModal() == .OK {
            for u in panel.urls {
                sendFileURL(u)
            }
        }
    }

    func sendFileURL(_ url: URL) {
        guard url.isFileURL else { return }
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: url.path, isDirectory: &isDir), !isDir.boolValue else {
            status = "폴더가 아닌 일반 파일을 선택하세요 (최대 100 MiB)."
            return
        }
        command("putFile", ["path": url.path, "target": targetDevice])
    }

    func openDownloadsFolder() {
        if !lastSavedFile.isEmpty && FileManager.default.fileExists(atPath: lastSavedFile) {
            NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: lastSavedFile)])
            return
        }
        let dir = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Downloads/ClipBridge", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        NSWorkspace.shared.open(dir)
    }

    func restoreHistory(_ entry: HistoryItem) {
        if entry.kind == "file" {
            command("getFile", ["itemId": entry.id])
        } else {
            command("get", ["itemId": entry.id])
        }
    }

    func handle(_ e: Event) {
        switch e.kind {
        case "status":
            status = e.value
            if e.value.hasPrefix("업데이트 실패") || e.value.hasPrefix("업데이트 서버") || e.value.hasPrefix("최신 버전") { updating = false }
        case "update":
            updateVersion = e.value
            if !updating { status = "새 버전 \(e.value)을 설치할 수 있습니다." }
            onModeChange?()
        case "updateInstalled": relaunch(e.value)
        case "mode":
            mode = e.value; host = e.host; count = e.count; code = ""
            if !addresses.contains(selectedIP) { selectedIP = addresses.first ?? "" }
            lastChange = NSPasteboard.general.changeCount
            if mode.isEmpty {
                sharing = 0
                invitation = ""
                history = []
                devices = []
                targetDevice = ""
            } else {
                sharing = e.sharing ?? 0
                command("history")
            }
            onModeChange?()
        case "history":
            history = e.history ?? []
            if let devs = e.devices {
                devices = devs
                if !targetDevice.isEmpty && !devs.contains(where: { $0.id == targetDevice }) {
                    targetDevice = ""
                }
            }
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
        case "fileSaved":
            lastSavedFile = e.value
        case "openLink":
            guard auto, let url = Self.extractHTTPURL(e.value) else { return }
            if NSWorkspace.shared.open(url) {
                status = "원격 기기에서 보낸 링크를 열었습니다."
            }
        case "clip", "autoClip":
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
