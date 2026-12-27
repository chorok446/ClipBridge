package kr.clipbridge

import java.io.DataInputStream
import java.io.DataOutputStream
import java.io.EOFException
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.io.InterruptedIOException
import java.io.OutputStream
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Socket
import java.security.GeneralSecurityException
import java.security.MessageDigest
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket
import javax.net.ssl.TrustManager
import javax.net.ssl.X509TrustManager

// Independent of Android, so the identical TLS and framing path can run on a JVM.
internal object Wire {
    private val IPV4_PATTERN = Regex("[0-9]{1,3}(\\.[0-9]{1,3}){3}")
    private const val ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"

    // Shared only by the send and watch calls of one automation session.
    // Closing old watches lets the next session subscribe immediately.
    class Calls {
        private val sockets = HashSet<Socket>()
        private val children = HashSet<Calls>()
        @Volatile
        var stopped = false
            private set

        @Synchronized
        @Throws(IOException::class)
        fun add(s: Socket) {
            if (stopped) throw InterruptedIOException()
            sockets.add(s)
        }

        @Synchronized
        fun remove(s: Socket) {
            sockets.remove(s)
        }

        /** Calls that can be cancelled alone, and are cancelled with these. */
        @Synchronized
        fun child(): Calls = Calls().also { if (stopped) it.cancel() else children.add(it) }

        @Synchronized
        fun release(child: Calls) {
            children.remove(child)
        }

        @Synchronized
        fun cancel() {
            stopped = true
            children.forEach { it.cancel() }
            children.clear()
            val pending = sockets.toTypedArray()
            if (pending.isNotEmpty()) {
                Thread({
                    for (s in pending) {
                        try {
                            s.close()
                        } catch (_: IOException) {
                        }
                    }
                }, "ClipBridge-close").start()
            }
        }
    }

    class Result(val response: String, val pin: String, val binary: ByteArray? = null)

    private fun fingerprint(certificate: ByteArray): String {
        val bytes = MessageDigest.getInstance("SHA-256").digest(certificate)
        val out = StringBuilder()
        var bits = 0
        var acc = 0
        for (b in bytes) {
            acc = (acc shl 8) or (b.toInt() and 0xff)
            bits += 8
            while (bits >= 5) {
                bits -= 5
                out.append(ALPHABET[(acc shr bits) and 31])
            }
        }
        if (bits > 0) out.append(ALPHABET[(acc shl (5 - bits)) and 31])
        return out.toString()
    }

    private fun readFrame(input: DataInputStream): String {
        val size = input.readInt()
        if (size < 2 || size > 524288) throw IOException()
        val data = ByteArray(size)
        input.readFully(data)
        return String(data, Charsets.UTF_8)
    }

    // Extract top-level numeric "size" field without matching inside quoted text values.
    internal fun topLevelSize(json: String): Int {
        var depth = 0
        var i = 0
        val n = json.length
        while (i < n) {
            when (json[i]) {
                '{' -> {
                    depth++
                    i++
                }
                '}' -> {
                    depth--
                    i++
                }
                '"' -> {
                    val start = i + 1
                    i++
                    var escaped = false
                    var end = -1
                    while (i < n) {
                        val ch = json[i]
                        if (escaped) {
                            escaped = false
                        } else if (ch == '\\') {
                            escaped = true
                        } else if (ch == '"') {
                            end = i
                            i++
                            break
                        }
                        i++
                    }
                    if (end < 0) return 0
                    if (depth == 1 && end - start == 4 && json.regionMatches(start, "size", 0, 4)) {
                        while (i < n && json[i].isWhitespace()) i++
                        if (i < n && json[i] == ':') {
                            i++
                            while (i < n && json[i].isWhitespace()) i++
                            val numStart = i
                            while (i < n && json[i] in '0'..'9') i++
                            if (i > numStart) {
                                return json.substring(numStart, i).toLongOrNull()
                                    ?.coerceAtMost(Int.MAX_VALUE.toLong())?.toInt() ?: 0
                            }
                        }
                    }
                }
                else -> i++
            }
        }
        return 0
    }

    fun copyExactly(input: InputStream, out: OutputStream, size: Int, moved: (Int) -> Unit = {}) {
        val buffer = ByteArray(65536)
        var left = size
        while (left > 0) {
            val n = input.read(buffer, 0, minOf(left, buffer.size))
            if (n < 0) throw EOFException()
            out.write(buffer, 0, n)
            left -= n
            moved(n)
        }
    }

    // Large bodies are streamed: [file] is sent after the hub is ready, and [sink]
    // consumes a binary reply that would otherwise be buffered in Result.binary.
    fun exchange(
        host: String,
        port: Int,
        expected: String,
        pairing: Boolean,
        json: String,
        watch: Boolean = false,
        calls: Calls = Calls(),
        image: ByteArray? = null,
        maxBinary: Int = 16 shl 20,
        file: File? = null,
        moved: (Int) -> Unit = {},
        sink: ((frame: String, body: InputStream, size: Int) -> Unit)? = null
    ): Result {
        if (!IPV4_PATTERN.matches(host)) throw IOException("IP")
        val ip = InetAddress.getByName(host)
        if (ip !is Inet4Address || !(ip.isSiteLocalAddress || ip.isLoopbackAddress)) throw IOException("IP")
        if (expected.length != (if (pairing) 16 else 52)) throw CertificateException()

        var full: String? = null
        val trust = object : X509TrustManager {
            override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
            override fun checkClientTrusted(c: Array<X509Certificate>?, type: String?) {
                throw CertificateException()
            }

            override fun checkServerTrusted(chain: Array<X509Certificate>?, type: String?) {
                if (chain == null || chain.size != 1) throw CertificateException()
                try {
                    val actual = fingerprint(chain[0].encoded)
                    if (!actual.startsWith(expected)) throw CertificateException("pin")
                    full = actual
                } catch (e: GeneralSecurityException) {
                    throw CertificateException(e)
                }
            }
        }
        val context = SSLContext.getInstance("TLS")
        context.init(null, arrayOf<TrustManager>(trust), null)
        val s = context.socketFactory.createSocket() as SSLSocket
        try {
            s.use {
                calls.add(s)
                s.enabledProtocols = arrayOf("TLSv1.3")
                s.connect(InetSocketAddress(ip, port), 4000)
                s.soTimeout = 5000
                s.startHandshake()
                val verifiedPin = full ?: throw CertificateException()
                // The hub can hold a watch request for 18 seconds.
                if (watch) s.soTimeout = 25000
                if (calls.stopped) throw InterruptedIOException()
                val out = DataOutputStream(s.outputStream)
                val body = json.toByteArray(Charsets.UTF_8)
                out.writeInt(body.size)
                out.write(body)
                out.flush()
                val input = DataInputStream(s.inputStream)
                if (image != null || file != null) {
                    val ack = readFrame(input)
                    if (ack != "{\"ready\":true}") return Result(ack, verifiedPin)
                    if (calls.stopped) throw InterruptedIOException()
                    s.soTimeout = if (file != null) 120000 else 35000
                    if (file != null) file.inputStream().use { copyExactly(it, out, file.length().toInt(), moved) } else out.write(image!!)
                    out.flush()
                }
                val frame = readFrame(input)
                val binarySize = topLevelSize(frame)
                if (binarySize > 0) {
                    if (binarySize > maxBinary) throw IOException("payload too large")
                    s.soTimeout = if (binarySize > (16 shl 20)) 120000 else 35000
                    if (sink != null) {
                        sink(frame, input, binarySize)
                        return Result(frame, verifiedPin)
                    }
                    val payload = ByteArray(binarySize)
                    input.readFully(payload)
                    return Result(frame, verifiedPin, payload)
                }
                return Result(frame, verifiedPin)
            }
        } finally {
            calls.remove(s)
        }
    }
}
