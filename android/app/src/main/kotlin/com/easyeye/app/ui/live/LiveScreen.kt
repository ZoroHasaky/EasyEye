package com.easyeye.app.ui.live

import android.Manifest
import android.app.Activity
import android.content.pm.ActivityInfo
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.widget.Toast
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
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
import com.easyeye.app.R
import com.easyeye.app.di.ServerHttpEntryPoint
import com.easyeye.app.live.Gallery
import com.easyeye.app.live.LivePlayer
import com.easyeye.app.live.Playback
import com.easyeye.app.live.PlayerUi
import com.easyeye.app.live.Stream
import com.easyeye.app.net.ApiError
import com.easyeye.app.net.ApiHost
import com.easyeye.app.ui.onboarding.errorText
import com.easyeye.player.PlaybackStateMachine.Fallback
import com.easyeye.player.PlaybackStateMachine.State
import dagger.hilt.android.EntryPointAccessors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter

private val RecordingRed = Color(0xFFE5484D)

/** 实时预览（design/mockups app-a2；横屏全屏 app-a6）。 */
@Composable
fun LiveScreen(
    onBack: () -> Unit,
    onSwitch: (Long) -> Unit,
    onPlayback: (Long) -> Unit,
    vm: LiveViewModel = hiltViewModel(),
) {
    val ui by vm.ui.collectAsStateWithLifecycle()
    val list by vm.cameras.collectAsStateWithLifecycle()
    val message by vm.message.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val activity = context as? Activity
    val config = LocalConfiguration.current
    // 手机横屏时全屏（docs/05 §3.4）。平板横屏是常态，显示正常布局，全屏只由按钮切换
    val phone = config.smallestScreenWidthDp < 600
    var tabletFullscreen by rememberSaveable { mutableStateOf(false) }
    val landscape = if (phone) config.orientation == Configuration.ORIENTATION_LANDSCAPE else tabletFullscreen

    var pui by remember { mutableStateOf(PlayerUi()) }
    val http = remember { EntryPointAccessors.fromApplication(context.applicationContext, ServerHttpEntryPoint::class.java).serverHttp() }
    val player = remember { LivePlayer(context, http) { pui = it } }
    DisposableEffect(Unit) { onDispose { player.release() } }

    val cam = ui.camera
    val plan = ui.plan
    player.firstFrameTimeoutMs = if (ui.lan) 5_000 else 8_000
    // 画面在页面可见时播放，进入后台时关闭（docs/05 §3.5）
    var visible by remember { mutableStateOf(false) }
    LifecycleStartEffect(Unit) {
        vm.onStart()
        visible = true
        onStopOrDispose {
            visible = false
            vm.onStop()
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
            Toast.makeText(context, text, Toast.LENGTH_SHORT).show()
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

    // 横屏时全屏沉浸（docs/05 §3.4）
    DisposableEffect(landscape) {
        val window = activity?.window
        if (window != null) {
            val ctl = WindowCompat.getInsetsController(window, window.decorView)
            if (landscape) {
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
                if (landscape) ActivityInfo.SCREEN_ORIENTATION_SENSOR_PORTRAIT else ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
        } else {
            tabletFullscreen = !tabletFullscreen
        }
    }
    BackHandler(enabled = landscape) { toggleFullscreen() }

    val video: @Composable (Modifier) -> Unit = { mod ->
        VideoBox(player, cam, pui, ui, landscape, onRetry = player::retryNow, onFullscreen = toggleFullscreen, modifier = mod)
    }

    if (cam == null && list.loaded) {
        Column(
            Modifier.fillMaxSize().padding(32.dp),
            verticalArrangement = Arrangement.Center,
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text(stringResource(R.string.live_gone))
            TextButton(onClick = onBack) { Text(stringResource(R.string.back)) }
        }
        return
    }

    // 全屏和普通布局中，画面在组合树中的位置保持不变，只改变周围的内容和尺寸：
    // 播放器的 View 只能有一个父 View，位置变了 Compose 会先把它加到新位置，再从旧位置移除，导致崩溃
    Column(Modifier.fillMaxSize()) {
        if (!landscape) Header(cam, ui, onBack)
        // 画面最高占屏幕的 55%，平板横屏时下方的按钮仍然可见：高度受限时缩小宽度，两侧留黑边。
        // 尺寸必须满足约束：SurfaceView 不受 Compose 裁剪，超出的部分会盖住标题和按钮
        Box(
            Modifier.fillMaxWidth().then(if (landscape) Modifier.weight(1f) else Modifier).background(Color.Black),
            contentAlignment = Alignment.Center,
        ) {
            video(
                if (landscape) {
                    Modifier.fillMaxSize()
                } else {
                    Modifier.heightIn(max = (config.screenHeightDp * 0.55f).dp).aspectRatio(16f / 9f)
                },
            )
        }
        if (landscape) return@Column
        Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(bottom = 24.dp)) {
            Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 20.dp), horizontalArrangement = Arrangement.SpaceEvenly) {
                Control(R.drawable.ic_photo_camera, stringResource(R.string.live_snapshot), tag = "snapshot", onClick = snapshot)
                Control(
                    if (ui.muted) R.drawable.ic_volume_off else R.drawable.ic_volume_up,
                    stringResource(if (ui.muted) R.string.live_muted else R.string.live_sound_on),
                    tag = "mute",
                    onClick = vm::toggleMuted,
                )
                Control(
                    R.drawable.ic_tune,
                    stringResource(if (plan?.stream == Stream.SUB) R.string.live_sub else R.string.live_main),
                    tag = "stream",
                    active = true,
                    enabled = cam != null && Playback.hasSub(cam),
                    onClick = vm::toggleStream,
                )
                Control(R.drawable.ic_history, stringResource(R.string.live_playback), tag = "playback") { cam?.let { onPlayback(it.id) } }
            }
            if (ui.isAdmin && cam != null) AdminSettings(cam, ui.saving, vm::setRecording, vm::setMotion)
            Switcher(list.cameras, cam?.id, onSwitch)
        }
    }
}

/** 预览页自己的提示，与接口错误码一起经 [LiveViewModel.message] 显示 */
private object Msg {
    const val SAVED = "saved"
    const val SAVE_FAILED = "save_failed"
    const val NO_FRAME = "no_frame"
    const val STORAGE_DENIED = "storage_denied"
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
private fun Header(
    cam: Camera?,
    ui: LiveUi,
    onBack: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().padding(start = 4.dp, end = 16.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconButton(onClick = onBack, modifier = Modifier.testTag("back")) {
            Icon(painterResource(R.drawable.ic_arrow_back), contentDescription = stringResource(R.string.back))
        }
        Column(Modifier.padding(start = 4.dp)) {
            Text(
                cam?.name.orEmpty(),
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.Bold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            val status = cam?.status
            val recording = status?.recording == true
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (recording) Box(Modifier.size(7.dp).background(RecordingRed, CircleShape))
                val parts =
                    listOfNotNull(
                        when {
                            cam?.enabled == false -> stringResource(R.string.cams_disabled)
                            recording -> stringResource(R.string.cams_recording)
                            status?.online == true -> stringResource(R.string.cams_online_not_recording)
                            status != null -> stringResource(R.string.cams_offline)
                            else -> null
                        },
                        stringResource(if (ui.lan) R.string.cams_lan else R.string.cams_wan),
                    )
                Text(
                    parts.joinToString(" · "),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    fontSize = 14.sp,
                    modifier = Modifier.padding(start = if (recording) 6.dp else 0.dp),
                )
            }
        }
    }
}

@Composable
private fun VideoBox(
    player: LivePlayer,
    cam: Camera?,
    pui: PlayerUi,
    ui: LiveUi,
    landscape: Boolean,
    onRetry: () -> Unit,
    onFullscreen: () -> Unit,
    modifier: Modifier,
) {
    val state = pui.state
    val fallback = pui.fallback
    Box(modifier.testTag("video")) {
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
            Column(
                Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.45f)),
                verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                val busy = state == State.WebRtcConnecting || state == State.HlsConnecting || state is State.Reconnecting
                if (busy &&
                    cam?.enabled != false
                ) {
                    CircularProgressIndicator(Modifier.size(32.dp), color = Color.White, strokeWidth = 2.5.dp)
                }
                Text(
                    overlay,
                    color = Color.White,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.padding(horizontal = 24.dp).testTag("overlay"),
                )
                if (state is State.Error) TextButton(onClick = onRetry) { Text(stringResource(R.string.retry), color = Color.White) }
            }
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
                fontSize = 13.sp,
                modifier =
                    Modifier
                        .align(Alignment.BottomStart)
                        .padding(12.dp)
                        .background(Color.Black.copy(alpha = 0.55f), RoundedCornerShape(8.dp))
                        .padding(horizontal = 10.dp, vertical = 6.dp)
                        .testTag("hint"),
            )
        }
        if (plan != null) {
            Text(
                stringResource(if (plan.stream == Stream.SUB) R.string.live_sub else R.string.live_main),
                color = Color.White,
                fontSize = 14.sp,
                modifier =
                    Modifier
                        .align(Alignment.TopEnd)
                        .padding(12.dp)
                        .background(Color.Black.copy(alpha = 0.55f), RoundedCornerShape(50))
                        .padding(horizontal = 12.dp, vertical = 4.dp),
            )
        }
        if (landscape) {
            Text(
                cam?.name.orEmpty(),
                color = Color.White,
                fontWeight = FontWeight.Bold,
                modifier =
                    Modifier
                        .align(Alignment.TopStart)
                        .padding(12.dp)
                        .background(Color.Black.copy(alpha = 0.55f), RoundedCornerShape(50))
                        .padding(horizontal = 12.dp, vertical = 4.dp),
            )
        }
        IconButton(
            onClick = onFullscreen,
            modifier =
                Modifier
                    .align(Alignment.BottomEnd)
                    .padding(8.dp)
                    .background(Color.Black.copy(alpha = 0.45f), CircleShape)
                    .testTag("fullscreen"),
        ) {
            Icon(
                painterResource(if (landscape) R.drawable.ic_fullscreen_exit else R.drawable.ic_fullscreen),
                contentDescription = stringResource(if (landscape) R.string.live_exit_fullscreen else R.string.live_fullscreen),
                tint = Color.White,
            )
        }
    }
}

@Composable
private fun Control(
    @DrawableRes icon: Int,
    label: String,
    tag: String,
    active: Boolean = false,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.width(76.dp)) {
        Surface(
            onClick = onClick,
            enabled = enabled,
            shape = CircleShape,
            color = if (active) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surface,
            shadowElevation = 1.dp,
            modifier = Modifier.size(60.dp).testTag(tag),
        ) {
            Box(contentAlignment = Alignment.Center) {
                Icon(
                    painterResource(icon),
                    contentDescription = null,
                    tint =
                        when {
                            !enabled -> MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.4f)
                            active -> MaterialTheme.colorScheme.primary
                            else -> MaterialTheme.colorScheme.onSurface
                        },
                )
            }
        }
        Text(label, fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 8.dp))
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
    Row(Modifier.padding(start = 20.dp, top = 4.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(stringResource(R.string.live_settings), color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(
            stringResource(R.string.live_admin),
            fontSize = 12.sp,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier =
                Modifier
                    .padding(start = 8.dp)
                    .background(MaterialTheme.colorScheme.surfaceVariant, RoundedCornerShape(6.dp))
                    .padding(horizontal = 6.dp, vertical = 2.dp),
        )
    }
    Surface(
        shape = RoundedCornerShape(20.dp),
        color = MaterialTheme.colorScheme.surface,
        modifier = Modifier.padding(horizontal = 16.dp).fillMaxWidth(),
    ) {
        Column {
            SettingRow(
                R.drawable.ic_videocam,
                stringResource(R.string.live_record),
                stringResource(R.string.live_record_sub, cam.retentionDays),
                cam.recordEnabled,
                !saving,
                "record",
                onRecord,
            )
            HorizontalDivider()
            SettingRow(
                R.drawable.ic_motion,
                stringResource(R.string.live_motion),
                stringResource(R.string.live_motion_sub, cam.motionSensitivity, cam.motionMasks.size),
                cam.motionEnabled,
                !saving,
                "motion",
                onMotion,
            )
        }
    }
}

@Composable
private fun SettingRow(
    @DrawableRes icon: Int,
    title: String,
    subtitle: String,
    checked: Boolean,
    enabled: Boolean,
    tag: String,
    onChange: (Boolean) -> Unit,
) {
    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 14.dp), verticalAlignment = Alignment.CenterVertically) {
        Icon(painterResource(icon), contentDescription = null)
        Column(Modifier.weight(1f).padding(start = 16.dp)) {
            Text(title, fontSize = 17.sp)
            Text(subtitle, fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Switch(checked = checked, onCheckedChange = onChange, enabled = enabled, modifier = Modifier.testTag(tag))
    }
}

@Composable
private fun Switcher(
    cameras: List<Camera>,
    current: Long?,
    onSwitch: (Long) -> Unit,
) {
    if (cameras.size < 2) return
    Text(
        stringResource(R.string.live_switch),
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 20.dp, top = 20.dp, bottom = 8.dp),
    )
    LazyRow(contentPadding = PaddingValues(horizontal = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        items(cameras, key = { it.id }) { c ->
            val selected = c.id == current
            Column(Modifier.width(150.dp).clickable(enabled = !selected) { onSwitch(c.id) }.testTag("switch-${c.id}")) {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .aspectRatio(16f / 9f)
                        .clip(RoundedCornerShape(14.dp))
                        .background(Color(0xFF0D0F13))
                        .then(
                            if (selected) Modifier.border(3.dp, MaterialTheme.colorScheme.primary, RoundedCornerShape(14.dp)) else Modifier,
                        ),
                ) {
                    if (c.enabled && c.status?.online == true) {
                        AsyncImage(
                            model = "${ApiHost.BASE_URL}cameras/${c.id}/snapshot",
                            contentDescription = null,
                            contentScale = ContentScale.Crop,
                            modifier = Modifier.fillMaxSize(),
                        )
                    }
                }
                Text(
                    c.name,
                    color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
                    fontWeight = if (selected) FontWeight.Bold else FontWeight.Normal,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(top = 6.dp),
                )
            }
        }
    }
}
