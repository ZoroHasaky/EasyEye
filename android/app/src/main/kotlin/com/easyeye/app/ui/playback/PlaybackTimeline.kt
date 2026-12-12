package com.easyeye.app.ui.playback

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyeye.app.R
import com.easyeye.app.playback.HomeTime
import com.easyeye.app.playback.Jumps
import com.easyeye.app.playback.Range
import com.easyeye.app.playback.TimelineView
import java.time.ZoneId
import kotlin.math.abs

private val RecordingColor = Color(0xFF9DB7EE)
private val TrackColor = Color(0xFFE4E8EF)
private val MotionColor = Color(0xFFE6A23C)
private val PlayheadColor = Color(0xFFE5484D)
private val TickColor = Color(0xFFB4BAC6)
private val LabelColor = Color(0xFF7D8596)

private object Gesture {
    /** 拖动超过这个距离算平移（放大后）或选时刻（24 小时档），否则松开时算点击 */
    const val TOUCH_SLOP_PX = 12f

    /** 双指间距变化到 1.6 倍时换一档缩放 */
    const val PINCH_STEP = 1.6f
}

private val ZOOM_LABELS = listOf(R.string.pb_zoom_24h, R.string.pb_zoom_1h, R.string.pb_zoom_10m)

/**
 * 时间轴（docs/05 §2.4，与 Web 的 PlaybackTimeline 一致，design/mockups app-a3）：三档缩放，双指捏合或按钮切换。
 * 24 小时档点击或拖动到某一时刻开始播放；放大后拖动是平移，点击才跳转。播放时刻移出可见范围时自动滚回中间。
 * 有录像的区间画成浅色条，移动片段画成色块（颜色深浅对应峰值强度，向前多显示 2 秒，docs/03 §7.3）。
 */
@Composable
fun PlaybackTimeline(
    from: Long,
    to: Long,
    recordings: List<Range>,
    motion: List<Range>,
    position: Long?,
    zone: ZoneId,
    onSeek: (Long) -> Unit,
    modifier: Modifier = Modifier,
    showZoom: Boolean = true,
) {
    var view by remember(from, to) { mutableStateOf(TimelineView(from, to)) }
    var dragging by remember { mutableStateOf<Long?>(null) }
    LaunchedEffect(position) { if (position != null && dragging == null) view = view.follow(position) }
    val current by rememberUpdatedState(view)
    val seek by rememberUpdatedState(onSeek)
    val pos by rememberUpdatedState(position)
    val measurer = rememberTextMeasurer()
    val labelStyle = TextStyle(fontSize = 11.sp, fontFamily = FontFamily.Monospace, color = LabelColor)

    Column(modifier) {
        Canvas(
            Modifier
                .fillMaxWidth()
                .height(80.dp)
                .testTag("timeline")
                .pointerInput(from, to) {
                    awaitEachGesture {
                        val down = awaitFirstDown()
                        val w = size.width.toFloat()
                        val startView = current
                        var moved = false
                        var pinch = 0f
                        var lastX = down.position.x
                        var scrolled = false
                        var pressed = awaitPointerEvent().changes.filter { it.pressed }
                        while (pressed.isNotEmpty()) {
                            if (pressed.size >= 2) {
                                // 双指捏合缩放，锚点是两指中点
                                val d = abs(pressed[0].position.x - pressed[1].position.x)
                                val mid = (pressed[0].position.x + pressed[1].position.x) / 2
                                if (pinch == 0f) pinch = d
                                val anchor = current.timeAt(mid / w)
                                if (d > pinch * Gesture.PINCH_STEP) {
                                    view = current.zoomTo(current.zoom + 1, anchor)
                                    pinch = d
                                } else if (d < pinch / Gesture.PINCH_STEP) {
                                    view = current.zoomTo(current.zoom - 1, anchor)
                                    pinch = d
                                }
                                moved = true
                                pressed.forEach { it.consume() }
                            } else {
                                val c = pressed[0]
                                // 先竖向移动：是在滚动页面，放弃这次手势，不跳转
                                if (!moved && abs(c.position.y - down.position.y) > Gesture.TOUCH_SLOP_PX) {
                                    scrolled = true
                                    break
                                }
                                if (abs(c.position.x - down.position.x) > Gesture.TOUCH_SLOP_PX) moved = true
                                if (moved && pinch == 0f) {
                                    if (startView.zoom == 0) {
                                        // 24 小时档：拖动就是选时刻，松开时跳转
                                        dragging = current.timeAt(c.position.x / w)
                                    } else {
                                        view = current.panBy(((lastX - c.position.x) / w * current.span).toLong())
                                    }
                                }
                                lastX = c.position.x
                                if (c.positionChange() != Offset.Zero) c.consume()
                            }
                            pressed = awaitPointerEvent().changes.filter { it.pressed }
                        }
                        val target = dragging
                        dragging = null
                        when {
                            scrolled -> Unit
                            target != null -> seek(target)
                            !moved -> seek(current.timeAt(down.position.x / w))
                        }
                    }
                },
        ) {
            drawTimeline(view, recordings, motion, dragging ?: pos, zone, measurer, labelStyle)
        }
        if (!showZoom) return@Column
        Box(Modifier.fillMaxWidth().padding(top = 12.dp), contentAlignment = Alignment.Center) {
            Surface(shape = RoundedCornerShape(12.dp), color = MaterialTheme.colorScheme.surfaceVariant) {
                Row(Modifier.padding(4.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    ZOOM_LABELS.forEachIndexed { i, res ->
                        val selected = view.zoom == i
                        Text(
                            stringResource(res),
                            color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                            fontSize = 15.sp,
                            modifier =
                                Modifier
                                    .then(
                                        if (selected) {
                                            Modifier.background(MaterialTheme.colorScheme.surface, RoundedCornerShape(9.dp))
                                        } else {
                                            Modifier
                                        },
                                    ).clickable { view = view.zoomTo(i, position ?: (view.viewStart + view.span / 2)) }
                                    .padding(horizontal = 14.dp, vertical = 6.dp)
                                    .testTag("zoom-$i"),
                        )
                    }
                }
            }
        }
    }
}

private fun motionColor(peak: Double?): Color {
    // 峰值 0.01 → 浅；0.3 以上 → 最深（与 Web 一致）
    val k = (((peak ?: 0.2) - 0.01) / 0.29).coerceIn(0.0, 1.0)
    return MotionColor.copy(alpha = (0.45 + k * 0.55).toFloat())
}

@Suppress("LongParameterList")
private fun DrawScope.drawTimeline(
    view: TimelineView,
    recordings: List<Range>,
    motion: List<Range>,
    position: Long?,
    zone: ZoneId,
    measurer: androidx.compose.ui.text.TextMeasurer,
    labelStyle: TextStyle,
) {
    val w = size.width
    val top = 4.dp.toPx()
    val trackH = 44.dp.toPx()
    drawRect(TrackColor, Offset(0f, top), Size(w, trackH))
    val bar = { start: Long, end: Long, color: Color, y: Float, h: Float ->
        val x0 = (view.fractionOf(start) * w).coerceIn(0f, w)
        val x1 = (view.fractionOf(end) * w).coerceIn(0f, w)
        // 很短的片段也至少画 2 像素，否则看不见
        if (end > view.viewStart && start < view.viewEnd) drawRect(color, Offset(x0, y), Size((x1 - x0).coerceAtLeast(2f), h))
    }
    recordings.forEach { bar(it.start, it.end, RecordingColor, top, trackH) }
    // 移动片段画在录像条的下半部分，两者重叠时都能看到（与 Web 一致）
    motion.forEach { bar(it.start - Jumps.MOTION_LEAD, it.end, motionColor(it.peak), top + trackH / 2, trackH / 2) }

    // 刻度和标签。窄屏时标签间隔加倍
    val z = TimelineView.ZOOMS[view.zoom]
    var labelEvery = z.label
    val minLabelPx = 52.dp.toPx()
    while (labelEvery.toFloat() / view.span * w < minLabelPx) labelEvery *= 2
    val tickTop = top + trackH + 4.dp.toPx()
    val first = view.from + Math.floorDiv(view.viewStart - view.from + z.tick - 1, z.tick) * z.tick
    var t = first
    while (t <= view.viewEnd) {
        val x = view.fractionOf(t) * w
        val isLabel = (t - view.from) % labelEvery == 0L
        drawLine(TickColor, Offset(x, tickTop), Offset(x, tickTop + (if (isLabel) 6 else 3).dp.toPx()), 1.dp.toPx())
        if (isLabel) {
            val label = if (t >= view.to) "24:00" else HomeTime.hourMinute(t, zone)
            val layout = measurer.measure(label, labelStyle)
            val lx = (x - layout.size.width / 2).coerceIn(0f, w - layout.size.width)
            drawText(layout, topLeft = Offset(lx, tickTop + 8.dp.toPx()))
        }
        t += z.tick
    }
    if (position != null && position in view.viewStart..view.viewEnd) {
        val x = view.fractionOf(position) * w
        drawRect(PlayheadColor, Offset(x - 1.dp.toPx(), 0f), Size(2.dp.toPx(), top * 2 + trackH))
    }
}
