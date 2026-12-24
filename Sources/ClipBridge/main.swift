import SwiftUI

final class AppDelegate: NSObject, NSApplicationDelegate {
    let model = Model()
    var window: NSWindow!
    var item: NSStatusItem!

    func applicationDidFinishLaunching(_ notification: Notification) {
        window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 480, height: 760),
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
            systemSymbolName: model.sharing > 0 ? "arrow.triangle.2.circlepath.circle.fill" : "doc.on.clipboard",
            accessibilityDescription: "ClipBridge"
        )
        let m = NSMenu()
        @discardableResult func add(_ text: String, _ action: Selector, checked: Bool = false) -> NSMenuItem {
            let entry = m.addItem(withTitle: text, action: action, keyEquivalent: "")
            entry.target = self
            entry.state = checked ? .on : .off
            return entry
        }
        add(tr("ClipBridge 열기", "Open ClipBridge"), #selector(show))
        if !model.mode.isEmpty {
            m.addItem(.separator())
            add(tr("자동 보내기", "Auto send"), #selector(toggleSend), checked: model.sends)
            add(tr("자동 받기", "Auto receive"), #selector(toggleReceive), checked: model.receives)
            m.addItem(.separator())
            add(tr("현재 복사본 보내기", "Send clipboard"), #selector(send))
            add(tr("최근 항목 받기", "Receive latest item"), #selector(receive))
            add(tr("복사한 링크 원격 열기", "Open copied link on another device"), #selector(sendLink))
            add(tr("파일 보내기…", "Send files…"), #selector(sendFile))
            add(tr("받은 파일 폴더 열기", "Open received files"), #selector(openDownloads))
            let histItem = m.addItem(withTitle: tr("최근 공유 기록 (\(model.history.count))", "Recent (\(model.history.count))"), action: nil, keyEquivalent: "")
            let sub = NSMenu()
            if model.history.isEmpty {
                let empty = sub.addItem(withTitle: tr("기록 없음", "Nothing yet"), action: nil, keyEquivalent: "")
                empty.isEnabled = false
            } else {
                for (index, entry) in model.history.enumerated() {
                    let prefix: String = {
                        switch entry.kind {
                        case "image": return tr("[이미지] ", "[Image] ")
                        case "link": return tr("[링크] ", "[Link] ")
                        case "file": return tr("[파일] ", "[File] ")
                        default: return ""
                        }
                    }()
                    let title = String((prefix + entry.preview).prefix(52))
                    let row = sub.addItem(withTitle: title, action: #selector(pickHistory(_:)), keyEquivalent: "")
                    row.target = self
                    row.tag = index
                }
                sub.addItem(.separator())
                let clear = sub.addItem(withTitle: tr("기록 비우기", "Clear"), action: #selector(clearHistory), keyEquivalent: "")
                clear.target = self
            }
            histItem.submenu = sub
        }
        m.addItem(.separator())
        add(tr("로그인 시 자동 실행", "Open at login"), #selector(toggleLogin), checked: model.launchAtLogin)
        add(tr("메뉴 막대에서 조용히 시작", "Start in the menu bar"), #selector(toggleHidden), checked: model.startHidden)
        m.addItem(.separator())
        add(model.updateTitle, #selector(update))
        add(tr("종료", "Quit"), #selector(quit))
        item.menu = m
    }

    @objc func show() { NSApp.activate(ignoringOtherApps: true); window.makeKeyAndOrderFront(nil) }
    @objc func toggleSend() { model.setAuto(send: !model.sends, receive: model.receives) }
    @objc func toggleReceive() { model.setAuto(send: model.sends, receive: !model.receives) }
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
