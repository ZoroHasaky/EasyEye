package com.easyeye.player

import com.easyeye.player.PlaybackStateMachine.Failure
import com.easyeye.player.PlaybackStateMachine.Fallback
import com.easyeye.player.PlaybackStateMachine.State
import com.easyeye.player.PlaybackStateMachine.Transport
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PlaybackStateMachineTest {
    @Test
    fun webRtcSuccess() {
        val m = PlaybackStateMachine()
        assertEquals(Transport.WEBRTC, m.start())
        m.onFirstFrame()
        assertEquals(State.Playing(Transport.WEBRTC), m.state)
        assertNull(m.fallback)
    }

    @Test
    fun fallsBackToHlsAndStaysThere() {
        val m = PlaybackStateMachine()
        m.start()
        assertTrue(m.onWebRtcFailed())
        assertEquals(State.HlsConnecting, m.state)
        assertEquals(Fallback.WEBRTC_FAILED, m.fallback)
        m.onFirstFrame()
        assertEquals(State.Playing(Transport.HLS), m.state)
        // 中断后重连直接用 LL-HLS
        m.onFailed(Failure.OTHER)
        assertEquals(Transport.HLS, m.start())
    }

    @Test
    fun webRtcFailureOnlyCountsWhileConnecting() {
        val m = PlaybackStateMachine()
        m.start()
        m.onFirstFrame()
        assertFalse(m.onWebRtcFailed())
        assertEquals(State.Playing(Transport.WEBRTC), m.state)
    }

    @Test
    fun hlsOnlyCodec() {
        val m = PlaybackStateMachine()
        assertEquals(Transport.HLS, m.start(hlsOnly = true))
        assertNull(m.fallback)
    }

    @Test
    fun offlineRetriesWithBackoff() {
        val m = PlaybackStateMachine()
        m.start()
        assertEquals(1_000L, m.onFailed(Failure.OFFLINE))
        assertEquals(State.Offline(1, 1_000), m.state)
        m.start()
        assertEquals(2_000L, m.onFailed(Failure.OFFLINE))
        // 重试连接期间仍按离线显示
        m.start()
        assertTrue(m.waitingOnline)
        m.onFailed(Failure.OFFLINE)
        // 摄像头重新上线：立即重试，退避从头开始
        assertTrue(m.retryNow())
        m.start()
        assertEquals(1_000L, m.onFailed(Failure.OFFLINE))
    }

    @Test
    fun onlineAgainClearsWaiting() {
        val m = PlaybackStateMachine()
        m.start()
        m.onFailed(Failure.OFFLINE)
        m.start()
        m.onFirstFrame()
        assertFalse(m.waitingOnline)
    }

    @Test
    fun fatalErrorStops() {
        val m = PlaybackStateMachine()
        m.start()
        assertNull(m.onFailed(Failure.FATAL, "forbidden"))
        assertEquals(State.Error("forbidden"), m.state)
        assertTrue(m.retryNow())
    }

    @Test
    fun reconnectBackoffAndReset() {
        val m = PlaybackStateMachine()
        m.start()
        m.onFirstFrame()
        val delays =
            List(6) {
                m.onFailed(Failure.OTHER).also { m.start() }
            }
        assertEquals(listOf(1_000L, 2_000L, 4_000L, 8_000L, 15_000L, 15_000L), delays)
        m.onFirstFrame()
        assertEquals(1_000L, m.onFailed(Failure.OTHER))
    }

    @Test
    fun stoppedIgnoresLateFailures() {
        val m = PlaybackStateMachine()
        m.start()
        m.stop()
        assertNull(m.onFailed(Failure.OTHER))
        assertEquals(State.Idle, m.state)
    }
}
