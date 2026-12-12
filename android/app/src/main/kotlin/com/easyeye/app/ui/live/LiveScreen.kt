@file:Suppress("TooManyFunctions")

package com.easyeye.app.ui.live

import android.Manifest
import android.app.Activity
import android.content.pm.ActivityInfo
import android.content.pm.PackageManager
import android.content.res.Configuration
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import coil3.compose.AsyncImage
import com.easyeye.api.models.Camera
import com.easyeye.api.models.VideoInfo
import com.easyeye.app.R
import com.easyeye.app.di.ServerHttpEntryPoint
import com.easyeye.app.live.Gallery
import com.easyeye.app.live.LivePlayer
import com.easyeye.app.live.Playback
import com.easyeye.app.live.PlayerUi
import com.easyeye.app.live.Stream
import com.easyeye.app.net.ApiError
import com.easyeye.app.net.ApiHost
import com.easyeye.app.ui.components.DockButton
import com.easyeye.app.ui.components.DockDivider
import com.easyeye.app.ui.components.EmptyState
import com.easyeye.app.ui.components.FlatCard
import com.easyeye.app.ui.components.Hairline
import com.easyeye.app.ui.components.HudPill
import com.easyeye.app.ui.components.InfoRow
import com.easyeye.app.ui.components.OverlayIconButton
import com.easyeye.app.ui.components.OverlayPill
import com.easyeye.app.ui.components.SectionHeader
import com.easyeye.app.ui.components.SideDock
import com.easyeye.app.ui.components.StatusPill
import com.easyeye.app.ui.components.SwitchRow
import com.easyeye.app.ui.components.Toaster
import com.easyeye.app.ui.components.Tone
import com.easyeye.app.ui.components.ToolTile
import com.easyeye.app.ui.components.TopBar
import com.easyeye.app.ui.components.VideoCorners
import com.easyeye.app.ui.components.VideoStatus
import com.easyeye.app.ui.components.isTablet
import com.easyeye.app.ui.components.windowSize
import com.easyeye.app.ui.onboarding.errorText
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.PlayerPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space
import com.easyeye.app.ui.theme.StatusColor
import com.easyeye.player.PlaybackStateMachine.Fallback
import com.easyeye.player.PlaybackStateMachine.State
import com.easyeye.player.PlaybackStateMachine.Transport
import dagger.hilt.android.EntryPointAccessors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter

/** 平板上页面内容的最大宽度，居中显示 */
private val ContentMaxWidth = 760.dp

/**
 * 实时预览（docs/05 §3.4）：画面是一张圆角卡片，下面是快捷操作、摄像头设置（管理员）和切换摄像头。
 * 全屏时画面占满屏幕，操作在右侧的深色栏里。[onBack] 为 null 时页面嵌在主页的右栏里（平板双栏），
 * 不显示返回按钮和切换摄像头，全屏时用 [onFullscreen] 通知主页隐藏列表和导航栏。
 */
@Composable
fun LiveScreen(
    cameraId: Long,
    onBack: (() -> Unit)?,
    onSwitch: (Long) -> Unit,
    onPlayback: (Long) -> Unit,
    onFullscreen: (Boolean) -> Unit = {},
    vm: LiveViewModel = hiltViewModel(),
) {
    val embedded = onBack == null
    val latest by remember(vm, cameraId) { vm.uiFor(cameraId) }.collectAsStateWithLifecycle()
    // 刚换摄像头时可能还是上一台的状态，不显示
    val ui = if (latest.cameraId == cameraId) latest else LiveUi()
    val list by vm.cameras.collectAsStateWithLifecycle()
    val message by vm.message.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val activity = context as? Activity
    val palette = LocalPalette.current
    // 手机横屏时全屏（docs/05 §3.4）。平板横屏是常态，显示正常布局，全屏只由按钮切换
    val phone = !isTablet()
    var tabletFullscreen by rememberSaveable { mutableStateOf(false) }
    val fullscreen = if (phone) LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE else tabletFullscreen

    var pui by remember { mutableStateOf(PlayerUi()) }
    val http = remember { EntryPointAccessors.fromApplication(context.applicationContext, ServerHttpEntryPoint::class.java).serverHttp() }
    val player = remember { LivePlayer(context, http) { pui = it } }
    DisposableEffect(Unit) { onDispose { player.release() } }

    // 摄像头直接从列表里取：换摄像头后的第一帧就有，不用等 ViewModel 的状态更新
    val cam = list.cameras.firstOrNull { it.id == cameraId }
    val plan = ui.plan
    player.firstFrameTimeoutMs = if (ui.lan) 5_000 else 8_000
    // 画面在页面可见时播放，进入后台时关闭（docs/05 §3.5）
    var visible by remember { mutableStateOf(false) }
    LifecycleStartEffect(Unit) {
        vm.onStart(ownList = !embedded)
        visible = true
        onStopOrDispose {
            visible = false
            vm.onStop(ownList = !embedded)
            player.stop()
        }
    }
    val playable = cam != null && cam.enabled && plan != null && !plan.unsupported && ui.address != null
    // 地址变了（网络切换后重新选择地址）时重新连接（docs/05 §3.2）
    LaunchedEffect(visible, playable, cam?.id, plan?.stream, ui.address) {
        if (visible && playable) player.play(cam!!.id, plan!!.stream, vm.webRtcFailed(ui.address)) else player.stop()
    }
    // 按地址记住 WebRTC 不可用（docs/05 §3.2）
    player.onWebRtcFailed = { ui.address?.let(vm::markWebRtcFailed) }
    // 摄像头重新上线时立即重试，不等退避
    LaunchedEffect(cam?.status?.online) { if (cam?.status?.online == true) player.retryNow() }
    LaunchedEffect(ui.muted) { player.setMuted(ui.muted) }

    message?.let {
        val text = messageText(it)
        LaunchedEffect(it) {
            Toaster.show(text, Msg.tone(it))
            vm.clearMessage()
        }
    }

    val scope = rememberCoroutineScope()
    val save: () -> Unit = {
        player.snapshot { bmp ->
            if (bmp == null) {
                vm.reportMessage(Msg.NO_FRAME)
            } else {
                scope.launch {
                    val name = "${cam?.name.orEmpty()}_${LocalDateTime.now().format(DateTimeFormatter.ofPattern("yyyyMMdd_HHmmss"))}"
                    val ok = withContext(Dispatchers.IO) { Gallery.save(context, bmp, name) }
                    vm.reportMessage(if (ok) Msg.SAVED else Msg.SAVE_FAILED)
                }
            }
        }
    }
    val permission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
            if (granted) save() else vm.reportMessage(Msg.STORAGE_DENIED)
        }
    val snapshot = {
        val needs =
            Gallery.needsPermission &&
                ContextCompat.checkSelfPermission(context, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED
        if (needs) permission.launch(Manifest.permission.WRITE_EXTERNAL_STORAGE) else save()
    }

    // 全屏时隐藏系统栏（docs/05 §3.4）
    DisposableEffect(fullscreen) {
        val window = activity?.window
        if (window != null) {
            val ctl = WindowCompat.getInsetsController(window, window.decorView)
            if (fullscreen) {
                ctl.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                ctl.hide(WindowInsetsCompat.Type.systemBars())
            } else {
                ctl.show(WindowInsetsCompat.Type.systemBars())
            }
        }
        onDispose { window?.let { WindowCompat.getInsetsController(it, it.decorView).show(WindowInsetsCompat.Type.systemBars()) } }
    }
    // 离开页面时恢复为跟随系统方向
    DisposableEffect(Unit) { onDispose { activity?.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED } }
    val toggleFullscreen = {
        if (phone) {
            activity?.requestedOrientation =
                if (fullscreen) ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT else ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
        } else {
            tabletFullscreen = !tabletFullscreen
        }
    }
    BackHandler(enabled = fullscreen) { toggleFullscreen() }
    val reportFullscreen by rememberUpdatedState(onFullscreen)
    LaunchedEffect(fullscreen) { reportFullscreen(fullscreen) }
    DisposableEffect(Unit) { onDispose { reportFullscreen(false) } }

    if (cam == null && list.loaded) {
        Box(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing).padding(Space.Lg), contentAlignment = Alignment.Center) {
            EmptyState(
                R.drawable.ic_videocam_off,
                stringResource(R.string.live_gone),
                actionLabel = if (onBack != null) stringResource(R.string.back) else null,
                onAction = onBack,
            )
        }
        return
    }

    // 全屏和普通布局中，画面在组合树中的位置保持不变，只改变周围的内容和尺寸：
    // 播放器的 View 只能有一个父 View，位置变了 Compose 会先把它加到新位置，再从旧位置移除，导致崩溃
    Column(
        Modifier
            .fillMaxSize()
            .background(if (fullscreen) PlayerPalette.canvas else palette.canvas)
            .then(if (fullscreen) Modifier else Modifier.windowInsetsPadding(WindowInsets.safeDrawing)),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (!fullscreen) TopBar(cam?.name.orEmpty(), subtitle = statusLine(cam, ui), onBack = onBack)
        Row(
            if (fullscreen) {
                Modifier
                    .weight(
                        1f,
                    ).fillMaxWidth()
            } else {
                Modifier.widthIn(max = ContentMaxWidth).fillMaxWidth().padding(horizontal = Space.Lg)
            },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.weight(1f).then(if (fullscreen) Modifier.fillMaxHeight() else Modifier), contentAlignment = Alignment.Center) {
                // 画面最高占窗口的 55%，平板横屏时下方的按钮仍然可见：高度受限时缩小宽度。
                // 尺寸必须满足约束：SurfaceView 不受 Compose 裁剪，超出的部分会盖住标题和按钮
                VideoBox(
                    player = player,
                    cam = cam,
                    pui = pui,
                    ui = ui,
                    fullscreen = fullscreen,
                    onRetry = player::retryNow,
                    onFullscreen = toggleFullscreen,
                    modifier =
                        if (fullscreen) {
                            Modifier.fillMaxSize()
                        } else {
                            Modifier.heightIn(max = windowSize().height * 0.55f).aspectRatio(16f / 9f)
                        },
                )
            }
            if (fullscreen) {
                FullscreenDock(
                    muted = ui.muted,
                    sub = plan?.stream == Stream.SUB,
                    canSwitchStream = cam != null && Playback.hasSub(cam),
                    onSnapshot = snapshot,
                    onMute = vm::toggleMuted,
                    onStream = vm::toggleStream,
                    onExit = toggleFullscreen,
                )
            }
        }
        if (fullscreen) return@Column
        // 下方的内容滚动时不贴着画面
        Spacer(Modifier.height(Space.Sm))
        Column(
            Modifier
                .weight(1f)
                .widthIn(max = ContentMaxWidth)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(start = Space.Lg, end = Space.Lg, top = Space.Sm, bottom = Space.Lg),
            verticalArrangement = Arrangement.spacedBy(Space.Md),
        ) {
            SectionHeader(stringResource(R.string.live_quick))
            QuickTools(
                muted = ui.muted,
                sub = plan?.stream == Stream.SUB,
                canSwitchStream = cam != null && Playback.hasSub(cam),
                onSnapshot = snapshot,
                onMute = vm::toggleMuted,
                onStream = vm::toggleStream,
                onPlayback = { cam?.let { onPlayback(it.id) } },
            )
            if (ui.isAdmin && cam != null) AdminSettings(cam, ui.saving, vm::setRecording, vm::setMotion)
            if (cam != null) InfoCard(cam, ui)
            if (!embedded) Switcher(list.cameras, cameraId, onSwitch)
        }
    }
}

/** 预览页自己的提示，与接口错误码一起经 [LiveViewModel.message] 显示 */
private object Msg {
    const val SAVED = "saved"
    const val SAVE_FAILED = "save_failed"
    const val NO_FRAME = "no_frame"
    const val STORAGE_DENIED = "storage_denied"

    fun tone(code: String): Tone =
        when (code) {
            SAVED -> Tone.SUCCESS
            NO_FRAME -> Tone.WARNING
            else -> Tone.DANGER
        }
}

@Composable
private fun messageText(code: String): String =
    when (code) {
        Msg.SAVED -> stringResource(R.string.live_saved)
        Msg.SAVE_FAILED -> stringResource(R.string.live_save_failed)
        Msg.NO_FRAME -> stringResource(R.string.live_no_frame)
        Msg.STORAGE_DENIED -> stringResource(R.string.live_storage_denied)
        else -> errorText(ApiError(0, code))
    }

@Composable
private fun statusText(cam: Camera?): String? {
    val status = cam?.status
    return when {
        cam == null -> null
        !cam.enabled -> stringResource(R.string.cams_disabled)
        status?.recording == true -> stringResource(R.string.cams_recording)
        status?.online == true -> stringResource(R.string.cams_online_not_recording)
        status != null -> stringResource(R.string.cams_offline)
        else -> null
    }
}

/** 标题下的一行：摄像头状态和连接方式 */
@Composable
private fun statusLine(
    cam: Camera?,
    ui: LiveUi,
): String = listOfNotNull(statusText(cam), stringResource(if (ui.lan) R.string.cams_lan else R.string.cams_wan)).joinToString(" · ")

private fun codecLabel(codec: VideoInfo.Codec): String =
    when (codec) {
        VideoInfo.Codec.H264 -> "H.264"
        VideoInfo.Codec.H265 -> "H.265"
    }

/** 这一路码流的分辨率、编码和帧率，例如 2560×1440 · H.265 · 25 fps；没有连接测试结果时为 null */
private fun videoSummary(
    cam: Camera,
    stream: Stream,
    fps: Boolean = false,
): String? {
    val v = (if (stream == Stream.SUB) cam.streamInfo.sub else cam.streamInfo.main)?.video ?: return null
    return listOfNotNull(
        "${v.width}×${v.height}",
        codecLabel(v.codec),
        v.fps
            .takeIf {
                fps && it > 0
            }?.let { "${it.toInt()} fps" },
    ).joinToString(" · ")
}

@Composable
private fun VideoBox(
    player: LivePlayer,
    cam: Camera?,
    pui: PlayerUi,
    ui: LiveUi,
    fullscreen: Boolean,
    onRetry: () -> Unit,
    onFullscreen: () -> Unit,
    modifier: Modifier,
) {
    val palette = LocalPalette.current
    val state = pui.state
    val fallback = pui.fallback
    Box(modifier.background(PlayerPalette.canvas).testTag("video")) {
        AndroidView({ player.view }, Modifier.fillMaxSize())
        val plan = ui.plan
        val overlay: String? =
            when {
                cam?.enabled == false -> stringResource(R.string.live_disabled)
                plan?.unsupported == true -> stringResource(R.string.live_unsupported)
                state is State.Offline || (pui.waitingOnline && state !is State.Playing) -> stringResource(R.string.live_offline)
                state is State.Reconnecting -> stringResource(R.string.live_reconnecting)
                state is State.Error -> stringResource(R.string.live_error)
                state == State.WebRtcConnecting || state == State.HlsConnecting || state == State.Idle ->
                    stringResource(
                        R.string.live_connecting,
                    )
                else -> null
            }
        if (overlay != null) {
            // 连接时先显示截图，减少黑屏时间
            if (cam != null && cam.enabled && state !is State.Playing) {
                AsyncImage(
                    model = "${ApiHost.BASE_URL}cameras/${cam.id}/snapshot",
                    contentDescription = null,
                    contentScale = ContentScale.Fit,
                    modifier = Modifier.fillMaxSize(),
                )
            }
            val busy = state == State.WebRtcConnecting || state == State.HlsConnecting || state is State.Reconnecting
            VideoStatus(
                overlay,
                loading = busy && cam?.enabled != false,
                textTag = "overlay",
                actionLabel = if (state is State.Error) stringResource(R.string.retry) else null,
                onAction = onRetry,
            )
        }
        // 提示：H.265 改用子码流、改用 LL-HLS、子码流没有声音
        val hint =
            when {
                plan?.h265Fallback == true -> stringResource(R.string.live_h265_fallback)
                fallback == Fallback.WEBRTC_UNAVAILABLE -> stringResource(R.string.live_hls_unavailable)
                fallback == Fallback.WEBRTC_FAILED -> stringResource(R.string.live_hls_fallback)
                !ui.muted &&
                    plan?.stream == Stream.SUB &&
                    cam != null &&
                    Playback.subHasNoSound(
                        cam,
                    ) -> stringResource(R.string.live_sub_no_sound)
                else -> null
            }
        if (hint != null && overlay == null) {
            Text(
                hint,
                color = Color.White,
                fontSize = 12.sp,
                lineHeight = 16.sp,
                modifier =
                    Modifier
                        .align(Alignment.BottomStart)
                        .padding(start = 12.dp, bottom = 12.dp, end = 64.dp)
                        .background(Color(0x9E000000), RoundedCornerShape(Radius.Sm))
                        .padding(horizontal = 10.dp, vertical = 6.dp)
                        .testTag("hint"),
            )
        }
        Row(Modifier.align(Alignment.TopStart).padding(12.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            if (fullscreen) OverlayPill(cam?.name.orEmpty(), fontSize = 12)
            if (cam?.status?.recording == true) OverlayPill(stringResource(R.string.cams_recording), dot = StatusColor.Recording)
        }
        if (cam != null && plan != null) {
            val transport =
                when ((state as? State.Playing)?.transport) {
                    Transport.WEBRTC -> "WebRTC"
                    Transport.HLS -> "LL-HLS"
                    null -> null
                }
            val quality = stringResource(if (plan.stream == Stream.SUB) R.string.live_sub else R.string.live_main)
            HudPill(
                listOfNotNull(quality, videoSummary(cam, plan.stream), transport).joinToString(" · "),
                Modifier.align(Alignment.TopEnd).padding(12.dp),
            )
        }
        if (!fullscreen) {
            OverlayIconButton(
                R.drawable.ic_fullscreen,
                contentDescription = stringResource(R.string.live_fullscreen),
                onClick = onFullscreen,
                modifier = Modifier.align(Alignment.BottomEnd).padding(10.dp).testTag("fullscreen"),
            )
            VideoCorners(Radius.Xl, palette.canvas, palette.line)
        }
    }
}

/** 全屏时画面右侧的操作栏 */
@Composable
private fun FullscreenDock(
    muted: Boolean,
    sub: Boolean,
    canSwitchStream: Boolean,
    onSnapshot: () -> Unit,
    onMute: () -> Unit,
    onStream: () -> Unit,
    onExit: () -> Unit,
) {
    SideDock(atEnd = true) {
        val slot = Modifier.weight(1f).fillMaxWidth()
        DockButton(R.drawable.ic_photo_camera, stringResource(R.string.live_snapshot), onSnapshot, slot.testTag("fs-snapshot"))
        DockDivider()
        DockButton(
            if (muted) R.drawable.ic_volume_off else R.drawable.ic_volume_up,
            stringResource(if (muted) R.string.live_muted else R.string.live_sound_on),
            onMute,
            slot.testTag("fs-mute"),
            active = !muted,
        )
        DockDivider()
        DockButton(
            if (sub) R.drawable.ic_sd else R.drawable.ic_hd,
            stringResource(if (sub) R.string.live_sub else R.string.live_main),
            onStream,
            slot.testTag("fs-stream"),
            enabled = canSwitchStream,
        )
        DockDivider()
        DockButton(R.drawable.ic_fullscreen_exit, stringResource(R.string.live_exit_fullscreen), onExit, slot.testTag("fs-exit"))
    }
}

/** 快捷操作：截图、声音、画质、回放，两列磁贴 */
@Composable
private fun QuickTools(
    muted: Boolean,
    sub: Boolean,
    canSwitchStream: Boolean,
    onSnapshot: () -> Unit,
    onMute: () -> Unit,
    onStream: () -> Unit,
    onPlayback: () -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            ToolTile(
                R.drawable.ic_photo_camera,
                stringResource(R.string.live_snapshot),
                onSnapshot,
                Modifier.weight(1f).testTag("snapshot"),
            )
            ToolTile(
                if (muted) R.drawable.ic_volume_off else R.drawable.ic_volume_up,
                stringResource(if (muted) R.string.live_muted else R.string.live_sound_on),
                onMute,
                Modifier.weight(1f).testTag("mute"),
                highlighted = !muted,
            )
        }
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            ToolTile(
                if (sub) R.drawable.ic_sd else R.drawable.ic_hd,
                stringResource(if (sub) R.string.live_sub else R.string.live_main),
                onStream,
                Modifier.weight(1f).testTag("stream"),
                enabled = canSwitchStream,
            )
            ToolTile(R.drawable.ic_history, stringResource(R.string.live_playback), onPlayback, Modifier.weight(1f).testTag("playback"))
        }
    }
}

/** 管理员可见的录像和侦测开关（docs/05 §3.4）。 */
@Composable
private fun AdminSettings(
    cam: Camera,
    saving: Boolean,
    onRecord: (Boolean) -> Unit,
    onMotion: (Boolean) -> Unit,
) {
    SectionHeader(stringResource(R.string.live_settings), trailing = { StatusPill(stringResource(R.string.live_admin), Tone.MUTED) })
    FlatCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(horizontal = Space.Lg, vertical = Space.Xs)) {
        SwitchRow(
            stringResource(R.string.live_record),
            cam.recordEnabled,
            onRecord,
            subtitle = stringResource(R.string.live_record_sub, cam.retentionDays),
            icon = R.drawable.ic_videocam,
            enabled = !saving,
            tag = "record",
        )
        Hairline()
        SwitchRow(
            stringResource(R.string.live_motion),
            cam.motionEnabled,
            onMotion,
            subtitle = stringResource(R.string.live_motion_sub, cam.motionSensitivity, cam.motionMasks.size),
            icon = R.drawable.ic_motion,
            enabled = !saving,
            tag = "motion",
        )
    }
}

/** 摄像头的状态、码流和连接方式 */
@Composable
private fun InfoCard(
    cam: Camera,
    ui: LiveUi,
) {
    FlatCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(horizontal = Space.Lg, vertical = Space.Xs)) {
        val status = cam.status
        val (label, tone) =
            when {
                !cam.enabled -> stringResource(R.string.cams_disabled) to Tone.MUTED
                status == null -> stringResource(R.string.cams_waiting) to Tone.WARNING
                status.recording -> stringResource(R.string.cams_recording) to Tone.DANGER
                status.online -> stringResource(R.string.cams_online_not_recording) to Tone.SUCCESS
                else -> stringResource(R.string.cams_offline) to Tone.MUTED
            }
        InfoRow(stringResource(R.string.live_info_status), icon = R.drawable.ic_videocam, trailing = { StatusPill(label, tone) })
        videoSummary(cam, Stream.MAIN, fps = true)?.let {
            Hairline()
            InfoRow(stringResource(R.string.live_info_main), icon = R.drawable.ic_hd, value = it)
        }
        videoSummary(cam, Stream.SUB, fps = true)?.let {
            Hairline()
            InfoRow(stringResource(R.string.live_info_sub), icon = R.drawable.ic_sd, value = it)
        }
        Hairline()
        InfoRow(
            stringResource(R.string.live_info_connection),
            icon = if (ui.lan) R.drawable.ic_lan else R.drawable.ic_public,
            value = stringResource(if (ui.lan) R.string.cams_lan else R.string.cams_wan),
        )
    }
}

/** 向左右各伸出 [by]，抵消父布局的左右留白 */
private fun Modifier.bleed(by: Dp): Modifier =
    layout { measurable, constraints ->
        val extra = by.roundToPx() * 2
        val placeable = measurable.measure(constraints.copy(maxWidth = constraints.maxWidth + extra))
        layout(constraints.maxWidth, placeable.height) { placeable.place(-extra / 2, 0) }
    }

@Composable
private fun Switcher(
    cameras: List<Camera>,
    current: Long,
    onSwitch: (Long) -> Unit,
) {
    if (cameras.size < 2) return
    val palette = LocalPalette.current
    SectionHeader(stringResource(R.string.live_switch))
    // 摄像头多时一屏放不下：打开时让当前这台和它前面的一台在可见范围内
    val index = cameras.indexOfFirst { it.id == current }
    val state = rememberLazyListState(initialFirstVisibleItemIndex = (index - 1).coerceAtLeast(0))
    // 这一行横向滚动时一直滑到屏幕边缘，不在页面的左右留白处被截断
    LazyRow(
        state = state,
        contentPadding = PaddingValues(horizontal = Space.Lg),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        modifier = Modifier.bleed(Space.Lg),
    ) {
        items(cameras, key = { it.id }) { c ->
            val selected = c.id == current
            val shape = RoundedCornerShape(Radius.Md)
            Column(
                Modifier
                    .width(150.dp)
                    .clip(shape)
                    .clickable(enabled = !selected) { onSwitch(c.id) }
                    .testTag("switch-${c.id}"),
            ) {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .aspectRatio(16f / 9f)
                        .clip(shape)
                        .background(palette.stage),
                ) {
                    if (c.enabled && c.status?.online == true) {
                        AsyncImage(
                            model = "${ApiHost.BASE_URL}cameras/${c.id}/snapshot",
                            contentDescription = null,
                            contentScale = ContentScale.Crop,
                            modifier = Modifier.fillMaxSize(),
                        )
                    }
                    // 描边画在截图之上
                    Box(
                        Modifier.matchParentSize().border(
                            if (selected) 2.dp else 1.dp,
                            if (selected) palette.primary else palette.line,
                            shape,
                        ),
                    )
                }
                Spacer(Modifier.height(6.dp))
                Text(
                    c.name,
                    fontSize = 13.sp,
                    color = if (selected) palette.primaryText else palette.text,
                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}
