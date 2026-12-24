package kr.clipbridge

import java.util.Locale

/** Pure rules. Never use the contents of an accessibility event as a payload. */
internal object AutoPolicy {
    const val OFF = 0
    const val SEND = 1
    const val BOTH = 2
    const val RECEIVE = 3

    fun sends(mode: Int): Boolean = mode == SEND || mode == BOTH
    fun receives(mode: Int): Boolean = mode == RECEIVE || mode == BOTH
    fun mode(send: Boolean, receive: Boolean): Int =
        if (send) (if (receive) BOTH else SEND) else (if (receive) RECEIVE else OFF)

    private val NUMERIC_CODE = Regex("[0-9][0-9 -]{2,12}[0-9]")
    private val PAIR_CODE = Regex("(?i)(?:[A-Z2-7]{4}-?){4}[0-9]{6}")
    private val CODE_IN_TEXT = Regex(
        "(?is)(?=.*[0-9]{4,8}).*(?:인증.?번호|인증.?코드|보안.?코드|일회용|verification code|one.time (?:code|password)|\\botp\\b).*"
    )
    private val TRAILING_PUNCT = Regex("[.!。]+$")

    private val CLICK_LABELS = setOf(
        "이미지 복사", "사진 복사", "스크린샷 복사", "이미지 복사하기",
        "copy image", "copy photo", "copy screenshot", "copy image to clipboard",
        "복사", "복사하기", "복사할 텍스트", "텍스트 복사",
        "링크 복사", "링크 주소 복사", "주소 복사", "url 복사",
        "클립보드에 복사", "잘라내기", "잘라내기(cut)",
        "copy", "copy text", "copy link", "copy link address",
        "copy url", "copy to clipboard", "copy address", "cut"
    )

    private val EXACT_NOTICES = setOf(
        "image copied", "photo copied", "screenshot copied", "copied", "text copied", "link copied"
    )

    private val SUFFIX_NOTICES = listOf(
        "copied to clipboard", "copied to the clipboard",
        "복사했습니다", "복사되었습니다", "복사됐습니다",
        "복사했어요", "복사되었어요", "복사됐어요",
        "복사됨", "복사완료", "복사 완료"
    )

    fun signal(label: CharSequence?, click: Boolean): Boolean {
        if (label == null || label.isEmpty() || label.length > 100) return false
        val s = label.toString().trim().lowercase(Locale.ROOT).replace(TRAILING_PUNCT, "")
        if (click) return s in CLICK_LABELS
        return s in EXACT_NOTICES || SUFFIX_NOTICES.any { s.endsWith(it) }
    }

    fun eligible(text: String?): Boolean {
        if (text.isNullOrEmpty() || text.length > 65536 || text.indexOf('\u0000') >= 0
            || text.toByteArray(Charsets.UTF_8).size > 65536
        ) return false
        val s = text.trim()
        if (s.isEmpty() || s.startsWith("clipbridge://", ignoreCase = true)) return false
        if (NUMERIC_CODE.matches(s) || PAIR_CODE.matches(s)) return false
        return s.length > 512 || !CODE_IN_TEXT.matches(s)
    }

    // The Android timestamp is wall-clock time. Reject a stale clipboard when
    // a click did not actually copy anything, even just after enabling sync.
    fun fresh(timestamp: Long, enabledAt: Long, eventAt: Long, last: Long, now: Long): Boolean {
        return timestamp > enabledAt && timestamp > last && timestamp >= eventAt - 1600
            && timestamp <= now && now - timestamp < 3000 && now - eventAt < 2500
    }
}
