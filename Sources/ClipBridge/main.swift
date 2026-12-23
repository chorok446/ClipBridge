import SwiftUI

final class AppDelegate: NSObject, NSApplicationDelegate {
    let model = Model()
    var window: NSWindow!
    var item: NSStatusItem!
    func applicationDidFinishLaunching(_ notification: Notification) {
        window = NSWindow(contentRect: NSRect(x:0,y:0,width:490,height:536),
            styleMask: [.titled,.closable,.miniaturizable], backing:.buffered, defer:false)
        window.title = "ClipBridge"
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView:Panel(model:model))
        window.center()
        item = NSStatusBar.system.statusItem(withLength:NSStatusItem.variableLength)
        model.onModeChange = { [weak self] in self?.menu() }
        menu()
        show()
        model.start()
    }
    func menu(){
        item.button?.image = NSImage(systemSymbolName:model.auto ? "arrow.triangle.2.circlepath.circle.fill":"doc.on.clipboard",accessibilityDescription:"ClipBridge")
        let m = NSMenu()
        func add(_ text:String,_ action:Selector){
            let entry = m.addItem(withTitle:text,action:action,keyEquivalent:"")
            entry.target = self
        }
        add("ClipBridge 열기",#selector(show))
        if !model.mode.isEmpty {
            m.addItem(.separator())
            add(model.auto ? "자동 공유 끄기" : "자동 받기 켜기",#selector(toggle))
            add("현재 복사본 보내기",#selector(send))
            add("최근 항목 받기",#selector(receive))
        }
        m.addItem(.separator())
        add("종료",#selector(quit))
        item.menu=m
    }
    @objc func show(){NSApp.activate(ignoringOtherApps:true);window.makeKeyAndOrderFront(nil)}
    @objc func toggle(){model.toggle(model.auto ? 0 : 1)}
    @objc func send(){model.send()}
    @objc func receive(){model.command("get")}
    @objc func quit(){NSApp.terminate(nil)}
    func applicationWillTerminate(_ notification: Notification){model.stop()}
}
let app=NSApplication.shared
let delegate=AppDelegate()
app.delegate=delegate
app.setActivationPolicy(.accessory)
app.run()
