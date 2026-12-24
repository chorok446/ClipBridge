package kr.clipbridge

import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.os.PersistableBundle

internal object ClipText {
    internal const val ORIGIN = "kr.clipbridge.received"

    fun blocked(clip: ClipData?): Boolean = clip != null && blocked(clip.description)

    fun blocked(description: ClipDescription?): Boolean {
        val flags = description?.extras ?: return false
        return flags.getBoolean(ClipDescription.EXTRA_IS_SENSITIVE, false)
            || flags.getBoolean(ORIGIN, false)
    }

    fun plain(clip: ClipData?): String? {
        if (clip == null || clip.itemCount == 0 || blocked(clip)) return null
        return clip.getItemAt(0).text?.toString()
    }

    fun write(board: ClipboardManager, text: String) {
        val clip = ClipData.newPlainText("ClipBridge", text)
        val flags = PersistableBundle().apply {
            putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true)
            putBoolean(ORIGIN, true)
        }
        clip.description.extras = flags
        board.setPrimaryClip(clip)
    }
}
