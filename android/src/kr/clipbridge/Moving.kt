package kr.clipbridge

import android.os.SystemClock
import java.util.concurrent.CopyOnWriteArrayList

/** Files on their way, kept outside the activity so that the progress survives a rotation. */
internal class Moving private constructor(private val sending: Boolean, private val count: Int, private val parent: Wire.Calls) {
    /** Ends with the connection it belongs to, or alone when the user cancels. */
    val calls = parent.child()
    private val since = SystemClock.uptimeMillis()
    @Volatile
    private var name = ""
    @Volatile
    private var index = 0
    @Volatile
    private var size = 0L
    @Volatile
    private var done = 0L

    val cancelled: Boolean get() = calls.stopped && !parent.stopped
    val percent: Int get() = if (size > 0) (done * 100 / size).toInt() else 0

    /** The name comes last because a long one is cut off. */
    val summary: String
        get() = (if (sending) tr("보내는 중 $percent%", "Sending $percent%") else tr("받는 중 $percent%", "Receiving $percent%")) +
            (if (count > 1) " ($index/$count)" else "") + (if (name.isEmpty()) "" else " · $name")

    fun next() {
        index++
        size = 0
        done = 0
    }

    fun start(file: String, bytes: Long) {
        name = file
        done = 0
        size = bytes
    }

    fun moved(bytes: Int) {
        done += bytes
    }

    fun end() {
        all.remove(this)
        parent.release(calls)
    }

    companion object {
        private val all = CopyOnWriteArrayList<Moving>()

        fun begin(sending: Boolean, count: Int, parent: Wire.Calls) = Moving(sending, count, parent).also { all.add(it) }

        /** Null for the first moments, so that small files don't flicker by. */
        fun current(): Moving? = all.firstOrNull { SystemClock.uptimeMillis() - it.since > 400 }

        fun cancelAll() = all.forEach { it.calls.cancel() }
    }
}
