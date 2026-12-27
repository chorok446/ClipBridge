# Security policy

[English](#english) · [한국어](#한국어)

## English

### Reporting a vulnerability

Please do not open a public issue. Use **Security → Report a vulnerability** in this repository. This is a personal project, so response times are not guaranteed. Only the latest release is fixed.

### Security model

- ClipBridge is for personal devices you trust, inside a private network or VPN. Do not expose TCP 48321 to the internet. The hub accepts connections only from private IPv4 and loopback addresses.
- Connections use TLS 1.3 and pin the hub's certificate fingerprint instead of relying on a CA. A device is enrolled with a code that works once within two minutes, then authenticates with its own token. On the hub, you can remove one device or all of them; its token stops working and its file transfers are cut off at once.
- **Enrolled devices trust each other.** Any of them can read the sharing history and the files held by the hub. Any of them can also save files to, or open http(s) links on, devices that receive automatically. Choosing a target device is a convenience, not access control.
- Files received on Mac and Windows are labeled like browser downloads, so Gatekeeper and SmartScreen check programs before they run. Links are limited to http(s).
- Credentials and the hub's temporary files are stored in the user's folder without additional encryption.
- Desktop updates are signed with an Ed25519 key that exists only on the maintainer's Mac, and the signature covers the version. Access to the GitHub account alone is not enough to ship one. This applies from 0.4.2; earlier versions check only HTTPS and the SHA-256 list. On Android, the system requires the same signing key as the installed app.
- No external security audit has been performed.

## 한국어

### 취약점 제보

공개 이슈에 적지 말고 이 저장소의 **Security → Report a vulnerability**로 제보해 주세요. 개인 프로젝트라 답변 시점을 보장하지 않습니다. 최신 릴리스만 수정합니다.

### 보안 모델

- 신뢰하는 개인 기기끼리 사설 네트워크나 VPN 안에서 쓰는 앱입니다. TCP 48321을 인터넷에 공개하지 마세요. 허브는 사설 IPv4와 루프백에서 온 연결만 받습니다.
- TLS 1.3을 사용하고 CA 대신 허브 인증서 지문을 고정합니다. 기기는 2분 동안 한 번만 쓸 수 있는 코드로 등록하고, 이후 기기별 토큰으로 인증합니다. 허브에서 기기 하나 또는 전체를 해제할 수 있으며, 해제하면 토큰이 무효가 되고 진행 중인 파일 전송도 바로 끊습니다.
- **등록한 기기끼리는 서로 신뢰합니다.** 어느 기기든 공유 기록과 보관 중인 파일을 볼 수 있고, 자동 받기를 켠 기기에 파일을 저장하거나 http(s) 링크를 열 수 있습니다. 전송 대상 지정은 편의 기능이며 접근 제어가 아닙니다.
- Mac과 Windows에서 받은 파일에는 웹에서 내려받은 파일이라는 표시를 붙여, 프로그램이라면 실행 전에 Gatekeeper와 SmartScreen이 검사하게 합니다. 링크는 http(s)만 엽니다.
- 인증 정보와 허브의 임시 파일은 사용자 폴더에 저장하며 별도로 암호화하지 않습니다.
- 데스크톱 업데이트는 관리자의 Mac에만 있는 Ed25519 키로 서명하고, 서명에 버전도 포함합니다. GitHub 계정만으로는 업데이트를 배포할 수 없습니다. 0.4.2부터 적용되며, 이전 버전은 HTTPS와 SHA-256 목록만 확인합니다. Android는 운영체제가 기존 앱과 같은 서명인지 검사합니다.
- 외부 전문가의 보안 점검을 받은 적이 없습니다.
