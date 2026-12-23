package kr.clipbridge;

import android.content.*;

public final class StopReceiver extends BroadcastReceiver {
    @Override public void onReceive(Context context, Intent intent) {
        ClipboardService.setMode(context, AutoPolicy.OFF);
    }
}
