package com.easyeye.player

import com.easyeye.player.PlaybackStateMachine.State
import com.easyeye.player.PlaybackStateMachine.Transport
import org.junit.Assert.assertEquals
import org.junit.Test

class PlaybackStateMachineTest {

    @Test
    fun webRtcSuccess() {
        val m = PlaybackStateMachine()
        m.start()
        m.onFirstFrame()
        assertEquals(State.Playing(Transport.WEBRTC), m.state)
    }

    @Test
    fun fallsBackToHlsThenError() {
        val m = PlaybackStateMachine()
        m.start()
        m.onConnectFailed("ice timeout")
        assertEquals(State.HlsConnecting, m.state)
        m.onConnectFailed("hls 404")
        assertEquals(State.Error("hls 404"), m.state)
    }

    @Test
    fun hlsSuccessAfterWebRtcFailure() {
        val m = PlaybackStateMachine()
        m.start()
        m.onConnectFailed("udp blocked")
        m.onFirstFrame()
        assertEquals(State.Playing(Transport.HLS), m.state)
    }

    @Test
    fun reconnectBackoffAndReset() {
        val m = PlaybackStateMachine()
        m.start()
        m.onFirstFrame()
        val delays = List(6) { m.onInterrupted().also { m.onReconnectDue() } }
        assertEquals(listOf(1_000L, 2_000L, 4_000L, 8_000L, 15_000L, 15_000L), delays)
        m.onFirstFrame()
        assertEquals(1_000L, m.onInterrupted())
    }
}
