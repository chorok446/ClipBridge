package kr.clipbridge

private fun check(condition: Boolean) {
    if (!condition) throw AssertionError()
}

fun main() {
    for (s in arrayOf("복사", "이미지 복사", "스크린샷 복사", "Copy image", "링크 주소 복사", "Copy link", "Copy", "COPY", "Copy text")) {
        check(AutoPolicy.signal(s, true))
    }
    for (s in arrayOf("클립보드에 복사했어요.", "텍스트가 복사되었습니다.", "Image copied", "Text copied", "Copied to clipboard.")) {
        check(AutoPolicy.signal(s, false))
    }
    for (s in arrayOf("저장", "Copywriter", "Copyright", "붙여넣기", "Copy failed", "이전 복사본 보기")) {
        check(!AutoPolicy.signal(s, true) && !AutoPolicy.signal(s, false))
    }
    for (s in arrayOf(
        "", " ", "1234", "812 584", "코드 인증번호 123456", "OTP: 844176", "AAAA-BCDE-FGHI-JKLM-234567",
        "clipbridge://join?host=127.0.0.1", "test\u0000", "한".repeat(22000)
    )) {
        check(!AutoPolicy.eligible(s))
    }
    for (s in arrayOf("안녕하세요 ☀", "https://example.org/한국어", "a".repeat(65536))) {
        check(AutoPolicy.eligible(s))
    }
    check(AutoPolicy.fresh(8900, 5100, 9000, 8100, 9200))
    check(!AutoPolicy.fresh(8900, 9000, 9000, 8000, 9200))
    check(!AutoPolicy.fresh(8900, 5100, 9000, 8900, 9200))
    check(!AutoPolicy.fresh(6200, 5100, 9000, 5800, 9200))
    check(!AutoPolicy.fresh(8900, 5100, 9000, 8100, 13000))
    check(!AutoPolicy.fresh(9800, 5100, 9000, 8100, 9200))
    for (send in listOf(true, false)) for (receive in listOf(true, false)) {
        val mode = AutoPolicy.mode(send, receive)
        if (AutoPolicy.sends(mode) != send || AutoPolicy.receives(mode) != receive) throw AssertionError("mode")
    }
    if (!Versions.newer("v0.10.0", "0.9.9") || Versions.newer("v0.4.0", "0.4.0")
        || Versions.newer("v0.3.9", "0.4.0") || Versions.newer("v0.5.0-beta", "0.4.0") || Versions.newer("", "0.4.0")
    ) throw AssertionError("version order")
    println("PASS: copy signals, sensitive content, stale and duplicate timestamps")
}
