@file:Suppress("TooManyFunctions")

package com.easyeye.app.ui.playback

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
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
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
import com.easyeye.app.R
import com.easyeye.app.di.ServerHttpEntryPoint
import com.easyeye.app.live.Gallery
import com.easyeye.app.net.ApiError
import com.easyeye.app.playback.HomeTime
import com.easyeye.app.playback.MediaVodEngine
import com.easyeye.app.playback.PlaybackController
import com.easyeye.app.playback.PlaybackState
import com.easyeye.app.playback.ServerWindowSource
import com.easyeye.app.ui.onboarding.errorText
import dagger.hilt.android.EntryPointAccessors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.DayOfWeek
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.TextStyle
import java.util.Locale

private object Tick {
    const val POSITION_MS = 250L
}

/**
 * 录像回放（docs/05 §2.4、§3.4，design/mockups app-a3）。[onBack] 为 null 时是主页的“回放”标签，没有返回按钮；
 * 进入、退出全屏时调用 [onFullscreen]，主页据此隐藏底部标签栏。
 */
@Composable
fun PlaybackScreen(
    onBack: (() -> Unit)?,
    onFullscreen: (Boolean) -> Unit = {},
    vm: PlaybackViewModel = hiltViewModel(),
) {
    val ui by vm.ui.collectAsStateWithLifecycle()
    val list by vm.cameras.collectAsStateWithLifecycle()
    val conn by vm.address.collectAsState()
    val message by vm.message.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val activity = context as? Activity
    val config = LocalConfiguration.current
    val phone = config.smallestScreenWidthDp < 600
    var tabletFullscreen by rememberSaveable { mutableStateOf(false) }
    val landscape = if (phone) config.orientation == Configuration.ORIENTATION_LANDSCAPE else tabletFullscreen
    val compact = config.screenWidthDp > config.screenHeightDp
    val scope = rememberCoroutineScope()

    val engine =
        remember {
            val http = EntryPointAccessors.fromApplication(context.applicationContext, ServerHttpEntryPoint::class.java).serverHttp()
            MediaVodEngine(context, http)
        }
    val source = remember { EntryPointAccessors.fromApplication(context.applicationContext, PlaybackEntryPoint::class.java).windowSource() }
    val cameraId = ui.cameraId
    val controller =
        remember(cameraId) {
            engine.controller = null
            cameraId?.let { PlaybackController(it, source, engine, scope).also { c -> engine.controller = c } }
        }
    DisposableEffect(controller) { onDispose { controller?.stop() } }
    DisposableEffect(Unit) { onDispose { engine.release() } }

    var speed by rememberSaveable { mutableFloatStateOf(1f) }
    var muted by rememberSaveable { mutableStateOf(true) }
    LaunchedEffect(controller, speed) { controller?.setSpeed(speed) }
    LaunchedEffect(muted) { engine.setMuted(muted) }

    val idle = remember { kotlinx.coroutines.flow.MutableStateFlow(PlaybackState.IDLE) }
    val state by (controller?.state ?: idle).collectAsStateWithLifecycle()
    var position by remember { mutableStateOf<Long?>(null) }

    // 页面可见时播放，进入后台时暂停并停止加载；地址变化或回到前台时从当前时刻继续
    var visible by remember { mutableStateOf(false) }
    // 换摄像头后 controller 是新的；这里的回调只注册一次，要用当前的 controller，
    // 否则进入后台时会停掉旧的 controller，而旧的和新的共用同一个播放器
    val currentController by rememberUpdatedState(controller)
    LifecycleStartEffect(Unit) {
        vm.onStart(ownList = onBack != null)
        visible = true
        onStopOrDispose {
            visible = false
            vm.onStop(ownList = onBack != null)
            currentController?.stop()
        }
    }
    val address = conn.address
    LaunchedEffect(controller, ui.startSeq, visible, address != null) {
        val at = (position ?: ui.startAt)?.takeIf { visible && address != null && ui.zoneKnown }
        if (controller != null && at != null) {
            position = at
            controller.seek(at)
        }
    }
    // 定时读取播放位置；播过 0 点时切换日期（docs/05 §2.4）
    LaunchedEffect(controller) {
        position = null
        while (isActive) {
            delay(Tick.POSITION_MS)
            val p = controller?.takeIf { it.state.value != PlaybackState.LOADING }?.position()
            if (p != null) {
                position = p
                vm.onPosition(p)
            }
        }
    }
    // 换了日期（从日历选的）：从这一天开始
    LaunchedEffect(ui.startSeq) { if (ui.startSeq > 0) position = null }

    message?.let {
        val text = stringResource(if (it == PlaybackViewModel.MSG_NO_NEXT) R.string.pb_no_next_motion else R.string.pb_no_prev_motion)
        LaunchedEffect(it) {
            Toast.makeText(context, text, Toast.LENGTH_SHORT).show()
            vm.clearMessage()
        }
    }

    val seek: (Long) -> Unit = { at ->
        position = at
        controller?.seek(at)
    }
    val jump: (Boolean) -> Unit = { forward -> scope.launch { vm.jump(position, forward)?.let(seek) } }

    val toast = { res: Int -> Toast.makeText(context, res, Toast.LENGTH_SHORT).show() }
    val save: () -> Unit = {
        engine.snapshot { bmp ->
            if (bmp == null) {
                toast(R.string.live_no_frame)
            } else {
                scope.launch {
                    val stamp = position?.let { HomeTime.clock(it, ui.zone).replace(":", "") } ?: ""
                    val name = "${vm.camera?.name.orEmpty()}_${ui.date.format(DateTimeFormatter.BASIC_ISO_DATE)}_$stamp"
                    val ok = withContext(Dispatchers.IO) { Gallery.save(context, bmp, name) }
                    toast(if (ok) R.string.live_saved else R.string.live_save_failed)
                }
            }
        }
    }
    val permission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
            if (granted) save() else toast(R.string.live_storage_denied)
        }
    val snapshot = {
        val needs =
            Gallery.needsPermission &&
                ContextCompat.checkSelfPermission(context, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED
        if (needs) permission.launch(Manifest.permission.WRITE_EXTERNAL_STORAGE) else save()
    }

    // 横屏全屏，与实时预览一致（docs/05 §3.4）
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
    val reportFullscreen by rememberUpdatedState(onFullscreen)
    LaunchedEffect(landscape) { reportFullscreen(landscape) }
    DisposableEffect(Unit) { onDispose { reportFullscreen(false) } }

    if (list.loaded && list.cameras.isEmpty()) {
        Box(Modifier.fillMaxSize().padding(32.dp), contentAlignment = Alignment.Center) {
            Text(stringResource(R.string.cams_empty), color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        return
    }

    var showCalendar by remember { mutableStateOf(false) }
    if (showCalendar) {
        MonthDialog(ui, onMonth = vm::showMonth, onSelect = {
            showCalendar = false
            vm.selectDay(it)
        }, onDismiss = { showCalendar = false })
    }

    // 画面在组合树中的位置不随全屏改变（与实时预览相同，docs/05 §3.5）
    Column(Modifier.fillMaxSize()) {
        if (!landscape) {
            Header(
                title = vm.camera?.name.orEmpty(),
                cameras = list.cameras.map { it.id to it.name },
                onBack = onBack,
                onCamera = { vm.selectCamera(it, position) },
                onCalendar = { showCalendar = true },
            )
            // 平板横屏时屏幕较矮，不显示周历，留出空间给时间轴；日期仍可从右上角的日历选
            if (!compact) WeekStrip(ui, onSelect = vm::selectDay)
        }
        Box(
            Modifier.fillMaxWidth().then(if (landscape) Modifier.weight(1f) else Modifier).background(Color.Black),
            contentAlignment = Alignment.Center,
        ) {
            val mod =
                if (landscape) Modifier.fillMaxSize() else Modifier.heightIn(max = (config.screenHeightDp * 0.4f).dp).aspectRatio(16f / 9f)
            Box(mod.testTag("video")) {
                AndroidView({ engine.view }, Modifier.fillMaxSize())
                Text(
                    "${ui.date} ${position?.let { HomeTime.clock(it, ui.zone) } ?: "--:--:--"}",
                    color = Color.White,
                    fontFamily = FontFamily.Monospace,
                    fontSize = 13.sp,
                    modifier = Modifier.align(Alignment.TopStart).padding(10.dp).testTag("stamp"),
                )
                StatusOverlay(state, controller?.error)
            }
        }
        // 全屏时画面下方保留播放控制和时间轴（不显示缩放按钮，仍可双指缩放）
        if (landscape) {
            FullscreenBar(
                state = state,
                clock = position?.let { HomeTime.clock(it, ui.zone) } ?: "--:--:--",
                speed = speed,
                onSpeed = { speed = it },
                onToggle = { controller?.toggle() },
                onPrev = { jump(false) },
                onNext = { jump(true) },
                onExit = toggleFullscreen,
            )
            PlaybackTimeline(
                ui.dayFrom,
                ui.dayTo,
                ui.recordings,
                ui.motion,
                position,
                ui.zone,
                onSeek = seek,
                modifier = Modifier.background(MaterialTheme.colorScheme.surface).padding(bottom = 4.dp),
                showZoom = false,
            )
            return@Column
        }
        Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(bottom = 24.dp)) {
            Text(
                position?.let { HomeTime.clock(it, ui.zone) } ?: "--:--:--",
                fontFamily = FontFamily.Monospace,
                fontWeight = FontWeight.Bold,
                fontSize = if (compact) 28.sp else 36.sp,
                textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth().padding(top = if (compact) 8.dp else 16.dp).testTag("clock"),
            )
            Text(
                subtitle(ui, position),
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth().padding(top = 4.dp, bottom = 12.dp),
            )
            ui.timelineError?.let {
                Text(errorText(ApiError(0, it)), color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 16.dp))
            }
            PlaybackTimeline(ui.dayFrom, ui.dayTo, ui.recordings, ui.motion, position, ui.zone, onSeek = seek)
            Controls(
                state = state,
                hasMotion = ui.hasMotion,
                onPrev = { jump(false) },
                onNext = { jump(true) },
                onToggle = { controller?.toggle() },
            )
            Row(Modifier.fillMaxWidth().padding(top = 20.dp), horizontalArrangement = Arrangement.SpaceEvenly) {
                SpeedButton(speed) { speed = it }
                SmallControl(R.drawable.ic_photo_camera, stringResource(R.string.live_snapshot), "pb-snapshot", snapshot)
                SmallControl(
                    if (muted) R.drawable.ic_volume_off else R.drawable.ic_volume_up,
                    stringResource(if (muted) R.string.live_muted else R.string.live_sound_on),
                    "pb-mute",
                ) { muted = !muted }
                SmallControl(R.drawable.ic_fullscreen, stringResource(R.string.live_fullscreen), "pb-fullscreen", toggleFullscreen)
            }
        }
    }
}

@Composable
private fun subtitle(
    ui: PlaybackUi,
    position: Long?,
): String {
    val day = stringResource(R.string.pb_day, ui.date.monthValue, ui.date.dayOfMonth, weekday(ui.date.dayOfWeek))
    if (ui.recordings.isEmpty()) return "$day · ${stringResource(R.string.pb_no_recording_day)}"
    val m = position?.let { p -> ui.motion.firstOrNull { p in (it.start - 2_000)..it.end } }
    return if (m != null) {
        "$day · ${stringResource(R.string.pb_motion_at, HomeTime.hourMinute(m.start, ui.zone), HomeTime.hourMinute(m.end, ui.zone))}"
    } else {
        val minutes = ui.recordings.sumOf { it.end - it.start } / 60_000
        "$day · ${stringResource(R.string.pb_recorded, minutes / 60, minutes % 60)}"
    }
}

private fun weekday(d: DayOfWeek) = d.getDisplayName(TextStyle.SHORT, Locale.CHINA)

@Composable
private fun StatusOverlay(
    state: PlaybackState,
    error: ApiError?,
) {
    val text =
        when (state) {
            PlaybackState.LOADING -> stringResource(R.string.pb_loading)
            PlaybackState.BUFFERING -> stringResource(R.string.pb_buffering)
            PlaybackState.ENDED -> stringResource(R.string.pb_ended)
            PlaybackState.NO_RECORDING -> stringResource(R.string.pb_no_recording)
            PlaybackState.ERROR -> error?.let { errorText(it) } ?: stringResource(R.string.live_error)
            else -> null
        } ?: return
    val dim = state == PlaybackState.LOADING || state == PlaybackState.BUFFERING
    Column(
        Modifier.fillMaxSize().background(Color.Black.copy(alpha = if (dim) 0.35f else 0.7f)),
        verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (dim) CircularProgressIndicator(Modifier.size(28.dp), color = Color.White, strokeWidth = 2.5.dp)
        Text(text, color = Color.White, textAlign = TextAlign.Center, modifier = Modifier.padding(horizontal = 24.dp).testTag("pb-status"))
    }
}

@Composable
private fun Header(
    title: String,
    cameras: List<Pair<Long, String>>,
    onBack: (() -> Unit)?,
    onCamera: (Long) -> Unit,
    onCalendar: () -> Unit,
) {
    var menu by remember { mutableStateOf(false) }
    Row(
        Modifier.fillMaxWidth().padding(start = 4.dp, end = 8.dp, top = 8.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (onBack != null) {
            IconButton(onClick = onBack, modifier = Modifier.testTag("back")) {
                Icon(painterResource(R.drawable.ic_arrow_back), contentDescription = stringResource(R.string.back))
            }
        }
        Column(Modifier.weight(1f).padding(start = if (onBack == null) 16.dp else 4.dp)) {
            Box {
                Row(Modifier.clickable { menu = true }.testTag("pb-camera"), verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        title,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(" ▾", color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    cameras.forEach { (id, name) ->
                        DropdownMenuItem(text = { Text(name) }, onClick = {
                            menu = false
                            onCamera(id)
                        }, modifier = Modifier.testTag("pb-cam-$id"))
                    }
                }
            }
            Text(stringResource(R.string.pb_title), color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 14.sp)
        }
        IconButton(onClick = onCalendar, modifier = Modifier.testTag("calendar")) {
            Icon(painterResource(R.drawable.ic_calendar), contentDescription = stringResource(R.string.pb_calendar))
        }
    }
}

/** 选中日期所在的一周（周一开头），有录像的日期下方有圆点，今天之后的日期不能选。 */
@Composable
private fun WeekStrip(
    ui: PlaybackUi,
    onSelect: (LocalDate) -> Unit,
) {
    val monday = ui.date.minusDays((ui.date.dayOfWeek.value - 1).toLong())
    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp)) {
        for (i in 0 until 7) {
            val d = monday.plusDays(i.toLong())
            val selected = d == ui.date
            val future = d > ui.today
            Column(
                Modifier
                    .weight(1f)
                    .clickable(enabled = !future) { onSelect(d) }
                    .padding(vertical = 4.dp)
                    .testTag("day-$d"),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Text(weekday(d.dayOfWeek).takeLast(1), fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Box(
                    Modifier
                        .padding(top = 4.dp)
                        .size(40.dp)
                        .background(if (selected) MaterialTheme.colorScheme.primary else Color.Transparent, CircleShape),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        d.dayOfMonth.toString(),
                        fontSize = 18.sp,
                        color =
                            when {
                                selected -> Color.White
                                future -> MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.5f)
                                else -> MaterialTheme.colorScheme.onSurface
                            },
                    )
                }
                Box(
                    Modifier
                        .padding(top = 3.dp)
                        .size(5.dp)
                        .background(if (d in ui.calendarDays) MaterialTheme.colorScheme.primary else Color.Transparent, CircleShape),
                )
            }
        }
    }
}

/** 月历：标出有录像的日期，没有录像的日期和今天之后的日期不能选（与 Web 的 RecordingCalendar 一致）。 */
@Composable
private fun MonthDialog(
    ui: PlaybackUi,
    onMonth: (java.time.YearMonth) -> Unit,
    onSelect: (LocalDate) -> Unit,
    onDismiss: () -> Unit,
) {
    val month = ui.month
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
        title = {
            Row(verticalAlignment = Alignment.CenterVertically) {
                TextButton(onClick = { onMonth(month.minusMonths(1)) }, modifier = Modifier.testTag("prev-month")) { Text("‹") }
                Text(
                    stringResource(R.string.pb_month, month.year, month.monthValue),
                    modifier = Modifier.weight(1f),
                    textAlign = TextAlign.Center,
                )
                TextButton(
                    onClick = { onMonth(month.plusMonths(1)) },
                    enabled = month < java.time.YearMonth.from(ui.today),
                    modifier = Modifier.testTag("next-month"),
                ) { Text("›") }
            }
        },
        text = {
            Column {
                Row {
                    DayOfWeek.entries.forEach {
                        Text(
                            weekday(it).takeLast(1),
                            Modifier.weight(1f),
                            textAlign = TextAlign.Center,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
                val first = month.atDay(1)
                val lead = first.dayOfWeek.value - 1
                val rows = (lead + month.lengthOfMonth() + 6) / 7
                for (r in 0 until rows) {
                    Row {
                        for (c in 0 until 7) {
                            val n = r * 7 + c - lead + 1
                            val d = if (n in 1..month.lengthOfMonth()) month.atDay(n) else null
                            val has = d != null && d in ui.calendarDays && d <= ui.today
                            Box(
                                Modifier
                                    .weight(1f)
                                    .aspectRatio(1f)
                                    .padding(2.dp)
                                    .background(
                                        if (d == ui.date) MaterialTheme.colorScheme.primary else Color.Transparent,
                                        CircleShape,
                                    ).clickable(enabled = has) { d?.let(onSelect) },
                                contentAlignment = Alignment.Center,
                            ) {
                                if (d != null) {
                                    Text(
                                        d.dayOfMonth.toString(),
                                        fontWeight = if (has) FontWeight.Bold else FontWeight.Normal,
                                        color =
                                            when {
                                                d == ui.date -> Color.White
                                                has -> MaterialTheme.colorScheme.primary
                                                else -> MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.5f)
                                            },
                                    )
                                }
                            }
                        }
                    }
                }
            }
        },
    )
}

@Composable
private fun Controls(
    state: PlaybackState,
    hasMotion: Boolean,
    onPrev: () -> Unit,
    onNext: () -> Unit,
    onToggle: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().padding(top = 20.dp),
        horizontalArrangement = Arrangement.SpaceEvenly,
        verticalAlignment = Alignment.Top,
    ) {
        RoundControl(
            R.drawable.ic_skip_previous,
            stringResource(if (hasMotion) R.string.pb_prev_motion else R.string.pb_prev),
            "prev-seg",
            onPrev,
        )
        val playing = state == PlaybackState.PLAYING || state == PlaybackState.BUFFERING
        Surface(
            onClick = onToggle,
            enabled = state != PlaybackState.NO_RECORDING && state != PlaybackState.IDLE,
            shape = CircleShape,
            color = MaterialTheme.colorScheme.primary,
            shadowElevation = 4.dp,
            modifier = Modifier.size(72.dp).testTag("play"),
        ) {
            Box(contentAlignment = Alignment.Center) {
                Icon(
                    painterResource(if (playing) R.drawable.ic_pause else R.drawable.ic_play),
                    contentDescription = stringResource(if (playing) R.string.pb_pause else R.string.pb_play),
                    tint = Color.White,
                    modifier = Modifier.size(36.dp),
                )
            }
        }
        RoundControl(
            R.drawable.ic_skip_next,
            stringResource(if (hasMotion) R.string.pb_next_motion else R.string.pb_next),
            "next-seg",
            onNext,
        )
    }
}

/** 全屏时画面下方的一行控制：上一个、播放/暂停、下一个、时刻、倍速、退出全屏 */
@Composable
private fun FullscreenBar(
    state: PlaybackState,
    clock: String,
    speed: Float,
    onSpeed: (Float) -> Unit,
    onToggle: () -> Unit,
    onPrev: () -> Unit,
    onNext: () -> Unit,
    onExit: () -> Unit,
) {
    val playing = state == PlaybackState.PLAYING || state == PlaybackState.BUFFERING
    Row(
        Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surface).padding(horizontal = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        IconButton(onClick = onPrev, modifier = Modifier.testTag("fs-prev")) {
            Icon(painterResource(R.drawable.ic_skip_previous), stringResource(R.string.pb_prev))
        }
        IconButton(
            onClick = onToggle,
            enabled = state != PlaybackState.NO_RECORDING && state != PlaybackState.IDLE,
            modifier = Modifier.testTag("fs-play"),
        ) {
            Icon(
                painterResource(if (playing) R.drawable.ic_pause else R.drawable.ic_play),
                stringResource(if (playing) R.string.pb_pause else R.string.pb_play),
            )
        }
        IconButton(onClick = onNext, modifier = Modifier.testTag("fs-next")) {
            Icon(painterResource(R.drawable.ic_skip_next), stringResource(R.string.pb_next))
        }
        Text(
            clock,
            fontFamily = FontFamily.Monospace,
            fontWeight = FontWeight.Bold,
            fontSize = 18.sp,
            modifier = Modifier.weight(1f).padding(start = 8.dp).testTag("fs-clock"),
        )
        val speeds = PlaybackController.SPEEDS
        TextButton(onClick = { onSpeed(speeds[(speeds.indexOf(speed) + 1) % speeds.size]) }, modifier = Modifier.testTag("fs-speed")) {
            Text(if (speed == 0.5f) "0.5×" else "${speed.toInt()}×", fontWeight = FontWeight.Bold)
        }
        IconButton(onClick = onExit, modifier = Modifier.testTag("fs-exit")) {
            Icon(painterResource(R.drawable.ic_fullscreen_exit), stringResource(R.string.live_exit_fullscreen))
        }
    }
}

@Composable
private fun RoundControl(
    @DrawableRes icon: Int,
    label: String,
    tag: String,
    onClick: () -> Unit,
) {
    Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.width(96.dp)) {
        Surface(
            onClick = onClick,
            shape = CircleShape,
            color = MaterialTheme.colorScheme.surface,
            shadowElevation = 1.dp,
            modifier = Modifier.size(60.dp).testTag(tag),
        ) {
            Box(contentAlignment = Alignment.Center) { Icon(painterResource(icon), contentDescription = null) }
        }
        Text(label, fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 8.dp))
    }
}

@Composable
private fun SmallControl(
    @DrawableRes icon: Int,
    label: String,
    tag: String,
    onClick: () -> Unit,
) {
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier.width(72.dp).clickable(onClick = onClick).testTag(tag),
    ) {
        Box(Modifier.size(40.dp), contentAlignment = Alignment.Center) { Icon(painterResource(icon), contentDescription = null) }
        Text(label, fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(top = 4.dp))
    }
}

/** 倍速：点击依次切换 0.5×、1×、2×、4×（docs/05 §2.4） */
@Composable
private fun SpeedButton(
    speed: Float,
    onSpeed: (Float) -> Unit,
) {
    val speeds = PlaybackController.SPEEDS
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier =
            Modifier.width(72.dp).clickable { onSpeed(speeds[(speeds.indexOf(speed) + 1) % speeds.size]) }.testTag("speed"),
    ) {
        Surface(shape = RoundedCornerShape(50), color = MaterialTheme.colorScheme.surface, shadowElevation = 1.dp) {
            Text(
                if (speed == 0.5f) "0.5×" else "${speed.toInt()}×",
                fontWeight = FontWeight.Bold,
                modifier = Modifier.padding(horizontal = 14.dp, vertical = 8.dp),
            )
        }
        Text(
            stringResource(R.string.pb_speed),
            fontSize = 14.sp,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(top = 4.dp),
        )
    }
}

@dagger.hilt.EntryPoint
@dagger.hilt.InstallIn(dagger.hilt.components.SingletonComponent::class)
interface PlaybackEntryPoint {
    fun windowSource(): ServerWindowSource
}
