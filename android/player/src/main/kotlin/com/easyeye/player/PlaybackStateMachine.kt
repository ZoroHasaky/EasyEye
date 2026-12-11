package com.easyeye.player

/**
 * 播放器连接状态机（docs/05 §1.2）：优先 WebRTC，失败或超时后改用 LL-HLS，再失败进入错误状态。
 * 播放中断后按 1、2、4、8 秒退避重连，之后每 15 秒一次。
 *
 * 只包含状态转换逻辑，不依赖 Android，便于单元测试。具体的 WebRTC / Media3 实现在 M3-A4 接入。
 */
class PlaybackStateMachine {
    sealed interface State {
        data object Idle : State

        data object WebRtcConnecting : State

        data object HlsConnecting : State

        data class Playing(
            val transport: Transport,
        ) : State

        data class Reconnecting(
            val attempt: Int,
            val delayMillis: Long,
        ) : State

        data class Error(
            val reason: String,
        ) : State
    }

    enum class Transport { WEBRTC, HLS }

    var state: State = State.Idle
        private set

    private var reconnectAttempt = 0

    fun start() {
        reconnectAttempt = 0
        state = State.WebRtcConnecting
    }

    /** 出现第一帧。 */
    fun onFirstFrame() {
        state =
            when (state) {
                State.WebRtcConnecting -> State.Playing(Transport.WEBRTC)
                State.HlsConnecting -> State.Playing(Transport.HLS)
                else -> return
            }
        reconnectAttempt = 0
    }

    /** 当前方式连接失败或超时（局域网 5 秒、外网 8 秒内没有第一帧）。 */
    fun onConnectFailed(reason: String) {
        state =
            when (state) {
                State.WebRtcConnecting -> State.HlsConnecting
                State.HlsConnecting -> State.Error(reason)
                else -> return
            }
    }

    /** 播放中断（ICE 断开、HLS 请求失败）。返回下一次重连前的等待时间。 */
    fun onInterrupted(): Long {
        val delay = backoffMillis(reconnectAttempt)
        reconnectAttempt++
        state = State.Reconnecting(reconnectAttempt, delay)
        return delay
    }

    /** 重连等待结束，重新从 WebRTC 开始尝试。 */
    fun onReconnectDue() {
        if (state is State.Reconnecting) state = State.WebRtcConnecting
    }

    fun stop() {
        state = State.Idle
        reconnectAttempt = 0
    }

    companion object {
        private val BACKOFF = longArrayOf(1_000, 2_000, 4_000, 8_000)
        private const val STEADY_RETRY_MILLIS = 15_000L

        fun backoffMillis(attempt: Int): Long = BACKOFF.getOrElse(attempt) { STEADY_RETRY_MILLIS }
    }
}
