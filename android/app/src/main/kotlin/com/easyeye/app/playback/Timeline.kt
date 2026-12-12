package com.easyeye.app.playback

/** 有录像或有移动的时间段（毫秒）。[peak] 是移动片段的峰值强度 0～1，录像区间为 null。 */
data class Range(
    val start: Long,
    val end: Long,
    val peak: Double? = null,
) {
    operator fun contains(t: Long) = t in start until end
}

/**
 * 时间轴的可见范围（docs/05 §2.4，与 Web 的 PlaybackTimeline 一致）：三档缩放 24 小时 / 1 小时 / 10 分钟。
 * 24 小时档显示整天；放大后可以平移，播放时刻移出可见范围时自动移回中间。
 */
data class TimelineView(
    val from: Long,
    val to: Long,
    val zoom: Int = 0,
    val viewStart: Long = from,
) {
    /** 可见范围（毫秒）、刻度间隔、标签间隔 */
    data class Zoom(
        val span: Long,
        val tick: Long,
        val label: Long,
    )

    val span: Long get() = minOf(ZOOMS[zoom].span, to - from)
    val viewEnd: Long get() = viewStart + span

    fun fractionOf(t: Long): Float = (t - viewStart).toFloat() / span

    fun timeAt(fraction: Float): Long = viewStart + (fraction.coerceIn(0f, 1f) * span).toLong()

    private fun clampStart(s: Long) = s.coerceIn(from, to - span)

    /** 缩放时保持锚点（双指中点或播放时刻）在屏幕上的位置不变 */
    fun zoomTo(
        z: Int,
        anchor: Long,
    ): TimelineView {
        val nz = z.coerceIn(0, ZOOMS.lastIndex)
        if (nz == zoom) return this
        val ratio = (anchor - viewStart).toDouble() / span
        val next = copy(zoom = nz)
        return next.copy(viewStart = next.clampStart(anchor - (ratio * next.span).toLong()))
    }

    fun panBy(deltaMs: Long): TimelineView = if (zoom == 0) this else copy(viewStart = clampStart(viewStart + deltaMs))

    /** 播放时刻离边缘不到 10% 时，把它移回中间 */
    fun follow(position: Long): TimelineView {
        if (zoom == 0) return this
        val margin = span / 10
        if (position in (viewStart + margin)..(viewEnd - margin)) return this
        return copy(viewStart = clampStart(position - span / 2))
    }

    companion object {
        private const val HOUR = 3_600_000L
        private const val MINUTE = 60_000L
        val ZOOMS =
            listOf(
                Zoom(24 * HOUR, HOUR, 2 * HOUR),
                Zoom(HOUR, 5 * MINUTE, 10 * MINUTE),
                Zoom(10 * MINUTE, MINUTE, 2 * MINUTE),
            )
    }
}

/**
 * 上一个 / 下一个移动片段（docs/05 §2.4）：跳到片段开始前 2 秒，看到移动发生的过程（docs/03 §7.3）。
 * 摄像头没有移动片段时（关闭了侦测）按录像区间跳转，跳到区间开始。
 * 判断“之前、之后”时留出余量：刚跳到片段开始前 2 秒，再按“上一个”应该跳到更早的片段。
 */
object Jumps {
    const val MOTION_LEAD = 2_000L
    private const val SLACK = MOTION_LEAD + 1_000L

    fun isBefore(
        r: Range,
        p: Long,
    ) = r.start < p - SLACK

    fun isAfter(
        r: Range,
        p: Long,
    ) = r.start > p + SLACK

    /** 在这一天的列表中找跳转目标，没有时返回 null */
    fun target(
        list: List<Range>,
        position: Long,
        forward: Boolean,
        motion: Boolean,
    ): Long? {
        val r = if (forward) list.firstOrNull { isAfter(it, position) } else list.lastOrNull { isBefore(it, position) }
        return r?.let { if (motion) it.start - MOTION_LEAD else it.start }
    }

    /** 列表中没有时向服务端查询的起点 */
    fun searchFrom(
        position: Long,
        forward: Boolean,
    ) = if (forward) position + SLACK else position - SLACK
}
