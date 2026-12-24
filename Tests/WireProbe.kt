package kr.clipbridge

import java.io.BufferedReader
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.InputStreamReader
import javax.net.ssl.SSLHandshakeException

fun main(args: Array<String>) {
    val code = BufferedReader(InputStreamReader(System.`in`, Charsets.UTF_8)).readLine().replace("-", "")
    val port = args[0].toInt()
    val req = "{\"op\":\"pair\",\"code\":\"${code.substring(16)}\"}"
    try {
        Wire.exchange("127.0.0.1", port, "0000000000000000", true, req)
        throw AssertionError("did not reject pin")
    } catch (_: SSLHandshakeException) {
    }
    val join = Wire.exchange("127.0.0.1", port, code.substring(0, 16), true, req)
    val match = Regex("[A-Z2-7]{52}").find(join.response) ?: throw AssertionError("no token")
    val cred = "\"token\":\"${match.value}\""
    // Ensure embedded "size" inside text is NOT misinterpreted as a binary frame.
    if (Wire.topLevelSize("{\"id\":\"A\",\"text\":\"{\\\"size\\\":9999}\"}") != 0) {
        throw AssertionError("false positive topLevelSize")
    }
    if (Wire.topLevelSize("{\"id\":\"A\",\"size\":128}") != 128) {
        throw AssertionError("missed topLevelSize")
    }
    val r = Wire.exchange("127.0.0.1", port, join.pin, false, "{\"op\":\"get\",$cred}").response
    if (!r.contains("Mac에서 갤럭시 🌊")) throw AssertionError("get")
    // Stream a file larger than one TLS record and the image limit in both directions.
    val file = File.createTempFile("probe", ".bin")
    try {
        file.writeBytes(ByteArray(20 shl 20) { (it * 31 + it / 7).toByte() })
        val receipt = Wire.exchange(
            "127.0.0.1", port, join.pin, false,
            "{\"op\":\"putFile\",$cred,\"name\":\"휴가 사진.bin\",\"size\":${file.length()}}", file = file
        ).response
        val id = Regex("\"id\":\"([A-Z2-7]{52})\"").find(receipt)?.groupValues?.get(1) ?: throw AssertionError(receipt)
        val got = ByteArrayOutputStream()
        val reply = Wire.exchange(
            "127.0.0.1", port, join.pin, false, "{\"op\":\"getFile\",$cred,\"itemId\":\"$id\"}", maxBinary = 100 shl 20
        ) { _, body, size -> Wire.copyExactly(body, got, size) }
        if (!reply.response.contains("휴가 사진.bin") || !got.toByteArray().contentEquals(file.readBytes())) throw AssertionError("file")
        val denied = Wire.exchange(
            "127.0.0.1", port, join.pin, false, "{\"op\":\"putFile\",$cred,\"name\":\"x\",\"size\":104857601}", file = file
        ).response
        if (!denied.contains("error")) throw AssertionError("oversize accepted")
    } finally {
        file.delete()
    }
    val data = "{\"op\":\"put\",$cred,\"text\":\"S25에서 Windows ✨ https://example.org\"}"
    Wire.exchange("127.0.0.1", port, join.pin, false, data)
}
