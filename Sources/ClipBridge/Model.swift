import AppKit
import ServiceManagement
import SwiftUI
import UniformTypeIdentifiers

struct DeviceInfo: Decodable, Identifiable, Hashable {
    var id: String
    var name: String
    var seen: Int64?

    /// Tells apart devices with the same name, such as a phone that was connected again.
    var activity: String {
        guard let seen else { return tr("허브를 켠 뒤 접속하지 않음", "Not seen since the hub started") }
        let minutes = max(0, Int(Date().timeIntervalSince1970) - Int(seen)) / 60
        if minutes < 1 { return tr("방금 접속", "Active just now") }
        if minutes < 60 { return tr("\(minutes)분 전 접속", "Active \(minutes) min ago") }
        return minutes < 1440 ? tr("\(minutes / 60)시간 전 접속", "Active \(minutes / 60) h ago") : tr("\(minutes / 1440)일 전 접속", "Active \(minutes / 1440) d ago")
    }
}

/// "Mac · mini" is shown as "mini".
func shortName(_ name: String) -> String { name.components(separatedBy: " · ").last ?? name }

struct HistoryItem: Decodable, Identifiable {
    var id: String
    var kind: String
    var preview: String
    var url: String?
    var from: String?
    var size: Int?
    var at: Int64

    var source: String { from.map(shortName) ?? tr("이 Mac", "This Mac") }

    var ago: String {
        let minutes = Int(Date().timeIntervalSince1970 - TimeInterval(at)) / 60
        if minutes < 1 { return tr("방금", "Just now") }
        return minutes < 60 ? tr("\(minutes)분 전", "\(minutes) min ago") : tr("\(minutes / 60)시간 전", "\(minutes / 60) h ago")
    }

    var symbolName: String {
        switch kind {
        case "link": return "link"
        case "image": return "photo"
        case "file": return "doc"
        default: return "text.alignleft"
        }
    }
}

struct Transfer: Decodable, Equatable {
    var name: String
    var sending: Bool
    var percent: Int
    var waiting: Int

    /// The name comes last because a long one is cut off.
    var summary: String {
        let state = sending ? tr("보내는 중 \(percent)%", "Sending \(percent)%") : tr("받는 중 \(percent)%", "Receiving \(percent)%")
        return state + (waiting > 0 ? tr(" (대기 \(waiting)개)", " (\(waiting) waiting)") : "") + (name.isEmpty ? "" : " · " + name)
    }
}

struct Event: Decodable {
    var transfer: Transfer?
    var image: Data?
    var history: [HistoryItem]?
    var devices: [DeviceInfo]?
    var kind: String
    var value: String
    var host: String
    var count: Int
    var sharing: Int?
    var from: String?
}

final class Model: ObservableObject {
    @Published var mode = ""
    @Published var revoke = false
    @Published var removing: DeviceInfo?
    @Published var host = ""
    @Published var code = ""
    @Published var invitation = ""
    @Published var count = 0
    @Published var status = ""
    @Published var sharing = 0
    // 0 off, 1 receive, 2 both, 3 send. The same values are stored by the helper.
    var sends: Bool { sharing >= 2 }
    var receives: Bool { sharing == 1 || sharing == 2 }
    @Published var online = true
    @Published var showSettings = false
    @Published var confirmClear = false
    var hubName: String { devices.first { $0.id == "hub" }.map { shortName($0.name) } ?? tr("허브", "Hub") }
    var targetName: String { devices.first { $0.id == targetDevice }.map { shortName($0.name) } ?? tr("모든 기기", "All devices") }
    var headline: String {
        if !online { return tr("허브에 연결할 수 없습니다", "Can't reach the hub") }
        if mode == "hub" { return count == 0 ? tr("기기를 추가하세요", "Add your first device") : tr("기기 \(count)대와 공유 중", "Sharing with \(count) device\(count == 1 ? "" : "s")") }
        return tr("\(hubName)에 연결됨", "Connected to \(hubName)")
    }
    @Published var hubChoice = true
    @Published var selectedIP = ""
    @Published var history: [HistoryItem] = []
    @Published var devices: [DeviceInfo] = []
    @Published var targetDevice = ""
    @Published var lastSavedFile = ""
    @Published var transfer: Transfer?
    // Not @State: its macro plugin ships only with Xcode, and this app builds with Command Line Tools.
    @Published var dropTargeted = false
    @Published var updateVersion = ""
    @Published var updating = false
    let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
    var updateTitle: String { updateVersion.isEmpty ? tr("업데이트 확인", "Check for updates") : tr("새 버전 \(updateVersion) 설치", "Install version \(updateVersion)") }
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
        process.environment = ProcessInfo.processInfo.environment.merging(["CLIPBRIDGE_LANG": korean ? "ko" : "en"]) { $1 }
        process.standardOutput = output
        process.terminationHandler = { [weak self] _ in
            DispatchQueue.main.async {
                self?.sharing = 0
                self?.status = tr("연결 서비스가 종료되었습니다. 앱을 다시 실행하세요.", "The connection service stopped. Open the app again.")
                self?.onModeChange?()
            }
        }
        do { try process.run() }
        catch { status = tr("연결 서비스를 실행할 수 없습니다.", "Can't start the connection service."); return }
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
            guard let self, self.sends else { return }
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
                status = tr("시스템 설정 → 일반 → 로그인 항목에서 ClipBridge를 허용해 주세요.", "Allow ClipBridge in System Settings → General → Login Items.")
            } else {
                status = enabled ? tr("로그인 시 자동으로 실행됩니다.", "ClipBridge will open at login.") : tr("로그인 시 자동 실행을 해제했습니다.", "ClipBridge won't open at login.")
            }
        } catch {
            launchAtLogin = SMAppService.mainApp.status == .enabled
            status = tr("로그인 항목 설정 실패 · 앱을 응용 프로그램 폴더로 옮긴 뒤 시도하세요.", "Couldn't change the login item · Move the app to Applications and try again.")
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
        catch { status = tr("업데이트를 설치했습니다. 앱을 다시 실행하세요.", "Update installed. Open the app again."); return }
        NSApp.terminate(nil)
    }

    func setAuto(send: Bool, receive: Bool) {
        lastChange = NSPasteboard.general.changeCount
        sharing = send ? (receive ? 2 : 3) : (receive ? 1 : 0)
        command("auto", ["auto": sharing > 0, "sharing": sharing])
        onModeChange?()
    }

    func send() {
        if let text = Clipboard.text(.general) {
            command("put", ["text": text])
        } else if let img = Clipboard.image(.general) {
            command("putImage", ["image": img.base64EncodedString()])
        } else {
            status = tr("전송 가능한 텍스트(64 KiB) 또는 이미지가 클립보드에 없습니다.", "There is no text (up to 64 KiB) or image to send.")
        }
    }

    func sendClipboardLink() {
        let raw = NSPasteboard.general.string(forType: .string) ?? ""
        guard let u = Self.extractHTTPURL(raw) else {
            status = tr("먼저 http:// 또는 https:// 링크를 복사하세요.", "Copy an http:// or https:// link first.")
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
        panel.prompt = tr("파일 보내기", "Send files")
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
            status = tr("폴더가 아닌 일반 파일을 선택하세요 (최대 100 MiB).", "Choose files, not folders (up to 100 MiB).")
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
        case "update":
            updateVersion = e.value
            if !updating { status = tr("새 버전 \(e.value)을 설치할 수 있습니다.", "Version \(e.value) is ready to install.") }
            onModeChange?()
        case "updateInstalled": relaunch(e.value)
        case "updateIdle": updating = false
        case "link": online = e.value == "connected"
        case "mode":
            online = true
            mode = e.value; host = e.host; count = e.count; code = ""
            if !addresses.contains(selectedIP) { selectedIP = addresses.first ?? "" }
            lastChange = NSPasteboard.general.changeCount
            if mode.isEmpty {
                sharing = 0
                invitation = ""
                history = []
                devices = []
                targetDevice = ""
                showSettings = false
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
            status = tr("코드 1회 사용 가능 · 발급 후 2분간 유효", "The code works once within 2 minutes")
            DispatchQueue.main.asyncAfter(deadline: .now() + 120) { [weak self] in
                if self?.invitation == e.value { self?.invitation = ""; self?.status = tr("코드가 만료되었습니다.", "The code expired.") }
            }
        case "count": count = e.count
        case "paired":
            count = e.count; invitation = ""
            if count > 0 { status = tr("새 기기를 연결했습니다.", "New device connected.") }
        case "transfer": transfer = e.transfer
        case "fileSaved":
            lastSavedFile = e.value
        case "openLink":
            guard receives, let url = Self.extractHTTPURL(e.value) else { return }
            if NSWorkspace.shared.open(url) {
                status = tr("원격 기기에서 보낸 링크를 열었습니다.", "Opened a link from another device.")
            }
        case "clip", "autoClip":
            if e.kind == "autoClip" && !receives { return }
            let board = NSPasteboard.general
            if e.kind == "autoClip", sharing == 2, board.changeCount != lastChange { return }
            if Clipboard.write(e.value, image: e.image, to: board) { status = (e.from.map { shortName($0) + " · " } ?? "") + tr("받기 완료 · ⌘V로 붙여넣으세요.", "Received · Paste with ⌘V.") }
            else { status = tr("클립보드에 쓰지 못했습니다.", "Couldn't write to the clipboard.") }
            lastChange = board.changeCount
        default: break
        }
    }
}
