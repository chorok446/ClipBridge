package kr.clipbridge

import android.app.Activity
import android.app.AlertDialog
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.SharedPreferences
import android.content.pm.PackageManager
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.view.WindowManager
import android.widget.Button
import android.widget.CheckBox
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlin.math.roundToInt

class MainActivity : Activity() {
    private lateinit var layout: LinearLayout
    private var ip: EditText? = null
    private var code: EditText? = null
    private lateinit var status: TextView
    private val controls = ArrayList<Button>()
    private var shared: String? = null
    private var photo: Uri? = null
    private var files: List<Uri> = emptyList()
    private var autoState: TextView? = null
    private var configure: Button? = null
    private var stop: Button? = null
    private var restricted: List<View> = emptyList()
    private var targetBtn: Button? = null
    private var updateBtn: Button? = null
    private var update: Update.Release? = null
    private var historyList: LinearLayout? = null
    private var devices: List<Transfer.DeviceEntry> = emptyList()
    private var targetDeviceId = ""
    private var targetDeviceLabel = "연결된 모든 기기"
    private val observer = SharedPreferences.OnSharedPreferenceChangeListener { _, _ -> refreshMode() }
    private val refresh = Runnable { refreshMode() }

    override fun onResume() {
        super.onResume()
        Transfer.settings(this).registerOnSharedPreferenceChangeListener(observer)
        refreshMode()
        loadHistory(false)
        layout.postDelayed(refresh, 800)
        if (update == null && System.currentTimeMillis() - lastCheck > 3_600_000) checkUpdate(true)
    }

    override fun onPause() {
        layout.removeCallbacks(refresh)
        Transfer.settings(this).unregisterOnSharedPreferenceChangeListener(observer)
        super.onPause()
    }

    private fun refreshMode() {
        val stateView = autoState ?: return
        val mode = ClipboardService.mode(this)
        val ready = ClipboardService.connected() || ClipboardService.authorized(this)
        stateView.text = when {
            mode == AutoPolicy.OFF -> "현재 수동 공유 중입니다."
            !ready -> "접근성 설정에서 ClipBridge 서비스를 켜 주세요."
            mode == AutoPolicy.BOTH -> "양방향 자동 공유 사용 중"
            else -> "휴대폰에서 자동 보내기 사용 중"
        }
        configure?.text = when {
            mode == AutoPolicy.OFF -> "자동 공유 설정"
            !ready -> "접근성 설정 열기"
            else -> "공유 방식 변경"
        }
        stop?.visibility = if (mode == AutoPolicy.OFF) View.GONE else View.VISIBLE
        // Android 13+ blocks accessibility for apps installed from an APK file.
        val blocked = Build.VERSION.SDK_INT >= 33 && mode != AutoPolicy.OFF && !ready
        restricted.forEach { it.visibility = if (blocked) View.VISIBLE else View.GONE }
    }

    private fun checkUpdate(quiet: Boolean) {
        if (!quiet) status.text = "업데이트 확인 중…"
        Update.check(this) { ok, found ->
            if (isDestroyed || isFinishing) return@check
            if (ok) lastCheck = System.currentTimeMillis()
            update = found
            showUpdate()
            if (!quiet) status.text = when {
                found != null -> "새 버전 ${found.version}을 설치할 수 있습니다."
                ok -> "최신 버전입니다."
                else -> "업데이트를 확인하지 못했습니다. 인터넷 연결을 확인하세요."
            }
        }
    }

    private fun showUpdate() {
        updateBtn?.text = update?.let { "새 버전 ${it.version} 설치" } ?: "업데이트 확인 · 현재 ${Update.current(this)}"
    }

    private fun chooseTargetDevice() {
        val labels = ArrayList<String>()
        val ids = ArrayList<String>()
        labels.add("연결된 모든 기기")
        ids.add("")
        for (d in devices) {
            labels.add(d.name)
            ids.add(d.id)
        }
        AlertDialog.Builder(this)
            .setTitle("전송 대상 기기 선택")
            .setItems(labels.toTypedArray()) { _, which ->
                targetDeviceId = ids[which]
                targetDeviceLabel = labels[which]
                targetBtn?.text = "전송 대상: $targetDeviceLabel ▾"
            }
            .show()
    }

    private fun chooseMode() {
        if (ClipboardService.mode(this) != AutoPolicy.OFF && !ClipboardService.connected()) {
            openAccessibility()
            return
        }
        AlertDialog.Builder(this)
            .setTitle("자동으로 공유할까요?")
            .setMessage(
                "접근성 서비스가 복사 버튼과 복사 알림 문구를 확인합니다. 복사할 때 짧은 창이 나타나며, 클립보드의 텍스트와 선택한 경우 이미지가 등록한 허브를 통해 연결된 내 기기에 전달됩니다.\n\n" +
                    "비밀번호 등 민감한 내용도 포함될 수 있습니다. 양방향 모드에서는 컴퓨터에서 보낸 텍스트·이미지·링크·파일이 이 휴대폰에서 수신됩니다. 앱 또는 알림에서 언제든지 중지할 수 있습니다."
            )
            .setNegativeButton("취소", null)
            .setNeutralButton("보내기만") { _, _ -> enableAuto(AutoPolicy.SEND) }
            .setPositiveButton("양방향") { _, _ -> enableAuto(AutoPolicy.BOTH) }
            .show()
    }

    private fun enableAuto(mode: Int) {
        ClipboardService.setMode(this, mode)
        if (Build.VERSION.SDK_INT >= 33 &&
            checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(android.Manifest.permission.POST_NOTIFICATIONS), 41)
        } else {
            openAccessibility()
        }
    }

    override fun onRequestPermissionsResult(request: Int, permissions: Array<out String>, results: IntArray) {
        super.onRequestPermissionsResult(request, permissions, results)
        if (request == 41 && ClipboardService.mode(this) != AutoPolicy.OFF) openAccessibility()
    }

    private fun openAccessibility() {
        if (!ClipboardService.connected()) {
            try {
                startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))
            } catch (_: ActivityNotFoundException) {
                status.text = "설정 → 접근성에서 ClipBridge를 켜세요."
            }
        }
        refreshMode()
    }

    private fun addAutoControls() {
        label("자동 공유", 21, INK, 24)
        autoState = label("", 15, GREEN, 8)
        val images = CheckBox(this).apply {
            text = "복사한 사진과 스크린샷도 자동 전송"
            textSize = 15f
            setTextColor(INK)
            isChecked = Transfer.settings(this@MainActivity).getBoolean(ClipImage.AUTO, false)
            setOnCheckedChangeListener { _, checked ->
                Transfer.settings(this@MainActivity).edit().putBoolean(ClipImage.AUTO, checked).apply()
            }
        }
        add(images, 8)
        configure = button("자동 공유 설정", true, ::chooseMode)
        restricted = listOf(
            label(
                "접근성 액세스가 거부되면, 거부 메시지를 닫고 앱 정보에서 오른쪽 위 ⋮ → ‘제한된 설정 허용’을 누른 뒤 접근성을 다시 켜세요.",
                14, MUTED, 12
            ),
            button("앱 정보 열기", false) {
                try {
                    startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:$packageName")))
                } catch (_: ActivityNotFoundException) {
                    status.text = "설정 → 애플리케이션 → ClipBridge를 여세요."
                }
            }
        )
        stop = button("자동 공유 중지", false) {
            ClipboardService.setMode(this, AutoPolicy.OFF)
            status.text = "자동 공유를 중지했습니다."
        }
        refreshMode()
    }

    private fun dp(n: Int): Int = (resources.displayMetrics.density * n).roundToInt()

    private fun <T : View> add(v: T, gap: Int): T {
        val p = LinearLayout.LayoutParams(
            LinearLayout.LayoutParams.MATCH_PARENT,
            LinearLayout.LayoutParams.WRAP_CONTENT
        ).apply {
            topMargin = dp(gap)
        }
        layout.addView(v, p)
        return v
    }

    private fun label(s: String, size: Int, color: Int, gap: Int): TextView =
        add(
            TextView(this).apply {
                text = s
                textSize = size.toFloat()
                setTextColor(color)
                setLineSpacing(dp(3).toFloat(), 1f)
                if (size > 20) typeface = Typeface.DEFAULT_BOLD
            },
            gap
        )

    private fun bg(color: Int): GradientDrawable =
        GradientDrawable().apply {
            setColor(color)
            cornerRadius = dp(14).toFloat()
        }

    private fun button(title: String, main: Boolean, task: () -> Unit): Button =
        add(
            Button(this).apply {
                text = title
                textSize = 16f
                isAllCaps = false
                minHeight = dp(56)
                setTextColor(if (main) Color.WHITE else GREEN)
                background = bg(if (main) GREEN else 0xffdfeeea.toInt())
                setOnClickListener { task() }
                controls.add(this)
            },
            12
        )

    private fun input(hintText: String, value: String?): EditText =
        add(
            EditText(this).apply {
                setSingleLine()
                hint = hintText
                setText(value ?: "")
                inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                textSize = 16f
                setTextColor(INK)
                background = bg(Color.WHITE)
                setPadding(dp(14), dp(16), dp(14), dp(16))
            },
            12
        )

    @Suppress("DEPRECATION")
    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        val scroll = ScrollView(this).apply {
            setOnApplyWindowInsetsListener { v, insets ->
                v.setPadding(
                    insets.systemWindowInsetLeft,
                    insets.systemWindowInsetTop,
                    insets.systemWindowInsetRight,
                    insets.systemWindowInsetBottom
                )
                insets
            }
        }
        layout = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(24), dp(24), dp(24), dp(28))
        }
        scroll.addView(layout)
        setContentView(scroll)
        val i = intent
        if (Intent.ACTION_SEND == i.action) {
            val s = i.getCharSequenceExtra(Intent.EXTRA_TEXT)
            val stream = i.getParcelableExtra<Uri>(Intent.EXTRA_STREAM)
            if (i.type?.startsWith("image/") == true) {
                if (stream != null && stream.scheme == "content") photo = stream
                if (photo == null) photo = ClipImage.fromClip(i.clipData)
                if (photo == null) {
                    Toast.makeText(this, ClipImage.unavailable(), Toast.LENGTH_LONG).show()
                    finish()
                    return
                }
            } else if (stream != null) {
                files = listOf(stream)
            } else if (s != null) {
                shared = s.toString()
            }
        } else if (Intent.ACTION_SEND_MULTIPLE == i.action) {
            files = i.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM)?.filterNotNull() ?: emptyList()
        }
        render("")
    }

    private fun render(message: String) {
        layout.removeAllViews()
        controls.clear()
        autoState = null
        targetBtn = null
        updateBtn = null
        historyList = null
        label("ClipBridge", 18, GREEN, 0).typeface = Typeface.DEFAULT_BOLD
        if (Transfer.host(this).isEmpty()) {
            label("Mac 허브 연결", 28, INK, 26)
            label("Mac의 ‘기기 추가’에서 표시되는 IP와 일회용 연결 코드를 입력하세요.", 15, MUTED, 10)
            val uri = intent.data
            val link = uri != null && uri.scheme == "clipbridge" && uri.host == "join"
            ip = input("허브 IP  ·  192.168.0.10", if (link) uri?.getQueryParameter("host") else "")
            code = input("연결 코드", if (link) uri?.getQueryParameter("code") else "")
            button("이 허브에 연결", true) { transfer("pair", null) }
            label("직접 발급한 코드만 사용하세요. 코드는 한 번만 사용할 수 있고 2분 뒤 만료됩니다.", 14, MUTED, 18)
        } else {
            label("클립보드 · 링크 공유", 28, INK, 26)
            label("등록한 허브    ${Transfer.host(this)}", 15, MUTED, 10)
            when {
                photo != null -> {
                    label("선택한 사진 한 장을 연결된 기기의 클립보드로 보냅니다.", 16, INK, 24)
                    button("이미지 보내기", true) { transfer("put", null) }
                    label("원본 파일은 다운로드 폴더로 보냅니다. 촬영 위치 등 사진 정보도 함께 전달됩니다.", 14, MUTED, 22)
                    targetBtn = button("전송 대상: $targetDeviceLabel ▾", false, ::chooseTargetDevice)
                    button("원본 파일로 보내기", false) { sendFiles(listOf(photo!!), true) }
                    button("취소", false, ::finish)
                }
                files.isNotEmpty() -> {
                    label("선택한 파일 ${files.size}개를 보냅니다. 파일당 최대 100 MiB입니다.", 16, INK, 24)
                    targetBtn = button("전송 대상: $targetDeviceLabel ▾", false, ::chooseTargetDevice)
                    button("파일 보내기", true) { sendFiles(files, true) }
                    button("취소", false, ::finish)
                }
                shared != null -> {
                    val detectedUrl = Transfer.extractUrl(shared)
                    label(if (detectedUrl != null) "공유 메뉴에서 받은 링크" else "공유 메뉴에서 받은 텍스트", 16, GREEN, 24)
                    label(shared!!, 16, INK, 8).maxLines = 4
                    if (detectedUrl != null) {
                        targetBtn = button("전송 대상: $targetDeviceLabel ▾", false, ::chooseTargetDevice)
                        button("↗   컴퓨터 브라우저에서 바로 열기", true) { sendOpenLink(detectedUrl, true) }
                        button("클립보드로만 텍스트 보내기", false) { transfer("put", shared) }
                    } else {
                        button("이 텍스트 보내기", true) { transfer("put", shared) }
                    }
                    button("취소", false, ::finish)
                }
                else -> {
                    addAutoControls()
                    label("수동 공유 · 링크 · 파일", 21, INK, 22)
                    targetBtn = button("전송 대상: $targetDeviceLabel ▾", false, ::chooseTargetDevice)
                    button("↑   현재 복사본 보내기", false) { transfer("put", null) }
                    button("↓   최근 항목 받기", false) { transfer("get", null) }
                    button("↗   복사한 링크 원격 브라우저에서 열기", false) { sendOpenLink(null, false) }
                    button("＋   파일 보내기", false, ::pickFiles)
                    addHistorySection()
                    label("빠른 설정에서 바로 쓰기", 21, INK, 32)
                    label("빠른 설정 편집에서 ‘복사본 보내기’와 ‘복사본 받기’를 추가하세요. 앱을 열지 않고도 한 번에 전송할 수 있어요.", 15, MUTED, 10)
                    updateBtn = button("", false) {
                        val found = update
                        if (found == null) checkUpdate(false) else Update.install(this, found) {
                            if (!isDestroyed && !isFinishing) status.text = it
                        }
                    }
                    showUpdate()
                    button("이 기기 연결 삭제", false) {
                        AlertDialog.Builder(this)
                            .setTitle("허브 연결을 삭제할까요?")
                            .setMessage("다시 사용하려면 새 연결 코드가 필요합니다.")
                            .setNegativeButton("취소", null)
                            .setPositiveButton("삭제") { _, _ ->
                                ClipboardService.setMode(this, AutoPolicy.OFF)
                                Transfer.settings(this).edit().clear().apply()
                                intent.data = null
                                render("")
                            }
                            .show()
                    }
                }
            }
        }
        status = label(message, 15, GREEN, 20).apply {
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        }
    }

    private fun sendOpenLink(explicitText: String?, closeAfter: Boolean) {
        controls.forEach { it.isEnabled = false }
        status.text = "원격 브라우저로 링크 전송 중…"
        Transfer.openRemoteLink(this, explicitText, targetDeviceId) { ok, msg ->
            if (isDestroyed || isFinishing) return@openRemoteLink
            controls.forEach { it.isEnabled = true }
            if (ok && closeAfter) {
                Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
                finish()
            } else {
                status.text = msg
                status.setTextColor(if (ok) GREEN else 0xffa63429.toInt())
                if (ok) loadHistory(false)
            }
        }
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
            status.text = "파일 선택 앱을 열 수 없습니다. 파일의 공유 메뉴를 이용하세요."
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

    private fun sendFiles(uris: List<Uri>, closeAfter: Boolean) {
        controls.forEach { it.isEnabled = false }
        status.text = "파일 전송 준비 중…"
        Transfer.sendFiles(this, uris, targetDeviceId, { status.text = it }) { ok, msg -> fileDone(ok, msg, ok && closeAfter) }
    }

    private fun receiveFile(id: String) {
        controls.forEach { it.isEnabled = false }
        status.text = "파일 받는 중…"
        Transfer.receiveFile(this, id) { ok, msg -> fileDone(ok, msg, false) }
    }

    private fun fileDone(ok: Boolean, msg: String, close: Boolean) {
        if (isDestroyed || isFinishing) return
        controls.forEach { it.isEnabled = true }
        if (close) {
            Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
            finish()
            return
        }
        status.text = msg
        status.setTextColor(if (ok) GREEN else 0xffa63429.toInt())
        if (ok) loadHistory(false)
    }

    private fun addHistorySection() {
        label("최근 공유 기록", 21, INK, 26)
        label("항목을 누르면 클립보드로 복사하고 파일은 다운로드 폴더에 저장합니다. 링크는 길게 누르면 대상 기기 브라우저에서 바로 엽니다.", 14, MUTED, 6)
        val row = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        val reloadBtn = Button(this).apply {
            text = "새로고침"
            textSize = 14f
            isAllCaps = false
            setTextColor(GREEN)
            background = bg(0xffdfeeea.toInt())
            setOnClickListener { loadHistory(false) }
            controls.add(this)
        }
        val clearBtn = Button(this).apply {
            text = "기록 비우기"
            textSize = 14f
            isAllCaps = false
            setTextColor(0xffa63429.toInt())
            background = bg(0xfff4e3e1.toInt())
            setOnClickListener { loadHistory(true) }
            controls.add(this)
        }
        val lp1 = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f).apply { rightMargin = dp(8) }
        val lp2 = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f)
        row.addView(reloadBtn, lp1)
        row.addView(clearBtn, lp2)
        add(row, 10)
        historyList = add(LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }, 8)
    }

    private fun loadHistory(clear: Boolean) {
        if (Transfer.host(this).isEmpty()) return
        val container = historyList
        Transfer.history(this, clear) { ok, items, devs, msg ->
            if (isDestroyed || isFinishing) return@history
            if (ok) {
                devices = devs
                if (targetDeviceId.isNotEmpty() && devs.none { it.id == targetDeviceId }) {
                    targetDeviceId = ""
                    targetDeviceLabel = "연결된 모든 기기"
                } else if (targetDeviceId.isNotEmpty()) {
                    targetDeviceLabel = devs.firstOrNull { it.id == targetDeviceId }?.name ?: targetDeviceLabel
                }
                targetBtn?.text = "전송 대상: $targetDeviceLabel ▾"
            }
            if (msg.isNotEmpty()) {
                status.text = msg
                status.setTextColor(if (ok) GREEN else 0xffa63429.toInt())
            }
            if (!ok || container == null || historyList !== container) return@history
            container.removeAllViews()
            if (items.isEmpty()) {
                val empty = TextView(this).apply {
                    text = "저장된 최근 기록이 없습니다."
                    textSize = 14f
                    setTextColor(MUTED)
                    setPadding(dp(4), dp(6), dp(4), dp(6))
                }
                container.addView(empty)
                return@history
            }
            val fmt = SimpleDateFormat("HH:mm", Locale.getDefault())
            for (item in items) {
                val tag = when (item.kind) {
                    "link" -> "[링크]"
                    "image" -> "[이미지]"
                    "file" -> "[파일]"
                    else -> "[텍스트]"
                }
                val stamp = if (item.at > 0) fmt.format(Date(item.at * 1000L)) else ""
                val itemBtn = Button(this).apply {
                    text = "$stamp  $tag ${item.preview}"
                    textSize = 14f
                    isAllCaps = false
                    isSingleLine = true
                    gravity = Gravity.START or Gravity.CENTER_VERTICAL
                    setPadding(dp(14), dp(10), dp(14), dp(10))
                    setTextColor(INK)
                    background = bg(Color.WHITE)
                    setOnClickListener { if (item.kind == "file") receiveFile(item.id) else transfer("get", null, item.id) }
                    if (item.url.isNotEmpty()) {
                        setOnLongClickListener {
                            sendOpenLink(item.url, false)
                            true
                        }
                    }
                }
                val p = LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT,
                    LinearLayout.LayoutParams.WRAP_CONTENT
                ).apply { topMargin = dp(6) }
                container.addView(itemBtn, p)
            }
        }
    }

    private fun transfer(op: String, text: String?, itemId: String? = null) {
        val pairing = op == "pair"
        controls.forEach { it.isEnabled = false }
        status.text = "허브에 연결 중…"
        Transfer.run(
            this,
            op,
            if (pairing) ip?.text?.toString() ?: "" else "",
            if (pairing) code?.text?.toString() ?: "" else "",
            text,
            if (op == "put") photo else null,
            itemId
        ) { ok, msg ->
            if (isDestroyed || isFinishing) return@run
            controls.forEach { it.isEnabled = true }
            if (ok && pairing) {
                intent.data = null
                render(msg)
                loadHistory(false)
            } else if (ok && (text != null || photo != null)) {
                Toast.makeText(this, msg, Toast.LENGTH_SHORT).show()
                finish()
            } else {
                status.text = msg
                status.setTextColor(if (ok) GREEN else 0xffa63429.toInt())
                if (ok && op == "put") loadHistory(false)
            }
        }
    }

    companion object {
        private const val PICK_FILES = 42
        private var lastCheck = 0L
        private const val GREEN = 0xff006958.toInt()
        private const val INK = 0xff172f32.toInt()
        private const val MUTED = 0xff486064.toInt()
    }
}
