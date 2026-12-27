import SwiftUI
import CoreImage.CIFilterBuiltins
import UniformTypeIdentifiers

/// Korean when it is the preferred system language, English otherwise.
let korean = Locale.preferredLanguages.first?.hasPrefix("ko") ?? false
func tr(_ ko: String, _ en: String) -> String { korean ? ko : en }

private func qr(_ text: String) -> NSImage? {
    let filter = CIFilter.qrCodeGenerator()
    filter.message = Data(text.utf8)
    filter.correctionLevel = "M"
    guard let image = filter.outputImage?.transformed(by: CGAffineTransform(scaleX: 6, y: 6)),
          let cg = CIContext().createCGImage(image, from: image.extent) else { return nil }
    return NSImage(cgImage: cg, size: .zero)
}

private func color(_ light: Int, _ dark: Int) -> Color {
    func make(_ v: Int) -> NSColor {
        NSColor(srgbRed: Double(v >> 16 & 255) / 255, green: Double(v >> 8 & 255) / 255, blue: Double(v & 255) / 255, alpha: 1)
    }
    return Color(nsColor: NSColor(name: nil) { $0.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua ? make(dark) : make(light) })
}

private enum Look {
    static let ground = color(0xffffff, 0x0f1716), ink = color(0x12211f, 0xedf4f2), muted = color(0x566764, 0xa3b4b1)
    static let line = color(0xdfe6e4, 0x27322f), soft = color(0xeef3f2, 0x1a2523), slab = color(0x006958, 0x00574a)
    static let slabMuted = color(0xcfe6e1, 0xc3e0da), accent = color(0x006958, 0x7fd6c5), onAccent = color(0xffffff, 0x06231e)
    static let red = color(0xa63429, 0xff9d92), off = color(0x8a9a97, 0x7d8c89)
    static let warn = color(0xffd54a, 0xffd54a), onWarn = color(0x2a2100, 0x2a2100)
}

private struct Filled: ButtonStyle {
    var face = Look.soft, ink = Look.ink
    var wide = true
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.font(.system(size: 14, weight: .semibold)).foregroundStyle(ink)
            .padding(.horizontal, 16).frame(maxWidth: wide ? .infinity : nil).frame(height: wide ? 46 : 38)
            .background(face, in: RoundedRectangle(cornerRadius: 12))
            .opacity(configuration.isPressed ? 0.8 : 1).contentShape(Rectangle())
    }
}

private struct Flip: ToggleStyle {
    var track: Color, knob: Color, off: Color
    func makeBody(configuration: Configuration) -> some View {
        let on = configuration.isOn
        Button { configuration.isOn.toggle() } label: {
            ZStack(alignment: on ? .trailing : .leading) {
                if on { Capsule().fill(track) } else { RoundedRectangle(cornerRadius: 11.9).inset(by: 1).stroke(off, lineWidth: 2) }
                Circle().fill(on ? knob : off).frame(width: 16, height: 16).padding(5)
            }.frame(width: 46, height: 26).contentShape(Rectangle())
        }.buttonStyle(.plain)
    }
}

struct Panel: View {
    @ObservedObject var model: Model

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if model.mode.isEmpty { setup } else if model.showSettings { settings } else { home }
        }
        .foregroundStyle(Look.ink)
        .frame(width: 480, height: 760, alignment: .top)
        .background(Look.ground)
        .overlay(
            RoundedRectangle(cornerRadius: 12).strokeBorder(Look.accent, lineWidth: 3).padding(6)
                .opacity(model.dropTargeted && !model.mode.isEmpty ? 1 : 0)
        )
        .onDrop(of: [.fileURL], isTargeted: $model.dropTargeted) { providers in
            guard !model.mode.isEmpty else { return false }
            var accepted = false
            for provider in providers where provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) {
                accepted = true
                provider.loadItem(forTypeIdentifier: UTType.fileURL.identifier, options: nil) { item, _ in
                    let data = item as? Data
                    let url = (data.flatMap { URL(dataRepresentation: $0, relativeTo: nil) }) ?? (item as? URL)
                    if let url { DispatchQueue.main.async { model.sendFileURL(url) } }
                }
            }
            return accepted
        }
        .alert(tr("등록된 모든 기기를 해제할까요?", "Remove all devices?"), isPresented: $model.revoke) {
            Button(tr("취소", "Cancel"), role: .cancel) {}
            Button(tr("모두 해제", "Remove all"), role: .destructive) { model.command("revoke") }
        } message: {
            Text(tr("공유 중인 항목과 기록도 지워집니다. 기기마다 다시 연결해야 합니다.", "Shared items and the history are cleared too. Each device must be connected again."))
        }
        .alert(tr("\(model.removing?.name ?? "") 연결을 해제할까요?", "Remove \(model.removing?.name ?? "")?"),
               isPresented: Binding(get: { model.removing != nil }, set: { if !$0 { model.removing = nil } }), presenting: model.removing) { device in
            Button(tr("취소", "Cancel"), role: .cancel) {}
            Button(tr("연결 해제", "Remove"), role: .destructive) { model.command("removeDevice", ["target": device.id]) }
        } message: { _ in
            Text(tr("다시 사용하려면 새 코드로 연결해야 합니다. 다른 기기와 공유 기록은 그대로 유지됩니다.", "It needs a new code to connect again. Your other devices and the shared items stay."))
        }
        .alert(tr("최근 공유를 비울까요?", "Clear recent items?"), isPresented: $model.confirmClear) {
            Button(tr("취소", "Cancel"), role: .cancel) {}
            Button(tr("비우기", "Clear"), role: .destructive) { model.command("clearHistory") }
        } message: {
            Text(tr("모든 기기의 공유 기록과 허브에 보관 중인 파일이 지워집니다.", "This clears the history on every device and the files held by the hub."))
        }
    }

    // MARK: Home

    private var home: some View {
        VStack(alignment: .leading, spacing: 0) {
            slab
            HStack(spacing: 10) {
                Button { model.send() } label: { Label(tr("복사본 보내기", "Send clipboard"), systemImage: "arrow.up") }
                    .buttonStyle(Filled(face: Look.accent, ink: Look.onAccent))
                Button { model.chooseAndSendFiles() } label: { Label(tr("파일 보내기", "Send files"), systemImage: "doc") }
                    .buttonStyle(Filled())
            }.padding(.top, 14)
            Menu {
                Picker("", selection: $model.targetDevice) {
                    Text(tr("모든 기기", "All devices")).tag("")
                    ForEach(model.devices) { Text($0.name).tag($0.id) }
                }.pickerStyle(.inline).labelsHidden()
            } label: {
                HStack(spacing: 6) {
                    Text(tr("파일과 링크 받을 기기", "Send files and links to")).foregroundStyle(Look.muted)
                    Text(model.targetName).fontWeight(.bold)
                    Image(systemName: "chevron.down").font(.system(size: 10, weight: .semibold))
                }.font(.system(size: 13)).frame(height: 40).contentShape(Rectangle())
            }.menuStyle(.button).buttonStyle(.plain).menuIndicator(.hidden).fixedSize()
            if model.invitation.isEmpty { recent } else { invite }
            Spacer(minLength: 0)
            Rectangle().fill(Look.line).frame(height: 1).overlay(alignment: .leading) {
                if let moving = model.transfer {
                    GeometryReader { Rectangle().fill(Look.accent).frame(width: $0.size.width * CGFloat(moving.percent) / 100, height: 3).offset(y: -1) }
                }
            }
            HStack {
                if let moving = model.transfer {
                    Text(moving.summary).font(.system(size: 12)).monospacedDigit().lineLimit(1).truncationMode(.middle).help(moving.name)
                    link(tr("취소", "Cancel")) { model.command("cancelTransfers") }
                        .accessibilityLabel(tr("파일 전송 취소", "Cancel file transfer"))
                } else {
                    Text(tr("창에 파일을 끌어 놓아도 보냅니다", "You can also drop files on this window")).font(.system(size: 12)).foregroundStyle(Look.muted)
                }
                Spacer()
                if model.transfer == nil && !model.updateVersion.isEmpty {
                    Button(model.updateTitle) { model.showSettings = true }.buttonStyle(.plain)
                        .font(.system(size: 13, weight: .semibold)).foregroundStyle(Look.accent)
                }
                icon("slider.horizontal.3", tr("설정", "Settings")) { model.showSettings = true }
            }.frame(height: 48)
        }.padding(.horizontal, 24).padding(.top, 20)
    }

    private var slab: some View {
        let ink = model.online ? Color.white : Look.onWarn
        let muted = model.online ? Look.slabMuted : Look.onWarn
        let face = model.online ? Look.slab : Look.warn
        return VStack(alignment: .leading, spacing: 0) {
            Text(model.headline).font(.system(size: 23, weight: .bold)).foregroundStyle(ink).lineLimit(1).accessibilityAddTraits(.isHeader)
            Text(model.status).font(.system(size: 13)).foregroundStyle(muted).lineLimit(1).truncationMode(.tail)
                .help(model.status).padding(.top, 4).padding(.bottom, 12)
            automatic(tr("자동 보내기", "Auto send"), tr("복사하면 다른 기기로 보냅니다", "Sends what you copy"),
                      Binding(get: { model.sends }, set: { model.setAuto(send: $0, receive: model.receives) }), ink, muted, face)
            automatic(tr("자동 받기", "Auto receive"), tr("다른 기기에서 복사한 내용을 받습니다", "Gets what you copy elsewhere"),
                      Binding(get: { model.receives }, set: { model.setAuto(send: model.sends, receive: $0) }), ink, muted, face)
        }
        .padding(.horizontal, 20).padding(.top, 18).padding(.bottom, 4)
        .background(face, in: RoundedRectangle(cornerRadius: 20))
    }

    private func automatic(_ name: String, _ note: String, _ on: Binding<Bool>, _ ink: Color, _ muted: Color, _ face: Color) -> some View {
        VStack(spacing: 0) {
            Rectangle().fill(ink.opacity(0.22)).frame(height: 1)
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(name).font(.system(size: 14, weight: .semibold)).foregroundStyle(ink)
                    Text(note).font(.system(size: 12)).foregroundStyle(muted)
                }
                Spacer()
                Toggle(name, isOn: on).toggleStyle(Flip(track: ink, knob: face, off: ink)).accessibilityLabel(name)
            }.frame(height: 62)
        }
    }

    private var recent: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 14) {
                Text(tr("최근 공유", "Recent")).font(.system(size: 16, weight: .bold)).accessibilityAddTraits(.isHeader)
                Spacer()
                if model.mode == "hub" { link(tr("기기 추가", "Add device")) { model.command("invite") } }
                if !model.history.isEmpty { link(tr("비우기", "Clear")) { model.confirmClear = true } }
            }.frame(height: 40)
            if model.history.isEmpty {
                Text(tr("아직 공유한 내용이 없습니다. 복사한 글, 링크, 사진, 파일이 여기에 표시됩니다.", "Nothing shared yet. Text, links, photos and files you share appear here."))
                    .font(.system(size: 13)).foregroundStyle(Look.muted).lineSpacing(3)
            } else {
                ScrollView {
                    VStack(spacing: 0) {
                        ForEach(model.history) { entry in
                            if entry.id != model.history.first?.id { Rectangle().fill(Look.line).frame(height: 1) }
                            row(entry)
                        }
                    }
                }
            }
        }
    }

    private func row(_ entry: HistoryItem) -> some View {
        HStack(spacing: 0) {
            Button { model.restoreHistory(entry) } label: {
                HStack(spacing: 14) {
                    Image(systemName: entry.symbolName).font(.system(size: 15)).foregroundStyle(Look.accent)
                        .frame(width: 36, height: 36).background(Look.soft, in: RoundedRectangle(cornerRadius: 10))
                    VStack(alignment: .leading, spacing: 2) {
                        Text(entry.preview).font(.system(size: 14)).lineLimit(1).truncationMode(.tail)
                        Text("\(entry.source) · \(entry.ago)").font(.system(size: 12)).foregroundStyle(Look.muted).lineLimit(1)
                    }
                    Spacer(minLength: 0)
                }.frame(height: 58).contentShape(Rectangle())
            }.buttonStyle(.plain)
            if entry.kind == "file" {
                icon("arrow.down.to.line", tr("파일 저장", "Save file")) { model.restoreHistory(entry) }
            } else if let url = entry.url, !url.isEmpty {
                icon("arrow.up.forward.square", tr("다른 기기에서 링크 열기", "Open link on another device")) { model.sendRemoteLink(url) }
            }
        }
    }

    private var invite: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Text(tr("기기 추가", "Add device")).font(.system(size: 16, weight: .bold))
                Spacer()
                link(tr("새 코드", "New code")) { model.command("invite") }
                link(tr("닫기", "Close")) { model.invitation = "" }
            }.frame(height: 40)
            HStack(alignment: .top, spacing: 18) {
                if !model.selectedIP.isEmpty, let img = qr("clipbridge://join?host=\(model.selectedIP)&code=\(model.invitation)") {
                    Image(nsImage: img).interpolation(.none).resizable().frame(width: 140, height: 140)
                        .padding(10).background(.white, in: RoundedRectangle(cornerRadius: 14))
                        .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(Look.line))
                        .accessibilityLabel(tr("연결용 QR 코드", "QR code for connecting"))
                }
                VStack(alignment: .leading, spacing: 8) {
                    Text(tr("갤럭시 카메라로 QR을 스캔하세요. Windows나 다른 Mac에는 아래 내용을 입력합니다.", "Scan the QR code with your phone's camera. On Windows or another Mac, enter the details below."))
                        .foregroundStyle(Look.muted).lineSpacing(3).fixedSize(horizontal: false, vertical: true)
                    if model.addresses.count > 1 {
                        Picker(tr("허브 IP", "Hub IP address"), selection: $model.selectedIP) {
                            ForEach(model.addresses, id: \.self) { Text($0).tag($0) }
                        }.labelsHidden().fixedSize()
                    } else {
                        Text(model.host.isEmpty ? tr("내부 IP 없음", "No private IP address") : model.host).textSelection(.enabled)
                    }
                    Text(model.invitation).font(.system(size: 13, weight: .semibold, design: .monospaced)).textSelection(.enabled)
                    Text(tr("한 기기 전용 · 2분 뒤 만료", "For one device · Expires in 2 minutes")).foregroundStyle(Look.muted)
                }.font(.system(size: 13))
            }
        }
    }

    // MARK: Settings

    private var settings: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 4) {
                icon("arrow.left", tr("뒤로", "Back")) { model.showSettings = false }
                Text(tr("설정", "Settings")).font(.system(size: 21, weight: .bold)).accessibilityAddTraits(.isHeader)
            }.frame(height: 56).padding(.leading, -12)
            ScrollView { options }
            Text(model.status).font(.system(size: 13)).foregroundStyle(Look.muted).lineLimit(3).textSelection(.enabled).padding(.vertical, 12)
            HStack {
                Spacer()
                Button(tr("앱 종료", "Quit app")) { NSApp.terminate(nil) }.buttonStyle(Filled(wide: false))
            }.padding(.bottom, 20)
        }.padding(.horizontal, 24).padding(.top, 8)
            .onAppear { model.command("history") }
            .onReceive(Timer.publish(every: 15, on: .main, in: .common).autoconnect()) { _ in model.command("history") }
    }

    private var options: some View {
        VStack(alignment: .leading, spacing: 0) {
            group(tr("업데이트", "Updates"))
            item(model.updateVersion.isEmpty ? tr("버전 \(model.version)", "Version \(model.version)") : tr("새 버전 \(model.updateVersion)", "Version \(model.updateVersion) is available"),
                 model.updateVersion.isEmpty ? "" : tr("설치하면 앱이 다시 시작됩니다", "The app restarts after installing")) {
                Button(model.updateVersion.isEmpty ? tr("확인", "Check") : tr("설치", "Install")) { model.update() }
                    .buttonStyle(model.updateVersion.isEmpty ? Filled(wide: false) : Filled(face: Look.accent, ink: Look.onAccent, wide: false))
                    .disabled(model.updating)
            }
            group(tr("실행", "Startup"))
            item(tr("로그인 시 자동 실행", "Open at login"), "") { flip(tr("로그인 시 자동 실행", "Open at login"), model.launchAtLogin, model.setLaunchAtLogin) }
            Rectangle().fill(Look.line).frame(height: 1)
            item(tr("메뉴 막대에서 조용히 시작", "Start in the menu bar"), tr("실행할 때 창을 열지 않습니다", "Doesn't open the window at startup")) {
                flip(tr("메뉴 막대에서 조용히 시작", "Start in the menu bar"), model.startHidden, model.setStartHidden)
            }
            group(tr("받은 파일", "Received files"))
            item("~/Downloads/ClipBridge", "") {
                Button(tr("폴더 열기", "Open folder")) { model.openDownloadsFolder() }.buttonStyle(Filled(wide: false))
            }
            group(tr("연결", "Connection"))
            if model.mode == "hub" {
                item(tr("이 Mac이 허브입니다", "This Mac is the hub"), model.host) {
                    Button(tr("허브 중지", "Stop hub")) { model.command("reset") }.buttonStyle(Filled(ink: Look.red, wide: false))
                }
                Rectangle().fill(Look.line).frame(height: 1)
                item(tr("등록 기기 \(model.count)대", "\(model.count) enrolled device\(model.count == 1 ? "" : "s")"),
                     model.count == 0 ? tr("홈의 ‘기기 추가’에서 연결합니다", "Use “Add device” on the main screen") : "") {
                    if model.count > 0 {
                        Button(tr("모두 해제", "Remove all")) { model.revoke = true }.buttonStyle(Filled(ink: Look.red, wide: false))
                    }
                }
                ForEach(model.devices) { device in
                    Rectangle().fill(Look.line).frame(height: 1)
                    item(device.name, device.activity) {
                        Button(tr("연결 해제", "Remove")) { model.removing = device }.buttonStyle(Filled(ink: Look.red, wide: false))
                            .accessibilityLabel(tr("\(device.name) 연결 해제", "Remove \(device.name)"))
                    }
                }
            } else {
                item(model.hubName, model.host) {
                    Button(tr("연결 삭제", "Disconnect")) { model.command("reset") }.buttonStyle(Filled(ink: Look.red, wide: false))
                }
            }
        }
    }

    // MARK: First run

    @ViewBuilder private var setup: some View {
        VStack(alignment: .leading, spacing: 16) {
            Text(tr("이 Mac을 어떻게 쓸까요?", "How will you use this Mac?")).font(.system(size: 23, weight: .bold)).accessibilityAddTraits(.isHeader)
            choice(true, tr("허브로 사용", "Use as the hub"), tr("항상 켜 두는 Mac 한 대에서 고르세요. 다른 기기가 이 Mac에 연결합니다.", "Choose this on one Mac that stays on. Your other devices connect to it."))
            choice(false, tr("다른 허브에 연결", "Connect to a hub"), tr("이미 허브로 쓰는 Mac이 있을 때 고르세요.", "Choose this if another Mac is already the hub."))
            if model.hubChoice {
                Button(tr("허브 시작", "Start hub")) { model.command("hub") }.buttonStyle(Filled(face: Look.accent, ink: Look.onAccent))
            } else {
                input(tr("허브 IP", "Hub IP address"), "192.168.0.10", $model.host)
                input(tr("연결 코드", "Connection code"), "ABCD-EFGH-…", $model.code)
                Button(tr("연결하기", "Connect")) { model.command("pair", ["host": model.host, "code": model.code]) }
                    .buttonStyle(Filled(face: Look.accent, ink: Look.onAccent))
                    .disabled(model.code.isEmpty || model.host.isEmpty).keyboardShortcut(.defaultAction)
            }
            Text(model.status).font(.system(size: 13)).foregroundStyle(Look.accent).fixedSize(horizontal: false, vertical: true)
            Spacer()
        }.padding(24)
    }

    private func choice(_ hub: Bool, _ title: String, _ note: String) -> some View {
        let on = model.hubChoice == hub
        return Button { model.hubChoice = hub } label: {
            HStack(spacing: 14) {
                Image(systemName: on ? "largecircle.fill.circle" : "circle").font(.system(size: 18)).foregroundStyle(on ? Look.accent : Look.off)
                VStack(alignment: .leading, spacing: 3) {
                    Text(title).font(.system(size: 15, weight: .semibold))
                    Text(note).font(.system(size: 13)).foregroundStyle(Look.muted).fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
            }.padding(16).contentShape(Rectangle())
                .overlay(RoundedRectangle(cornerRadius: 14).strokeBorder(on ? Look.accent : Look.line, lineWidth: 2))
        }.buttonStyle(.plain).accessibilityAddTraits(on ? .isSelected : [])
    }

    // MARK: Parts

    private func input(_ name: String, _ example: String, _ value: Binding<String>) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(name).font(.system(size: 13, weight: .semibold))
            TextField(name, text: value, prompt: Text(example)).textFieldStyle(.plain).font(.system(size: 15))
                .padding(.horizontal, 14).frame(height: 44).background(Look.soft, in: RoundedRectangle(cornerRadius: 12))
        }
    }

    private func group(_ name: String) -> some View {
        Text(name).font(.system(size: 13, weight: .bold)).foregroundStyle(Look.accent).padding(.top, 16).accessibilityAddTraits(.isHeader)
    }

    private func item(_ title: String, _ note: String, @ViewBuilder control: () -> some View) -> some View {
        HStack(spacing: 14) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.system(size: 14, weight: .medium)).lineLimit(1)
                if !note.isEmpty { Text(note).font(.system(size: 12)).foregroundStyle(Look.muted).lineLimit(1).truncationMode(.tail).help(note) }
            }
            Spacer(minLength: 0)
            control()
        }.frame(height: 56)
    }

    private func flip(_ name: String, _ on: Bool, _ change: @escaping (Bool) -> Void) -> some View {
        Toggle(name, isOn: Binding(get: { on }, set: change))
            .toggleStyle(Flip(track: Look.accent, knob: Look.onAccent, off: Look.off)).accessibilityLabel(name)
    }

    private func link(_ title: String, _ task: @escaping () -> Void) -> some View {
        Button(title, action: task).buttonStyle(.plain).font(.system(size: 13, weight: .semibold)).foregroundStyle(Look.accent)
    }

    private func icon(_ name: String, _ label: String, _ task: @escaping () -> Void) -> some View {
        Button(action: task) {
            Image(systemName: name).font(.system(size: 15, weight: .medium)).frame(width: 40, height: 40).contentShape(Rectangle())
        }.buttonStyle(.plain).accessibilityLabel(label).help(label)
    }
}
