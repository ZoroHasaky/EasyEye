package com.easyeye.player

import android.content.Context
import android.graphics.Bitmap
import android.os.Handler
import android.os.Looper
import android.view.PixelCopy
import android.view.SurfaceView
import androidx.annotation.OptIn
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.HttpDataSource
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.hls.HlsMediaSource
import okhttp3.OkHttpClient

/**
 * 用 Media3 播放 LL-HLS 直播或 HLS 点播（docs/05 §3.5）。
 * [http] 是 App 访问服务器用的客户端：地址可以是接口的占位地址，由它换成当前地址并带上令牌。
 * 所有回调都在主线程。
 */
@OptIn(UnstableApi::class)
class HlsPlayer(
    context: Context,
    http: OkHttpClient,
    private val listener: Listener,
) {
    interface Listener {
        fun onFirstFrame()

        /** [httpStatus] 是播放列表或分片请求的 HTTP 状态码，不是 HTTP 错误时为 0 */
        fun onError(
            httpStatus: Int,
            message: String,
        )

        /** 播放状态变化（Player.STATE_*），回放用来显示缓冲、暂停和播完 */
        fun onStateChanged(
            playbackState: Int,
            playWhenReady: Boolean,
        ) = Unit
    }

    private val sourceFactory = HlsMediaSource.Factory(OkHttpDataSource.Factory(http))

    val player: ExoPlayer = ExoPlayer.Builder(context).build()

    init {
        player.volume = 0f
        player.addListener(
            object : Player.Listener {
                override fun onRenderedFirstFrame() = listener.onFirstFrame()

                override fun onPlaybackStateChanged(playbackState: Int) = listener.onStateChanged(playbackState, player.playWhenReady)

                override fun onPlayWhenReadyChanged(
                    playWhenReady: Boolean,
                    reason: Int,
                ) = listener.onStateChanged(player.playbackState, playWhenReady)

                override fun onPlayerError(error: PlaybackException) {
                    val status = (error.cause as? HttpDataSource.InvalidResponseCodeException)?.responseCode ?: 0
                    listener.onError(status, error.errorCodeName)
                }
            },
        )
    }

    /**
     * 直播从最新位置开始，点播从 [startPositionMs] 开始。
     * [recorded] 为 true 时是录像回放：包含正在写入录像的列表是 EVENT 类型，Media3 按直播处理，
     * 固定为 1 倍速，不为追赶直播边缘自动调整速度。
     */
    fun play(
        url: String,
        startPositionMs: Long = 0,
        recorded: Boolean = false,
    ) {
        val item =
            MediaItem
                .Builder()
                .setUri(url)
                .apply {
                    if (recorded) {
                        setLiveConfiguration(
                            MediaItem.LiveConfiguration
                                .Builder()
                                .setMinPlaybackSpeed(1f)
                                .setMaxPlaybackSpeed(1f)
                                .build(),
                        )
                    }
                }.build()
        player.setMediaSource(sourceFactory.createMediaSource(item), if (recorded) recordedStart(startPositionMs) else startPositionMs)
        player.prepare()
        player.playWhenReady = true
    }

    companion object {
        /**
         * 录像回放的开始位置。包含正在写入录像的列表按直播处理，这时 Media3 把开始位置 0 当成“没有指定”，
         * 改从直播边缘开始（MaskingMediaSource 用 0 表示默认位置），播出来的是最新的画面而不是这段录像的开头。
         * 所以从头播放时传 1 毫秒。
         */
        internal fun recordedStart(startPositionMs: Long): Long = startPositionMs.coerceAtLeast(1)
    }

    fun setMuted(muted: Boolean) {
        player.volume = if (muted) 0f else 1f
    }

    fun seekTo(positionMs: Long) = player.seekTo(positionMs)

    /** 当前播放位置（毫秒，相对于列表开始） */
    val positionMs: Long get() = player.currentPosition

    var playWhenReady: Boolean
        get() = player.playWhenReady
        set(value) {
            player.playWhenReady = value
        }

    fun setSpeed(speed: Float) = player.setPlaybackSpeed(speed)

    fun stop() {
        player.stop()
        player.clearMediaItems()
    }

    fun release() = player.release()

    /** 截图：对 SurfaceView 用 PixelCopy（docs/05 §3.5）。 */
    fun snapshot(
        view: SurfaceView,
        callback: (Bitmap?) -> Unit,
    ) {
        val size = player.videoSize
        val w = if (size.width > 0) size.width else view.width
        val h = if (size.height > 0) size.height else view.height
        if (w <= 0 || h <= 0 || !view.holder.surface.isValid) return callback(null)
        val bmp = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
        PixelCopy.request(
            view,
            bmp,
            { result -> callback(if (result == PixelCopy.SUCCESS) bmp else null) },
            Handler(Looper.getMainLooper()),
        )
    }
}
