package com.easyeye.player

/**
 * 播放器连接状态机（docs/05 §1.2），与 Web 的 PlayerController 行为一致：
 * - 优先 WebRTC；超时、ICE 失败或无法创建连接时改用 LL-HLS，之后的重连也直接用 LL-HLS；
 * - 摄像头离线时按退避间隔重试（刚添加或刚启用的摄像头几秒后才拉到流）；
 * - 播放中断后按 1、2、4、8 秒重试，之后每 15 秒一次；
 * - 没有权限等无法恢复的错误停在 Error，等用户点“重试”。
 *
 * 只包含状态转换逻辑，不依赖 Android，便于单元测试。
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

        data class Offline(
            val attempt: Int,
            val delayMillis: Long,
        ) : State

        data class Error(
            val reason: String,
        ) : State
    }

    enum class Transport { WEBRTC, HLS }

    enum class Failure {
        /** 摄像头离线或已停用（接口返回 camera_offline） */
        OFFLINE,

        /** 没有权限、摄像头不存在等，重试也不会好 */
        FATAL,

        /** 网络错误、播放中断 */
        OTHER,
    }

    /** 为什么改用了 LL-HLS，用于画面上的提示 */
    enum class Fallback { WEBRTC_FAILED, WEBRTC_UNAVAILABLE }

    var state: State = State.Idle
        private set

    var fallback: Fallback? = null
        private set

    /** 上一次失败是摄像头离线：重试连接期间界面仍显示“离线”，不在“正在连接”和“离线”之间来回跳 */
    var waitingOnline = false
        private set

    private var attempt = 0
    private var preferHls = false

    /** 开始（或重连时重新开始）一次连接，返回这次使用的方式。[hlsOnly] 为 true 时编码只有 LL-HLS 能播。 */
    fun start(hlsOnly: Boolean = false): Transport {
        val t = if (hlsOnly || preferHls) Transport.HLS else Transport.WEBRTC
        state = if (t == Transport.HLS) State.HlsConnecting else State.WebRtcConnecting
        return t
    }

    /** 出现第一帧。 */
    fun onFirstFrame() {
        state =
            when (state) {
                State.WebRtcConnecting -> State.Playing(Transport.WEBRTC)
                State.HlsConnecting -> State.Playing(Transport.HLS)
                else -> return
            }
        attempt = 0
        waitingOnline = false
    }

    /**
     * WebRTC 没能出画面（超时、ICE 失败；[unavailable] 表示无法创建连接）。
     * 返回 true 时应立即改用 LL-HLS。
     */
    fun onWebRtcFailed(unavailable: Boolean = false): Boolean {
        if (state != State.WebRtcConnecting) return false
        preferHls = true
        fallback = if (unavailable) Fallback.WEBRTC_UNAVAILABLE else Fallback.WEBRTC_FAILED
        state = State.HlsConnecting
        return true
    }

    /** 连接失败或播放中断。返回下一次重试前的等待时间；无法恢复的错误返回 null。 */
    fun onFailed(
        kind: Failure,
        reason: String = "",
    ): Long? {
        if (state == State.Idle) return null
        waitingOnline = kind == Failure.OFFLINE
        if (kind == Failure.FATAL) {
            state = State.Error(reason)
            return null
        }
        val delay = backoffMillis(attempt)
        attempt++
        state = if (kind == Failure.OFFLINE) State.Offline(attempt, delay) else State.Reconnecting(attempt, delay)
        return delay
    }

    /** 用户点“重试”，或摄像头重新上线：返回 true 时应立即重新开始，不等定时器。 */
    fun retryNow(): Boolean {
        val s = state
        if (s !is State.Offline && s !is State.Reconnecting && s !is State.Error) return false
        attempt = 0
        return true
    }

    /**
     * 当前地址上 WebRTC 之前已经失败过（docs/05 §3.2）：直接用 LL-HLS，不再等超时。
     * 提示与 WebRTC 失败时相同。换了地址时由调用方新建状态机或传 false。
     */
    fun preferHls(on: Boolean) {
        preferHls = on
        fallback = if (on) fallback ?: Fallback.WEBRTC_FAILED else null
    }

    fun stop() {
        state = State.Idle
        attempt = 0
        waitingOnline = false
    }

    companion object {
        private val BACKOFF = longArrayOf(1_000, 2_000, 4_000, 8_000)
        private const val STEADY_RETRY_MILLIS = 15_000L

        fun backoffMillis(attempt: Int): Long = BACKOFF.getOrElse(attempt) { STEADY_RETRY_MILLIS }
    }
}
