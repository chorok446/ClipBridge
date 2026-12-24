package kr.clipbridge

import android.content.ClipData
import android.content.Context
import android.graphics.Bitmap
import android.graphics.ColorSpace
import android.graphics.ImageDecoder
import android.net.Uri
import java.io.ByteArrayOutputStream
import java.io.IOException
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sqrt

internal object ClipImage {
    const val AUTO = "auto_send_images"
    const val MAX_BYTES = 16 shl 20
    private const val MAX_PIXELS = 13_000_000

    fun fromClip(clip: ClipData?): Uri? {
        if (clip == null || ClipText.blocked(clip) || clip.itemCount != 1) return null
        val uri = clip.getItemAt(0).uri
        return if (uri != null && uri.scheme == "content") uri else null
    }

    // Use the current per-URI read grant. No path lookup, gallery access or network URLs.
    fun encode(context: Context, uri: Uri): ByteArray {
        if (uri.scheme != "content") throw IOException("content URI required")
        val resolver = context.contentResolver
        val mime = resolver.getType(uri)
        if (mime != null && !mime.startsWith("image/") && mime != "application/octet-stream") {
            throw IOException("not an image")
        }
        var lossless = true
        var bitmap = ImageDecoder.decodeBitmap(ImageDecoder.createSource(resolver, uri)) { decoder, info, _ ->
            val size = info.size
            val w = size.width
            val h = size.height
            val scale = min(1.0, min(8192.0 / max(w, h), sqrt(MAX_PIXELS / (w.toDouble() * h))))
            if (scale < 1) {
                decoder.setTargetSize(max(1, (scale * w).toInt()), max(1, (scale * h).toInt()))
            }
            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
            decoder.setTargetColorSpace(ColorSpace.get(ColorSpace.Named.SRGB))
            lossless = info.mimeType == "image/png" || info.mimeType == "image/webp"
        }
        try {
            // Re-encode pixels only, without camera metadata. Preserve screenshot detail.
            val png = bitmap.hasAlpha() || lossless
            repeat(4) {
                val out = ByteArrayOutputStream()
                val format = if (png) Bitmap.CompressFormat.PNG else Bitmap.CompressFormat.JPEG
                if (!bitmap.compress(format, 94, out)) throw IOException("encode failed")
                if (out.size() <= MAX_BYTES) return out.toByteArray()
                val smaller = Bitmap.createScaledBitmap(
                    bitmap,
                    max(1, bitmap.width * 2 / 3),
                    max(1, bitmap.height * 2 / 3),
                    true
                )
                if (bitmap !== smaller) bitmap.recycle()
                bitmap = smaller
            }
            throw IOException("image too large")
        } finally {
            bitmap.recycle()
        }
    }

    fun unavailable(): String =
        tr("이미지를 읽지 못했습니다. 갤러리에서 공유 → ClipBridge를 이용하세요.", "Couldn't read the image. In your gallery, use Share → ClipBridge.")
}
