package kr.clipbridge

import android.app.Activity
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.widget.Toast
import java.io.IOException
import java.net.URL
import java.util.concurrent.Executors
import javax.net.ssl.HttpsURLConnection

/** Android itself rejects an update that is not signed with the installed app's key. */
internal object Update {
    private const val RELEASES = "https://github.com/chorok446/ClipBridge/releases"
    private const val MAX_BYTES = 200L shl 20
    private val io = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())

    class Release(val version: String, val url: String)

    fun current(c: Context): String = c.packageManager.getPackageInfo(c.packageName, 0).versionName ?: ""

    private fun open(url: String): HttpsURLConnection {
        val conn = URL(url).openConnection() as HttpsURLConnection
        conn.connectTimeout = 10000
        conn.readTimeout = 30000
        if (conn.responseCode != 200) {
            conn.disconnect()
            throw IOException("HTTP ${conn.responseCode}")
        }
        return conn
    }

    // The redirect of the "latest release" page names the tag, without the REST API's shared rate limit.
    private fun latest(c: Context): Release? {
        val conn = URL("$RELEASES/latest").openConnection() as HttpsURLConnection
        conn.connectTimeout = 10000
        conn.readTimeout = 20000
        conn.instanceFollowRedirects = false
        val location = try {
            conn.getHeaderField("Location")
        } finally {
            conn.disconnect()
        }
        val prefix = "$RELEASES/tag/"
        if (location == null || !location.startsWith(prefix)) throw IOException("no release")
        val tag = location.removePrefix(prefix)
        if (!Versions.newer(tag, current(c))) return null
        return Release(tag.removePrefix("v"), "$RELEASES/download/$tag/ClipBridge.apk")
    }

    /** Delivers the newer release, or null with ok=true when this version is current. */
    fun check(c: Context, done: (ok: Boolean, release: Release?) -> Unit) {
        val app = c.applicationContext
        io.execute {
            val result = runCatching { latest(app) }
            main.post { done(result.isSuccess, result.getOrNull()) }
        }
    }

    fun install(a: Activity, release: Release, status: (String) -> Unit) {
        if (!a.packageManager.canRequestPackageInstalls()) {
            status(tr("ClipBridge의 앱 설치를 허용한 뒤 업데이트를 다시 누르세요.", "Allow ClipBridge to install apps, then tap Install again."))
            try {
                a.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${a.packageName}")))
            } catch (_: RuntimeException) {
            }
            return
        }
        status(tr("업데이트 내려받는 중 · ${release.version}", "Downloading version ${release.version}"))
        val app = a.applicationContext
        io.execute {
            val installer = app.packageManager.packageInstaller
            var id = -1
            try {
                val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
                params.setAppPackageName(app.packageName)
                if (Build.VERSION.SDK_INT >= 31) {
                    params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
                }
                id = installer.createSession(params)
                installer.openSession(id).use { session ->
                    val conn = open(release.url)
                    try {
                        session.openWrite("ClipBridge.apk", 0, -1).use { out ->
                            conn.inputStream.use { input ->
                                val buffer = ByteArray(65536)
                                var total = 0L
                                while (true) {
                                    val n = input.read(buffer)
                                    if (n < 0) break
                                    total += n
                                    if (total > MAX_BYTES) throw IOException("too large")
                                    out.write(buffer, 0, n)
                                }
                            }
                            session.fsync(out)
                        }
                    } finally {
                        conn.disconnect()
                    }
                    // The system fills in the result, so the explicit intent must be mutable.
                    val flags = PendingIntent.FLAG_UPDATE_CURRENT or
                        (if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0)
                    session.commit(
                        PendingIntent.getBroadcast(app, id, Intent(app, UpdateReceiver::class.java), flags).intentSender
                    )
                }
                main.post { status(tr("설치 준비 완료 · 확인 창이 나오면 업데이트를 누르세요.", "Ready to install · Confirm if Android asks.")) }
            } catch (_: Exception) {
                if (id >= 0) runCatching { installer.abandonSession(id) }
                main.post { status(tr("업데이트 실패 · 인터넷 연결을 확인하고 다시 시도하세요.", "Update failed · Check your internet connection and try again.")) }
            }
        }
    }
}

class UpdateReceiver : BroadcastReceiver() {
    @Suppress("DEPRECATION")
    override fun onReceive(c: Context, i: Intent) {
        when (i.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                val confirm = i.getParcelableExtra<Intent>(Intent.EXTRA_INTENT) ?: return
                try {
                    c.startActivity(confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                } catch (_: RuntimeException) {
                    Toast.makeText(c, tr("ClipBridge를 열고 업데이트를 다시 누르세요.", "Open ClipBridge and tap Install again."), Toast.LENGTH_LONG).show()
                }
            }
            PackageInstaller.STATUS_SUCCESS, PackageInstaller.STATUS_FAILURE_ABORTED -> Unit
            PackageInstaller.STATUS_FAILURE_CONFLICT, PackageInstaller.STATUS_FAILURE_INCOMPATIBLE ->
                Toast.makeText(c, tr("서명이 다르거나 호환되지 않아 업데이트하지 않았습니다.", "Not updated: the signature differs or the app is incompatible."), Toast.LENGTH_LONG).show()
            else -> Toast.makeText(c, tr("업데이트를 설치하지 못했습니다.", "Couldn't install the update."), Toast.LENGTH_LONG).show()
        }
    }
}
