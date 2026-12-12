package com.easyeye.app.playback

import kotlin.math.roundToLong

/**
 * 回放列表中各分片的播放位置和实际时刻（docs/05 §2.4 第 3 条）。服务端在每个录像文件的第一个分片前写
 * `EXT-X-PROGRAM-DATE-TIME`（docs/03 §5.1），文件之间的小空隙按它校准，不会累积偏差。
 * Media3 只用列表中第一个 PROGRAM-DATE-TIME，所以这里自己解析。
 */
class VodPlaylist(
    val segments: List<Segment>,
) {
    /** [positionMs] 是分片在列表中的开始位置，[timeMs] 是它对应的实际时刻（没有 PROGRAM-DATE-TIME 时为 null） */
    data class Segment(
        val positionMs: Long,
        val durationMs: Long,
        val timeMs: Long?,
    )

    /** 实际时刻换算成播放位置；没有对应分片时按窗口开始换算 */
    fun toPosition(
        at: Long,
        windowStart: Long,
    ): Long {
        val s = segments.lastOrNull { it.timeMs != null && it.timeMs <= at } ?: return (at - windowStart).coerceAtLeast(0)
        return s.positionMs + minOf(s.durationMs, at - s.timeMs!!)
    }

    /** 播放位置换算成实际时刻 */
    fun toTime(
        positionMs: Long,
        windowStart: Long,
    ): Long {
        val s = segments.lastOrNull { it.positionMs <= positionMs && it.timeMs != null }
        return if (s == null) windowStart + positionMs else s.timeMs!! + (positionMs - s.positionMs)
    }

    companion object {
        private const val PDT = "#EXT-X-PROGRAM-DATE-TIME:"
        private const val EXTINF = "#EXTINF:"

        fun parse(text: String): VodPlaylist {
            val out = mutableListOf<Segment>()
            var pos = 0L
            var pendingTime: Long? = null
            var duration: Long? = null
            for (raw in text.lineSequence()) {
                val line = raw.trim()
                when {
                    line.startsWith(PDT) -> {
                        pendingTime = runCatching { HomeTime.parse(line.removePrefix(PDT)) }.getOrNull()
                    }

                    line.startsWith(EXTINF) -> {
                        duration =
                            line
                                .removePrefix(EXTINF)
                                .substringBefore(',')
                                .toDoubleOrNull()
                                ?.let { (it * 1000).roundToLong() }
                    }

                    line.isNotEmpty() && !line.startsWith("#") && duration != null -> {
                        val prev = out.lastOrNull()
                        val time = pendingTime ?: prev?.timeMs?.let { it + prev.durationMs }
                        out += Segment(pos, duration, time)
                        pos += duration
                        pendingTime = null
                        duration = null
                    }
                }
            }
            return VodPlaylist(out)
        }
    }
}
