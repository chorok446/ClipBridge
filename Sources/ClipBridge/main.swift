import SwiftUI

final class AppDelegate: NSObject, NSApplicationDelegate {
    let model = Model()
    var window: NSWindow!
    var item: NSStatusItem!

    func applicationDidFinishLaunching(_ notification: Notification) {
        window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 540, height: 735),
            styleMask: [.titled, .closable, .miniaturizable],
            backing: .buffered,
            defer: false
        )
        window.title = "ClipBridge"
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: Panel(model: model))
        window.center()
        item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        model.onModeChange = { [weak self] in self?.menu() }
        menu()
        if !model.startHidden && !CommandLine.arguments.contains("--hidden") {
            show()
        }
        model.start()
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        show()
        return true
    }

    func menu() {
        item.button?.image = NSImage(
            systemSymbolName: model.auto ? "arrow.triangle.2.circlepath.circle.fill" : "doc.on.clipboard",
            accessibilityDescription: "ClipBridge"
        )
        let m = NSMenu()
        @discardableResult func add(_ text: String, _ action: Selector, checked: Bool = false) -> NSMenuItem {
            let entry = m.addItem(withTitle: text, action: action, keyEquivalent: "")
            entry.target = self
            entry.state = checked ? .on : .off
            return entry
        }
        add("ClipBridge 열기", #selector(show))
        if !model.mode.isEmpty {
            m.addItem(.separator())
            add("수동 공유", #selector(setManual), checked: model.sharing == 0)
            add("받기만 자동", #selector(setReceiveOnly), checked: model.sharing == 1)
            add("양방향 자동", #selector(setBidirectional), checked: model.sharing == 2)
            m.addItem(.separator())
            add("현재 복사본 보내기", #selector(send))
            add("최근 항목 받기", #selector(receive))
            add("복사한 링크 원격 열기", #selector(sendLink))
            add("파일 보내기…", #selector(sendFile))
            add("받은 파일 폴더 열기", #selector(openDownloads))
            let histItem = m.addItem(withTitle: "최근 공유 기록 (\(model.history.count))", action: nil, keyEquivalent: "")
            let sub = NSMenu()
            if model.history.isEmpty {
                let empty = sub.addItem(withTitle: "기록 없음", action: nil, keyEquivalent: "")
                empty.isEnabled = false
            } else {
                for (index, entry) in model.history.enumerated() {
                    let prefix: String = {
                        switch entry.kind {
                        case "image": return "[이미지] "
                        case "link": return "[링크] "
                        case "file": return "[파일] "
                        default: return ""
                        }
                    }()
                    let title = String((prefix + entry.preview).prefix(52))
                    let row = sub.addItem(withTitle: title, action: #selector(pickHistory(_:)), keyEquivalent: "")
                    row.target = self
                    row.tag = index
                }
                sub.addItem(.separator())
                let clear = sub.addItem(withTitle: "기록 비우기", action: #selector(clearHistory), keyEquivalent: "")
                clear.target = self
            }
            histItem.submenu = sub
        }
        m.addItem(.separator())
        add("로그인 시 자동 실행", #selector(toggleLogin), checked: model.launchAtLogin)
        add("메뉴 막대에서 조용히 시작", #selector(toggleHidden), checked: model.startHidden)
        m.addItem(.separator())
        add(model.updateTitle, #selector(update))
        add("종료", #selector(quit))
        item.menu = m
    }

    @objc func show() { NSApp.activate(ignoringOtherApps: true); window.makeKeyAndOrderFront(nil) }
    @objc func setManual() { model.toggle(0) }
    @objc func setReceiveOnly() { model.toggle(1) }
    @objc func setBidirectional() { model.toggle(2) }
    @objc func send() { model.send() }
    @objc func receive() { model.command("get") }
    @objc func sendLink() { model.sendClipboardLink() }
    @objc func sendFile() { model.chooseAndSendFiles() }
    @objc func openDownloads() { model.openDownloadsFolder() }
    @objc func pickHistory(_ sender: NSMenuItem) {
        let idx = sender.tag
        if idx >= 0 && idx < model.history.count {
            model.restoreHistory(model.history[idx])
        }
    }
    @objc func clearHistory() { model.command("clearHistory") }
    @objc func toggleLogin() { model.setLaunchAtLogin(!model.launchAtLogin) }
    @objc func toggleHidden() { model.setStartHidden(!model.startHidden) }
    @objc func update() { model.update() }
    @objc func quit() { NSApp.terminate(nil) }
    func applicationWillTerminate(_ notification: Notification) { model.stop() }
}

let app = NSApplication.shared
let delegate = AppDelegate()
app.delegate = delegate
app.setActivationPolicy(.accessory)
app.run()
