package com.easyeye.app.ui.cameras

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import coil3.compose.AsyncImage
import com.easyeye.api.models.Camera
import com.easyeye.app.R
import com.easyeye.app.cameras.GridLayout
import com.easyeye.app.di.ServerHttpEntryPoint
import com.easyeye.app.live.DecoderCaps
import com.easyeye.app.live.LivePlayer
import com.easyeye.app.live.Playback
import com.easyeye.app.live.PlayerUi
import com.easyeye.app.live.Stream
import com.easyeye.app.net.ApiHost
import com.easyeye.player.PlaybackStateMachine.State
import dagger.hilt.android.EntryPointAccessors
import kotlin.math.abs

private object Swipe {
    /** 横向滑动超过这个距离时翻页 */
    val PAGE_DP = 48.dp
}

/**
 * 实况页的多画面（docs/05 §3.4）：按 [layout] 同时播放一页摄像头的子码流，始终静音；左右滑动或点页码翻页，
 * 只播放当前页。点击某一格进入单画面。[playing] 为 false（页面不可见、地址还没选好）时全部停止。
 */
@Composable
fun MultiView(
    cameras: List<Camera>,
    layout: GridLayout,
    landscape: Boolean,
    address: String?,
    lan: Boolean,
    playing: Boolean,
    webRtcFailed: (String?) -> Boolean,
    markWebRtcFailed: (String) -> Unit,
    onOpen: (Camera) -> Unit,
) {
    val pages = layout.pages(cameras)
    var page by rememberSaveable(layout) { mutableStateOf(0) }
    if (page >= pages.size) page = (pages.size - 1).coerceAtLeast(0)
    val current = pages.getOrNull(page).orEmpty()
    val pageCount by rememberUpdatedState(pages.size)
    val threshold = with(LocalDensity.current) { Swipe.PAGE_DP.toPx() }

    Column(Modifier.fillMaxSize()) {
        if (pages.size > 1) {
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 8.dp),
                horizontalArrangement = Arrangement.Center,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                TextButton(onClick = { page-- }, enabled = page > 0, modifier = Modifier.testTag("grid-prev")) {
                    Text("‹ " + stringResource(R.string.cams_prev_page))
                }
                Text(
                    stringResource(R.string.cams_page, page + 1, pages.size),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 12.dp).testTag("grid-page"),
                )
                TextButton(onClick = { page++ }, enabled = page < pages.size - 1, modifier = Modifier.testTag("grid-next")) {
                    Text(stringResource(R.string.cams_next_page) + " ›")
                }
            }
        }
        BoxWithConstraints(
            Modifier
                .weight(1f)
                .fillMaxWidth()
                .padding(horizontal = 8.dp, vertical = 4.dp)
                .pointerInput(layout) {
                    var total = 0f
                    detectHorizontalDragGestures(
                        onDragStart = { total = 0f },
                        onDragEnd = { page = (page + pageDelta(total, threshold)).coerceIn(0, (pageCount - 1).coerceAtLeast(0)) },
                    ) { change, dx ->
                        total += dx
                        change.consume()
                    }
                }.testTag("camera-multiview"),
            contentAlignment = Alignment.TopCenter,
        ) {
            val (cols, rows) = layout.dims(landscape)
            val gap = 4.dp
            // 每格 16:9，按宽和高中较紧的一边定尺寸。尺寸必须在约束内：SurfaceView 不受 Compose 裁剪
            val byWidth = (maxWidth - gap * (cols - 1)) / cols
            val byHeight = (maxHeight - gap * (rows - 1)) / rows * (16f / 9f)
            val w = minOf(byWidth, byHeight)
            val h = w * (9f / 16f)
            Column(verticalArrangement = Arrangement.spacedBy(gap)) {
                for (r in 0 until rows) {
                    Row(horizontalArrangement = Arrangement.spacedBy(gap)) {
                        for (c in 0 until cols) {
                            val cam = current.getOrNull(r * cols + c)
                            Box(Modifier.size(w, h).background(Color(0xFF0D0F13), RoundedCornerShape(6.dp))) {
                                if (cam != null) {
                                    key(cam.id) {
                                        Tile(cam, address, lan, playing, webRtcFailed, markWebRtcFailed) { onOpen(cam) }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Tile(
    cam: Camera,
    address: String?,
    lan: Boolean,
    playing: Boolean,
    webRtcFailed: (String?) -> Boolean,
    markWebRtcFailed: (String) -> Unit,
    onClick: () -> Unit,
) {
    val context = LocalContext.current
    var pui by remember { mutableStateOf(PlayerUi()) }
    val player =
        remember {
            val http = EntryPointAccessors.fromApplication(context.applicationContext, ServerHttpEntryPoint::class.java).serverHttp()
            LivePlayer(context, http) { pui = it }
        }
    DisposableEffect(Unit) { onDispose { player.release() } }
    player.firstFrameTimeoutMs = if (lan) 5_000 else 8_000
    player.onWebRtcFailed = { address?.let(markWebRtcFailed) }
    // 宫格用子码流（docs/02 §6）；没有子码流或设备不能解码时按单画面的规则选择
    val plan = remember(cam) { Playback.plan(cam, Stream.SUB, DecoderCaps.system) }
    val playable = cam.enabled && !plan.unsupported && address != null
    LaunchedEffect(playing, playable, plan.stream, address) {
        if (playing && playable) {
            player.setMuted(true)
            player.play(cam.id, plan.stream, webRtcFailed(address))
        } else {
            player.stop()
        }
    }
    LaunchedEffect(cam.status?.online) { if (cam.status?.online == true) player.retryNow() }

    val state = pui.state
    Box(Modifier.fillMaxSize().testTag("tile-${cam.id}")) {
        AndroidView({ player.view }, Modifier.fillMaxSize())
        // 点击由覆盖在画面上的层处理：播放器的 View 会收到触摸事件，放在外层的 clickable 不一定能收到
        Box(Modifier.fillMaxSize().clickable(onClick = onClick))
        val overlay: String? =
            when {
                !cam.enabled -> stringResource(R.string.cams_disabled_tile)
                plan.unsupported -> stringResource(R.string.live_unsupported)
                state is State.Offline || (pui.waitingOnline && state !is State.Playing) -> stringResource(R.string.cams_offline_tile)
                state is State.Error -> stringResource(R.string.live_error)
                state !is State.Playing -> ""
                else -> null
            }
        if (overlay != null) {
            if (cam.enabled && state !is State.Playing) {
                AsyncImage(
                    model = "${ApiHost.BASE_URL}cameras/${cam.id}/snapshot",
                    contentDescription = null,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
            }
            Column(
                Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.35f)),
                verticalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterVertically),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                if (overlay.isEmpty()) {
                    CircularProgressIndicator(Modifier.size(22.dp), color = Color.White, strokeWidth = 2.dp)
                } else {
                    Text(overlay, color = Color.White, fontSize = 12.sp, modifier = Modifier.padding(horizontal = 8.dp))
                }
            }
        }
        Text(
            cam.name,
            color = Color.White,
            fontSize = 12.sp,
            fontWeight = FontWeight.Bold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier =
                Modifier
                    .align(Alignment.BottomStart)
                    .padding(6.dp)
                    .background(Color.Black.copy(alpha = 0.5f), RoundedCornerShape(50))
                    .padding(horizontal = 8.dp, vertical = 2.dp),
        )
        if (cam.status?.recording == true) {
            Box(
                Modifier
                    .align(Alignment.TopEnd)
                    .padding(8.dp)
                    .size(8.dp)
                    .background(Color(0xFFE5484D), RoundedCornerShape(50)),
            )
        }
    }
}

/** 横向拖动 [totalPx] 后翻几页：向左滑是下一页 */
internal fun pageDelta(
    totalPx: Float,
    thresholdPx: Float,
): Int =
    when {
        abs(totalPx) < thresholdPx -> 0
        totalPx < 0 -> 1
        else -> -1
    }
