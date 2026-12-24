package kr.clipbridge;

import java.nio.charset.StandardCharsets;
import java.util.Locale;
import java.util.regex.Pattern;

/** Pure rules. Never use the contents of an accessibility event as a payload. */
final class AutoPolicy {
    static final int OFF = 0, SEND = 1, BOTH = 2;
    private static final Pattern NUMERIC_CODE = Pattern.compile("[0-9][0-9 -]{2,12}[0-9]");
    private static final Pattern PAIR_CODE = Pattern.compile("(?i)(?:[A-Z2-7]{4}-?){4}[0-9]{6}");
    private static final Pattern CODE_IN_TEXT = Pattern.compile(
        "(?is)(?=.*[0-9]{4,8}).*(?:인증.?번호|인증.?코드|보안.?코드|일회용|verification code|one.time (?:code|password)|\\botp\\b).*");

    static boolean signal(CharSequence label, boolean click) {
        if (label == null || label.length() == 0 || label.length() > 100) return false;
        String s = label.toString().trim().toLowerCase(Locale.ROOT).replaceAll("[.!。]+$", "");
        if (click) {
            switch (s) {
                case "이미지 복사": case "사진 복사": case "스크린샷 복사": case "이미지 복사하기":
                case "copy image": case "copy photo": case "copy screenshot": case "copy image to clipboard":
                case "복사": case "복사하기": case "복사할 텍스트": case "텍스트 복사":
                case "링크 복사": case "링크 주소 복사": case "주소 복사": case "url 복사":
                case "클립보드에 복사": case "잘라내기": case "잘라내기(cut)":
                case "copy": case "copy text": case "copy link": case "copy link address":
                case "copy url": case "copy to clipboard": case "copy address": case "cut":
                    return true;
                default: return false;
            }
        }
        return s.equals("image copied") || s.equals("photo copied") || s.equals("screenshot copied") || s.equals("copied") || s.equals("text copied") || s.equals("link copied")
            || s.endsWith("copied to clipboard") || s.endsWith("copied to the clipboard")
            || s.endsWith("복사했습니다") || s.endsWith("복사되었습니다") || s.endsWith("복사됐습니다")
            || s.endsWith("복사했어요") || s.endsWith("복사되었어요") || s.endsWith("복사됐어요")
            || s.endsWith("복사됨") || s.endsWith("복사완료") || s.endsWith("복사 완료");
    }

    static boolean eligible(String text) {
        if (text == null || text.isEmpty() || text.length() > 65536 || text.indexOf(0) >= 0
            || text.getBytes(StandardCharsets.UTF_8).length > 65536) return false;
        String s = text.trim();
        if (s.isEmpty() || s.regionMatches(true, 0, "clipbridge://", 0, 13)) return false;
        if (NUMERIC_CODE.matcher(s).matches() || PAIR_CODE.matcher(s).matches()) return false;
        return s.length() > 512 || !CODE_IN_TEXT.matcher(s).matches();
    }

    // The Android timestamp is wall-clock time. Reject a stale clipboard when
    // a click did not actually copy anything, even just after enabling sync.
    static boolean fresh(long timestamp, long enabledAt, long eventAt, long last, long now) {
        return timestamp > enabledAt && timestamp > last && timestamp >= eventAt - 1600
            && timestamp <= now && now - timestamp < 3000 && now - eventAt < 2500;
    }
}
