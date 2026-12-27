package kr.clipbridge

import android.Manifest
import android.app.Activity
import android.app.AlertDialog
import android.app.StatusBarManager
import android.content.ActivityNotFoundException
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.drawable.Icon
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.text.InputType
import android.util.Size
import android.view.View
import android.view.WindowManager
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ProgressBar
import android.widget.RadioButton
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import android.window.OnBackInvokedCallback
import android.window.OnBackInvokedDispatcher

class MainActivity : Activity() {
    private enum class Page { HOME, SETTINGS }

    private lateinit var ui: Ui
    private lateinit var scroll: ScrollView
    private lateinit var layout: LinearLayout
    private var page = Page.HOME
    private var status: TextView? = null
    private var statusText = ""
    private var progress: View? = null
    private var progressText: TextView? = null
    private var progressBar: ProgressBar? = null
    private var busy = false

    private var shared: String? = null
    private var photo: Uri? = null
    private var files: List<Uri> = emptyList()

    private var online: Boolean? = null // null until the first answer from the hub
    private var history: List<Transfer.HistoryEntry> = emptyList()
    private var devices: List<Transfer.DeviceEntry> = emptyList()
    private var targetId = ""
    private var update: Update.Release? = null
    private var ready = false
    private var backCallback: OnBackInvokedCallback? = null

    private val sharing: Boolean get() = photo != null || shared != null || files.isNotEmpty()
    private val hubName: String
        get() = devices.firstOrNull { it.id == "hub" }?.name?.substringAfterLast(" · ") ?: tr("허브", "Hub")

    private val poll = object : Runnable {
        override fun run() {
            loadHistory(false)
            if (accessibilityReady() != ready) render()
            layout.postDelayed(this, 6000)
        }
    }

    private val progressTick = object : Runnable {
        override fun run() {
            showProgress()
            layout.postDelayed(this, 300)
        }
    }

    @Suppress("DEPRECATION")
    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        ui = Ui(this)
        window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        layout = ui.column()
        scroll = ScrollView(this).apply {
            isFillViewport = true
            setBackgroundColor(ui.ground)
            setOnApplyWindowInsetsListener { v, insets ->
                v.setPadding(
                    insets.systemWindowInsetLeft, insets.systemWindowInsetTop,
                    insets.systemWindowInsetRight, insets.systemWindowInsetBottom
                )
                insets
            }
            addView(layout)
        }
        setContentView(scroll)
        if (!readShare()) return
        render()
    }

    @Suppress("DEPRECATION")
    private fun readShare(): Boolean {
        val i = intent
        if (Intent.ACTION_SEND == i.action) {
            val stream = i.getParcelableExtra<Uri>(Intent.EXTRA_STREAM)
            if (i.type?.startsWith("image/") == true) {
                photo = stream?.takeIf { it.scheme == "content" } ?: ClipImage.fromClip(i.clipData)
                if (photo == null) {
                    Toast.makeText(this, ClipImage.unavailable(), Toast.LENGTH_LONG).show()
                    finish()
                    return false
                }
            } else if (stream != null) {
                files = listOf(stream)
            } else {
                shared = i.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString()
            }
        } else if (Intent.ACTION_SEND_MULTIPLE == i.action) {
            files = i.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM)?.filterNotNull() ?: emptyList()
        }
        return true
    }

    override fun onResume() {
        super.onResume()
        ClipboardService.listener = {
            say(it)
            loadHistory(false)
        }
        render()
        layout.post(poll)
        layout.post(progressTick)
        if (update == null && System.currentTimeMillis() - lastCheck > 3_600_000) checkUpdate(true)
    }

    override fun onPause() {
        layout.removeCallbacks(poll)
        layout.removeCallbacks(progressTick)
        ClipboardService.listener = null
        super.onPause()
    }

    // region Rendering

    private fun accessibilityReady() = ClipboardService.connected() || ClipboardService.authorized(this)

    private fun add(v: View, top: Int = 0) {
        val height = v.layoutParams?.height ?: LinearLayout.LayoutParams.WRAP_CONTENT
        layout.addView(v, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, height).apply {
            topMargin = ui.dp(top)
        })
    }

    private fun render() {
        val y = scroll.scrollY
        ready = accessibilityReady()
        layout.removeAllViews()
        layout.setPadding(ui.dp(20), ui.dp(8), ui.dp(20), ui.dp(24))
        status = null
        progress = null
        when {
            Transfer.host(this).isEmpty() -> pairing()
            sharing -> share()
            page == Page.SETTINGS -> settings()
            else -> home()
        }
        scroll.post { scroll.scrollTo(0, y) }
        interceptBack(page == Page.SETTINGS && !sharing && Transfer.host(this).isNotEmpty())
    }

    private fun interceptBack(on: Boolean) {
        if (Build.VERSION.SDK_INT < 33 || on == (backCallback != null)) return
        if (on) {
            backCallback = OnBackInvokedCallback { open(Page.HOME) }.also {
                onBackInvokedDispatcher.registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, it)
            }
        } else {
            backCallback?.let(onBackInvokedDispatcher::unregisterOnBackInvokedCallback)
            backCallback = null
        }
    }

    @Deprecated("Used below Android 13")
    @Suppress("DEPRECATION")
    override fun onBackPressed() {
        if (page == Page.SETTINGS) open(Page.HOME) else super.onBackPressed()
    }

    private fun open(next: Page) {
        page = next
        statusText = ""
        render()
        scroll.post { scroll.scrollTo(0, 0) }
    }

    private fun say(message: String) {
        statusText = message
        status?.text = message
    }

    private fun title(s: String, back: (() -> Unit)?, action: View?) {
        add(ui.row().apply {
            minimumHeight = ui.dp(56)
            if (back != null) {
                addView(ui.iconButton("back", tr("뒤로", "Back"), ui.ink, back).apply {
                    (layoutParams as LinearLayout.LayoutParams).marginStart = -ui.dp(12)
                })
            }
            addView(ui.heading(s, 22, ui.ink), LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
            if (action != null) {
                addView(action)
                (action.layoutParams as LinearLayout.LayoutParams).marginEnd = -ui.dp(12)
            }
        })
    }

    private fun statusLine(color: Int): TextView = ui.text(statusText, 14, color).apply {
        accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        status = this
    }

    private fun slab(headline: String, warning: Boolean): LinearLayout = ui.column().apply {
        background = ui.fill(if (warning) ui.warn else ui.slab, 20)
        setPadding(ui.dp(20), ui.dp(18), ui.dp(20), ui.dp(if (warning) 18 else 6))
        addView(ui.heading(headline, 24, if (warning) ui.onWarn else -1))
        addView(statusLine(if (warning) ui.onWarn else ui.slabMuted), LinearLayout.LayoutParams(
            LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT
        ).apply { topMargin = ui.dp(4); bottomMargin = ui.dp(if (warning) 0 else 12) })
    }

    /** Hidden unless a file is on its way. The ticker fills it in. */
    private fun progressRow() {
        val label = ui.oneLine("", 14, ui.ink)
        val bar = ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal).apply {
            max = 100
            progressTintList = android.content.res.ColorStateList.valueOf(ui.accent)
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
        }
        val row = ui.row().apply {
            minimumHeight = ui.dp(56)
            addView(ui.column().apply {
                addView(label)
                addView(bar, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, ui.dp(12)))
            }, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
            addView(ui.small(tr("취소", "Cancel"), ui.accent) { Moving.cancelAll() })
            (getChildAt(1).layoutParams as LinearLayout.LayoutParams).marginStart = ui.dp(14)
        }
        add(row, 8)
        progress = row
        progressText = label
        progressBar = bar
        showProgress()
    }

    private fun showProgress() {
        val now = Moving.current()
        progress?.visibility = if (now == null) View.GONE else View.VISIBLE
        if (now == null) return
        val summary = now.summary
        if (progressText?.text?.toString() != summary) progressText?.text = summary
        progressBar?.progress = now.percent
    }

    private fun home() {
        title("ClipBridge", null, ui.iconButton("gear", tr("설정", "Settings"), ui.ink) { open(Page.SETTINGS) })
        val mode = ClipboardService.mode(this)
        if (mode != AutoPolicy.OFF && !ready) return permission()
        if (statusText.isEmpty()) {
            statusText = if (mode == AutoPolicy.OFF) tr("자동 공유가 꺼져 있습니다", "Automatic sharing is off") else ClipboardService.latest
        }
        val lost = online == false
        if (lost) statusText = tr("Mac이 켜져 있는지, 같은 Wi-Fi나 VPN에 연결됐는지 확인하세요.", "Check that your Mac is on and that you're on the same Wi-Fi or VPN.")
        add(slab(if (lost) tr("허브에 연결할 수 없습니다", "Can't reach the hub") else if (online == null) tr("허브 확인 중", "Looking for the hub") else tr("${hubName}에 연결됨", "Connected to $hubName"), lost).apply {
            if (!lost) {
                val rule = 0x38ffffff
                addView(ui.rule(rule))
                addView(autoRow(tr("자동 보내기", "Auto send"), tr("복사하면 다른 기기로 보냅니다", "Sends what you copy"), AutoPolicy.sends(mode)) { setAuto(it, AutoPolicy.receives(mode)) })
                addView(ui.rule(rule))
                addView(autoRow(tr("자동 받기", "Auto receive"), tr("다른 기기에서 복사한 내용을 받습니다", "Gets what you copy elsewhere"), AutoPolicy.receives(mode)) { setAuto(AutoPolicy.sends(mode), it) })
            }
        }, 4)
        if (lost) add(ui.button(tr("다시 연결", "Try again"), null, true) { online = null; render(); loadHistory(false) }, 14)
        progressRow()
        actions(14, !lost)
        add(ui.row().apply {
            minimumHeight = ui.dp(48)
            background = ui.ripple(null, 12)
            addView(ui.text(tr("파일과 링크 받을 기기  ", "Send files and links to  "), 14, ui.muted))
            addView(ui.text(targetName(), 14, ui.ink, true))
            addView(ui.icon("down", ui.ink), LinearLayout.LayoutParams(ui.dp(16), ui.dp(16)).apply { marginStart = ui.dp(6) })
            setOnClickListener { chooseTarget() }
        }, 2)
        add(ui.row().apply {
            minimumHeight = ui.dp(48)
            addView(ui.heading(tr("최근 공유", "Recent"), 17, ui.ink), LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
            if (history.isNotEmpty()) addView(ui.text(tr("비우기", "Clear"), 14, ui.accent).apply {
                minHeight = ui.dp(48)
                gravity = android.view.Gravity.CENTER
                setPadding(ui.dp(8), 0, 0, 0)
                setOnClickListener { confirmClear() }
            })
        }, 6)
        if (history.isEmpty()) {
            add(ui.text(tr("아직 공유한 내용이 없습니다. 복사한 글, 링크, 사진, 파일이 여기에 표시됩니다.", "Nothing shared yet. Text, links, photos and files you share appear here."), 14, ui.muted), 2)
        }
        history.forEachIndexed { i, item ->
            if (i > 0) add(ui.rule())
            add(historyRow(item))
        }
    }

    private fun autoRow(name: String, note: String, on: Boolean, changed: (Boolean) -> Unit): View =
        ui.setting(name, note, -1, ui.slabMuted, ui.toggle(name, on, true, changed))

    private fun actions(top: Int, primary: Boolean) {
        add(ui.row().apply {
            val half = { LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.MATCH_PARENT, 1f) }
            addView(ui.button(tr("복사본 보내기", "Send clipboard"), "up", primary) { transfer("put", null) }, half())
            addView(ui.button(tr("파일 보내기", "Send files"), "file", false, ::pickFiles), half().apply { marginStart = ui.dp(10) })
        }, top)
    }

    private fun historyRow(item: Transfer.HistoryEntry): View = ui.row().apply {
        addView(ui.row().apply {
            minimumHeight = ui.dp(60)
            setPadding(0, ui.dp(8), 0, ui.dp(8))
            background = ui.ripple(null, 12)
            val kind = if (item.kind in KINDS) item.kind else "text"
            addView(ui.icon(kind, ui.accent).apply {
                background = ui.fill(ui.soft, 10)
                setPadding(ui.dp(8), ui.dp(8), ui.dp(8), ui.dp(8))
            }, LinearLayout.LayoutParams(ui.dp(36), ui.dp(36)))
            addView(ui.column().apply {
                addView(ui.oneLine(item.preview, 15, ui.ink))
                val from = if (item.from.isEmpty()) tr("이 휴대폰", "This phone") else item.from.substringAfterLast(" · ")
                addView(ui.oneLine("$from · ${ago(item.at)}", 13, ui.muted))
            }, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f).apply { marginStart = ui.dp(14) })
            setOnClickListener { if (item.kind == "file") receiveFile(item.id) else transfer("get", null, item.id) }
        }, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        if (item.kind == "file") {
            addView(ui.iconButton("save", tr("파일 저장", "Save file"), ui.accent) { receiveFile(item.id) })
        } else if (item.url.isNotEmpty()) {
            addView(ui.iconButton("open", tr("다른 기기에서 링크 열기", "Open link on another device"), ui.accent) { sendOpenLink(item.url, false) })
        }
    }

    private fun ago(at: Long): String {
        val minutes = (System.currentTimeMillis() / 1000 - at) / 60
        return when {
            minutes < 1 -> tr("방금", "Just now")
            minutes < 60 -> tr("${minutes}분 전", "$minutes min ago")
            else -> tr("${minutes / 60}시간 전", "${minutes / 60} h ago")
        }
    }

    private fun permission() {
        statusText = tr("접근성 권한이 꺼져 있어 복사한 내용을 자동으로 보내거나 받을 수 없습니다.", "Accessibility access is off, so ClipBridge can't send or receive automatically.")
        add(slab(tr("자동 공유가 멈춰 있습니다", "Automatic sharing is paused"), true), 4)
        val steps = if (Build.VERSION.SDK_INT >= 33) listOf(
            tr("접근성 설정에서 ClipBridge를 켭니다", "Turn on ClipBridge in Accessibility settings"),
            tr("거부되면 앱 정보에서 오른쪽 위 ⋮ 메뉴를 엽니다", "If access is denied, open App info and tap ⋮ at the top right"),
            tr("‘제한된 설정 허용’을 누르고 다시 켭니다", "Tap “Allow restricted settings”, then turn it on again")
        ) else listOf(tr("접근성 설정에서 ClipBridge를 켭니다", "Turn on ClipBridge in Accessibility settings"))
        steps.forEachIndexed { i, step ->
            if (i > 0) add(ui.rule())
            add(ui.row().apply {
                minimumHeight = ui.dp(60)
                addView(ui.text("${i + 1}", 15, ui.accent, true).apply {
                    gravity = android.view.Gravity.CENTER
                    background = ui.fill(ui.soft, 16)
                }, LinearLayout.LayoutParams(ui.dp(32), ui.dp(32)).apply { marginEnd = ui.dp(14) })
                addView(ui.text(step, 15, ui.ink), LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
            }, if (i == 0) 10 else 0)
        }
        add(ui.button(tr("접근성 설정 열기", "Open Accessibility settings"), null, true, ::openAccessibility), 12)
        if (Build.VERSION.SDK_INT >= 33) add(ui.button(tr("앱 정보 열기", "Open App info"), null, false, ::openAppInfo), 10)
        add(ui.small(tr("자동 공유 끄기", "Turn off automatic sharing"), ui.muted) { setMode(AutoPolicy.OFF) }.apply { background = ui.ripple(null, 12) }, 6)
        add(ui.heading(tr("권한 없이도 쓸 수 있어요", "Works without this access"), 17, ui.ink), 26)
        actions(10, false)
    }

    private fun group(name: String, first: Boolean = false) = add(ui.heading(name, 14, ui.accent), if (first) 8 else 22)

    private fun settings() {
        title(tr("설정", "Settings"), { open(Page.HOME) }, null)
        val set = { name: String, note: String, control: View? -> add(ui.setting(name, note, ui.ink, ui.muted, control)) }
        group(tr("자동 공유", "Automatic sharing"), true)
        val prefs = Transfer.settings(this)
        set(tr("사진과 스크린샷도 보내기", "Include photos and screenshots"), tr("끄면 글과 링크만 자동으로 보냅니다", "When off, only text and links are sent"),
            ui.toggle(tr("사진과 스크린샷도 보내기", "Include photos and screenshots"), prefs.getBoolean(ClipImage.AUTO, false), false) {
                prefs.edit().putBoolean(ClipImage.AUTO, it).apply()
            })
        add(ui.rule())
        set(tr("접근성 권한", "Accessibility access"), if (ready) tr("사용 중", "On") else tr("꺼짐", "Off"), ui.iconButton("next", tr("접근성 설정 열기", "Open Accessibility settings"), ui.muted, ::openAccessibility))
        group(tr("업데이트", "Updates"))
        val found = update
        set(
            if (found != null) tr("새 버전 ${found.version}", "Version ${found.version} is available") else tr("버전 ${Update.current(this)}", "Version ${Update.current(this)}"),
            if (found != null) tr("Android가 설치 확인을 요청할 수 있습니다", "Android may ask you to confirm") else "",
            if (found != null) ui.small(tr("설치", "Install"), ui.accent) { Update.install(this, found, ::sayAlive) }
            else ui.small(tr("확인", "Check"), ui.ink) { checkUpdate(false) }
        )
        if (Build.VERSION.SDK_INT >= 33) {
            group(tr("빠른 설정", "Quick Settings"))
            set(tr("알림창에 버튼 추가", "Add tiles"), tr("복사본 보내기와 받기를 한 번에 실행합니다", "Send or receive the clipboard in one tap"), ui.small(tr("추가", "Add"), ui.ink, ::addTiles))
        }
        group(tr("연결", "Connection"))
        set(hubName, Transfer.host(this), ui.small(tr("연결 삭제", "Disconnect"), ui.red, ::confirmUnpair))
        add(statusLine(ui.muted), 16)
    }

    private fun pairing() {
        title(tr("Mac 허브 연결", "Connect to your Mac"), null, null)
        add(ui.text(tr("Mac의 ClipBridge에서 ‘기기 추가’를 누르고, 기본 카메라로 QR을 스캔하거나 아래에 직접 입력하세요.", "In ClipBridge on your Mac, click “Add device”. Then scan the QR code with your camera or enter the details here."), 15, ui.muted), 4)
        val link = intent.data?.takeIf { it.scheme == "clipbridge" && it.host == "join" }
        val ip = input(tr("허브 IP", "Hub IP address"), "192.168.0.10", link?.getQueryParameter("host"))
        val code = input(tr("연결 코드", "Connection code"), "ABCD-EFGH-…", link?.getQueryParameter("code"))
        add(ui.button(tr("연결하기", "Connect"), null, true) { transfer("pair", null, null, ip.text.toString(), code.text.toString()) }, 20)
        add(statusLine(ui.accent), 14)
        add(ui.text(tr("직접 발급한 코드만 사용하세요. 코드는 한 번만 쓸 수 있고 2분 뒤 만료됩니다.", "Only use a code you created yourself. It works once and expires after 2 minutes."), 14, ui.muted), 10)
    }

    private fun input(name: String, example: String, value: String?): EditText {
        val field = EditText(this).apply {
            id = View.generateViewId()
            isSingleLine = true
            hint = example
            setText(value ?: "")
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
            textSize = 16f
            setTextColor(ui.ink)
            setHintTextColor(ui.muted)
            background = ui.fill(ui.soft, 12)
            setPadding(ui.dp(16), ui.dp(15), ui.dp(16), ui.dp(15))
        }
        add(ui.text(name, 14, ui.ink, true).apply { labelFor = field.id }, 18)
        add(field, 6)
        return field
    }

    private fun share() {
        val one = photo
        val text = shared
        val url = Transfer.extractUrl(text)
        title(
            when {
                one != null -> tr("사진 보내기", "Send photo")
                text != null -> if (url != null) tr("링크 보내기", "Send link") else tr("글 보내기", "Send text")
                else -> tr("파일 ${files.size}개 보내기", "Send ${files.size} file${if (files.size == 1) "" else "s"}")
            }, null, ui.iconButton("close", tr("닫기", "Close"), ui.ink, ::finish)
        )
        when {
            one != null -> {
                thumbnails(listOf(one))
                add(ui.button(tr("클립보드로 보내기", "Send to clipboard"), "up", true) { transfer("put", null) }, 16)
                add(ui.text(tr("모든 기기에서 바로 붙여넣을 수 있습니다. 촬영 위치 등 사진 정보는 지웁니다.", "Ready to paste on every device. The location and other photo details are removed."), 14, ui.muted), 8)
                targets()
                add(ui.button(tr("원본 파일로 보내기", "Send original file"), "file", false) { sendFiles(listOf(one), true) }, 16)
                add(ui.text(tr("다운로드 폴더에 저장됩니다. 촬영 위치도 함께 전달됩니다.", "Saved to the Downloads folder. The photo's location is included."), 14, ui.muted), 8)
            }
            text != null -> {
                add(ui.text(text, 16, ui.ink).apply {
                    maxLines = 5
                    ellipsize = android.text.TextUtils.TruncateAt.END
                    background = ui.fill(ui.soft, 14)
                    setPadding(ui.dp(16), ui.dp(14), ui.dp(16), ui.dp(14))
                }, 8)
                if (url != null) {
                    targets()
                    add(ui.button(tr("브라우저에서 열기", "Open in browser"), "open", true) { sendOpenLink(url, true) }, 16)
                }
                add(ui.button(tr("클립보드로 보내기", "Send to clipboard"), "up", url == null) { transfer("put", text) }, if (url == null) 16 else 10)
            }
            else -> {
                thumbnails(files)
                add(ui.text(tr("원본 그대로 보냅니다. 사진에는 촬영 위치가 들어 있을 수 있습니다. 파일당 최대 100 MiB입니다.", "Sends the originals, up to 100 MiB each. Photos may include their location."), 14, ui.muted), 12)
                targets()
                add(ui.button(tr("보내기", "Send"), "up", true) { sendFiles(files, true) }, 20)
            }
        }
        progressRow()
        add(statusLine(ui.accent), 14)
    }

    private fun thumbnails(uris: List<Uri>) {
        val row = ui.row()
        uris.take(3).forEach { uri ->
            val view = ImageView(this).apply {
                scaleType = ImageView.ScaleType.CENTER_CROP
                background = ui.fill(ui.soft, 14)
                clipToOutline = true
                contentDescription = tr("보낼 항목", "Item to send")
            }
            row.addView(view, LinearLayout.LayoutParams(ui.dp(104), ui.dp(104)).apply { marginEnd = ui.dp(8) })
            view.setImageDrawable(null)
            Thread {
                val bitmap = try {
                    contentResolver.loadThumbnail(uri, Size(320, 320), null)
                } catch (_: Exception) {
                    null
                }
                runOnUiThread {
                    if (bitmap != null) view.setImageBitmap(bitmap) else {
                        view.setImageDrawable(ui.icon("file", ui.accent).drawable)
                        view.scaleType = ImageView.ScaleType.CENTER
                    }
                }
            }.start()
        }
        add(row, 8)
    }

    private fun targets() {
        add(ui.heading(tr("받을 기기", "Send to"), 17, ui.ink), 20)
        val choices = listOf(Transfer.DeviceEntry("", tr("모든 기기", "All devices"))) + devices
        for (d in choices) {
            val on = d.id == targetId
            add(ui.row().apply {
                minimumHeight = ui.dp(56)
                background = ui.ripple(ui.fill(ui.ground, 14, if (on) ui.accent else ui.line), 14)
                setPadding(ui.dp(12), 0, ui.dp(16), 0)
                addView(RadioButton(this@MainActivity).apply {
                    isChecked = on
                    isClickable = false
                    text = d.name
                    textSize = 15f
                    setTextColor(ui.ink)
                    setPadding(ui.dp(8), 0, 0, 0)
                })
                setOnClickListener { targetId = d.id; render() }
            }, 8)
        }
    }

    // endregion

    // region Actions

    private fun targetName(): String = devices.firstOrNull { it.id == targetId }?.name?.substringAfterLast(" · ") ?: tr("모든 기기", "All devices")

    private fun chooseTarget() {
        val choices = listOf(Transfer.DeviceEntry("", tr("모든 기기", "All devices"))) + devices
        AlertDialog.Builder(this)
            .setTitle(tr("파일과 링크 받을 기기", "Send files and links to"))
            .setSingleChoiceItems(choices.map { it.name }.toTypedArray(), choices.indexOfFirst { it.id == targetId }) { dialog, which ->
                targetId = choices[which].id
                dialog.dismiss()
                render()
            }
            .show()
    }

    private fun setAuto(send: Boolean, receive: Boolean) {
        val next = AutoPolicy.mode(send, receive)
        if (ClipboardService.mode(this) != AutoPolicy.OFF || next == AutoPolicy.OFF) return setMode(next)
        AlertDialog.Builder(this)
            .setTitle(tr("자동 공유를 켤까요?", "Turn on automatic sharing?"))
            .setMessage(
                tr("접근성 서비스가 복사 버튼과 복사 알림 문구를 확인합니다. 복사할 때 짧은 창이 나타나며, 복사한 내용은 등록한 허브를 거쳐 연결된 내 기기에 전달됩니다.\n\n", "The accessibility service looks for copy buttons and “copied” messages. A small window appears briefly when you copy, and what you copied goes through your hub to your connected devices.\n\n") +
                    tr("비밀번호 등 민감한 내용도 포함될 수 있습니다. 자동 받기를 켜면 다른 기기에서 보낸 글·이미지·링크·파일을 이 휴대폰에서 받습니다. 언제든지 끌 수 있습니다.", "This can include passwords and other sensitive content. With Auto receive on, this phone receives text, images, links and files from your other devices. You can turn it off at any time.")
            )
            .setNegativeButton(tr("취소", "Cancel")) { _, _ -> render() }
            .setOnCancelListener { render() }
            .setPositiveButton(tr("켜기", "Turn on")) { _, _ -> setMode(next) }
            .show()
    }

    private fun setMode(mode: Int) {
        statusText = ""
        ClipboardService.setMode(this, mode)
        if (mode != AutoPolicy.OFF && Build.VERSION.SDK_INT >= 33 &&
            checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 41)
        render()
    }

    private fun openAccessibility() {
        try {
            startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))
        } catch (_: ActivityNotFoundException) {
            say(tr("설정 → 접근성에서 ClipBridge를 켜세요.", "Turn on ClipBridge in Settings → Accessibility."))
        }
    }

    private fun openAppInfo() {
        try {
            startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:$packageName")))
        } catch (_: ActivityNotFoundException) {
            say(tr("설정 → 애플리케이션 → ClipBridge를 여세요.", "Open Settings → Apps → ClipBridge."))
        }
    }

    private fun addTiles() {
        if (Build.VERSION.SDK_INT < 33) return
        val bar = getSystemService(StatusBarManager::class.java)
        fun request(service: Class<*>, name: String, icon: String, then: () -> Unit) = bar.requestAddTileService(
            ComponentName(this, service), name,
            Icon.createWithResource(this, resources.getIdentifier(icon, "drawable", packageName)), mainExecutor
        ) { then() }
        request(SendTile::class.java, tr("복사본 보내기", "Send clipboard"), "send") {
            request(ReceiveTile::class.java, tr("복사본 받기", "Receive clipboard"), "receive") {}
        }
    }

    private fun confirmUnpair() {
        AlertDialog.Builder(this)
            .setTitle(tr("허브 연결을 삭제할까요?", "Disconnect from the hub?"))
            .setMessage(tr("다시 사용하려면 새 연결 코드가 필요합니다.", "You'll need a new connection code to use it again."))
            .setNegativeButton(tr("취소", "Cancel"), null)
            .setPositiveButton(tr("삭제", "Disconnect")) { _, _ ->
                ClipboardService.setMode(this, AutoPolicy.OFF)
                Transfer.disconnect(this)
                intent.data = null
                history = emptyList()
                devices = emptyList()
                targetId = ""
                online = null
                statusText = ""
                open(Page.HOME)
            }
            .show()
    }

    private fun confirmClear() {
        AlertDialog.Builder(this)
            .setTitle(tr("최근 공유를 비울까요?", "Clear recent items?"))
            .setMessage(tr("모든 기기의 공유 기록과 허브에 보관 중인 파일이 지워집니다.", "This clears the history on every device and the files held by the hub."))
            .setNegativeButton(tr("취소", "Cancel"), null)
            .setPositiveButton(tr("비우기", "Clear")) { _, _ -> loadHistory(true) }
            .show()
    }

    private fun checkUpdate(quiet: Boolean) {
        if (!quiet) say(tr("업데이트 확인 중…", "Checking for updates…"))
        Update.check(this) { ok, found ->
            if (isDestroyed || isFinishing) return@check
            if (ok) lastCheck = System.currentTimeMillis()
            update = found
            if (!quiet) statusText = when {
                found != null -> tr("새 버전 ${found.version}을 설치할 수 있습니다.", "Version ${found.version} is ready to install.")
                ok -> tr("최신 버전입니다.", "You have the latest version.")
                else -> tr("업데이트를 확인하지 못했습니다. 인터넷 연결을 확인하세요.", "Couldn't check for updates. Check your internet connection.")
            }
            if (page == Page.SETTINGS) render()
        }
    }

    private fun sayAlive(message: String) {
        if (!isDestroyed && !isFinishing) say(message)
    }

    private fun loadHistory(clear: Boolean) {
        if (Transfer.host(this).isEmpty()) return
        Transfer.history(this, clear) { ok, items, devs, msg ->
            if (isDestroyed || isFinishing) return@history
            val before = listOf(online, history.map { it.id }, devices.map { it.id + it.name })
            // A refused request also has a message; only an unreachable hub changes the headline.
            if (ok || msg.isEmpty()) {
                if (online == false && ok) statusText = ""
                online = ok
            }
            if (ok) {
                if (!clear) devices = devs
                history = items
                if (devices.none { it.id == targetId }) targetId = ""
            } else if (online != false) say(msg)
            if (clear && ok) say(msg)
            if (before != listOf(online, history.map { it.id }, devices.map { it.id + it.name })) render()
        }
    }

    private fun begin(message: String): Boolean {
        if (busy) return false
        busy = true
        say(message)
        return true
    }

    private fun done(ok: Boolean, message: String, close: Boolean) {
        busy = false
        if (isDestroyed || isFinishing) return
        if (ok && close) {
            Toast.makeText(this, message, Toast.LENGTH_SHORT).show()
            finish()
            return
        }
        say(message)
        if (ok) loadHistory(false)
    }

    private fun sendOpenLink(url: String, close: Boolean) {
        if (!begin(tr("링크 보내는 중…", "Sending link…"))) return
        Transfer.openRemoteLink(this, url, targetId) { ok, msg -> done(ok, msg, close) }
    }

    @Suppress("DEPRECATION")
    private fun pickFiles() {
        try {
            startActivityForResult(
                Intent(Intent.ACTION_OPEN_DOCUMENT)
                    .addCategory(Intent.CATEGORY_OPENABLE)
                    .setType("*/*")
                    .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true),
                PICK_FILES
            )
        } catch (_: ActivityNotFoundException) {
            say(tr("파일 선택 앱을 열 수 없습니다. 파일의 공유 메뉴를 이용하세요.", "Can't open the file picker. Use the file's Share menu."))
        }
    }

    @Suppress("DEPRECATION")
    override fun onActivityResult(request: Int, result: Int, data: Intent?) {
        super.onActivityResult(request, result, data)
        if (request != PICK_FILES || result != RESULT_OK || data == null) return
        val clip = data.clipData
        val picked = if (clip != null) (0 until clip.itemCount).mapNotNull { clip.getItemAt(it).uri } else listOfNotNull(data.data)
        if (picked.isNotEmpty()) sendFiles(picked, false)
    }

    private fun sendFiles(uris: List<Uri>, close: Boolean) {
        if (!begin(tr("파일 준비 중…", "Preparing files…"))) return
        Transfer.sendFiles(this, uris, targetId, ::sayAlive) { ok, msg -> done(ok, msg, close) }
    }

    private fun receiveFile(id: String) {
        if (!begin(tr("파일 받는 중…", "Receiving file…"))) return
        Transfer.receiveFile(this, id) { ok, msg -> done(ok, msg, false) }
    }

    private fun transfer(op: String, text: String?, itemId: String? = null, ip: String = "", code: String = "") {
        if (!begin(tr("허브에 연결 중…", "Contacting the hub…"))) return
        Transfer.run(this, op, ip, code, text, if (op == "put") photo else null, itemId) { ok, msg ->
            done(ok, msg, op == "put" && (text != null || photo != null))
            if (ok && op == "pair" && !isDestroyed) {
                intent.data = null
                statusText = ""
                render()
            }
        }
    }

    // endregion

    companion object {
        private const val PICK_FILES = 42
        private val KINDS = setOf("text", "link", "image", "file")
        private var lastCheck = 0L
    }
}
