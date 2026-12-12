package com.easyeye.app.live

import android.content.Context
import android.graphics.Bitmap
import android.os.Handler
import android.os.Looper
import android.view.SurfaceView
import android.view.View
import android.widget.FrameLayout
import com.easyeye.app.net.ApiHost
import com.easyeye.player.HlsPlayer
import com.easyeye.player.PlaybackStateMachine
import com.easyeye.player.PlaybackStateMachine.Failure
import com.easyeye.player.PlaybackStateMachine.State
import com.easyeye.player.PlaybackStateMachine.Transport
import com.easyeye.player.Rtc
import com.easyeye.player.WhepError
import com.easyeye.player.WhepPlayer
import okhttp3.OkHttpClient
import org.webrtc.SurfaceViewRenderer

/** 播放器状态，供界面显示。[waitingOnline] 为 true 时摄像头离线，正在等待它重新上线。 */
data class PlayerUi(
    val state: State = State.Idle,
    val fallback: PlaybackStateMachine.Fallback? = null,
    val waitingOnline: Boolean = false,
)

/**
 * 播放一路实时画面（docs/05 §1.2、§3.5）：先用 WebRTC，没出画面时改用 LL-HLS；中断后自动重连。
 * 画面放在 [view] 里：WebRTC 用 SurfaceViewRenderer，LL-HLS 用 Media3 渲染到 SurfaceView，同一时间只显示一个。
 * 所有方法都在主线程调用。每个连接阶段一个小函数（开始、出画面、失败、改用 LL-HLS、定时器）。
 */
@Suppress("TooManyFunctions")
class LivePlayer(
    context: Context,
    private val http: OkHttpClient,
    private val onState: (PlayerUi) -> Unit,
) {
    val view = FrameLayout(context)

    private val main = Handler(Looper.getMainLooper())
    private val machine = PlaybackStateMachine()
    private val rtcAvailable = Rtc.init(context)
    private var rtcView: SurfaceViewRenderer? = null
    private val hlsView = SurfaceView(context)
    private val whep: WhepPlayer? =
        if (rtcAvailable) {
            WhepPlayer(
                http,
                object : WhepPlayer.Listener {
                    override fun onFirstFrame() = firstFrame()

                    override fun onDisconnected() {
                        if (machine.state is State.Playing) failed(Failure.OTHER, "connection lost") else rtcFailed()
                    }

                    override fun onError(error: WhepError) {
                        when (error) {
                            is WhepError.Http -> httpFailed(error.status, error.code)

                            // SDP 协商失败等手机侧的问题改用 LL-HLS
                            is WhepError.Other -> rtcFailed()
                        }
                    }
                },
            )
        } else {
            null
        }
    private val hls =
        HlsPlayer(
            context,
            http,
            object : HlsPlayer.Listener {
                override fun onFirstFrame() = firstFrame()

                // 播放列表返回 404：摄像头离线或已停用
                override fun onError(
                    httpStatus: Int,
                    message: String,
                ) = httpFailed(httpStatus, if (httpStatus == 404) "camera_offline" else message)
            },
        ).also { it.player.setVideoSurfaceView(hlsView) }

    private var cameraId = 0L
    private var stream = Stream.SUB
    private var muted = true
    private val pending = mutableListOf<Runnable>()

    /** WebRTC 等待第一帧的时间：局域网 5 秒，外网 8 秒（docs/05 §1.2） */
    var firstFrameTimeoutMs = 5_000L

    init {
        view.addView(hlsView, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        hlsView.visibility = View.GONE
    }

    val state: State get() = machine.state

    /**
     * 开始播放。[webRtcFailedBefore] 为 true 时当前地址上 WebRTC 之前没能出画面（例如只有 HTTPS 反代），
     * 直接用 LL-HLS（docs/05 §3.2）。
     */
    fun play(
        cameraId: Long,
        stream: Stream,
        webRtcFailedBefore: Boolean = false,
    ) {
        stop()
        this.cameraId = cameraId
        this.stream = stream
        machine.preferHls(webRtcFailedBefore)
        start()
    }

    /** WebRTC 在当前地址上没能出画面时调用，由页面记下这个地址 */
    var onWebRtcFailed: () -> Unit = {}

    fun setMuted(value: Boolean) {
        muted = value
        whep?.setMuted(value)
        hls.setMuted(value)
    }

    /** 用户点“重试”，或摄像头重新上线时立即重试。 */
    fun retryNow() {
        if (machine.retryNow()) start()
    }

    /** 离开页面、进入后台时停止，释放连接（docs/05 §3.5）。 */
    fun stop() {
        cancelTimers()
        whep?.stop()
        removeRtcView()
        hls.stop()
        hlsView.visibility = View.GONE
        machine.stop()
        emit()
    }

    fun release() {
        stop()
        hls.release()
    }

    fun snapshot(callback: (Bitmap?) -> Unit) {
        when ((machine.state as? State.Playing)?.transport) {
            Transport.WEBRTC -> whep?.snapshot(callback) ?: callback(null)
            Transport.HLS -> hls.snapshot(hlsView, callback)
            null -> callback(null)
        }
    }

    private fun start() {
        cancelTimers()
        when (machine.start()) {
            // 无法创建 WebRTC（Rtc.init 失败）：直接改用 LL-HLS，不等超时
            Transport.WEBRTC -> if (rtcAvailable) startRtc() else rtcFailed()
            Transport.HLS -> startHls()
        }
    }

    private fun startRtc() {
        emit()
        hls.stop()
        hlsView.visibility = View.GONE
        // SurfaceViewRenderer 释放后不能再 init，每次连接新建一个
        removeRtcView()
        val v = SurfaceViewRenderer(view.context)
        view.addView(v, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        rtcView = v
        whep!!.start("${ApiHost.BASE_URL}media/cameras/$cameraId/${stream.path}/whep", v)
        whep.setMuted(muted)
        later(firstFrameTimeoutMs) { if (machine.state == State.WebRtcConnecting) rtcFailed() }
    }

    private fun startHls() {
        emit()
        whep?.stop()
        removeRtcView()
        hlsView.visibility = View.VISIBLE
        hls.setMuted(muted)
        hls.play("${ApiHost.BASE_URL}media/cameras/$cameraId/${stream.path}/hls/index.m3u8")
    }

    private fun removeRtcView() {
        rtcView?.let { view.removeView(it) }
        rtcView = null
    }

    private fun firstFrame() {
        machine.onFirstFrame()
        emit()
    }

    private fun rtcFailed() {
        if (machine.onWebRtcFailed(unavailable = !rtcAvailable)) {
            if (rtcAvailable) onWebRtcFailed()
            cancelTimers()
            startHls()
        }
    }

    private fun httpFailed(
        status: Int,
        code: String,
    ) {
        val kind =
            when {
                code == "camera_offline" -> Failure.OFFLINE
                status == 401 || status == 403 || (status == 404 && code == "not_found") -> Failure.FATAL
                else -> Failure.OTHER
            }
        failed(kind, code)
    }

    private fun failed(
        kind: Failure,
        reason: String,
    ) {
        cancelTimers()
        whep?.stop()
        removeRtcView()
        hls.stop()
        val delay = machine.onFailed(kind, reason)
        emit()
        if (delay != null) later(delay) { start() }
    }

    private fun emit() = onState(PlayerUi(machine.state, machine.fallback, machine.waitingOnline))

    private fun later(
        ms: Long,
        block: () -> Unit,
    ) {
        val r =
            object : Runnable {
                override fun run() {
                    pending.remove(this)
                    block()
                }
            }
        pending += r
        main.postDelayed(r, ms)
    }

    private fun cancelTimers() {
        pending.forEach(main::removeCallbacks)
        pending.clear()
    }
}
