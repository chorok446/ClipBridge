package kr.clipbridge;

import android.content.ClipData;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.os.PersistableBundle;

final class ClipText {
    private static final String ORIGIN = "kr.clipbridge.received";

    static boolean blocked(ClipData clip) {
        if (clip == null) return false;
        return blocked(clip.getDescription());
    }

    static boolean blocked(ClipDescription description) {
        PersistableBundle flags = description.getExtras();
        return flags != null && (flags.getBoolean(ClipDescription.EXTRA_IS_SENSITIVE, false)
            || flags.getBoolean(ORIGIN, false));
    }

    static String plain(ClipData clip) {
        if (clip == null || clip.getItemCount() == 0 || blocked(clip)) return null;
        CharSequence text = clip.getItemAt(0).getText();
        return text == null ? null : text.toString();
    }

    static void write(ClipboardManager board, String text) {
        ClipData clip = ClipData.newPlainText("ClipBridge", text);
        PersistableBundle flags = new PersistableBundle();
        flags.putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true);
        flags.putBoolean(ORIGIN, true);
        clip.getDescription().setExtras(flags);
        board.setPrimaryClip(clip);
    }
}
