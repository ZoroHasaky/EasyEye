package com.easyeye.player

import android.content.Context
import android.os.SystemClock
import androidx.annotation.OptIn
import androidx.media3.common.Format
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DecoderReuseEvaluation
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.analytics.AnalyticsListener
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import okhttp3.OkHttpClient

/**
 * 用 Media3 播放 LL-HLS 直播或 HLS 点播（docs/05 §3.5）。请求头里带上认证信息。
 * 记录首帧时间、拖动后出画面的时间和解码器名称。
 */
@OptIn(UnstableApi::class)
class HlsPlayer(
    context: Context,
    http: OkHttpClient,
    headers: Map<String, String>,
    private val listener: Listener,
) {
    interface Listener {
        fun onFirstFrame(
            elapsedMs: Long,
            width: Int,
            height: Int,
        )

        fun onSeekRendered(elapsedMs: Long)

        fun onDecoder(
            name: String,
            format: String,
        )

        fun onError(message: String)
    }

    val player: ExoPlayer =
        ExoPlayer
            .Builder(context)
            .setMediaSourceFactory(
                DefaultMediaSourceFactory(context)
                    .setDataSourceFactory(OkHttpDataSource.Factory(http).setDefaultRequestProperties(headers)),
            ).build()

    private var startedAt = 0L
    private var seekAt = 0L
    private var firstDone = false

    init {
        player.addListener(
            object : Player.Listener {
                override fun onRenderedFirstFrame() {
                    val now = SystemClock.elapsedRealtime()
                    val size = player.videoSize
                    if (!firstDone) {
                        firstDone = true
                        listener.onFirstFrame(now - startedAt, size.width, size.height)
                    } else if (seekAt > 0) {
                        listener.onSeekRendered(now - seekAt)
                        seekAt = 0
                    }
                }

                override fun onPlayerError(error: PlaybackException) = listener.onError("${error.errorCodeName}: ${error.message}")
            },
        )
        player.addAnalyticsListener(
            object : AnalyticsListener {
                override fun onVideoDecoderInitialized(
                    eventTime: AnalyticsListener.EventTime,
                    decoderName: String,
                    initializedTimestampMs: Long,
                    initializationDurationMs: Long,
                ) = listener.onDecoder(decoderName, "")

                override fun onVideoInputFormatChanged(
                    eventTime: AnalyticsListener.EventTime,
                    format: Format,
                    decoderReuseEvaluation: DecoderReuseEvaluation?,
                ) = listener.onDecoder("", "${format.sampleMimeType} ${format.codecs ?: ""} ${format.width}x${format.height}")
            },
        )
    }

    fun play(
        url: String,
        startPositionMs: Long = 0,
    ) {
        firstDone = false
        startedAt = SystemClock.elapsedRealtime()
        player.setMediaItem(MediaItem.fromUri(url), startPositionMs)
        player.prepare()
        player.playWhenReady = true
    }

    fun seekTo(positionMs: Long) {
        seekAt = SystemClock.elapsedRealtime()
        player.seekTo(positionMs)
    }

    fun setSpeed(speed: Float) = player.setPlaybackSpeed(speed)

    fun release() = player.release()
}
