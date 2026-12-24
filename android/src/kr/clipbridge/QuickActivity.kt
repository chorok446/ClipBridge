package kr.clipbridge

import android.app.Activity
import android.os.Bundle
import android.widget.TextView
import android.widget.Toast

class QuickActivity : Activity() {
    private var started = false

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        val v = TextView(this).apply {
            setPadding(64, 52, 64, 52)
            text = tr("ClipBridge  ·  연결 중…", "ClipBridge  ·  Connecting…")
        }
        setContentView(v)
    }

    override fun onWindowFocusChanged(focused: Boolean) {
        super.onWindowFocusChanged(focused)
        if (focused && !started) {
            started = true
            Transfer.run(this, intent.action ?: "", "", "", null) { _, msg ->
                Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
                finish()
            }
        }
    }
}
