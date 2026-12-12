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
import androidx.compose.material3.Text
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
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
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
import com.easyeye.app.ui.components.OverlayPill
import com.easyeye.app.ui.components.RoundIconButton
import com.easyeye.app.ui.components.VideoCorners
import com.easyeye.app.ui.components.VideoStatus
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space
import com.easyeye.app.ui.theme.StatusColor
import com.easyeye.player.PlaybackStateMachine.State
import dagger.hilt.android.EntryPointAccessors
import kotlin.math.abs

private object Swipe {
    /** 横向滑动超过这个距离时翻页 */
    val PAGE_DP = 48.dp
}

/**
 * 实况页的多画面（docs/05 §3.4）：按 [layout] 同时播放一页摄像头的子码流，始终静音；左右滑动或点箭头翻页，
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
    val palette = LocalPalette.current
    val pages = layout.pages(cameras)
    var page by rememberSaveable(layout) { mutableStateOf(0) }
    if (page >= pages.size) page = (pages.size - 1).coerceAtLeast(0)
    val current = pages.getOrNull(page).orEmpty()
    val pageCount by rememberUpdatedState(pages.size)
    val threshold = with(LocalDensity.current) { Swipe.PAGE_DP.toPx() }

    Column(Modifier.fillMaxSize()) {
        if (pages.size > 1) {
            Row(
                Modifier.fillMaxWidth().padding(top = Space.Xs),
                horizontalArrangement = Arrangement.spacedBy(Space.Md, Alignment.CenterHorizontally),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                RoundIconButton(
                    R.drawable.ic_chevron_left,
                    contentDescription = stringResource(R.string.cams_prev_page),
                    onClick = { page-- },
                    enabled = page > 0,
                    modifier = Modifier.testTag("grid-prev"),
                )
                Text(
                    stringResource(R.string.cams_page, page + 1, pages.size),
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium,
                    color = palette.muted,
                    modifier = Modifier.testTag("grid-page"),
                )
                RoundIconButton(
                    R.drawable.ic_chevron_right,
                    contentDescription = stringResource(R.string.cams_next_page),
                    onClick = { page++ },
                    enabled = page < pages.size - 1,
                    modifier = Modifier.testTag("grid-next"),
                )
            }
        }
        BoxWithConstraints(
            Modifier
                .weight(1f)
                .fillMaxWidth()
                .padding(horizontal = Space.Lg, vertical = Space.Sm)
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
            val gap = Space.Sm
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
                            Box(Modifier.size(w, h).background(palette.stage)) {
                                if (cam != null) {
                                    key(cam.id) {
                                        Tile(cam, address, lan, playing, webRtcFailed, markWebRtcFailed) { onOpen(cam) }
                                    }
                                }
                                // 圆角盖在画面之上；空格子也画，整页的格子形状一致
                                VideoCorners(Radius.Md, palette.canvas, palette.line)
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
            VideoStatus(overlay, loading = overlay.isEmpty(), scrim = 0.35f, compact = true)
        }
        OverlayPill(
            cam.name,
            Modifier.align(Alignment.BottomStart).padding(8.dp),
            dot = if (cam.status?.recording == true) StatusColor.Recording else null,
        )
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
