package com.easyeye.app.live

import com.easyeye.api.models.AudioInfo
import com.easyeye.api.models.Camera
import com.easyeye.api.models.CameraStreamInfo
import com.easyeye.api.models.StreamInfo
import com.easyeye.api.models.VideoInfo
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PlaybackTest {
    private fun video(codec: VideoInfo.Codec) = VideoInfo(codec, 1920, 1080, 25.0, 2.0, false)

    private fun cam(
        main: StreamInfo? = null,
        sub: StreamInfo? = null,
        subUrl: String? = null,
    ) = Camera(
        id = 1,
        name = "c",
        roomId = 0,
        sort = 0,
        enabled = true,
        recordEnabled = true,
        recordAudio = true,
        retentionDays = 7,
        recordingsLimitBytes = 0,
        motionEnabled = false,
        motionSensitivity = 5,
        motionMasks = emptyList(),
        streamInfo = CameraStreamInfo(main = main, sub = sub),
        subUrl = subUrl,
    )

    private val noHevc = DecoderCaps { it == VideoInfo.Codec.H264 }
    private val all = DecoderCaps { true }
    private val h264 = StreamInfo(video(VideoInfo.Codec.H264))
    private val h265 = StreamInfo(video(VideoInfo.Codec.H265))

    @Test
    fun subWithoutSubStreamUsesMain() {
        assertEquals(Stream.MAIN, Playback.plan(cam(main = h264, subUrl = ""), Stream.SUB, all).stream)
        // 成员看不到地址：按连接测试结果判断
        assertEquals(Stream.MAIN, Playback.plan(cam(main = h264), Stream.SUB, all).stream)
        // 没有测试结果时按有子码流处理
        assertEquals(Stream.SUB, Playback.plan(cam(), Stream.SUB, all).stream)
    }

    @Test
    fun h265FallsBackToSub() {
        val p = Playback.plan(cam(main = h265, sub = h264, subUrl = "rtsp://x/sub"), Stream.MAIN, noHevc)
        assertEquals(Plan(Stream.SUB, h265Fallback = true, unsupported = false), p)
        // 设备支持 H.265 时不回退
        assertEquals(Stream.MAIN, Playback.plan(cam(main = h265, sub = h264, subUrl = "rtsp://x/sub"), Stream.MAIN, all).stream)
    }

    @Test
    fun unsupported() {
        assertTrue(Playback.plan(cam(main = h265, subUrl = ""), Stream.MAIN, noHevc).unsupported)
        assertTrue(Playback.plan(cam(main = h265, sub = h265, subUrl = "rtsp://x/sub"), Stream.MAIN, noHevc).unsupported)
    }

    @Test
    fun subSound() {
        val aac = AudioInfo("AAC", 48000, 1)
        val g711 = AudioInfo("G711A", 8000, 1)
        assertTrue(Playback.subHasNoSound(cam(main = h264.copy(audio = aac), sub = h264.copy(audio = aac))))
        assertTrue(Playback.subHasNoSound(cam(main = h264.copy(audio = aac), sub = h264)))
        assertFalse(Playback.subHasNoSound(cam(main = h264.copy(audio = g711), sub = h264.copy(audio = g711))))
        // 主码流本来就没有声音
        assertFalse(Playback.subHasNoSound(cam(main = h264, sub = h264)))
    }
}
