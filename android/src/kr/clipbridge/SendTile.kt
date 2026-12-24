package kr.clipbridge

import android.app.PendingIntent
import android.content.Intent
import android.os.Build
import android.service.quicksettings.TileService

open class SendTile : TileService() {
    internal open fun operation(): String = "put"

    override fun onClick() {
        super.onClick()
        if (isLocked) unlockAndRun(::launch) else launch()
    }

    @Suppress("DEPRECATION")
    private fun launch() {
        val i = Intent(this, QuickActivity::class.java)
            .setAction(operation())
            .addFlags(
                Intent.FLAG_ACTIVITY_NEW_TASK or
                    Intent.FLAG_ACTIVITY_MULTIPLE_TASK or
                    Intent.FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS
            )
        if (Build.VERSION.SDK_INT >= 34) {
            startActivityAndCollapse(
                PendingIntent.getActivity(this, 0, i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            )
        } else {
            startActivityAndCollapse(i)
        }
    }
}
