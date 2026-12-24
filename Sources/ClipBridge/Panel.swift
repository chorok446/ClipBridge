import SwiftUI
import CoreImage.CIFilterBuiltins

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
        VStack(alignment:.leading,spacing:18) {
            HStack(spacing:12) {
                Image(systemName:"doc.on.clipboard.fill").font(.system(size:25)).foregroundStyle(.teal)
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
            HStack(spacing:8) {
                Image(systemName:"info.circle").foregroundStyle(.secondary)
                Text(model.status).font(.callout).lineLimit(2).textSelection(.enabled)
                Spacer()
                Button("종료") { NSApp.terminate(nil) }.buttonStyle(.link)
            }
        }
        .padding(26).frame(width:490,height:536)
        .alert("등록된 모든 기기를 해제할까요?",isPresented:$model.revoke){
            Button("취소",role:.cancel){}
            Button("모두 해제",role:.destructive){model.command("revoke")}
        } message: {Text("공유 중인 항목도 지워집니다. 기기마다 다시 연결해야 합니다.")}
    }

    @ViewBuilder var setup: some View {
        Picker("이 Mac의 역할",selection:$model.hubChoice) {
            Text("Mac mini · 허브").tag(true)
            Text("MacBook · 클라이언트").tag(false)
        }.labelsHidden().pickerStyle(.segmented)
        if model.hubChoice {
            Text("이 Mac에서 클립보드를 연결하세요").font(.title3.bold())
            Text("집에서 켜 두는 Mac 한 대를 허브로 사용합니다. 다른 기기에서는 이 Mac의 내부 IP와 일회용 코드를 입력하세요.")
                .foregroundStyle(.secondary).lineSpacing(4).fixedSize(horizontal:false,vertical:true)
            Button("허브 시작"){model.command("hub")}.buttonStyle(.borderedProminent).controlSize(.large)
        } else {
            Text("허브에 표시된 정보를 입력하세요").font(.headline)
            TextField("허브 IP  ·  192.168.0.10", text:$model.host)
            TextField("일회용 연결 코드", text:$model.code).font(.system(.body,design:.monospaced))
            Button("기기 연결"){model.command("pair",["host":model.host,"code":model.code])}
                .buttonStyle(.borderedProminent).controlSize(.large).disabled(model.code.isEmpty || model.host.isEmpty)
        }
        Divider()
        Label("최근 텍스트나 이미지 한 건만 허브 메모리에 2분간 유지합니다.",systemImage:"clock")
        Label("자동 공유는 앱을 켤 때마다 직접 선택합니다.",systemImage:"hand.raised")
    }

    @ViewBuilder var connected: some View {
        if model.mode=="hub" {
            HStack {
                if model.addresses.count>1 {
                    Picker("허브 IP",selection:$model.selectedIP){
                        ForEach(model.addresses,id:\.self){Text($0).tag($0)}
                    }.frame(maxWidth:260)
                } else {
                    Text(model.host.isEmpty ? "내부 IP 없음" : "허브 IP   \(model.host)").textSelection(.enabled)
                }
                Spacer()
                Button(model.invitation.isEmpty ? "기기 추가" : "새 코드"){model.command("invite")}
            }
            if !model.invitation.isEmpty {
                HStack(spacing:16){
                    if !model.selectedIP.isEmpty,
                       let img=qr("clipbridge://join?host=\(model.selectedIP)&code=\(model.invitation)") {
                        Image(nsImage:img).interpolation(.none).resizable().frame(width:110,height:110)
                            .padding(10).background(.white).clipShape(RoundedRectangle(cornerRadius:8))
                    }
                    VStack(alignment:.leading,spacing:8){
                        Text("갤럭시로 QR을 스캔하거나 직접 입력").font(.callout)
                        Text(model.invitation).font(.system(size:14,weight:.semibold,design:.monospaced))
                            .textSelection(.enabled)
                        Text("한 기기 전용 · 2분 뒤 만료").foregroundStyle(.secondary)
                    }
                }
            } else {
                Text("같은 네트워크 또는 WireGuard에서 접근 가능한 내부 IP를 사용하세요.").foregroundStyle(.secondary)
            }
        } else { Text("허브  ·  \(model.host)").textSelection(.enabled) }
        Divider()
        Picker("공유 방식", selection: Binding(get:{model.sharing}, set:model.toggle)) {
            Text("수동").tag(0)
            Text("받기만 자동").tag(1)
            Text("양방향 자동").tag(2)
        }.pickerStyle(.segmented).labelsHidden()
        Text("자동 수신 시 이 Mac의 클립보드가 바뀝니다. 양방향 자동을 켜면 비밀번호나 인증번호도 전송될 수 있습니다.")
            .font(.callout).foregroundStyle(.secondary).fixedSize(horizontal:false,vertical:true)
        HStack {
            Button { model.send() } label: { Label("현재 복사본 보내기",systemImage:"arrow.up") }.buttonStyle(.borderedProminent)
            Button { model.command("get") } label: { Label("최근 항목 받기",systemImage:"arrow.down") }
        }.controlSize(.large)
        HStack{
            Button(model.mode=="hub" ? "허브 중지" : "연결 삭제"){model.command("reset")}.buttonStyle(.link)
            Spacer()
            if model.mode=="hub" {Button("모든 기기 해제"){model.revoke=true}.buttonStyle(.link).foregroundStyle(.red)}
        }
    }
}
