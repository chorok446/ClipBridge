package kr.clipbridge;

import android.app.Activity;
import android.os.Bundle;
import android.view.WindowManager;
import android.widget.TextView;

/** A visible, short-lived foreground confirmation of an automatic copy. */
public final class CopyActivity extends Activity {
    private boolean handled;
    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        getWindow().addFlags(WindowManager.LayoutParams.FLAG_SECURE);
        TextView message = new TextView(this);
        int pad = (int)(18 * getResources().getDisplayMetrics().density);
        message.setPadding(pad,pad,pad,pad);
        message.setText("ClipBridge  ·  복사본 확인 중");
        setContentView(message);
        message.postDelayed(this::finish,1200);
    }
    @Override public void onWindowFocusChanged(boolean focused) {
        super.onWindowFocusChanged(focused);
        if (focused && !handled) {
            handled = true;
            getWindow().getDecorView().postDelayed(() -> {
                if (!isFinishing() && !isDestroyed()) ClipboardService.readFocused(this);
                finish();
            },100);
        }
    }
}
