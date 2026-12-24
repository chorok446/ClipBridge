package kr.clipbridge;

import android.accessibilityservice.AccessibilityService;
import android.accessibilityservice.AccessibilityServiceInfo;
import android.app.*;
import android.content.*;
import android.os.*;
import android.view.accessibility.AccessibilityEvent;
import java.util.concurrent.*;
import org.json.JSONObject;

/** Listens only for copy indications. The payload is read by CopyActivity with focus. */
public final class ClipboardService extends AccessibilityService {
    static final String PREF = "clipboard_mode";
    private static final String CHANNEL = "clipboard_sync";
    private static final int NOTICE = 2001;
    private static ClipboardService active;
    private final Handler main = new Handler(Looper.getMainLooper());
    private final ExecutorService sendQueue = Executors.newSingleThreadExecutor();
    private final ExecutorService watchQueue = Executors.newSingleThreadExecutor();
    private volatile Session session;
    private long lastTrigger, quietUntil;
    private volatile long lastStamp;
    @SuppressWarnings("deprecation")
    private static final int EVENTS = AccessibilityEvent.TYPE_VIEW_CLICKED
        | AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED | AccessibilityEvent.TYPE_NOTIFICATION_STATE_CHANGED
        | AccessibilityEvent.TYPE_ANNOUNCEMENT;

    private static final class Session {
        final String host, pin, token;
        final Wire.Calls calls = new Wire.Calls();
        final int mode;
        final long start = System.currentTimeMillis();
        Session(SharedPreferences p, int mode) {
            this.mode = mode;
            host = p.getString("host","");
            pin = p.getString("pin","");
            token = p.getString("token","");
        }
        JSONObject call(String op, String key, String value) throws Exception {
            JSONObject req = new JSONObject().put("op",op).put("token",token).put(key,value);
            return new JSONObject(Wire.exchange(host,48321,pin,false,req.toString(),op.equals("watch"),calls).response);
        }
    }

    static int mode(Context c) { return Transfer.settings(c).getInt(PREF,AutoPolicy.OFF); }
    static boolean connected() { return active != null; }
    static boolean authorized(Context c) {
        android.view.accessibility.AccessibilityManager manager =
            c.getSystemService(android.view.accessibility.AccessibilityManager.class);
        for (AccessibilityServiceInfo info : manager.getEnabledAccessibilityServiceList(
                AccessibilityServiceInfo.FEEDBACK_ALL_MASK)) {
            if (new ComponentName(c,ClipboardService.class).equals(ComponentName.unflattenFromString(info.getId())))
                return true;
        }
        return false;
    }
    static void setMode(Context c,int mode) {
        Transfer.settings(c).edit().putInt(PREF,mode).apply();
        if (active != null) active.configure();
        if (mode == AutoPolicy.OFF) c.getSystemService(NotificationManager.class).cancel(NOTICE);
    }
    static boolean unlocked(Context c) {
        return c.getSystemService(PowerManager.class).isInteractive()
            && !c.getSystemService(KeyguardManager.class).isKeyguardLocked();
    }

    @Override protected void onServiceConnected() {
        super.onServiceConnected();
        active = this;
        NotificationChannel channel = new NotificationChannel(CHANNEL,"클립보드 자동 공유",NotificationManager.IMPORTANCE_LOW);
        channel.setShowBadge(false);
        getSystemService(NotificationManager.class).createNotificationChannel(channel);
        configure();
    }

    private void cancelSession() {
        Session old = session;
        session = null;
        if (old != null) old.calls.cancel();
        main.removeCallbacksAndMessages(null);
    }

    private void configure() {
        cancelSession();
        int mode = mode(this);
        if (Transfer.host(this).isEmpty()) mode = AutoPolicy.OFF;
        AccessibilityServiceInfo info = getServiceInfo();
        if (info != null) {
            info.eventTypes = mode == AutoPolicy.OFF ? 0 : EVENTS;
            setServiceInfo(info);
        }
        if (mode == AutoPolicy.OFF) return;
        Session s = new Session(Transfer.settings(this),mode);
        session = s;
        lastStamp = lastTrigger = quietUntil = 0;
        notice(s,mode == AutoPolicy.BOTH ? "허브 연결 중" : "복사 동작을 기다리는 중");
        if (mode == AutoPolicy.BOTH) watch(s,"",0);
    }

    private void notice(Session s,String status) {
        if (session != s) return;
        PendingIntent open = PendingIntent.getActivity(this,0,
            new Intent(this,MainActivity.class).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP),
            PendingIntent.FLAG_IMMUTABLE);
        PendingIntent stop = PendingIntent.getBroadcast(this,0,new Intent(this,StopReceiver.class),PendingIntent.FLAG_IMMUTABLE);
        Notification n = new Notification.Builder(this,CHANNEL)
            .setSmallIcon(android.R.drawable.ic_menu_share)
            .setContentTitle(s.mode == AutoPolicy.BOTH ? "ClipBridge · 양방향 자동 공유" : "ClipBridge · 자동 보내기")
            .setContentText(status).setContentIntent(open).setOngoing(true)
            .setOnlyAlertOnce(true).setShowWhen(false).setVisibility(Notification.VISIBILITY_PRIVATE)
            .addAction(new Notification.Action.Builder(null,"자동 공유 중지",stop).build()).build();
        getSystemService(NotificationManager.class).notify(NOTICE,n);
    }

    // Only process short labels. Never request a view tree, keystrokes or event source.
    @SuppressWarnings("deprecation")
    @Override public void onAccessibilityEvent(AccessibilityEvent e) {
        Session s = session;
        if (s == null || e == null || e.isPassword() || !unlocked(this)
                || getPackageName().contentEquals(e.getPackageName() == null ? "" : e.getPackageName())) return;
        int type = e.getEventType();
        boolean click = type == AccessibilityEvent.TYPE_VIEW_CLICKED;
        if (!click && type != AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED
                && type != AccessibilityEvent.TYPE_ANNOUNCEMENT
                && (type != AccessibilityEvent.TYPE_NOTIFICATION_STATE_CHANGED ||
                    !"android.widget.Toast".equals(String.valueOf(e.getClassName())))) return;
        long now = SystemClock.uptimeMillis();
        if (now - lastTrigger < 850 || now - e.getEventTime() > 1700 || (!click && now < quietUntil)) return;
        boolean signal = AutoPolicy.signal(e.getContentDescription(),click);
        if (!signal) {
            for (CharSequence label : e.getText()) {
                if (AutoPolicy.signal(label,click)) {signal = true;break;}
            }
        }
        if (!signal) return;
        lastTrigger = now;
        long at = System.currentTimeMillis();
        main.postDelayed(() -> {
            if (s != session || !unlocked(this) || System.currentTimeMillis()-at > 1500) return;
            try {
                startActivity(new Intent(this,CopyActivity.class)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS
                             | Intent.FLAG_ACTIVITY_NO_ANIMATION)
                    .putExtra("start",s.start).putExtra("event",at));
            } catch (RuntimeException denied) {
                notice(s,"자동 읽기 제한 · 빠른 설정의 보내기를 사용하세요");
            }
        },180);
    }

    static void readFocused(Activity a) {
        ClipboardService service = active;
        if (service == null || !a.hasWindowFocus() || !unlocked(a)) return;
        Session s = service.session;
        if (s == null || s.start != a.getIntent().getLongExtra("start",-1)) return;
        long event = a.getIntent().getLongExtra("event",0);
        long now = System.currentTimeMillis();
        if (now - event > 2500 || now < event) return;
        try {
            ClipboardManager board = a.getSystemService(ClipboardManager.class);
            ClipDescription description = board.getPrimaryClipDescription();
            if (description == null || !AutoPolicy.fresh(description.getTimestamp(),s.start,event,service.lastStamp,now)) return;
            if (ClipText.blocked(description)) return;
            ClipData clip = board.getPrimaryClip();
            if (clip == null || clip.getDescription().getTimestamp() != description.getTimestamp()) return;
            android.net.Uri uri = ClipImage.fromClip(clip);
            if (uri != null) {
                if (!Transfer.settings(a).getBoolean(ClipImage.AUTO,false)) return;
                long stamp = description.getTimestamp();
                service.lastStamp = stamp;
                service.sendQueue.execute(() -> service.sendImage(s,uri,stamp));
                return;
            }
            String text = ClipText.plain(clip);
            if (!AutoPolicy.eligible(text)) {
                service.notice(s,"민감하거나 지원하지 않는 항목을 건너뛰었습니다");
                return;
            }
            long stamp = description.getTimestamp();
            service.lastStamp = stamp;
            service.sendQueue.execute(() -> {
                if (service.session != s || !unlocked(service) || System.currentTimeMillis()-stamp > 6000) return;
                try {
                    JSONObject r = s.call("put","text",text);
                    service.main.post(() -> service.notice(s,r.has("error") ? "전송 거부 · 연결 확인 필요" : "최근 복사본을 보냈습니다"));
                } catch (Exception offline) {
                    service.main.post(() -> service.notice(s,"전송 실패 · 네트워크와 허브를 확인하세요"));
                }
            });
        } catch (SecurityException denied) {
            service.notice(s,"자동 읽기 제한 · 빠른 설정의 보내기를 사용하세요");
        }
    }

    private void sendImage(Session s,android.net.Uri uri,long stamp) {
        if (session != s || !unlocked(this) || stamp != lastStamp) return;
        byte[] data;
        try { data = ClipImage.encode(this,uri); }
        catch (Exception | OutOfMemoryError e) {
            main.post(() -> notice(s,ClipImage.unavailable()));return;
        }
        if (session != s || !unlocked(this) || stamp != lastStamp
                || !Transfer.settings(this).getBoolean(ClipImage.AUTO,false)) return;
        try {
            JSONObject r = Transfer.upload(s.host,s.pin,s.token,s.calls,data);
            main.post(() -> notice(s,r.has("id") ? "이미지를 보냈습니다" : "이미지 전송 실패 · 허브를 업데이트하세요"));
        } catch (Exception e) {
            main.post(() -> notice(s,"이미지 전송 실패 · 네트워크와 허브를 확인하세요"));
        }
    }

    private void watch(Session s,String after,int failures) {
        if (session != s) return;
        if (!unlocked(this)) {
            main.postDelayed(() -> watch(s,after,failures),2500);
            return;
        }
        watchQueue.execute(() -> {
            if (session != s) return;
            try {
                JSONObject r = s.call("watch","after",after);
                if (r.has("error")) {
                    main.post(() -> notice(s,"허브에서 연결을 해제했습니다. 다시 등록하세요."));
                    return;
                }
                String next = r.getString("id");
                String text = r.optString("text","");
                main.post(() -> {
                    if (session != s) return;
                    if (!unlocked(this)) {
                        watch(s,after,failures);
                        return;
                    }
                    if (after.isEmpty() || failures > 0) notice(s,"허브에 연결됨");
                    if (!after.isEmpty() && !next.equals(after) && !text.isEmpty()) {
                        if (AutoPolicy.eligible(text)) {
                            quietUntil = SystemClock.uptimeMillis()+1100;
                            try {
                                ClipText.write(getSystemService(ClipboardManager.class),text);
                                notice(s,"새 복사본을 받았습니다");
                            } catch (RuntimeException denied) {
                                notice(s,"자동 수신 제한 · 빠른 설정의 받기를 사용하세요");
                            }
                        } else notice(s,"보호 대상 항목은 수동으로 받으세요");
                    }
                    watch(s,next,0);
                });
            } catch (Exception offline) {
                main.post(() -> {
                    if (s != session) return;
                    if (failures == 0) notice(s,"허브 연결 끊김 · 재시도 중");
                    int delay = Math.min(30000,2000 << Math.min(4,failures));
                    main.postDelayed(() -> watch(s,"",failures+1),delay);
                });
            }
        });
    }

    @Override public void onInterrupt() {}
    @Override public void onDestroy() {
        if (active == this) active = null;
        cancelSession();
        sendQueue.shutdownNow();
        watchQueue.shutdownNow();
        getSystemService(NotificationManager.class).cancel(NOTICE);
        super.onDestroy();
    }
}
