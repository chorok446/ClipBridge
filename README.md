# ClipBridge

**English** · [한국어](README.ko.md)

Share your clipboard, links and files between a Galaxy phone, Macs and Windows PCs without a cloud service. One Mac that stays on acts as the hub. The other devices connect to it over the same network or a VPN such as WireGuard.

> This is a personal project with no guaranteed support. It handles your clipboard, uses an Android accessibility service, and has not had an external security audit. Please read the [security model](SECURITY.md#english) first.
>
> The app interface is currently Korean only. This guide gives the Korean button names with translations.

| Device | Requirement |
| --- | --- |
| Hub | One Apple Silicon Mac with macOS 14 or later |
| Phone | Android 10 or later, designed around the Galaxy S25 |
| Windows | 64-bit (x64) Windows, optional |

## Features

| Feature | Galaxy | Mac | Windows |
| --- | --- | --- | --- |
| Copy and paste text and images | Send and receive | Send and receive | Send and receive |
| Send files, up to 100 MiB each | **Share → ClipBridge**, or **파일 보내기** (Send files) in the app | Drop on the window, or **파일 보내기…** | Drop on the window, or **파일 보내기…** |
| Where received files go | `Download/ClipBridge` | `~/Downloads/ClipBridge` | `Downloads\ClipBridge` |
| Open a copied link on another device | **복사한 링크 원격 브라우저에서 열기** | **링크 열기** (Open link) | **링크 열기** |
| Recent sharing history | Tap an item | Click an item | Double-click an item |

- **전송 대상** (Target device) applies to files and links. Text and images always go to every connected device.
- To receive automatically, turn on **받기만 자동** (Receive only) or **양방향 자동** (Both ways) on Mac, **자동 받기** (Auto receive) on Windows, or **양방향** (Both ways) on Galaxy. An incoming link opens in the browser immediately.
- If automatic receiving was off, pick the file from the history within 10 minutes.
- Copying a single photo file in Finder also sends the image. Use **파일 보내기** for several files or other types.
- Galaxy receives automatically only while unlocked. Anything copied while it was locked arrives if you unlock it within two minutes.
- When sharing a photo from Galaxy, **이미지 보내기** (Send image) sends a copy without metadata to the clipboard. **원본 파일로 보내기** (Send original file) keeps everything, including the location.

## Getting started

Download the file for each device from the [latest release](https://github.com/chorok446/ClipBridge/releases/latest).

1. **Hub Mac:** Unzip `ClipBridge-macOS.zip` and move the app to **Applications**. Open it, choose **Mac mini · 허브** (Hub), then click **허브 시작** (Start hub). Any Mac works, not only a Mac mini. Sharing stops while the hub is asleep or closed.
2. Click **기기 추가** (Add device) for each device. The code works once and expires after two minutes.
3. **Galaxy:** Install `ClipBridge.apk` and scan the QR code with the camera, or enter the hub's IP address and the code.
4. **Windows:** Run `ClipBridge.exe` and enter the IP address and a new code. Closing the window keeps the app in the system tray. **완전 종료** quits it.
5. **Another Mac:** Open the same app, choose **MacBook · 클라이언트** (Client), and enter a new code.

The Mac app is not notarized by Apple and the Windows app has no publisher signature, so you will see a warning the first time. Compare the file with `SHA256SUMS.txt` in the release, and do not turn off your system's protection as a whole. You can also build the apps yourself.

### Automatic sharing on Galaxy

1. In the app, open **자동 공유 설정** (Automatic sharing). Choose **보내기만** (Send only) or **양방향** (Both ways).
2. Allow notifications, then turn on **Accessibility → Installed apps → ClipBridge** in Android settings.
3. To include images, check **복사한 사진과 스크린샷도 자동 전송** (Also send copied photos and screenshots).

#### If accessibility access is denied

Android 13 and later block accessibility by default for apps installed from an APK file.

1. Try to turn on ClipBridge under **Accessibility → Installed apps** once, then close the message. The menu in step 3 appears only after this.
2. Tap **앱 정보 열기** (Open app info) in ClipBridge, or go to **Settings → Apps → ClipBridge**.
3. Tap **⋮ → Allow restricted settings** in the top right corner and confirm your identity.
4. Turn on ClipBridge under Accessibility again.

This applies only to ClipBridge. Allow it only for apps whose source you trust.

Accessibility is a powerful permission. ClipBridge uses it to recognize copy buttons and "copied" messages. It does not request the full screen contents, record keystrokes or perform gestures. Because [Android restricts clipboard access](https://developer.android.com/about/versions/10/privacy/changes#clipboard-data), a small window appears briefly after you copy.

Some apps do not signal a copy, and menus in languages other than Korean and English may be missed. In that case, use the share menu or the Quick Settings tiles **복사본 보내기** (Send clipboard) and **복사본 받기** (Receive clipboard).

## Updates

The apps check GitHub for new versions. Mac and Windows check shortly after starting and every 6 hours. Galaxy checks when you open the app, and every 12 hours while the automatic sharing service is running. The requests contain no device or clipboard information.

When **새 버전 설치** (Install new version) appears, click it. Mac and Windows replace the app and restart it. Galaxy asks you to allow installs from ClipBridge the first time, and Android may ask you to confirm. If a download is damaged or its signature is invalid, the existing app stays in place.

Versions before 0.4.0 do not have this feature, so install 0.4.0 manually once. When upgrading from 0.3 or earlier, update the hub and all devices together.

## Privacy and limits

- Text is limited to 64 KiB. Images are limited to 16 MiB, 13 megapixels and 8,192 pixels per side, and larger ones are scaled down.
- The hub keeps the 20 most recent items in memory for up to 24 hours, and every enrolled device can see them. **비우기** (Clear) or quitting the hub removes them.
- Files stay on the hub's disk for up to 10 minutes, with a 1 GiB total limit. The oldest files are removed first.
- Items marked sensitive and text that looks like a verification code are skipped when Galaxy sends automatically. This cannot catch every password. Switch to manual sharing before handling sensitive data.
- If you lose a device, click **모든 기기 해제** (Remove all devices) on the hub and enroll the others again.

## Troubleshooting

1. Make sure the hub Mac is awake and running ClipBridge. Test on the same network first, because guest Wi-Fi often blocks connections between devices.
2. The hub uses TCP port 48321 on a private IPv4 address. Reserve that address in your router. If it changes, remove the connection and enroll the device again.
3. Away from home, your VPN must route to the hub's private address. Never forward the port to the internet.

## Development

The hub and Windows app use only the Go standard library. The Mac app uses SwiftUI, and the Android app uses Kotlin with the Android SDK and no Gradle.

You need Go 1.24 or later, JDK 21, Kotlin 2.1.20, Android SDK Platform 36 with Build Tools 36.0.0, and the macOS Command Line Tools. Set `ANDROID_HOME` to your SDK. Tools placed in `.tooling` are used first.

```sh
./script/build_and_run.sh --build-only  # Mac app
./script/windows.sh                     # Windows app
./script/android.sh                     # Android app
./script/check.sh                       # tests; build the Mac and Windows apps first
./script/package.sh                     # combined archive in dist/
```

- `core/VERSION` is the only place that sets the version.
- `script/android.sh` creates a signing key in `.tooling` if none exists. An APK you build yourself cannot be installed over the release APK. Never publish the key.
- Work on `feature/*` or `fix/*` branches and open a pull request to `main`. CI checks all three platforms.
- To release, raise `core/VERSION`, merge, and run `./script/release.sh vX.Y.Z` on the Mac that has the signing key. Existing installations are offered the new version as soon as it is published.

Test records and emulator instructions are in the [Korean README](README.ko.md#개발-및-검증).

## License

[MIT](LICENSE). Notices for the bundled Go and Kotlin components are in [THIRD_PARTY_NOTICES.txt](THIRD_PARTY_NOTICES.txt).

Galaxy, Android, Mac and Windows are trademarks of their respective owners. This project is not affiliated with them.
