package kr.clipbridge

import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.database.Cursor
import android.database.MatrixCursor
import android.graphics.BitmapFactory
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.os.PersistableBundle
import android.provider.OpenableColumns
import java.io.File
import java.io.FileNotFoundException

/** Read-only temporary provider for images placed on the local Android clipboard. */
class ClipProvider : ContentProvider() {
    override fun onCreate(): Boolean = true

    private fun resolveFile(uri: Uri): File? {
        val name = uri.lastPathSegment ?: return null
        if (!SAFE_NAME.matches(name)) return null
        val ctx = context ?: return null
        val file = File(File(ctx.cacheDir, "received"), name)
        return if (file.isFile) file else null
    }

    override fun getType(uri: Uri): String? {
        val name = uri.lastPathSegment ?: return null
        if (!SAFE_NAME.matches(name)) return null
        return if (name.endsWith(".png")) "image/png" else "image/jpeg"
    }

    override fun query(
        uri: Uri,
        projection: Array<out String>?,
        selection: String?,
        selectionArgs: Array<out String>?,
        sortOrder: String?
    ): Cursor? {
        val file = resolveFile(uri) ?: return null
        val cols = projection ?: arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE)
        val cursor = MatrixCursor(cols, 1)
        val row = Array<Any?>(cols.size) { i ->
            when (cols[i]) {
                OpenableColumns.DISPLAY_NAME -> file.name
                OpenableColumns.SIZE -> file.length()
                else -> null
            }
        }
        cursor.addRow(row)
        return cursor
    }

    override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
        if (mode != "r") throw SecurityException("read-only")
        val file = resolveFile(uri) ?: throw FileNotFoundException()
        return ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
    }

    override fun insert(uri: Uri, values: ContentValues?): Uri? = null
    override fun delete(uri: Uri, selection: String?, selectionArgs: Array<out String>?): Int = 0
    override fun update(uri: Uri, values: ContentValues?, selection: String?, selectionArgs: Array<out String>?): Int = 0

    companion object {
        private const val AUTHORITY = "kr.clipbridge.provider"
        private val SAFE_NAME = Regex("^clip-[01]\\.(png|jpg)$")
        @Volatile
        private var slot = 0

        @Synchronized
        fun writeToClipboard(context: Context, board: ClipboardManager, data: ByteArray): Boolean {
            if (data.size < 8 || data.size > ClipImage.MAX_BYTES) return false
            val isPng = data[0] == 0x89.toByte() && data[1] == 0x50.toByte() &&
                data[2] == 0x4E.toByte() && data[3] == 0x47.toByte()
            val isJpeg = data[0] == 0xFF.toByte() && data[1] == 0xD8.toByte()
            if (!isPng && !isJpeg) return false

            val opts = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeByteArray(data, 0, data.size, opts)
            if (opts.outWidth !in 1..8192 || opts.outHeight !in 1..8192 ||
                opts.outWidth.toLong() * opts.outHeight > 13_000_000L
            ) return false

            val dir = File(context.cacheDir, "received")
            if (!dir.exists() && !dir.mkdirs()) return false
            slot = (slot + 1) and 1
            val ext = if (isPng) "png" else "jpg"
            val target = File(dir, "clip-$slot.$ext")
            val temp = File(dir, "pending-$slot.$ext")
            try {
                temp.writeBytes(data)
                if (!temp.renameTo(target)) {
                    target.writeBytes(data)
                    temp.delete()
                }
            } catch (_: Exception) {
                temp.delete()
                return false
            }
            val uri = Uri.parse("content://$AUTHORITY/${target.name}")
            val clip = ClipData.newUri(context.contentResolver, "ClipBridge", uri)
            val flags = PersistableBundle().apply {
                putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true)
                putBoolean(ClipText.ORIGIN, true)
            }
            clip.description.extras = flags
            board.setPrimaryClip(clip)
            return true
        }
    }
}
