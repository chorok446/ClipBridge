package core

import "strings"

// English selects the language of everything this process shows. Set it before NewDesktop.
// Messages are written in Korean in the code, also on the wire, and translated when shown.
var English bool

// T translates a message, or a format string before it is filled in.
func T(ko string) string {
	if English {
		return translate(ko)
	}
	return ko
}

func translate(ko string) string {
	if en, ok := english[ko]; ok {
		return en
	}
	return ko
}

// History previews are built on the hub, whose language may differ from the viewer's.
func translateHistory(list []HistoryItem) {
	for i := range list {
		if list[i].Kind == "image" {
			list[i].Preview = strings.Replace(list[i].Preview, "이미지", "image", 1)
		} else {
			list[i].Preview = translate(list[i].Preview)
		}
	}
}

var english = map[string]string{
	"공개된 릴리스가 없습니다":    "No public release was found",
	"업데이트 서버 응답 %d":    "The update server answered %d",
	"업데이트 검증 정보가 없습니다": "The update has no checksum",
	"앱 폴더에 쓸 수 없습니다. 앱을 쓰기 가능한 폴더로 옮긴 뒤 다시 시도하세요": "Can't write to the app's folder. Move the app to a writable folder and try again",
	"업데이트 파일 검증에 실패해 설치하지 않았습니다":                  "The update didn't match its checksum and was not installed",
	"앱을 응용 프로그램 폴더로 옮긴 뒤 다시 실행하세요":                "Move the app to Applications and open it again",
	"새 앱을 준비하지 못했습니다: %s":                         "Couldn't prepare the new app: %s",
	"최신 버전입니다 · ":                                 "You have the latest version · ",
	"업데이트 확인 실패 · ":                               "Couldn't check for updates · ",
	"업데이트 서버에 연결할 수 없습니다. 인터넷 연결을 확인하세요":          "Can't reach the update server. Check your internet connection",
	"업데이트 실패 · ":                                  "Update failed · ",
	"업데이트 내려받는 중 · ":                              "Downloading the update · ",
	"이 운영체제는 자동 업데이트를 지원하지 않습니다":                  "Automatic updates aren't supported on this system",
	"데스크톱": "Desktop",
	"기기 ":  "Device ",
	"허브에서 새 연결 코드를 발급하세요":                      "Create a new connection code on the hub",
	"연결 코드가 일치하지 않습니다":                         "The connection code doesn't match",
	"허브에 기기를 저장하지 못했습니다":                       "The hub couldn't save this device",
	"(공백 텍스트)":                                 "(blank text)",
	"이미지 (%d KB)":                              "Image (%d KB)",
	"%s 이미지 · %d×%d (%d KB)":                   "%s image · %d×%d (%d KB)",
	"허브가 중지되었습니다":                              "The hub has stopped",
	"기기 연결을 다시 설정하세요":                          "Connect this device again",
	"http:// 또는 https:// 링크만 원격으로 열 수 있습니다":    "Only http:// and https:// links can be opened",
	"대상 기기를 다시 선택하세요":                          "Choose the target device again",
	"이미지 크기를 확인하세요":                            "Check the image size",
	"손상되었거나 너무 큰 이미지입니다":                       "The image is damaged or too large",
	"64 KiB 이하의 텍스트만 보낼 수 있습니다":                "Text can be up to 64 KiB",
	"파일 받기를 지원하는 최신 버전으로 업데이트하세요":              "Update the app to receive files",
	"이미지 수신을 지원하지 않는 요청입니다":                    "This request doesn't support images",
	"해당 기록 항목이 만료되었거나 삭제되었습니다":                 "That item has expired or was deleted",
	"최근 2분 이내에 공유한 항목이 없습니다":                   "Nothing was shared in the last 2 minutes",
	"최근 이미지는 컴퓨터에서 받을 수 있습니다":                  "Receive the latest image on a computer",
	"연결이 해제되었습니다":                              "This device was disconnected",
	"다운로드 폴더를 찾을 수 없습니다":                       "Can't find the Downloads folder",
	"파일 크기는 1 B 이상 100 MiB 이하여야 합니다":           "Files must be between 1 B and 100 MiB",
	"동일한 이름의 파일이 너무 많습니다":                      "Too many files with the same name",
	"100 MiB 이하의 파일만 전송할 수 있습니다":               "Files can be up to 100 MiB",
	"임시 저장소를 준비하지 못했습니다":                       "Couldn't prepare temporary storage",
	"임시 파일을 만들지 못했습니다":                         "Couldn't create a temporary file",
	"파일 전송이 중단되었습니다":                           "The file transfer was interrupted",
	"허브 연결이 종료되었습니다":                           "The hub connection was closed",
	"100 MiB 이하의 파일과 기기 인증을 확인하세요":             "Check the file size (up to 100 MiB) and the device connection",
	"다른 파일 또는 이미지 전송 중입니다. 잠시 후 다시 시도하세요":      "Another transfer is in progress. Try again shortly",
	"전송 준비 실패":                                 "Couldn't start the transfer",
	"최근 10분 이내에 전송된 파일이 없습니다":                  "No files were sent in the last 10 minutes",
	"파일 보관 시간(10분)이 만료되었거나 삭제되었습니다":            "The file was deleted or passed its 10-minute limit",
	"임시 파일을 읽을 수 없습니다":                         "Can't read the temporary file",
	"전송할 파일을 읽을 수 없습니다":                        "Can't read the file",
	"폴더가 아닌 일반 파일만 보낼 수 있습니다":                  "Folders can't be sent. Choose a file",
	"1 B 이상 100 MiB 이하의 파일만 보낼 수 있습니다":         "Files must be between 1 B and 100 MiB",
	"임시 파일을 열 수 없습니다":                          "Can't open the temporary file",
	"잘못된 요청입니다":                                "Invalid request",
	"허브 인증서가 다릅니다. 주소와 연결 코드를 확인하세요":           "The hub's certificate doesn't match. Check the address and code",
	"허브의 사설 IPv4 주소를 입력하세요":                    "Enter the hub's private IPv4 address",
	"연결 코드 22자를 모두 입력하세요":                      "Enter all 22 characters of the code",
	"허브에 연결할 수 없습니다. IP와 네트워크를 확인하세요":          "Can't reach the hub. Check the IP address and network",
	"파일 전송 중 · ":                               "Sending · ",
	"파일 전송 완료 · %s (%s)":                       "File sent · %s (%s)",
	"파일 저장 완료 · ":                              "File saved · ",
	"설정 파일을 읽을 수 없습니다":                         "Can't read the settings file",
	"허브를 시작할 수 없습니다. 포트 48321 또는 설정 폴더를 확인하세요": "Can't start the hub. Check port 48321 and the settings folder",
	"설정을 저장할 수 없습니다":                           "Can't save the settings",
	"허브 실행 중":                                  "Hub is running",
	"연결 해제 저장 실패":                              "Couldn't save the change",
	"모든 기기 연결을 해제했습니다":                         "All devices were removed",
	"설정을 삭제하지 못했습니다":                           "Couldn't delete the settings",
	"연결 중지":                                    "Disconnected",
	"허브 확인 중…":                                 "Contacting the hub…",
	"연결 완료":                                    "Connected",
	"자동 공유 꺼짐":                                 "Automatic sharing is off",
	"자동 받기 켜짐":                                 "Auto receive is on",
	"자동 보내기와 받기 켜짐":                            "Auto send and receive are on",
	"자동 보내기 켜짐":                                "Auto send is on",
	"먼저 허브를 설정하세요":                             "Set up a hub first",
	"원격 기기 브라우저로 링크를 보냈습니다":                    "Link sent to the other device's browser",
	"최근 공유 기록을 모두 비웠습니다":                       "Recent items cleared",
	"16 MiB 이하의 이미지만 보낼 수 있습니다":                "Images can be up to 16 MiB",
	"공유 완료 · 2분간 수신 가능":                        "Sent · Available for 2 minutes",
	"이미지 공유 완료 · 2분간 수신 가능":                    "Image sent · Available for 2 minutes",
	"허브 연결됨":                                   "Connected to the hub",
	"사용자 설정 폴더를 열 수 없습니다":                      "Can't open the settings folder",
	"처리 지연으로 요청을 건너뛰었습니다":                      "Busy: a request was skipped",
	"이미지 크기 또는 기기 인증을 확인하세요":                   "Check the image size and the device connection",
	"이미지 처리 중입니다. 잠시 후 다시 시도하세요":               "An image is being processed. Try again shortly",
	"전송 중단": "Transfer interrupted",
}
