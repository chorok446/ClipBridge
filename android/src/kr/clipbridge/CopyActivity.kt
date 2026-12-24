package kr.clipbridge

import android.app.Activity
import android.os.Bundle
import android.view.WindowManager
import android.widget.TextView

/** A visible, short-lived foreground confirmation of an automatic copy. */
class CopyActivity : Activity() {
    private var handled = false

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        val pad = (18 * resources.displayMetrics.density).toInt()
        val message = TextView(this).apply {
            setPadding(pad, pad, pad, pad)
            text = tr("ClipBridge  ·  복사본 확인 중", "ClipBridge  ·  Checking the clipboard")
            postDelayed({ finish() }, 1200)
        }
        setContentView(message)
    }

    override fun onWindowFocusChanged(focused: Boolean) {
        super.onWindowFocusChanged(focused)
        if (focused && !handled) {
            handled = true
            window.decorView.postDelayed({
                if (!isFinishing && !isDestroyed) ClipboardService.readFocused(this)
                finish()
            }, 100)
        }
    }
}
