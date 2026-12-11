package com.easyeye.app.live

import android.media.MediaCodecList
import android.media.MediaFormat
import com.easyeye.api.models.Camera
import com.easyeye.api.models.VideoInfo

enum class Stream(
    val path: String,
) {
    MAIN("main"),
    SUB("sub"),
}

/** 播放哪一路码流、用什么方式（docs/05 §1.2 编码检查），与 Web 的 planPlayback 一致。 */
data class Plan(
    val stream: Stream,
    /** 主码流是 H.265 而设备不能解码，已改用子码流 */
    val h265Fallback: Boolean,
    /** 两路码流都无法解码 */
    val unsupported: Boolean,
)

/** 设备能解码哪些视频编码。WebRTC 和 Media3 都用系统的 MediaCodec，能力相同。 */
fun interface DecoderCaps {
    fun canDecode(codec: VideoInfo.Codec): Boolean

    companion object {
        val system =
            DecoderCaps { codec ->
                when (codec) {
                    VideoInfo.Codec.H264 -> true
                    VideoInfo.Codec.H265 -> hevcSupported
                }
            }

        private val hevcSupported: Boolean by lazy {
            runCatching {
                MediaCodecList(MediaCodecList.REGULAR_CODECS).findDecoderForFormat(
                    MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_HEVC, 1920, 1080),
                ) != null
            }.getOrDefault(false)
        }
    }
}

object Playback {
    /**
     * 摄像头是否配置了子码流。按配置判断，不看实时状态：刚添加时子码流要几秒才在线。
     * 成员看不到地址，按连接测试的结果判断；都没有时按有处理，请求失败后自动重试。
     */
    fun hasSub(c: Camera): Boolean {
        c.subUrl?.let { return it.isNotEmpty() }
        if (c.streamInfo.main != null) return c.streamInfo.sub != null
        return true
    }

    fun plan(
        c: Camera,
        wanted: Stream,
        caps: DecoderCaps,
    ): Plan {
        var stream = if (wanted == Stream.SUB && !hasSub(c)) Stream.MAIN else wanted

        // 没有连接测试结果时直接尝试
        fun ok(s: Stream) = codecOf(c, s)?.let(caps::canDecode) ?: true
        if (ok(stream)) return Plan(stream, h265Fallback = false, unsupported = false)
        val mainIsH265 = stream == Stream.MAIN && codecOf(c, Stream.MAIN) == VideoInfo.Codec.H265
        if (mainIsH265 && hasSub(c) && ok(Stream.SUB)) return Plan(Stream.SUB, h265Fallback = true, unsupported = false)
        return Plan(stream, h265Fallback = false, unsupported = true)
    }

    private fun codecOf(
        c: Camera,
        s: Stream,
    ): VideoInfo.Codec? = (if (s == Stream.MAIN) c.streamInfo.main else c.streamInfo.sub)?.video?.codec

    /**
     * 使用子码流时没有声音（docs/05 §1.1）：子码流不转换音频，WebRTC 只能播 G.711 和 Opus，
     * 所以 AAC 摄像头的子码流只有画面。只在连接测试显示主码流有声音、子码流没有可播的声音时提示。
     */
    fun subHasNoSound(c: Camera): Boolean {
        if (c.streamInfo.main?.audio == null) return false
        val sub =
            c.streamInfo.sub
                ?.audio
                ?.codec
                ?.uppercase() ?: return true
        return sub !in setOf("G711A", "G711U", "OPUS")
    }
}
