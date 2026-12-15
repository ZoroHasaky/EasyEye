package com.easyeye.app.playback

import com.easyeye.app.net.ApiError
import com.easyeye.app.net.ApiResult
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.LocalDate
import java.time.ZoneId

@OptIn(ExperimentalCoroutinesApi::class)
class PlaybackControllerTest {
    private class FakeEngine : VodEngine {
        val opened = mutableListOf<Pair<String, Long>>()
        val seeks = mutableListOf<Long>()
        override var positionMs = 0L
        override var playWhenReady = false
        var rate = 1f
        var stopped = 0

        override fun open(
            url: String,
            startPositionMs: Long,
        ) {
            opened += url to startPositionMs
            positionMs = startPositionMs
        }

        override fun seekTo(positionMs: Long) {
            seeks += positionMs
            this.positionMs = positionMs
        }

        override fun setSpeed(speed: Float) {
            rate = speed
        }

        override fun stop() {
            stopped++
        }
    }

    private class FakeSource : WindowSource {
        val windows = mutableListOf<Window>()
        val asked = mutableListOf<Long>()
        var playlist: VodPlaylist? = null

        override suspend fun window(
            cameraId: Long,
            at: Long,
        ): ApiResult<Window> {
            asked += at
            val w = windows.firstOrNull { at < it.end } ?: return ApiResult.Err(ApiError(404, "no_recording"))
            return ApiResult.Ok(w.copy(offsetMs = (at - w.start).coerceAtLeast(0)))
        }

        override suspend fun playlist(url: String) = playlist
    }

    private val scope = TestScope(StandardTestDispatcher())
    private val engine = FakeEngine()
    private val source = FakeSource()
    private val ctl = PlaybackController(1, source, engine, scope, now = { 10_000_000 })

    private fun w(
        start: Long,
        end: Long,
    ) = Window(start, end, 0, "/w/$start", live = false)

    @Test
    fun opensWindowAtOffsetAndSeeksInside() {
        source.windows += w(1_000_000, 2_000_000)
        ctl.setSpeed(2f)
        ctl.seek(1_500_000)
        assertEquals(PlaybackState.LOADING, ctl.state.value)
        scope.runCurrent()
        assertEquals(listOf("/w/1000000" to 500_000L), engine.opened)
        assertEquals(2f, engine.rate)
        assertTrue(engine.playWhenReady)
        ctl.onEngine(EngineState.READY, true)
        assertEquals(PlaybackState.PLAYING, ctl.state.value)
        assertEquals(1_500_000L, ctl.position())
        // 窗口内跳转不请求新窗口
        ctl.seek(1_800_000)
        assertEquals(listOf(800_000L), engine.seeks)
        assertEquals(1, source.asked.size)
    }

    @Test
    fun reloadRequestsNewWindowEvenInsideTheCurrentOne() {
        source.windows += w(1_000_000, 2_000_000)
        ctl.seek(1_000_000)
        scope.runCurrent()
        // 删除录像后：窗口里的文件可能已经不在了，重新请求
        source.windows.clear()
        source.windows += w(1_600_000, 2_000_000)
        ctl.reload(1_500_000)
        scope.runCurrent()
        assertEquals(listOf(1_000_000L, 1_500_000L), source.asked)
        assertEquals("/w/1600000" to 0L, engine.opened.last())
    }

    @Test
    fun outsideWindowRequestsNewOne() {
        source.windows += listOf(w(1_000_000, 2_000_000), w(3_000_000, 4_000_000))
        ctl.seek(1_000_000)
        scope.runCurrent()
        ctl.seek(3_500_000)
        scope.runCurrent()
        assertEquals("/w/3000000" to 500_000L, engine.opened.last())
    }

    @Test
    fun chainsToNextWindowAndStopsAtEnd() {
        source.windows += listOf(w(1_000_000, 2_000_000), w(2_000_000, 3_000_000))
        ctl.seek(1_000_000)
        scope.runCurrent()
        ctl.onEngine(EngineState.ENDED, true)
        scope.runCurrent()
        assertEquals(2_000_000L, source.asked.last())
        assertEquals("/w/2000000" to 0L, engine.opened.last())
        ctl.onEngine(EngineState.ENDED, true)
        scope.runCurrent()
        // 接着播时没有后续录像：停在末尾，不清掉窗口
        assertEquals(PlaybackState.ENDED, ctl.state.value)
        assertEquals(2_000_000L + 0, ctl.window?.start)
    }

    @Test
    fun noRecordingWhenNothingAfter() {
        ctl.seek(5_000_000)
        scope.runCurrent()
        assertEquals(PlaybackState.NO_RECORDING, ctl.state.value)
        assertNull(ctl.position())
        // 没有窗口时播放按钮不起作用
        ctl.toggle()
        assertEquals(PlaybackState.NO_RECORDING, ctl.state.value)
    }

    @Test
    fun latestSeekWins() {
        source.windows += listOf(w(1_000_000, 2_000_000), w(3_000_000, 4_000_000))
        ctl.seek(1_000_000)
        ctl.seek(3_000_000)
        scope.runCurrent()
        assertEquals(listOf("/w/3000000" to 0L), engine.opened)
    }

    @Test
    fun pauseAndBuffering() {
        source.windows += w(1_000_000, 2_000_000)
        ctl.seek(1_000_000)
        scope.runCurrent()
        ctl.onEngine(EngineState.READY, true)
        ctl.toggle()
        assertEquals(false, engine.playWhenReady)
        ctl.onEngine(EngineState.READY, false)
        assertEquals(PlaybackState.PAUSED, ctl.state.value)
        ctl.onEngine(EngineState.BUFFERING, true)
        assertEquals(PlaybackState.BUFFERING, ctl.state.value)
    }

    @Test
    fun engineError404() {
        source.windows += w(1_000_000, 2_000_000)
        ctl.seek(1_000_000)
        scope.runCurrent()
        ctl.onEngineError(404)
        assertEquals(PlaybackState.ERROR, ctl.state.value)
        assertEquals("not_found", ctl.error?.code)
        // 出错后再选时刻：重新请求窗口
        ctl.seek(1_200_000)
        scope.runCurrent()
        assertEquals(2, engine.opened.size)
    }

    @Test
    fun usesProgramDateTimeForPosition() {
        source.windows += w(1_000_000, 2_000_000)
        // 两个文件之间有 2 秒空隙：第二个文件从 1_012_000 开始，但在列表中的位置是 10 秒
        source.playlist =
            VodPlaylist(
                listOf(
                    VodPlaylist.Segment(0, 10_000, 1_000_000),
                    VodPlaylist.Segment(10_000, 10_000, 1_012_000),
                ),
            )
        ctl.seek(1_000_000)
        scope.runCurrent()
        engine.positionMs = 15_000
        assertEquals(1_017_000L, ctl.position())
        ctl.seek(1_015_000)
        assertEquals(13_000L, engine.seeks.last())
    }

    @Test
    fun liveWindowAcceptsSeekUntilNow() {
        source.windows += Window(9_000_000, 9_500_000, 0, "/live", live = true)
        ctl.seek(9_000_000)
        scope.runCurrent()
        ctl.seek(9_800_000)
        assertEquals(listOf(800_000L), engine.seeks)
    }
}

class VodPlaylistTest {
    @Test
    fun parsesServerPlaylist() {
        val text =
            """
            #EXTM3U
            #EXT-X-VERSION:7
            #EXT-X-TARGETDURATION:4
            #EXT-X-PLAYLIST-TYPE:VOD
            #EXT-X-MAP:URI="init.mp4"
            #EXT-X-PROGRAM-DATE-TIME:2026-12-10T06:00:00.000Z
            #EXTINF:4.000,
            seg/1/0.m4s
            #EXTINF:2.500,
            seg/1/1.m4s
            #EXT-X-PROGRAM-DATE-TIME:2026-12-10T06:00:08.000+00:00
            #EXTINF:4.000,
            seg/2/0.m4s
            #EXT-X-ENDLIST
            """.trimIndent()
        val p = VodPlaylist.parse(text)
        val t0 = HomeTime.parse("2026-12-10T06:00:00Z")
        assertEquals(
            listOf(
                VodPlaylist.Segment(0, 4_000, t0),
                VodPlaylist.Segment(4_000, 2_500, t0 + 4_000),
                VodPlaylist.Segment(6_500, 4_000, t0 + 8_000),
            ),
            p.segments,
        )
        // 空隙中的时刻落到下一个文件开始之前的分片末尾
        assertEquals(6_500L, p.toPosition(t0 + 7_000, t0))
        assertEquals(7_500L, p.toPosition(t0 + 9_000, t0))
        assertEquals(t0 + 9_000, p.toTime(7_500, t0))
        assertEquals(0L, p.toPosition(t0 - 5_000, t0))
    }
}

class TimelineTest {
    private val from = 0L
    private val to = 24 * 3_600_000L

    @Test
    fun zoomKeepsAnchorAndClamps() {
        val v = TimelineView(from, to)
        val z = v.zoomTo(1, 12 * 3_600_000L)
        assertEquals(3_600_000L, z.span)
        // 锚点在 24 小时档的正中，放大后仍在正中
        assertEquals(0.5f, z.fractionOf(12 * 3_600_000L), 0.001f)
        // 在一天开头放大不会超出这一天
        assertEquals(from, z.copy(viewStart = from).zoomTo(0, 60_000).viewStart)
        assertEquals(from, v.zoomTo(2, from).viewStart)
        assertEquals(to - 600_000, v.zoomTo(2, to).viewStart)
    }

    @Test
    fun panOnlyWhenZoomed() {
        val v = TimelineView(from, to)
        assertEquals(v, v.panBy(1_000_000))
        val z = v.zoomTo(1, 3_600_000L)
        assertEquals(z.viewStart + 60_000, z.panBy(60_000).viewStart)
    }

    @Test
    fun followsPlayhead() {
        val z = TimelineView(from, to).zoomTo(1, 0)
        assertEquals(z, z.follow(1_800_000))
        val moved = z.follow(5 * 3_600_000L)
        assertEquals(5 * 3_600_000L - 1_800_000, moved.viewStart)
    }

    @Test
    fun shortDayAtDstChange() {
        // 夏令时开始的那天只有 23 小时，24 小时档显示整天
        val zone = ZoneId.of("Europe/Berlin")
        val d = LocalDate.of(2026, 3, 29)
        val a = HomeTime.startOfDay(d, zone)
        val b = HomeTime.startOfDay(d.plusDays(1), zone)
        assertEquals(23 * 3_600_000L, b - a)
        assertEquals(23 * 3_600_000L, TimelineView(a, b).span)
    }

    @Test
    fun jumps() {
        val motion = listOf(Range(100_000, 110_000), Range(200_000, 220_000))
        assertEquals(198_000L, Jumps.target(motion, 100_000, forward = true, motion = true))
        // 刚跳到片段开始前 2 秒，再按“上一个”跳到更早的片段
        assertEquals(98_000L, Jumps.target(motion, 198_000, forward = false, motion = true))
        assertNull(Jumps.target(motion, 98_000, forward = false, motion = true))
        // 没有移动片段时按录像区间跳转，跳到区间开始
        assertEquals(200_000L, Jumps.target(motion, 150_000, forward = true, motion = false))
    }
}
