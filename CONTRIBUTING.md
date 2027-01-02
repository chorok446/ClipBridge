# Contributing

**English** · [한국어](CONTRIBUTING.ko.md)

Thank you for your interest in ClipBridge. This is a personal project maintained in spare time, so replies can take a while and some ideas may be declined. Issues and pull requests are welcome in English or Korean.

## Before you start

- **Security problems:** Do not open an issue. Follow the [security policy](SECURITY.md#english).
- **Bugs:** Search the [existing issues](https://github.com/chorok446/ClipBridge/issues) first, then use the bug report form. Remove clipboard contents, IP addresses and connection codes from logs and screenshots.
- **Features and larger changes:** Open an issue before writing code, so we can agree on the approach.
- **Small fixes:** Typos, translations and obvious bugs can go straight to a pull request.

### What fits the project

ClipBridge stays small and private. Changes are unlikely to be accepted if they need a cloud service or account, collect usage data, expose the hub to the internet, or add a large dependency for a small benefit.

## Labels

Each issue and pull request gets one type, plus the areas it touches. They are added automatically to pull requests from branches in this repository. A maintainer adds them to pull requests from forks.

| Label | Meaning |
|---|---|
| ✨ 기능 추가 | Feature: Something new |
| 🐞 오류 | Bug: Something is broken or wrong |
| 🎨 UI/UX | UI/UX: Looks, ease of use, accessibility |
| ⚡ 성능 | Performance: Faster or lighter |
| 🔒 보안 | Security: Encryption, signing, permissions |
| 📚 문서 | Docs: Guides and documentation |
| 🧪 테스트 | Tests |
| 🚀 배포·CI | CI and releases |
| 🧹 내부 정리 | Internal: Refactoring, versions, settings |
| ❓ 질문 | Question: Needs an answer or a decision |
| 👀 확인 필요 | Needs checking: Someone has to verify or try it |
| 📱 Android · 🍎 Mac · 🪟 Windows | Platform: Which app it affects |
| 🔄 연결·전송 | Connection: Pairing, clipboard and file transfer |

## Set up

The [README](README.md#development) lists the required tools and build commands. The [Architecture](https://github.com/chorok446/ClipBridge/wiki/Architecture) and [Protocol](https://github.com/chorok446/ClipBridge/wiki/Protocol) wiki pages explain how the parts fit together.

| You have | You can work on |
| --- | --- |
| Mac | Everything. The Windows app is cross-compiled. |
| Linux | Hub, Android app, protocol tests |
| Windows | Windows app and its tests |

## Make a change

1. Fork the repository and create a branch from `main` that starts with a [type](#commits), such as `feat/…` or `fix/…`.
2. Keep one topic per pull request.
3. Add a test that fails without your change when you touch logic, the protocol or security checks.
4. Run the checks for the parts you changed:

   ```sh
   go vet ./core ./cmd/bridge && go test -race ./core ./cmd/windows
   ./script/android-check.sh   # Android rules
   ./script/check.sh           # everything, on a Mac after building the apps
   ```

5. Open a pull request and fill in the template. CI starts after a maintainer approves the run for outside contributors.

### Code

- Format Go with `gofmt`. Match the style of the surrounding Swift and Kotlin code.
- Prefer the standard library and platform features. Explain any new dependency in the pull request.
- Comments explain why, not what.
- Hub changes must keep working with the previous release, because devices are not updated at the same moment.

### Text in the apps

Every message needs Korean and English. In Go, write Korean in the code and add the English to `core/lang.go`. In Swift and Kotlin, use `tr("한국어", "English")`. A test fails if one is missing. If you do not speak one of the languages, say so in the pull request and we will help.

### Commits

Start branches, commits and pull request titles with one of these types, e.g. `fix: reconnect after sleep`. The title alone should tell people what changes. Korean or English is fine. Pull requests are squashed into one commit.

| Type | When | Label |
|---|---|---|
| `feat` | Something new | ✨ 기능 추가 |
| `fix` | Something broken or wrong | 🐞 오류 |
| `ui` | Looks, ease of use, accessibility | 🎨 UI/UX |
| `perf` | Same behavior, faster | ⚡ 성능 |
| `security` | Vulnerabilities and permissions | 🔒 보안 |
| `docs` | Documentation only | 📚 문서 |
| `test` | Tests only | 🧪 테스트 |
| `ci` | Checks and releases | 🚀 배포·CI |
| `refactor` | Same behavior, cleaner code | 🧹 내부 정리 |
| `chore` | Versions, dependencies, settings | 🧹 내부 정리 |

## Review

A pull request is merged when CI passes on all three platforms and a maintainer agrees with the change. State clearly what you tested on real devices and what you did not. An untested part is fine if it is visible.

## Conduct

Be kind and assume good intent. Harassment, personal attacks and sharing someone's private information are not accepted. Such content is removed, and the author may be blocked. You can report it with GitHub's **Report content** menu.

## License

By contributing, you agree that your work is released under the [MIT License](LICENSE). Only submit code that you have the right to share, and name the source and license of anything you copied.
