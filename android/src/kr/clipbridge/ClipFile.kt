package kr.clipbridge

import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.webkit.MimeTypeMap
import java.io.File
import java.io.IOException
import java.io.InterruptedIOException
import java.util.Locale
import org.json.JSONObject

/** Streams whole files through the hub. Received files go to Download/ClipBridge without any storage permission. */
internal object ClipFile {
    const val MAX_BYTES = 100 shl 20
    private const val FOLDER = "Download/ClipBridge"

    /** A message that is safe to show to the user as is. */
    class Rejected(message: String) : IOException(message)

    private fun displayName(c: Context, uri: Uri): String {
        val name = try {
            c.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
                if (it.moveToFirst()) it.getString(0) else null
            }
        } catch (_: RuntimeException) {
            null
        }
        return (name ?: uri.lastPathSegment ?: "").take(200).ifBlank { "shared-file.bin" }
    }

    fun send(c: Context, host: String, pin: String, token: String, uri: Uri, target: String, moving: Moving) {
        if (uri.scheme != "content") throw Rejected(tr("이 앱이 공유한 파일은 읽을 수 없습니다.", "Files shared by this app can't be read."))
        // Providers may report a wrong or missing size, so copy first and announce the exact length.
        val temp = File.createTempFile("send-", null, c.cacheDir)
        try {
            val source = try {
                c.contentResolver.openInputStream(uri)
            } catch (_: SecurityException) {
                null
            } ?: throw Rejected(tr("파일을 읽지 못했습니다. 다시 선택하세요.", "Couldn't read the file. Choose it again."))
            source.use { input ->
                temp.outputStream().use { out ->
                    val buffer = ByteArray(65536)
                    var total = 0L
                    while (true) {
                        val n = input.read(buffer)
                        if (n < 0) break
                        if (moving.calls.stopped) throw InterruptedIOException()
                        total += n
                        if (total > MAX_BYTES) throw Rejected(tr("100 MiB 이하의 파일만 보낼 수 있습니다.", "Files can be up to 100 MiB."))
                        out.write(buffer, 0, n)
                    }
                    if (total == 0L) throw Rejected(tr("빈 파일은 보낼 수 없습니다.", "Empty files can't be sent."))
                }
            }
            val name = displayName(c, uri)
            moving.start(name, temp.length())
            val req = JSONObject()
                .put("op", "putFile")
                .put("token", token)
                .put("device", Transfer.deviceName()).put("lang", tr("ko", "en"))
                .put("name", name)
                .put("size", temp.length())
            if (target.isNotEmpty()) req.put("target", target)
            val reply = JSONObject(Wire.exchange(host, 48321, pin, false, req.toString(), calls = moving.calls, file = temp, moved = moving::moved).response)
            if (reply.has("error")) throw Rejected(reply.getString("error"))
            if (!reply.has("file")) throw IOException("no receipt")
        } finally {
            temp.delete()
        }
    }

    /** Returns the saved file name. An incomplete download never becomes visible. */
    fun receive(c: Context, host: String, pin: String, token: String, id: String, moving: Moving): String {
        val resolver = c.contentResolver
        val req = JSONObject()
            .put("op", "getFile")
            .put("token", token)
            .put("device", Transfer.deviceName()).put("lang", tr("ko", "en"))
            .put("itemId", id)
        var item: Uri? = null
        var saved: String? = null
        try {
            val res = Wire.exchange(host, 48321, pin, false, req.toString(), calls = moving.calls, maxBinary = MAX_BYTES) { frame, body, size ->
                val name = JSONObject(frame).getJSONObject("file").getString("name")
                moving.start(name, size.toLong())
                val mime = MimeTypeMap.getSingleton()
                    .getMimeTypeFromExtension(name.substringAfterLast('.', "").lowercase(Locale.ROOT))
                val row = ContentValues().apply {
                    put(MediaStore.MediaColumns.DISPLAY_NAME, name)
                    put(MediaStore.MediaColumns.MIME_TYPE, mime ?: "application/octet-stream")
                    put(MediaStore.MediaColumns.RELATIVE_PATH, FOLDER)
                    put(MediaStore.MediaColumns.IS_PENDING, 1)
                }
                val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, row) ?: throw IOException("insert")
                item = uri
                (resolver.openOutputStream(uri) ?: throw IOException("open")).use { Wire.copyExactly(body, it, size, moving::moved) }
                val ready = ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }
                if (resolver.update(uri, ready, null, null) != 1) throw IOException("publish")
                saved = name
            }
            val reply = JSONObject(res.response)
            if (reply.has("error")) throw Rejected(reply.getString("error"))
            return saved ?: throw IOException("no file")
        } catch (e: Exception) {
            if (saved == null) item?.let { resolver.delete(it, null, null) }
            throw e
        }
    }
}
