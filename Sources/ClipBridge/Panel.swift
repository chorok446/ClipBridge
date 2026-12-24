import SwiftUI
import CoreImage.CIFilterBuiltins
import UniformTypeIdentifiers

private func qr(_ text: String) -> NSImage? {
    let filter = CIFilter.qrCodeGenerator()
    filter.message = Data(text.utf8)
    filter.correctionLevel = "M"
    guard let image = filter.outputImage?.transformed(by: CGAffineTransform(scaleX: 6, y: 6)),
          let cg = CIContext().createCGImage(image, from: image.extent) else { return nil }
    return NSImage(cgImage: cg, size: .zero)
}

struct Panel: View {
    @ObservedObject var model: Model

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 12) {
                Image(systemName: "doc.on.clipboard.fill").font(.system(size: 25)).foregroundStyle(.teal)
                Text("ClipBridge").font(.title.bold())
                Spacer()
                if !model.mode.isEmpty {
                    Text(model.mode == "hub" ? "허브  ·  등록 기기 \(model.count)대" : "클라이언트")
                        .foregroundStyle(.secondary)
                }
            }
            if model.mode.isEmpty { setup } else { connected }
            Spacer(minLength: 0)
            Divider()
            HStack(spacing: 8) {
                Image(systemName: "info.circle").foregroundStyle(.secondary)
                Text(model.status).font(.callout).lineLimit(2).textSelection(.enabled)
                Spacer()
                Button(model.updateTitle) { model.update() }.buttonStyle(.link).disabled(model.updating)
                    .help("현재 버전 \(model.version)")
                Button("종료") { NSApp.terminate(nil) }.buttonStyle(.link)
            }
        }
        .padding(24).frame(width: 540, height: 735)
        .overlay(
            RoundedRectangle(cornerRadius: 12)
                .stroke(model.dropTargeted && !model.mode.isEmpty ? Color.teal : Color.clear, lineWidth: 3)
                .padding(6)
        )
        .onDrop(of: [.fileURL], isTargeted: $model.dropTargeted) { providers in
            guard !model.mode.isEmpty else { return false }
            var accepted = false
            for provider in providers {
                if provider.hasItemConformingToTypeIdentifier(UTType.fileURL.identifier) {
                    accepted = true
                    provider.loadItem(forTypeIdentifier: UTType.fileURL.identifier, options: nil) { item, _ in
                        let data = item as? Data
                        let url = (data.flatMap { URL(dataRepresentation: $0, relativeTo: nil) }) ?? (item as? URL)
                        if let url {
                            DispatchQueue.main.async { model.sendFileURL(url) }
                        }
                    }
                }
            }
            return accepted
        }
        .alert("등록된 모든 기기를 해제할까요?", isPresented: $model.revoke) {
            Button("취소", role: .cancel) {}
            Button("모두 해제", role: .destructive) { model.command("revoke") }
        } message: { Text("공유 중인 항목과 기록도 지워집니다. 기기마다 다시 연결해야 합니다.") }
    }

    @ViewBuilder var startupControls: some View {
        HStack(spacing: 18) {
            Toggle("로그인 시 자동 실행", isOn: Binding(get: { model.launchAtLogin }, set: model.setLaunchAtLogin))
            Toggle("메뉴 막대에서 조용히 시작", isOn: Binding(get: { model.startHidden }, set: model.setStartHidden))
        }.toggleStyle(.checkbox).font(.callout)
    }

    @ViewBuilder var setup: some View {
        Picker("이 Mac의 역할", selection: $model.hubChoice) {
            Text("Mac mini · 허브").tag(true)
            Text("MacBook · 클라이언트").tag(false)
        }.labelsHidden().pickerStyle(.segmented)
        if model.hubChoice {
            Text("이 Mac에서 클립보드를 연결하세요").font(.title3.bold())
            Text("집에서 켜 두는 Mac 한 대를 허브로 사용합니다. 다른 기기에서는 이 Mac의 내부 IP와 일회용 코드를 입력하세요.")
                .foregroundStyle(.secondary).lineSpacing(4).fixedSize(horizontal: false, vertical: true)
            Button("허브 시작") { model.command("hub") }.buttonStyle(.borderedProminent).controlSize(.large)
        } else {
            Text("허브에 표시된 정보를 입력하세요").font(.headline)
            TextField("허브 IP  ·  192.168.0.10", text: $model.host)
            TextField("일회용 연결 코드", text: $model.code).font(.system(.body, design: .monospaced))
            Button("기기 연결") { model.command("pair", ["host": model.host, "code": model.code]) }
                .buttonStyle(.borderedProminent).controlSize(.large).disabled(model.code.isEmpty || model.host.isEmpty)
        }
        Divider()
        startupControls
        Label("선택한 공유 방식은 다음 실행에도 그대로 유지됩니다.", systemImage: "arrow.clockwise")
    }

    @ViewBuilder var connected: some View {
        if model.mode == "hub" {
            HStack {
                if model.addresses.count > 1 {
                    Picker("허브 IP", selection: $model.selectedIP) {
                        ForEach(model.addresses, id: \.self) { Text($0).tag($0) }
                    }.frame(maxWidth: 260)
                } else {
                    Text(model.host.isEmpty ? "내부 IP 없음" : "허브 IP   \(model.host)").textSelection(.enabled)
                }
                Spacer()
                Button(model.invitation.isEmpty ? "기기 추가" : "새 코드") { model.command("invite") }
            }
            if !model.invitation.isEmpty {
                HStack(spacing: 16) {
                    if !model.selectedIP.isEmpty,
                       let img = qr("clipbridge://join?host=\(model.selectedIP)&code=\(model.invitation)") {
                        Image(nsImage: img).interpolation(.none).resizable().frame(width: 88, height: 88)
                            .padding(8).background(.white).clipShape(RoundedRectangle(cornerRadius: 8))
                    }
                    VStack(alignment: .leading, spacing: 6) {
                        Text("갤럭시로 QR을 스캔하거나 직접 입력").font(.callout)
                        Text(model.invitation).font(.system(size: 14, weight: .semibold, design: .monospaced))
                            .textSelection(.enabled)
                        Text("한 기기 전용 · 2분 뒤 만료").foregroundStyle(.secondary)
                    }
                }
            } else {
                Text("같은 네트워크 또는 WireGuard에서 접근 가능한 내부 IP를 사용하세요.").font(.callout).foregroundStyle(.secondary)
            }
        } else { Text("허브  ·  \(model.host)").textSelection(.enabled) }
        Divider()
        Picker("공유 방식", selection: Binding(get: { model.sharing }, set: model.toggle)) {
            Text("수동").tag(0)
            Text("받기만 자동").tag(1)
            Text("양방향 자동").tag(2)
        }.pickerStyle(.segmented).labelsHidden()
        HStack(spacing: 8) {
            Button { model.send() } label: { Label("복사본 보내기", systemImage: "arrow.up") }.buttonStyle(.borderedProminent)
            Button { model.command("get") } label: { Label("최근 항목 받기", systemImage: "arrow.down") }
            Button { model.sendClipboardLink() } label: { Label("링크 열기", systemImage: "safari") }
        }.controlSize(.regular)
        HStack(spacing: 8) {
            Button { model.chooseAndSendFiles() } label: { Label("파일 보내기…", systemImage: "paperplane") }
            Button { model.openDownloadsFolder() } label: { Label("받은 파일 폴더", systemImage: "folder") }
            Spacer()
            Text("창에 파일을 끌어놓아도 전송됩니다").font(.caption).foregroundStyle(.secondary)
        }.controlSize(.regular)
        HStack(spacing: 10) {
            Text("전송 대상").font(.callout).foregroundStyle(.secondary)
            Picker("전송 대상", selection: $model.targetDevice) {
                Text("연결된 모든 기기").tag("")
                ForEach(model.devices) { dev in
                    Text(dev.name).tag(dev.id)
                }
            }.labelsHidden().frame(maxWidth: 270)
            Spacer()
        }
        Divider()
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text("최근 공유 기록").font(.headline)
                Spacer()
                Button("새로고침") { model.command("history") }.buttonStyle(.link)
                if !model.history.isEmpty {
                    Button("비우기") { model.command("clearHistory") }.buttonStyle(.link).foregroundStyle(.red)
                }
            }
            if model.history.isEmpty {
                Text("공유한 텍스트·링크·이미지·파일 기록이 허브 메모리에 유지됩니다.")
                    .font(.callout).foregroundStyle(.secondary)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(model.history) { entry in
                            HStack(spacing: 6) {
                                Button {
                                    model.restoreHistory(entry)
                                } label: {
                                    HStack(spacing: 8) {
                                        Image(systemName: entry.symbolName).foregroundStyle(.teal).frame(width: 16)
                                        Text(entry.preview).lineLimit(1).truncationMode(.tail)
                                            .frame(maxWidth: .infinity, alignment: .leading)
                                        Text(entry.timeLabel).font(.caption).foregroundStyle(.secondary)
                                    }
                                    .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                                if let link = entry.url, !link.isEmpty {
                                    Button {
                                        model.sendRemoteLink(link)
                                    } label: {
                                        Image(systemName: "arrow.up.forward.app")
                                            .foregroundStyle(.teal)
                                            .help("선택한 대상 기기에서 이 링크 열기")
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                            .padding(.vertical, 5).padding(.horizontal, 8)
                            .background(Color.primary.opacity(0.05))
                            .clipShape(RoundedRectangle(cornerRadius: 6))
                        }
                    }
                }
                .frame(maxHeight: 130)
            }
        }
        startupControls
        HStack {
            Button(model.mode == "hub" ? "허브 중지" : "연결 삭제") { model.command("reset") }.buttonStyle(.link)
            Spacer()
            if model.mode == "hub" {
                Button("모든 기기 해제") { model.revoke = true }.buttonStyle(.link).foregroundStyle(.red)
            }
        }
    }
}
