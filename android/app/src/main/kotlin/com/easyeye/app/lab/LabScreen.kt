package com.easyeye.app.lab

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.view.ViewGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.ui.PlayerView
import com.easyeye.player.HlsPlayer
import com.easyeye.player.Rtc
import com.easyeye.player.WhepPlayer
import okhttp3.Call
import okhttp3.Callback
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import org.json.JSONObject
import org.webrtc.SurfaceViewRenderer
import java.io.IOException
import java.time.Instant
import java.util.concurrent.TimeUnit

// M0-4 技术验证页面：连接 easyeye-lab，测试 WebRTC、LL-HLS 和回放在手机上的表现。M3 起替换为正式界面。

private enum class Mode { NONE, WEBRTC, HLS, VOD }

// M0 验证用的临时代码，不再拆分
@Suppress("TooManyFunctions")
private class LabController(
    private val context: Context,
) {
    val logs = mutableStateListOf<String>()
    var mode by mutableStateOf(Mode.NONE)
    var stats by mutableStateOf("")
    private val main = Handler(Looper.getMainLooper())
    private val http =
        OkHttpClient
            .Builder()
            .connectTimeout(5, TimeUnit.SECONDS)
            .readTimeout(15, TimeUnit.SECONDS)
            .build()
    private var whep: WhepPlayer? = null
    var hls: HlsPlayer? = null
        private set
    var vodDurationMs = 0L

    init {
        log("设备 ${Build.MANUFACTURER} ${Build.MODEL}，Android ${Build.VERSION.RELEASE}（API ${Build.VERSION.SDK_INT}）")
    }

    fun log(line: String) {
        logs.add(0, line)
    }

    private fun headers(token: String) = mapOf("Cookie" to "lab=$token")

    fun startWebRtc(
        server: String,
        token: String,
        cam: Int,
        stream: String,
        view: SurfaceViewRenderer,
    ) {
        stop()
        mode = Mode.WEBRTC
        val tag = "WebRTC #$cam/$stream"
        whep =
            WhepPlayer(
                http,
                headers(token),
                object : WhepPlayer.Listener {
                    override fun onFirstFrame(
                        elapsedMs: Long,
                        width: Int,
                        height: Int,
                    ) {
                        log("$tag 首帧 $elapsedMs ms ${width}x$height")
                        main.postDelayed({
                            whep?.stats { s ->
                                log("$tag $s")
                                stats = s
                            }
                        }, 3000)
                    }

                    override fun onState(state: String) {
                        stats = "$tag $state"
                    }

                    override fun onError(message: String) = log("$tag 错误 $message")
                },
            ).also { it.start("$server/api/v1/media/cameras/$cam/$stream/whep", view) }
    }

    fun ensureHls(token: String): HlsPlayer {
        hls?.let { return it }
        return HlsPlayer(
            context,
            http,
            headers(token),
            object : HlsPlayer.Listener {
                override fun onFirstFrame(
                    elapsedMs: Long,
                    width: Int,
                    height: Int,
                ) = log("${mode.name} 首帧 $elapsedMs ms ${width}x$height")

                override fun onSeekRendered(elapsedMs: Long) = log("拖动后出画面 $elapsedMs ms")

                override fun onDecoder(
                    name: String,
                    format: String,
                ) {
                    if (name.isNotEmpty()) log("解码器 $name")
                    if (format.isNotEmpty()) log("格式 $format")
                }

                override fun onError(message: String) = log("${mode.name} 错误 $message")
            },
        ).also { hls = it }
    }

    fun startHls(
        server: String,
        token: String,
        cam: Int,
        stream: String,
    ) {
        stopWebRtc()
        mode = Mode.HLS
        ensureHls(token).play("$server/api/v1/media/cameras/$cam/$stream/hls/index.m3u8")
        main.postDelayed({ hls?.let { stats = "直播延迟 ${it.player.currentLiveOffset} ms" } }, 8000)
    }

    fun startVod(
        server: String,
        token: String,
        cam: Int,
        agoSeconds: Long,
    ) {
        stopWebRtc()
        mode = Mode.VOD
        val at = Instant.now().minusSeconds(agoSeconds).toString()
        val req =
            Request
                .Builder()
                .url("$server/api/v1/cameras/$cam/playback?at=$at")
                .header("Cookie", "lab=$token")
                .build()
        http.newCall(req).enqueue(
            object : Callback {
                override fun onFailure(
                    call: Call,
                    e: IOException,
                ) = main.post { log("回放 错误 ${e.message}") }.let { }

                override fun onResponse(
                    call: Call,
                    response: Response,
                ) {
                    val body = response.use { it.body.string() }
                    main.post {
                        if (!response.isSuccessful) return@post log("回放 HTTP ${response.code} $body")
                        val j = JSONObject(body)
                        val offsetMs = (j.getDouble("offset") * 1000).toLong()
                        vodDurationMs = 0
                        log("回放窗口 ${j.getInt("files")} 个文件，起点偏移 ${offsetMs / 1000} s")
                        ensureHls(token).play(server + j.getString("playlist"), offsetMs)
                    }
                }
            },
        )
    }

    /** 依次拖动到 10%、80%、35%，每次间隔 3 秒，记录出画面时间。 */
    fun seekTest() {
        val p = hls ?: return
        val dur = p.player.duration
        if (dur <= 0) return log("还没有拿到时长")
        listOf(0.1, 0.8, 0.35).forEachIndexed { i, f ->
            main.postDelayed({
                log("拖动到 ${(f * 100).toInt()}%")
                p.seekTo((dur * f).toLong())
            }, i * 3000L)
        }
    }

    fun setSpeed(speed: Float) {
        hls?.setSpeed(speed)
        log("倍速 ${speed}x")
    }

    private fun stopWebRtc() {
        whep?.stop()
        whep = null
    }

    fun stop() {
        stopWebRtc()
        hls?.player?.stop()
        mode = Mode.NONE
        stats = ""
    }

    fun release() {
        stop()
        hls?.release()
        hls = null
    }

    fun copyLogs() {
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
        cm.setPrimaryClip(ClipData.newPlainText("easyeye-lab", logs.reversed().joinToString("\n")))
        log("已复制到剪贴板")
    }
}

@Composable
fun LabScreen() {
    val context = LocalContext.current
    val prefs = remember { context.getSharedPreferences("lab", Context.MODE_PRIVATE) }
    val lab =
        remember {
            Rtc.init(context)
            LabController(context)
        }
    DisposableEffect(Unit) { onDispose { lab.release() } }

    var server by remember { mutableStateOf(prefs.getString("server", "http://192.168.10.204:8800")!!) }
    var token by remember { mutableStateOf(prefs.getString("token", "")!!) }
    var cam by remember { mutableStateOf(1) }
    var stream by remember { mutableStateOf("main") }
    var renderer by remember { mutableStateOf<SurfaceViewRenderer?>(null) }

    fun save() =
        prefs
            .edit()
            .putString("server", server)
            .putString("token", token)
            .apply()

    Column(Modifier.fillMaxSize().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text("易家看 M0 播放验证", style = MaterialTheme.typography.titleMedium)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(server, { server = it }, label = { Text("实验台地址") }, singleLine = true, modifier = Modifier.weight(1.6f))
            OutlinedTextField(token, { token = it }, label = { Text("令牌") }, singleLine = true, modifier = Modifier.weight(1f))
        }
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            for (n in 1..5) FilterChip(cam == n, { cam = n }, label = { Text("#$n") })
            listOf("main", "sub").forEach { s -> FilterChip(stream == s, { stream = s }, label = { Text(s) }) }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Button({
                save()
                renderer?.let { lab.startWebRtc(server, token, cam, stream, it) }
            }) { Text("WebRTC") }
            Button({
                save()
                lab.startHls(server, token, cam, stream)
            }) { Text("LL-HLS") }
            Button({
                save()
                lab.startVod(server, token, cam, 240)
            }) { Text("回放") }
            OutlinedButton({ lab.stop() }) { Text("停止") }
        }
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f)) {
            // SurfaceViewRenderer 始终存在，WebRTC 模式时显示在上层
            AndroidView(
                factory = { ctx -> SurfaceViewRenderer(ctx).also { renderer = it } },
                modifier = Modifier.fillMaxSize(),
            )
            if (lab.mode == Mode.HLS || lab.mode == Mode.VOD) {
                AndroidView(
                    factory = { ctx ->
                        PlayerView(ctx).apply {
                            layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
                            setBackgroundColor(android.graphics.Color.BLACK)
                        }
                    },
                    update = { it.player = lab.hls?.player },
                    modifier = Modifier.fillMaxSize(),
                )
            }
        }
        if (lab.mode == Mode.VOD) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                OutlinedButton({ lab.seekTest() }) { Text("拖动测试") }
                OutlinedButton({ lab.setSpeed(1f) }) { Text("1×") }
                OutlinedButton({ lab.setSpeed(4f) }) { Text("4×") }
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(lab.stats, fontSize = 12.sp, fontFamily = FontFamily.Monospace, modifier = Modifier.weight(1f))
            OutlinedButton({ lab.copyLogs() }) { Text("复制结果") }
        }
        LazyColumn(Modifier.weight(1f)) {
            items(lab.logs) { line ->
                Text(
                    line,
                    fontSize = 12.sp,
                    fontFamily = FontFamily.Monospace,
                    color = if (line.contains("错误")) Color(0xFFE5484D) else Color.Unspecified,
                )
            }
        }
    }
}
