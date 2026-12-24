package kr.clipbridge;

import android.content.*;
import android.graphics.*;
import android.net.Uri;
import android.util.Size;
import java.io.*;

final class ClipImage {
    static final String AUTO = "auto_send_images";
    static final int MAX_BYTES = 16 << 20;
    private static final int MAX_PIXELS = 13_000_000;

    static Uri fromClip(ClipData clip) {
        if (clip == null || ClipText.blocked(clip) || clip.getItemCount() != 1) return null;
        Uri uri = clip.getItemAt(0).getUri();
        return uri != null && "content".equals(uri.getScheme()) ? uri : null;
    }

    // Use the current per-URI read grant. No path lookup, gallery access or network URLs.
    static byte[] encode(Context context, Uri uri) throws IOException {
        if (!"content".equals(uri.getScheme())) throw new IOException("content URI required");
        ContentResolver resolver = context.getContentResolver();
        String mime = resolver.getType(uri);
        if (mime != null && !mime.startsWith("image/") && !"application/octet-stream".equals(mime))
            throw new IOException("not an image");
        boolean[] lossless = {true};
        Bitmap bitmap = ImageDecoder.decodeBitmap(ImageDecoder.createSource(resolver,uri), (decoder,info,source) -> {
            Size size = info.getSize();
            int w = size.getWidth(), h = size.getHeight();
            double scale = Math.min(1.0,Math.min(8192.0/Math.max(w,h),Math.sqrt(MAX_PIXELS/((double)w*h))));
            if (scale < 1) decoder.setTargetSize(Math.max(1,(int)(scale*w)),Math.max(1,(int)(scale*h)));
            decoder.setAllocator(ImageDecoder.ALLOCATOR_SOFTWARE);
            decoder.setTargetColorSpace(ColorSpace.get(ColorSpace.Named.SRGB));
            lossless[0] = "image/png".equals(info.getMimeType()) || "image/webp".equals(info.getMimeType());
        });
        try {
            // Re-encode pixels only, without camera metadata. Preserve screenshot detail.
            boolean png = bitmap.hasAlpha() || lossless[0];
            for (int attempt=0; attempt<4; attempt++) {
                ByteArrayOutputStream out = new ByteArrayOutputStream();
                if (!bitmap.compress(png ? Bitmap.CompressFormat.PNG : Bitmap.CompressFormat.JPEG,94,out))
                    throw new IOException("encode failed");
                if (out.size() <= MAX_BYTES) return out.toByteArray();
                Bitmap smaller = Bitmap.createScaledBitmap(bitmap,Math.max(1,bitmap.getWidth()*2/3),
                    Math.max(1,bitmap.getHeight()*2/3),true);
                if (bitmap != smaller) bitmap.recycle();
                bitmap = smaller;
            }
            throw new IOException("image too large");
        } finally { bitmap.recycle(); }
    }

    static String unavailable() {
        return "이미지를 읽지 못했습니다. 갤러리에서 공유 → ClipBridge를 이용하세요.";
    }
}
