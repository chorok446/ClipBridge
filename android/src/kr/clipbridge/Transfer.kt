package kr.clipbridge

import android.app.Activity
import android.content.ClipboardManager
import android.content.Context
import android.content.SharedPreferences
import android.net.Uri
import android.os.Build
import java.io.IOException
import java.util.Locale
import java.util.concurrent.Executors
import javax.net.ssl.SSLHandshakeException
import org.json.JSONObject

internal object Transfer {
    private val IO = Executors.newSingleThreadExecutor()
    private val KEY_PATTERN = Regex("[A-Z2-7]{16}[0-9]{6}")
    private val TRIM_PUNCT = charArrayOf('.', ',', ';', ')', '\'', '>', '"', ']', '(', '<', '[')

    /** Network calls of the current hub connection. Replaced when it is deleted. */
    @Volatile
    private var calls = Wire.Calls()

    /** Deletes the connection and stops everything still being sent over it. */
    fun disconnect(c: Context) {
        val old = calls
        calls = Wire.Calls()
        settings(c).edit().clear().apply()
        old.cancel()
    }

    private fun disconnected() = tr("연결을 삭제해 중단했습니다.", "Stopped because the connection was deleted.")

    private fun cancelled() = tr("전송을 취소했습니다.", "Canceled.")

    fun settings(c: Context): SharedPreferences =
        c.getSharedPreferences("peer", Context.MODE_PRIVATE)

    fun host(c: Context): String =
        settings(c).getString("host", "") ?: ""

    fun deviceName(): String {
        val mfg = (Build.MANUFACTURER ?: "").trim()
        val model = (Build.MODEL ?: "Android").trim()
        val combined = if (model.startsWith(mfg, ignoreCase = true)) model else "$mfg $model"
        return combined.trim().take(36).ifEmpty { "Galaxy" }
    }

    fun extractUrl(raw: String?): String? {
        if (raw.isNullOrBlank()) return null
        for (part in raw.trim().split(Regex("\\s+"))) {
            val clean = part.trim(*TRIM_PUNCT)
            if (clean.length in 8..4096) {
                val uri = Uri.parse(clean)
                val scheme = uri.scheme?.lowercase(Locale.ROOT)
                if ((scheme == "http" || scheme == "https") && !uri.host.isNullOrEmpty()) {
                    return clean
                }
            }
        }
        return null
    }

    fun interface Callback {
        fun done(ok: Boolean, message: String)
    }

    class DeviceEntry(val id: String, val name: String)
    class HistoryEntry(val id: String, val kind: String, val preview: String, val url: String, val at: Long, val from: String)

    fun interface HistoryCallback {
        fun done(ok: Boolean, items: List<HistoryEntry>, devices: List<DeviceEntry>, message: String)
    }

    fun upload(host: String, pin: String, token: String, calls: Wire.Calls, image: ByteArray): JSONObject {
        val req = JSONObject()
            .put("op", "putImage")
            .put("token", token)
            .put("device", deviceName()).put("lang", tr("ko", "en"))
            .put("size", image.size)
            .toString()
        return JSONObject(Wire.exchange(host, 48321, pin, false, req, false, calls, image).response)
    }

    fun history(a: Activity, clear: Boolean = false, cb: HistoryCallback) {
        val pref = settings(a)
        val address = host(a)
        val pin = pref.getString("pin", "") ?: ""
        val token = pref.getString("token", "") ?: ""
        val calls = calls
        if (address.isEmpty() || pin.isEmpty() || token.isEmpty()) {
            cb.done(false, emptyList(), emptyList(), tr("허브 연결 정보를 확인하세요.", "Check the hub connection."))
            return
        }
        IO.execute {
            try {
                val req = JSONObject()
                    .put("op", if (clear) "clearHistory" else "history")
                    .put("token", token)
                    .put("device", deviceName()).put("lang", tr("ko", "en"))
                val r = Wire.exchange(address, 48321, pin, false, req.toString(), calls = calls)
                val reply = JSONObject(r.response)
                if (reply.has("error")) {
                    val err = reply.getString("error")
                    a.runOnUiThread { cb.done(false, emptyList(), emptyList(), err) }
                    return@execute
                }
                val list = ArrayList<HistoryEntry>()
                val arr = reply.optJSONArray("history")
                if (arr != null) {
                    for (i in 0 until arr.length()) {
                        val obj = arr.getJSONObject(i)
                        list.add(
                            HistoryEntry(
                                obj.getString("id"),
                                obj.optString("kind", "text"),
                                obj.optString("preview", ""),
                                obj.optString("url", ""),
                                obj.optLong("at", 0L),
                                obj.optString("from", "")
                            )
                        )
                    }
                }
                val devs = ArrayList<DeviceEntry>()
                val devArr = reply.optJSONArray("devices")
                if (devArr != null) {
                    for (i in 0 until devArr.length()) {
                        val obj = devArr.getJSONObject(i)
                        devs.add(DeviceEntry(obj.getString("id"), obj.optString("name", tr("기기", "Device"))))
                    }
                }
                a.runOnUiThread {
                    if (!a.isFinishing && !a.isDestroyed && !calls.stopped) {
                        cb.done(true, list, devs, if (clear) tr("최근 공유 기록을 비웠습니다.", "Recent items cleared.") else "")
                    }
                }
            } catch (_: Exception) {
                a.runOnUiThread {
                    if (!a.isFinishing && !a.isDestroyed && !calls.stopped) {
                        cb.done(false, emptyList(), emptyList(), "") // Empty: the hub did not answer.
                    }
                }
            }
        }
    }

    fun sendFiles(a: Activity, uris: List<Uri>, target: String, progress: (String) -> Unit, cb: Callback) {
        val pref = settings(a)
        val address = host(a)
        val pin = pref.getString("pin", "") ?: ""
        val token = pref.getString("token", "") ?: ""
        val calls = calls
        val moving = Moving.begin(true, uris.size, calls)
        IO.execute {
            var sent = 0
            try {
                for (uri in uris) {
                    moving.next()
                    a.runOnUiThread { progress(tr("파일 전송 중… (${sent + 1}/${uris.size})", "Sending files… (${sent + 1}/${uris.size})")) }
                    ClipFile.send(a, address, pin, token, uri, target, moving)
                    sent++
                }
                a.runOnUiThread { cb.done(true, tr("파일 ${uris.size}개를 보냈습니다. 허브에서 10분간 받을 수 있어요.", "Sent ${uris.size} file${if (uris.size == 1) "" else "s"}. Available on the hub for 10 minutes.")) }
            } catch (e: Exception) {
                val reason = if (moving.cancelled) cancelled() else if (calls.stopped) disconnected() else if (e is ClipFile.Rejected) e.message else tr("네트워크와 허브를 확인하세요.", "Check the network and hub.")
                a.runOnUiThread { cb.done(false, tr("${uris.size}개 중 ${sent}개 전송 · $reason", "Sent $sent of ${uris.size} · $reason")) }
            } finally {
                moving.end()
            }
        }
    }

    fun receiveFile(a: Activity, itemId: String, cb: Callback) {
        val pref = settings(a)
        val address = host(a)
        val pin = pref.getString("pin", "") ?: ""
        val token = pref.getString("token", "") ?: ""
        val calls = calls
        val moving = Moving.begin(false, 1, calls)
        IO.execute {
            try {
                val name = ClipFile.receive(a, address, pin, token, itemId, moving)
                a.runOnUiThread { cb.done(true, tr("저장 완료 · 다운로드/ClipBridge/$name", "Saved · Download/ClipBridge/$name")) }
            } catch (e: Exception) {
                if (moving.cancelled) {
                    a.runOnUiThread { cb.done(false, cancelled()) }
                    return@execute
                }
                val reason = if (calls.stopped) disconnected() else if (e is ClipFile.Rejected) e.message else tr("저장 공간과 허브 연결을 확인하세요.", "Check your storage and the hub connection.")
                a.runOnUiThread { cb.done(false, tr("파일 받기 실패 · $reason", "Couldn't receive the file · $reason")) }
            } finally {
                moving.end()
            }
        }
    }

    fun openRemoteLink(a: Activity, explicitText: String?, target: String, cb: Callback) {
        val pref = settings(a)
        val address = host(a)
        val pin = pref.getString("pin", "") ?: ""
        val token = pref.getString("token", "") ?: ""
        val calls = calls
        if (address.isEmpty() || pin.isEmpty() || token.isEmpty()) {
            cb.done(false, tr("먼저 허브에 연결하세요.", "Connect to a hub first."))
            return
        }
        var raw = explicitText
        if (raw == null) {
            if (!a.hasWindowFocus()) {
                cb.done(false, tr("화면 잠금을 해제한 뒤 다시 시도하세요.", "Unlock the screen and try again."))
                return
            }
            val board = a.getSystemService(ClipboardManager::class.java)
            raw = board.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.text?.toString()
        }
        val url = extractUrl(raw)
        if (url == null) {
            cb.done(false, tr("먼저 http:// 또는 https:// 링크를 복사하세요.", "Copy an http:// or https:// link first."))
            return
        }
        IO.execute {
            try {
                val req = JSONObject()
                    .put("op", "openLink")
                    .put("token", token)
                    .put("device", deviceName()).put("lang", tr("ko", "en"))
                    .put("text", url)
                if (target.isNotEmpty()) req.put("target", target)
                val r = Wire.exchange(address, 48321, pin, false, req.toString(), calls = calls)
                val reply = JSONObject(r.response)
                if (reply.has("error")) {
                    val err = reply.getString("error")
                    a.runOnUiThread { cb.done(false, err) }
                    return@execute
                }
                a.runOnUiThread {
                    if (!a.isFinishing && !a.isDestroyed) {
                        cb.done(true, tr("선택한 기기의 브라우저로 링크를 열었습니다.", "Link sent to the browser."))
                    }
                }
            } catch (_: Exception) {
                a.runOnUiThread {
                    if (!a.isFinishing && !a.isDestroyed) {
                        cb.done(false, tr("링크 전송 실패 · 네트워크와 허브를 확인하세요.", "Couldn't send the link · Check the network and hub."))
                    }
                }
            }
        }
    }

    fun run(
        a: Activity,
        op: String,
        ip: String,
        code: String,
        shared: String?,
        photo: Uri? = null,
        itemId: String? = null,
        cb: Callback
    ) {
        val pairing = op == "pair"
        val pref = settings(a)
        val address = if (pairing) ip.trim() else host(a)
        val key = code.replace("-", "").replace(" ", "").trim().uppercase(Locale.ROOT)
        if (address.isEmpty()) {
            cb.done(false, tr("먼저 ClipBridge 앱에서 허브에 연결하세요.", "Connect to a hub in the ClipBridge app first."))
            return
        }
        if (pairing && !KEY_PATTERN.matches(key)) {
            cb.done(false, tr("허브에 표시된 연결 코드 22자를 입력하세요.", "Enter the 22-character code shown on the hub."))
            return
        }
        val board = a.getSystemService(ClipboardManager::class.java)
        var text = shared
        var imageUri = photo
        if (op == "put") {
            if (text == null && imageUri == null) {
                if (!a.hasWindowFocus()) {
                    cb.done(false, tr("화면 잠금을 해제한 뒤 다시 시도하세요.", "Unlock the screen and try again."))
                    return
                }
                val clip = board.primaryClip
                if (ClipText.blocked(clip)) {
                    cb.done(false, tr("민감한 항목과 방금 받은 항목은 공유하지 않습니다.", "Sensitive and just-received items aren't shared."))
                    return
                }
                imageUri = ClipImage.fromClip(clip)
                text = ClipText.plain(clip)
            }
            if (imageUri == null && (text.isNullOrEmpty() || text.contains("\u0000") || text.toByteArray(Charsets.UTF_8).size > 65536)) {
                cb.done(false, tr("텍스트 또는 이미지 한 장을 먼저 복사하세요.", "Copy some text or one image first."))
                return
            }
        }
        val image = imageUri
        val payload = text
        val pin = if (pairing) key.substring(0, 16) else (pref.getString("pin", "") ?: "")
        val token = pref.getString("token", "") ?: ""
        val calls = calls
        IO.execute {
            try {
                if (image != null) {
                    val data = try {
                        ClipImage.encode(a, image)
                    } catch (_: Throwable) {
                        a.runOnUiThread { cb.done(false, ClipImage.unavailable()) }
                        return@execute
                    }
                    val res = upload(address, pin, token, calls, data)
                    val ok = res.has("id")
                    a.runOnUiThread {
                        cb.done(ok, if (ok) tr("이미지를 보냈습니다.", "Image sent.") else tr("전송 실패 · Mac 허브를 업데이트하세요.", "Couldn't send · Update the Mac hub."))
                    }
                    return@execute
                }
                val req = JSONObject().put("op", op).put("device", deviceName()).put("lang", tr("ko", "en"))
                if (pairing) req.put("code", key.substring(16)) else req.put("token", token)
                if (op == "put") req.put("text", payload)
                if (op == "get") {
                    req.put("images", true)
                    if (!itemId.isNullOrEmpty()) req.put("itemId", itemId)
                }
                val r = Wire.exchange(address, 48321, pin, pairing, req.toString(), calls = calls)
                val reply = JSONObject(r.response)
                if (reply.has("error")) {
                    val msg = reply.getString("error")
                    a.runOnUiThread { cb.done(false, msg) }
                    return@execute
                }
                if (pairing) {
                    val auth = reply.getString("token")
                    if (auth.length != 52 || !pref.edit().putString("host", address).putString("pin", r.pin).putString("token", auth).commit()) {
                        throw IOException()
                    }
                }
                val result = if (op == "get") reply.optString("text", "") else ""
                val incomingImage = if (op == "get") r.binary else null
                a.runOnUiThread {
                    if (a.isFinishing || a.isDestroyed) return@runOnUiThread
                    if (op == "get") {
                        if (!a.hasWindowFocus()) {
                            cb.done(false, tr("다시 받기를 눌러 주세요.", "Please try receiving again."))
                            return@runOnUiThread
                        }
                        if (incomingImage != null && incomingImage.isNotEmpty()) {
                            if (!ClipProvider.writeToClipboard(a, board, incomingImage)) {
                                cb.done(false, tr("이미지를 클립보드에 저장하지 못했습니다.", "Couldn't put the image on the clipboard."))
                                return@runOnUiThread
                            }
                            cb.done(true, tr("이미지 복사 완료 · 붙여넣으세요.", "Image copied · Ready to paste."))
                            return@runOnUiThread
                        }
                        ClipText.write(board, result)
                    }
                    val doneMsg = when {
                        pairing -> tr("허브에 연결했습니다.", "Connected to the hub.")
                        op == "get" -> tr("복사 완료 · 붙여넣으세요.", "Copied · Ready to paste.")
                        else -> tr("공유 완료 · 2분간 받을 수 있어요.", "Sent · Available for 2 minutes.")
                    }
                    cb.done(true, doneMsg)
                }
            } catch (e: Exception) {
                val message = if (calls.stopped) {
                    disconnected()
                } else if (e is SSLHandshakeException) {
                    tr("허브 인증 실패 · IP와 코드를 확인하세요.", "Couldn't verify the hub · Check the IP address and code.")
                } else {
                    tr("연결 실패 · 허브 IP, Wi-Fi 또는 VPN을 확인하세요.", "Couldn't connect · Check the hub IP address, Wi-Fi or VPN.")
                }
                a.runOnUiThread { cb.done(false, message) }
            }
        }
    }
}
