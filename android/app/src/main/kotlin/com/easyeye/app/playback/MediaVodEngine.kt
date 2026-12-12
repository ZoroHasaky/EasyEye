package com.easyeye.app.playback

import android.content.Context
import android.graphics.Bitmap
import android.view.SurfaceView
import androidx.media3.common.Player
import com.easyeye.player.HlsPlayer
import okhttp3.OkHttpClient

/** 用 Media3 播放回放列表（docs/05 §3.5），把播放器事件转给 [PlaybackController]。 */
class MediaVodEngine(
    context: Context,
    http: OkHttpClient,
) : VodEngine {
    var controller: PlaybackController? = null
    val view = SurfaceView(context)

    private val hls =
        HlsPlayer(
            context,
            http,
            object : HlsPlayer.Listener {
                override fun onFirstFrame() = Unit

                override fun onError(
                    httpStatus: Int,
                    message: String,
                ) {
                    controller?.onEngineError(httpStatus)
                }

                override fun onStateChanged(
                    playbackState: Int,
                    playWhenReady: Boolean,
                ) {
                    val s =
                        when (playbackState) {
                            Player.STATE_BUFFERING -> EngineState.BUFFERING
                            Player.STATE_READY -> EngineState.READY
                            Player.STATE_ENDED -> EngineState.ENDED
                            else -> EngineState.IDLE
                        }
                    controller?.onEngine(s, playWhenReady)
                }
            },
        ).also { it.player.setVideoSurfaceView(view) }

    override fun open(
        url: String,
        startPositionMs: Long,
    ) = hls.play(url, startPositionMs, recorded = true)

    override fun seekTo(positionMs: Long) = hls.seekTo(positionMs)

    override val positionMs: Long get() = hls.positionMs

    override var playWhenReady: Boolean
        get() = hls.playWhenReady
        set(value) {
            hls.playWhenReady = value
        }

    override fun setSpeed(speed: Float) = hls.setSpeed(speed)

    fun setMuted(muted: Boolean) = hls.setMuted(muted)

    override fun stop() = hls.stop()

    fun release() = hls.release()

    fun snapshot(callback: (Bitmap?) -> Unit) = hls.snapshot(view, callback)
}
