package com.easyeye.player

import org.junit.Assert.assertEquals
import org.junit.Test

class HlsPlayerTest {
    // 开始位置 0 在直播窗口上会被 Media3 换成直播边缘，录像从头播放时要避开
    @Test
    fun recordedPlaybackNeverStartsAtZero() {
        assertEquals(1, HlsPlayer.recordedStart(0))
        assertEquals(1, HlsPlayer.recordedStart(-5))
        assertEquals(2_500, HlsPlayer.recordedStart(2_500))
    }
}
