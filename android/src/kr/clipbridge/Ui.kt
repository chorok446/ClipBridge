package kr.clipbridge

import android.annotation.SuppressLint
import android.content.Context
import android.content.res.ColorStateList
import android.content.res.Configuration
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Typeface
import android.graphics.drawable.Drawable
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.RippleDrawable
import android.text.TextUtils
import android.view.Gravity
import android.view.View
import android.widget.CompoundButton
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.Switch
import android.widget.TextView
import kotlin.math.roundToInt

/** Colors and view builders shared by every screen of the app. */
internal class Ui(private val c: Context) {
    val dark = c.resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK == Configuration.UI_MODE_NIGHT_YES
    private fun pick(light: Long, night: Long): Int = (if (dark) night else light).toInt()
    val ground = pick(0xffffffff, 0xff0f1716)
    val ink = pick(0xff12211f, 0xffedf4f2)
    val muted = pick(0xff566764, 0xffa3b4b1)
    val line = pick(0xffdfe6e4, 0xff27322f)
    val soft = pick(0xffeef3f2, 0xff1a2523)
    val slab = pick(0xff006958, 0xff00574a)
    val slabMuted = pick(0xffcfe6e1, 0xffc3e0da)
    val accent = pick(0xff006958, 0xff7fd6c5)
    val onAccent = pick(0xffffffff, 0xff06231e)
    val red = pick(0xffa63429, 0xffff9d92)
    val off = pick(0xff8a9a97, 0xff7d8c89)
    val warn = 0xffffd54a.toInt()
    val onWarn = 0xff2a2100.toInt()

    fun dp(n: Int): Int = (c.resources.displayMetrics.density * n).roundToInt()

    fun column(): LinearLayout = LinearLayout(c).apply { orientation = LinearLayout.VERTICAL }
    fun row(): LinearLayout = LinearLayout(c).apply { gravity = Gravity.CENTER_VERTICAL }

    fun fill(color: Int, radius: Int, stroke: Int = 0): GradientDrawable = GradientDrawable().apply {
        setColor(color)
        cornerRadius = dp(radius).toFloat()
        if (stroke != 0) setStroke(dp(2), stroke)
    }

    fun ripple(content: Drawable?, radius: Int): Drawable =
        RippleDrawable(ColorStateList.valueOf((muted and 0xffffff) or 0x33000000), content, fill(-1, radius))

    fun text(s: CharSequence, size: Int, color: Int, bold: Boolean = false): TextView = TextView(c).apply {
        text = s
        textSize = size.toFloat()
        setTextColor(color)
        setLineSpacing(dp(2).toFloat(), 1f)
        if (bold) typeface = Typeface.DEFAULT_BOLD
    }

    fun heading(s: String, size: Int, color: Int): TextView = text(s, size, color, true).apply { isAccessibilityHeading = true }

    fun oneLine(s: String, size: Int, color: Int): TextView = text(s, size, color).apply {
        maxLines = 1
        ellipsize = TextUtils.TruncateAt.END
    }

    // The build does not generate R, so drawables are looked up by name.
    @SuppressLint("DiscouragedApi")
    private fun drawable(name: String, color: Int): Drawable =
        c.getDrawable(c.resources.getIdentifier("ic_$name", "drawable", c.packageName))!!.mutate().apply { setTint(color) }

    fun icon(name: String, color: Int): ImageView = ImageView(c).apply {
        setImageDrawable(drawable(name, color))
        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
    }

    fun iconButton(name: String, label: String, color: Int, task: () -> Unit): ImageView = icon(name, color).apply {
        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_YES
        contentDescription = label
        tooltipText = label
        setPadding(dp(12), dp(12), dp(12), dp(12))
        background = ripple(null, 12)
        layoutParams = LinearLayout.LayoutParams(dp(48), dp(48))
        setOnClickListener { task() }
    }

    fun button(title: String, icon: String?, primary: Boolean, task: () -> Unit): LinearLayout {
        val color = if (primary) onAccent else ink
        return row().apply {
            gravity = Gravity.CENTER
            minimumHeight = dp(52)
            setPadding(dp(12), dp(8), dp(12), dp(8))
            background = ripple(fill(if (primary) accent else soft, 12), 12)
            if (icon != null) addView(icon(icon, color), LinearLayout.LayoutParams(dp(20), dp(20)).apply { marginEnd = dp(8) })
            addView(text(title, 15, color, true))
            contentDescription = title
            accessibilityDelegate = AS_BUTTON
            setOnClickListener { task() }
        }
    }

    fun small(title: String, color: Int, task: () -> Unit): TextView = text(title, 14, color, true).apply {
        gravity = Gravity.CENTER
        minHeight = dp(48)
        setPadding(dp(16), 0, dp(16), 0)
        background = ripple(fill(soft, 12), 12)
        accessibilityDelegate = AS_BUTTON
        setOnClickListener { task() }
    }

    /** One setting: title and note on the left, a control on the right. */
    fun setting(title: String, note: String, titleColor: Int, noteColor: Int, control: View?): LinearLayout = row().apply {
        minimumHeight = dp(64)
        setPadding(0, dp(10), 0, dp(10))
        addView(column().apply {
            addView(text(title, 15, titleColor).apply { typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL) })
            if (note.isNotEmpty()) addView(text(note, 13, noteColor))
        }, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f).apply { marginEnd = dp(14) })
        if (control != null) addView(control)
        if (control is Toggle) setOnClickListener { control.performClick() }
    }

    fun toggle(label: String, on: Boolean, onSlab: Boolean, changed: (Boolean) -> Unit): Toggle = Toggle(c, this, onSlab).apply {
        contentDescription = label
        isChecked = on
        setOnCheckedChangeListener { _, value -> changed(value) }
    }

    fun rule(color: Int = line): View = View(c).apply {
        setBackgroundColor(color)
        layoutParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 1.coerceAtLeast(dp(1)))
    }

    class Toggle(c: Context, private val ui: Ui, private val onSlab: Boolean) : CompoundButton(c) {
        private val paint = Paint(Paint.ANTI_ALIAS_FLAG)

        init {
            isClickable = true
            background = null
        }

        override fun getAccessibilityClassName(): CharSequence = Switch::class.java.name

        override fun onMeasure(w: Int, h: Int) = setMeasuredDimension(ui.dp(52), ui.dp(48))

        override fun onDraw(canvas: Canvas) {
            val edge = ui.dp(2).toFloat()
            val top = (height - ui.dp(28)) / 2f
            val right = width - edge / 2
            val radius = ui.dp(14).toFloat()
            val strong = if (onSlab) 0xffffffff.toInt() else if (isChecked) ui.accent else ui.off
            paint.color = strong
            paint.strokeWidth = edge
            paint.style = if (isChecked) Paint.Style.FILL_AND_STROKE else Paint.Style.STROKE
            canvas.drawRoundRect(ui.dp(4) + edge / 2, top + edge / 2, right, top + ui.dp(28) - edge / 2, radius, radius, paint)
            paint.style = Paint.Style.FILL
            paint.color = if (!isChecked) strong else if (onSlab) ui.slab else ui.onAccent
            val x = if (isChecked) right - ui.dp(14) else ui.dp(18).toFloat()
            canvas.drawCircle(x, height / 2f, ui.dp(9).toFloat(), paint)
        }
    }

    private companion object {
        val AS_BUTTON = object : View.AccessibilityDelegate() {
            override fun onInitializeAccessibilityNodeInfo(host: View, info: android.view.accessibility.AccessibilityNodeInfo) {
                super.onInitializeAccessibilityNodeInfo(host, info)
                info.className = android.widget.Button::class.java.name
            }
        }
    }
}
