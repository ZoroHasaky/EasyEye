package com.easyeye.app.playback

import com.easyeye.app.net.ApiError
import com.easyeye.app.net.ApiResult
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/** 回放状态（docs/05 §2.4）。ENDED：播到最后，之后没有录像；NO_RECORDING：选的时刻及之后都没有录像。 */
enum class PlaybackState { IDLE, LOADING, PLAYING, PAUSED, BUFFERING, ENDED, NO_RECORDING, ERROR }

/** 回放窗口（docs/03 §5.1）：[start] 对应列表的播放位置 0，[offsetMs] 是请求的时刻在列表中的位置。 */
data class Window(
    val start: Long,
    val end: Long,
    val offsetMs: Long,
    val playlist: String,
    val live: Boolean,
)

/** 回放用到的服务端接口，测试中替换。 */
interface WindowSource {
    suspend fun window(
        cameraId: Long,
        at: Long,
    ): ApiResult<Window>

    /** 读取并解析 HLS 列表，用于换算实际时刻；失败时返回 null，按窗口开始换算 */
    suspend fun playlist(url: String): VodPlaylist?
}

/** 播放器（Media3），测试中替换。 */
interface VodEngine {
    fun open(
        url: String,
        startPositionMs: Long,
    )

    fun seekTo(positionMs: Long)

    val positionMs: Long
    var playWhenReady: Boolean

    fun setSpeed(speed: Float)

    fun stop()
}

/** 播放器报告的状态，对应 Media3 的 Player.STATE_* */
enum class EngineState { IDLE, BUFFERING, READY, ENDED }

/**
 * 回放一个摄像头的录像（docs/05 §2.4 播放逻辑，与 Web 的 PlaybackController 一致）：
 * 按时刻请求回放窗口，目标在当前窗口内时直接跳转，不在就请求新窗口；播到窗口末尾时以 windowEnd 请求下一个窗口。
 * 所有方法都在主线程调用。
 */
class PlaybackController(
    private val cameraId: Long,
    private val source: WindowSource,
    private val engine: VodEngine,
    private val scope: CoroutineScope,
    private val now: () -> Long = System::currentTimeMillis,
) {
    private val _state = MutableStateFlow(PlaybackState.IDLE)
    val state: StateFlow<PlaybackState> = _state.asStateFlow()

    /** 状态为 ERROR 时的错误 */
    var error: ApiError? = null
        private set

    var window: Window? = null
        private set
    private var playlist: VodPlaylist? = null
    private var gen = 0
    private var speed = 1f

    /** 当前播放到的实际时刻（毫秒）。还没有窗口时返回 null。 */
    fun position(): Long? {
        val w = window ?: return null
        val pos = engine.positionMs
        return playlist?.toTime(pos, w.start) ?: (w.start + pos)
    }

    /** 跳到某一时刻：在当前窗口内直接跳转，不在就请求新窗口。 */
    fun seek(at: Long) {
        val w = window
        val inside = w != null && at >= w.start && (at < w.end || (w.live && at <= now()))
        if (inside && _state.value != PlaybackState.ERROR && _state.value != PlaybackState.LOADING) {
            engine.seekTo(playlist?.toPosition(at, w.start) ?: (at - w.start))
            engine.playWhenReady = true
            return
        }
        open(at, chained = false)
    }

    /** 从某一时刻重新请求窗口。删除录像后用：当前窗口里的文件可能已经不在了，不能在窗口内跳转（docs/05 §3.4）。 */
    fun reload(at: Long) = open(at, chained = false)

    fun setSpeed(s: Float) {
        speed = s
        engine.setSpeed(s)
    }

    fun toggle() {
        if (window == null) return
        when (_state.value) {
            PlaybackState.ENDED -> return
            else -> engine.playWhenReady = !engine.playWhenReady
        }
    }

    fun stop() {
        gen++
        engine.stop()
        window = null
        playlist = null
        _state.value = PlaybackState.IDLE
    }

    /** 播放器状态变化 */
    fun onEngine(
        s: EngineState,
        playWhenReady: Boolean,
    ) {
        if (window == null || _state.value == PlaybackState.LOADING || _state.value == PlaybackState.ERROR) return
        when (s) {
            EngineState.READY -> _state.value = if (playWhenReady) PlaybackState.PLAYING else PlaybackState.PAUSED
            EngineState.BUFFERING -> if (playWhenReady) _state.value = PlaybackState.BUFFERING
            // 播到窗口末尾：以 windowEnd 请求下一个窗口（docs/03 §5.1）
            EngineState.ENDED -> window?.let { open(it.end, chained = true) }
            EngineState.IDLE -> Unit
        }
    }

    /** 播放器报错，例如录像在播放期间被清理（404） */
    fun onEngineError(httpStatus: Int) {
        if (window == null) return
        error = ApiError(httpStatus, if (httpStatus == HTTP_NOT_FOUND) "not_found" else "playback_error")
        _state.value = PlaybackState.ERROR
    }

    private fun open(
        at: Long,
        chained: Boolean,
    ) {
        val g = ++gen
        _state.value = PlaybackState.LOADING
        scope.launch {
            val r = source.window(cameraId, at)
            if (g != gen) return@launch
            when (r) {
                is ApiResult.Err -> {
                    if (r.error.code == NO_RECORDING) {
                        // 接着播下一段时没有了，就停在末尾
                        if (chained) {
                            _state.value = PlaybackState.ENDED
                        } else {
                            engine.stop()
                            window = null
                            playlist = null
                            _state.value = PlaybackState.NO_RECORDING
                        }
                    } else {
                        error = r.error
                        _state.value = PlaybackState.ERROR
                    }
                }

                is ApiResult.Ok -> {
                    val w = r.value
                    val pl = source.playlist(w.playlist)
                    if (g != gen) return@launch
                    window = w
                    playlist = pl
                    engine.open(w.playlist, w.offsetMs)
                    engine.setSpeed(speed)
                    engine.playWhenReady = true
                    _state.value = PlaybackState.BUFFERING
                }
            }
        }
    }

    companion object {
        const val NO_RECORDING = "no_recording"
        private const val HTTP_NOT_FOUND = 404
        val SPEEDS = listOf(0.5f, 1f, 2f, 4f)
    }
}
