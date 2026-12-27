package kr.clipbridge

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.AccessibilityServiceInfo
import android.app.Activity
import android.app.KeyguardManager
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ClipboardManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityManager
import java.util.concurrent.Executors
import kotlin.math.min
import org.json.JSONObject

/** Listens only for copy indications. The payload is read by CopyActivity with focus. */
class ClipboardService : AccessibilityService() {
    private class Session(p: SharedPreferences, val mode: Int) {
        val host: String = p.getString("host", "") ?: ""
        val pin: String = p.getString("pin", "") ?: ""
        val token: String = p.getString("token", "") ?: ""
        val calls = Wire.Calls()
        val start = System.currentTimeMillis()

        fun call(op: String, key: String, value: String): JSONObject {
            val req = JSONObject()
                .put("op", op)
                .put("token", token)
                .put("device", Transfer.deviceName()).put("lang", tr("ko", "en"))
                .put(key, value)
            return JSONObject(Wire.exchange(host, 48321, pin, false, req.toString(), op == "watch", calls).response)
        }

        fun watchCall(after: String): Wire.Result {
            val req = JSONObject()
                .put("op", "watch")
                .put("token", token)
                .put("device", Transfer.deviceName()).put("lang", tr("ko", "en"))
                .put("after", after)
                .put("images", true)
            return Wire.exchange(host, 48321, pin, false, req.toString(), true, calls)
        }
    }

    private val main = Handler(Looper.getMainLooper())
    private val updates = Handler(Looper.getMainLooper()) // Survives cancelSession.
    private val checkUpdate = object : Runnable {
        override fun run() {
            Update.check(this@ClipboardService) { _, found -> if (found != null && active != null) updateNotice(found.version) }
            updates.postDelayed(this, 12 * 3_600_000L)
        }
    }
    private val sendQueue = Executors.newSingleThreadExecutor()
    private val watchQueue = Executors.newSingleThreadExecutor()
    private val fileQueue = Executors.newSingleThreadExecutor() // A large file must not hold up the clipboard.
    @Volatile
    private var session: Session? = null
    private var lastTrigger = 0L
    private var quietUntil = 0L
    @Volatile
    private var lastStamp = 0L

    override fun onServiceConnected() {
        super.onServiceConnected()
        active = this
        val channel = NotificationChannel(CHANNEL, tr("클립보드 자동 공유", "Automatic clipboard sharing"), NotificationManager.IMPORTANCE_LOW).apply {
            setShowBadge(false)
        }
        getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
        configure()
        updates.removeCallbacks(checkUpdate)
        updates.postDelayed(checkUpdate, 30_000)
    }

    private fun updateNotice(version: String) {
        val open = PendingIntent.getActivity(
            this,
            1,
            Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP),
            PendingIntent.FLAG_IMMUTABLE
        )
        val n = Notification.Builder(this, CHANNEL)
            .setSmallIcon(android.R.drawable.stat_sys_download_done)
            .setContentTitle(tr("ClipBridge $version 업데이트", "ClipBridge $version is available"))
            .setContentText(tr("앱을 열어 ‘새 버전 설치’를 누르세요.", "Open the app's settings to install it."))
            .setContentIntent(open)
            .setAutoCancel(true)
            .setOnlyAlertOnce(true)
            .build()
        getSystemService(NotificationManager::class.java).notify(UPDATE_NOTICE, n)
    }

    private fun cancelSession() {
        val old = session
        session = null
        old?.calls?.cancel()
        main.removeCallbacksAndMessages(null)
    }

    private fun configure() {
        cancelSession()
        var currentMode = mode(this)
        if (Transfer.host(this).isEmpty()) currentMode = AutoPolicy.OFF
        serviceInfo?.let { info ->
            info.eventTypes = if (AutoPolicy.sends(currentMode)) EVENTS else 0
            serviceInfo = info
        }
        if (currentMode == AutoPolicy.OFF) return
        val s = Session(Transfer.settings(this), currentMode)
        session = s
        lastStamp = 0
        lastTrigger = 0
        quietUntil = 0
        notice(s, if (AutoPolicy.receives(currentMode)) tr("허브 연결 중", "Connecting to the hub") else tr("복사 동작을 기다리는 중", "Waiting for you to copy something"))
        if (AutoPolicy.receives(currentMode)) watch(s, "", 0)
    }

    private fun notice(s: Session, status: String) {
        if (session !== s) return
        latest = status
        listener?.invoke(status)
        val open = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP),
            PendingIntent.FLAG_IMMUTABLE
        )
        val stop = PendingIntent.getBroadcast(this, 0, Intent(this, StopReceiver::class.java), PendingIntent.FLAG_IMMUTABLE)
        val n = Notification.Builder(this, CHANNEL)
            .setSmallIcon(android.R.drawable.ic_menu_share)
            .setContentTitle(when (s.mode) {
                AutoPolicy.BOTH -> tr("ClipBridge · 자동 보내기와 받기", "ClipBridge · Auto send and receive")
                AutoPolicy.RECEIVE -> tr("ClipBridge · 자동 받기", "ClipBridge · Auto receive")
                else -> tr("ClipBridge · 자동 보내기", "ClipBridge · Auto send")
            })
            .setContentText(status)
            .setContentIntent(open)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setShowWhen(false)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .addAction(Notification.Action.Builder(null, tr("자동 공유 중지", "Stop automatic sharing"), stop).build())
            .build()
        getSystemService(NotificationManager::class.java).notify(NOTICE, n)
    }

    // Only process short labels. Never request a view tree, keystrokes or event source.
    @Suppress("DEPRECATION")
    override fun onAccessibilityEvent(e: AccessibilityEvent?) {
        val s = session ?: return
        if (e == null || e.isPassword || !unlocked(this)
            || packageName.contentEquals(e.packageName ?: "")
        ) return
        val type = e.eventType
        val click = type == AccessibilityEvent.TYPE_VIEW_CLICKED
        if (!click && type != AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED
            && type != AccessibilityEvent.TYPE_ANNOUNCEMENT
            && (type != AccessibilityEvent.TYPE_NOTIFICATION_STATE_CHANGED
                || e.className?.toString() != "android.widget.Toast")
        ) return
        val now = SystemClock.uptimeMillis()
        if (now - lastTrigger < 850 || now - e.eventTime > 1700 || (!click && now < quietUntil)) return
        val signal = AutoPolicy.signal(e.contentDescription, click) || e.text.any { AutoPolicy.signal(it, click) }
        if (!signal) return
        lastTrigger = now
        val at = System.currentTimeMillis()
        main.postDelayed({
            if (s !== session || !unlocked(this) || System.currentTimeMillis() - at > 1500) return@postDelayed
            try {
                startActivity(
                    Intent(this, CopyActivity::class.java)
                        .addFlags(
                            Intent.FLAG_ACTIVITY_NEW_TASK
                                or Intent.FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS
                                or Intent.FLAG_ACTIVITY_NO_ANIMATION
                        )
                        .putExtra("start", s.start)
                        .putExtra("event", at)
                )
            } catch (_: RuntimeException) {
                notice(s, tr("자동 읽기 제한 · 빠른 설정의 보내기를 사용하세요", "Couldn't read the clipboard · Use the Quick Settings tile"))
            }
        }, 180)
    }

    private fun sendImage(s: Session, uri: Uri, stamp: Long) {
        if (session !== s || !unlocked(this) || stamp != lastStamp) return
        val data = try {
            ClipImage.encode(this, uri)
        } catch (_: Throwable) {
            main.post { notice(s, ClipImage.unavailable()) }
            return
        }
        if (session !== s || !unlocked(this) || stamp != lastStamp
            || !Transfer.settings(this).getBoolean(ClipImage.AUTO, false)
        ) return
        try {
            val r = Transfer.upload(s.host, s.pin, s.token, s.calls, data)
            main.post { notice(s, if (r.has("id")) tr("이미지를 보냈습니다", "Image sent") else tr("이미지 전송 실패 · 허브를 업데이트하세요", "Couldn't send the image · Update the hub")) }
        } catch (_: Exception) {
            main.post { notice(s, tr("이미지 전송 실패 · 네트워크와 허브를 확인하세요", "Couldn't send the image · Check the network and hub")) }
        }
    }

    private fun receiveFile(s: Session, id: String, name: String, from: String) {
        if (session !== s) return
        main.post { notice(s, tr("파일 받는 중 · ", "Receiving file · ") + name) }
        val moving = Moving.begin(false, 1, s.calls)
        val result = try {
            tr("${from}파일을 받았습니다 · ", "${from}File received · ") +
                ClipFile.receive(this, s.host, s.pin, s.token, id, moving)
        } catch (_: Exception) {
            if (moving.cancelled) tr("파일 받기를 취소했습니다", "File transfer canceled")
            else tr("파일 받기 실패 · 앱의 최근 공유 기록에서 다시 받으세요", "Couldn't receive the file · Try again from Recent in the app")
        } finally {
            moving.end()
        }
        main.post { notice(s, result) }
    }

    private fun watch(s: Session, after: String, failures: Int) {
        if (session !== s) return
        if (!unlocked(this)) {
            main.postDelayed({ watch(s, after, failures) }, 2500)
            return
        }
        watchQueue.execute {
            if (session !== s) return@execute
            try {
                val res = s.watchCall(after)
                val r = JSONObject(res.response)
                if (r.has("error")) {
                    main.post { notice(s, tr("허브에서 연결을 해제했습니다. 다시 등록하세요.", "The hub removed this device. Connect it again.")) }
                    return@execute
                }
                val next = r.getString("id")
                val text = r.optString("text", "")
                val openUrl = r.optString("openUrl", "")
                val from = r.optString("from", "").let { if (it.isEmpty()) "" else it.substringAfterLast(" · ") + " · " }
                val image = res.binary
                val file = r.optJSONObject("file")
                if (after.isNotEmpty() && next != after && file != null) {
                    val id = file.getString("id")
                    fileQueue.execute { receiveFile(s, id, file.optString("name"), from) }
                    // Advance even if the screen locked meanwhile, or the file would be saved twice.
                    main.post { watch(s, next, 0) }
                    return@execute
                }
                main.post {
                    if (session !== s) return@post
                    if (!unlocked(this)) {
                        watch(s, after, failures)
                        return@post
                    }
                    if (after.isEmpty() || failures > 0) notice(s, tr("허브에 연결됨", "Connected to the hub"))
                    if (after.isNotEmpty() && next != after) {
                        val validUrl = Transfer.extractUrl(openUrl)
                        if (validUrl != null && validUrl == openUrl) {
                            try {
                                startActivity(
                                    Intent(Intent.ACTION_VIEW, Uri.parse(validUrl))
                                        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                                )
                                notice(s, tr("${from}링크를 열었습니다", "${from}Link opened"))
                            } catch (_: Exception) {
                                ClipText.write(getSystemService(ClipboardManager::class.java), validUrl)
                                notice(s, tr("받은 링크를 클립보드에 복사했습니다", "Received link copied to the clipboard"))
                            }
                        } else if (image != null && image.isNotEmpty()) {
                            quietUntil = SystemClock.uptimeMillis() + 1100
                            try {
                                val ok = ClipProvider.writeToClipboard(
                                    this,
                                    getSystemService(ClipboardManager::class.java),
                                    image
                                )
                                notice(s, if (ok) tr("${from}이미지를 받았습니다", "${from}Image received") else tr("이미지 저장 실패 · 수동 받기를 사용하세요", "Couldn't save the image · Receive it manually"))
                            } catch (_: RuntimeException) {
                                notice(s, tr("자동 수신 제한 · 빠른 설정의 받기를 사용하세요", "Couldn't write to the clipboard · Use the Quick Settings tile"))
                            }
                        } else if (text.isNotEmpty()) {
                            if (AutoPolicy.eligible(text)) {
                                quietUntil = SystemClock.uptimeMillis() + 1100
                                try {
                                    ClipText.write(getSystemService(ClipboardManager::class.java), text)
                                    notice(s, tr("${from}글을 받았습니다", "${from}Text received"))
                                } catch (_: RuntimeException) {
                                    notice(s, tr("자동 수신 제한 · 빠른 설정의 받기를 사용하세요", "Couldn't write to the clipboard · Use the Quick Settings tile"))
                                }
                            } else {
                                notice(s, tr("보호 대상 항목은 수동으로 받으세요", "Protected item skipped · Receive it manually"))
                            }
                        }
                    }
                    watch(s, next, 0)
                }
            } catch (_: Exception) {
                main.post {
                    if (s !== session) return@post
                    if (failures == 0) notice(s, tr("허브 연결 끊김 · 재시도 중", "Hub connection lost · Retrying"))
                    val delay = min(30000, 2000 shl min(4, failures))
                    // Keep the position: the hub still holds what was shared while disconnected.
                    main.postDelayed({ watch(s, after, failures + 1) }, delay.toLong())
                }
            }
        }
    }

    override fun onInterrupt() {}

    override fun onDestroy() {
        if (active === this) active = null
        cancelSession()
        updates.removeCallbacksAndMessages(null)
        sendQueue.shutdownNow()
        watchQueue.shutdownNow()
        fileQueue.shutdownNow()
        getSystemService(NotificationManager::class.java).cancel(NOTICE)
        super.onDestroy()
    }

    companion object {
        const val PREF = "clipboard_mode"
        private const val CHANNEL = "clipboard_sync"
        private const val NOTICE = 2001
        private const val UPDATE_NOTICE = 2002
        @Volatile
        private var active: ClipboardService? = null
        var latest = "" // Main thread only, like listener.
            private set
        var listener: ((String) -> Unit)? = null

        @Suppress("DEPRECATION")
        private const val EVENTS = AccessibilityEvent.TYPE_VIEW_CLICKED or
            AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED or
            AccessibilityEvent.TYPE_NOTIFICATION_STATE_CHANGED or
            AccessibilityEvent.TYPE_ANNOUNCEMENT

        fun mode(c: Context): Int = Transfer.settings(c).getInt(PREF, AutoPolicy.OFF)
        fun connected(): Boolean = active != null

        fun authorized(c: Context): Boolean {
            val manager = c.getSystemService(AccessibilityManager::class.java)
            val expected = ComponentName(c, ClipboardService::class.java)
            return manager.getEnabledAccessibilityServiceList(AccessibilityServiceInfo.FEEDBACK_ALL_MASK)
                .any { expected == ComponentName.unflattenFromString(it.id) }
        }

        fun setMode(c: Context, mode: Int) {
            Transfer.settings(c).edit().putInt(PREF, mode).apply()
            active?.configure()
            if (mode == AutoPolicy.OFF) {
                c.getSystemService(NotificationManager::class.java).cancel(NOTICE)
            }
        }

        fun unlocked(c: Context): Boolean =
            c.getSystemService(PowerManager::class.java).isInteractive
                && !c.getSystemService(KeyguardManager::class.java).isKeyguardLocked

        fun readFocused(a: Activity) {
            val service = active ?: return
            if (!a.hasWindowFocus() || !unlocked(a)) return
            val s = service.session ?: return
            if (!AutoPolicy.sends(s.mode)) return
            if (s.start != a.intent.getLongExtra("start", -1)) return
            val event = a.intent.getLongExtra("event", 0)
            val now = System.currentTimeMillis()
            if (now - event > 2500 || now < event) return
            try {
                val board = a.getSystemService(ClipboardManager::class.java)
                val description = board.primaryClipDescription ?: return
                if (!AutoPolicy.fresh(description.timestamp, s.start, event, service.lastStamp, now)) return
                if (ClipText.blocked(description)) return
                val clip = board.primaryClip ?: return
                if (clip.description.timestamp != description.timestamp) return
                val uri = ClipImage.fromClip(clip)
                if (uri != null) {
                    if (!Transfer.settings(a).getBoolean(ClipImage.AUTO, false)) return
                    val stamp = description.timestamp
                    service.lastStamp = stamp
                    service.sendQueue.execute { service.sendImage(s, uri, stamp) }
                    return
                }
                val text = ClipText.plain(clip)
                if (text == null || !AutoPolicy.eligible(text)) {
                    service.notice(s, tr("민감하거나 지원하지 않는 항목을 건너뛰었습니다", "Skipped a sensitive or unsupported item"))
                    return
                }
                val stamp = description.timestamp
                service.lastStamp = stamp
                service.sendQueue.execute {
                    if (service.session !== s || !unlocked(service) || System.currentTimeMillis() - stamp > 6000) return@execute
                    try {
                        val r = s.call("put", "text", text)
                        service.main.post {
                            service.notice(s, if (r.has("error")) tr("전송 거부 · 연결 확인 필요", "The hub refused it · Check the connection") else tr("최근 복사본을 보냈습니다", "Clipboard sent"))
                        }
                    } catch (_: Exception) {
                        service.main.post { service.notice(s, tr("전송 실패 · 네트워크와 허브를 확인하세요", "Couldn't send · Check the network and hub")) }
                    }
                }
            } catch (_: SecurityException) {
                service.notice(s, tr("자동 읽기 제한 · 빠른 설정의 보내기를 사용하세요", "Couldn't read the clipboard · Use the Quick Settings tile"))
            }
        }
    }
}
