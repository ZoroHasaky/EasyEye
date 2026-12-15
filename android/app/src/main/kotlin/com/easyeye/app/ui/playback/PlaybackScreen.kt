@file:Suppress("TooManyFunctions")

package com.easyeye.app.ui.playback

import android.Manifest
import android.app.Activity
import android.content.pm.ActivityInfo
import android.content.pm.PackageManager
import android.content.res.Configuration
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
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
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
import com.easyeye.app.playback.RecordingSelection
import com.easyeye.app.playback.ServerWindowSource
import com.easyeye.app.ui.components.AppSheet
import com.easyeye.app.ui.components.Banner
import com.easyeye.app.ui.components.DockIconButton
import com.easyeye.app.ui.components.EmptyState
import com.easyeye.app.ui.components.FlatCard
import com.easyeye.app.ui.components.OptionRow
import com.easyeye.app.ui.components.OutlinePill
import com.easyeye.app.ui.components.OverlayPill
import com.easyeye.app.ui.components.PageTitle
import com.easyeye.app.ui.components.RoundIconButton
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
import dagger.hilt.android.EntryPointAccessors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.DayOfWeek
import java.time.LocalDate
import java.time.YearMonth
import java.time.format.DateTimeFormatter
import java.time.format.TextStyle
import java.util.Locale

private object Tick {
    const val POSITION_MS = 250L

    /** 还没有播放位置时显示的时刻 */
    const val NO_CLOCK = "--:--:--"
}

/** 平板上页面内容的最大宽度，居中显示 */
private val ContentMaxWidth = 760.dp

/**
 * 录像回放（docs/05 §2.4、§3.4）。[onBack] 为 null 时是主页的“回放”标签，没有返回按钮；
 * 进入、退出全屏时调用 [onFullscreen]，主页据此隐藏导航栏。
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
    val delete by vm.delete.collectAsStateWithLifecycle()
    val deleted by vm.deleted.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val activity = context as? Activity
    val palette = LocalPalette.current
    val phone = !isTablet()
    var tabletFullscreen by rememberSaveable { mutableStateOf(false) }
    val fullscreen = if (phone) LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE else tabletFullscreen
    val window = windowSize()
    val compact = window.width > window.height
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

    val idle = remember { MutableStateFlow(PlaybackState.IDLE) }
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
            Toaster.show(text)
            vm.clearMessage()
        }
    }

    val seek: (Long) -> Unit = { at ->
        position = at
        controller?.seek(at)
    }
    val jump: (Boolean) -> Unit = { forward -> scope.launch { vm.jump(position, forward)?.let(seek) } }

    // 删除了录像：提示删了多少，并从当前位置重新请求回放窗口。正在播的录像被删了就接着播之后的，
    // 回放窗口里后面的文件被删了也不会播到一半出错（docs/05 §3.4）
    deleted?.let { r ->
        val done = stringResource(R.string.pb_delete_done, r.files, RecordingSelection.bytes(r.bytes))
        val text = if (r.skipped > 0) stringResource(R.string.pb_delete_skipped, done, r.skipped) else done
        LaunchedEffect(r) {
            Toaster.show(text, if (r.skipped > 0) Tone.WARNING else Tone.SUCCESS)
            position?.let { controller?.reload(it) }
            vm.clearDeleted()
        }
    }

    val resources = LocalResources.current
    val toast = { res: Int, tone: Tone -> Toaster.show(resources.getString(res), tone) }
    val save: () -> Unit = {
        engine.snapshot { bmp ->
            if (bmp == null) {
                toast(R.string.live_no_frame, Tone.WARNING)
            } else {
                scope.launch {
                    val stamp = position?.let { HomeTime.clock(it, ui.zone).replace(":", "") } ?: ""
                    val name = "${vm.camera?.name.orEmpty()}_${ui.date.format(DateTimeFormatter.BASIC_ISO_DATE)}_$stamp"
                    val ok = withContext(Dispatchers.IO) { Gallery.save(context, bmp, name) }
                    if (ok) toast(R.string.live_saved, Tone.SUCCESS) else toast(R.string.live_save_failed, Tone.DANGER)
                }
            }
        }
    }
    val permission =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
            if (granted) save() else toast(R.string.live_storage_denied, Tone.DANGER)
        }
    val snapshot = {
        val needs =
            Gallery.needsPermission &&
                ContextCompat.checkSelfPermission(context, Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED
        if (needs) permission.launch(Manifest.permission.WRITE_EXTERNAL_STORAGE) else save()
    }

    // 全屏时隐藏系统栏，与实时预览一致（docs/05 §3.4）
    DisposableEffect(fullscreen) {
        val w = activity?.window
        if (w != null) {
            val ctl = WindowCompat.getInsetsController(w, w.decorView)
            if (fullscreen) {
                ctl.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                ctl.hide(WindowInsetsCompat.Type.systemBars())
            } else {
                ctl.show(WindowInsetsCompat.Type.systemBars())
            }
        }
        onDispose { w?.let { WindowCompat.getInsetsController(it, it.decorView).show(WindowInsetsCompat.Type.systemBars()) } }
    }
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

    if (list.loaded && list.cameras.isEmpty()) {
        Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing)) {
            if (onBack != null) TopBar(stringResource(R.string.pb_title), onBack = onBack) else TabTitle()
            EmptyState(R.drawable.ic_history, stringResource(R.string.cams_empty), Modifier.padding(Space.Lg))
        }
        return
    }

    var showCalendar by remember { mutableStateOf(false) }
    if (showCalendar) {
        MonthSheet(ui, onMonth = vm::showMonth, onSelect = {
            showCalendar = false
            vm.selectDay(it)
        }, onDismiss = { showCalendar = false })
    }
    var showCameras by remember { mutableStateOf(false) }
    if (showCameras) {
        CameraSheet(
            cameras = list.cameras.map { it.id to it.name },
            current = cameraId,
            onSelect = {
                showCameras = false
                vm.selectCamera(it, position)
            },
            onDismiss = { showCameras = false },
        )
    }
    delete?.let {
        DeleteRecordingsSheet(
            it,
            camera = vm.camera?.name.orEmpty(),
            ui = ui,
            position = position,
            onToggle = vm::toggleDelete,
            onToggleAll = vm::toggleDeleteAll,
            onDelete = vm::deleteSelected,
            onDismiss = vm::closeDelete,
        )
    }

    val clock = position?.let { HomeTime.clock(it, ui.zone) } ?: Tick.NO_CLOCK
    // 画面在组合树中的位置不随全屏改变（与实时预览相同，docs/05 §3.5）
    Column(
        Modifier
            .fillMaxSize()
            .background(if (fullscreen) PlayerPalette.canvas else palette.canvas)
            .then(if (fullscreen) Modifier else Modifier.windowInsetsPadding(WindowInsets.safeDrawing)),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (!fullscreen) {
            Header(
                camera = vm.camera?.name.orEmpty(),
                onBack = onBack,
                onCamera = { showCameras = true },
                onCalendar = { showCalendar = true },
                onDelete = if (ui.isAdmin && cameraId != null) ({ vm.openDelete(position) }) else null,
            )
            // 平板横屏时屏幕较矮，不显示周历，留出空间给时间轴；日期仍可从右上角的日历选
            if (!compact) WeekStrip(ui, onSelect = vm::selectDay)
        }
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
                val mod = if (fullscreen) Modifier.fillMaxSize() else Modifier.heightIn(max = window.height * 0.4f).aspectRatio(16f / 9f)
                Box(mod.background(PlayerPalette.canvas).testTag("video")) {
                    AndroidView({ engine.view }, Modifier.fillMaxSize())
                    OverlayPill("${ui.date} $clock", Modifier.align(Alignment.TopStart).padding(12.dp).testTag("stamp"), mono = true)
                    StatusOverlay(state, controller?.error)
                    if (!fullscreen) VideoCorners(Radius.Xl, palette.canvas, palette.line)
                }
            }
        }
        // 全屏时画面下方保留播放控制和时间轴（不显示缩放按钮，仍可双指缩放）
        if (fullscreen) {
            FullscreenBar(
                state = state,
                clock = clock,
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
                modifier =
                    Modifier
                        .background(PlayerPalette.chrome)
                        .windowInsetsPadding(WindowInsets.displayCutout.only(WindowInsetsSides.Horizontal))
                        .padding(start = Space.Md, end = Space.Md, bottom = 4.dp),
                showZoom = false,
                onDark = true,
            )
            return@Column
        }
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
            Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                Text(
                    clock,
                    fontFamily = FontFamily.Monospace,
                    fontWeight = FontWeight.SemiBold,
                    fontSize = if (compact) 26.sp else 32.sp,
                    color = palette.text,
                    modifier = Modifier.testTag("clock"),
                )
                Text(subtitle(ui, position), fontSize = 13.sp, color = palette.muted, textAlign = TextAlign.Center)
            }
            ui.timelineError?.let { Banner(errorText(ApiError(0, it)), Tone.DANGER) }
            FlatCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(horizontal = Space.Md, vertical = Space.Md)) {
                PlaybackTimeline(ui.dayFrom, ui.dayTo, ui.recordings, ui.motion, position, ui.zone, onSeek = seek)
            }
            Controls(
                state = state,
                hasMotion = ui.hasMotion,
                onPrev = { jump(false) },
                onNext = { jump(true) },
                onToggle = { controller?.toggle() },
            )
            Tools(
                speed = speed,
                muted = muted,
                onSpeed = { speed = it },
                onSnapshot = snapshot,
                onMute = { muted = !muted },
                onFullscreen = toggleFullscreen,
            )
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

internal fun weekday(d: DayOfWeek) = d.getDisplayName(TextStyle.SHORT, Locale.CHINA)

private fun speedLabel(speed: Float) = if (speed == 0.5f) "0.5×" else "${speed.toInt()}×"

private fun nextSpeed(speed: Float): Float {
    val speeds = PlaybackController.SPEEDS
    return speeds[(speeds.indexOf(speed) + 1) % speeds.size]
}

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
    val busy = state == PlaybackState.LOADING || state == PlaybackState.BUFFERING
    VideoStatus(text, loading = busy, scrim = if (busy) 0.35f else 0.7f, textTag = "pb-status")
}

@Composable
private fun TabTitle() {
    PageTitle(stringResource(R.string.tab_playback), Modifier.padding(start = Space.Lg, end = Space.Lg, top = Space.Md))
}

/**
 * 标题右侧是摄像头的切换入口和日历按钮，管理员还有删除录像按钮（[onDelete] 不为 null 时）。
 * 主页标签用大标题，从预览页进入时是带返回的顶栏。
 */
@Composable
private fun Header(
    camera: String,
    onBack: (() -> Unit)?,
    onCamera: () -> Unit,
    onCalendar: () -> Unit,
    onDelete: (() -> Unit)?,
) {
    val actions: @Composable () -> Unit = {
        OutlinePill(
            camera,
            onCamera,
            Modifier.testTag("pb-camera"),
            icon = R.drawable.ic_videocam,
            trailingIcon = R.drawable.ic_expand_more,
            maxTextWidth = 120.dp,
        )
        RoundIconButton(
            R.drawable.ic_calendar,
            contentDescription = stringResource(R.string.pb_calendar),
            onClick = onCalendar,
            modifier = Modifier.testTag("calendar"),
        )
        if (onDelete != null) {
            RoundIconButton(
                R.drawable.ic_delete,
                contentDescription = stringResource(R.string.pb_delete),
                onClick = onDelete,
                modifier = Modifier.testTag("pb-delete"),
            )
        }
    }
    if (onBack != null) {
        TopBar(stringResource(R.string.pb_title), onBack = onBack) {
            actions()
            Spacer(Modifier.width(Space.Sm))
        }
    } else {
        Row(
            Modifier.fillMaxWidth().padding(start = Space.Lg, end = Space.Lg, top = Space.Md),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space.Sm),
        ) {
            PageTitle(stringResource(R.string.tab_playback), Modifier.weight(1f))
            actions()
        }
    }
}

/** 选中日期所在的一周（周一开头），有录像的日期下方有圆点，今天之后的日期不能选。 */
@Composable
private fun WeekStrip(
    ui: PlaybackUi,
    onSelect: (LocalDate) -> Unit,
) {
    val palette = LocalPalette.current
    val monday = ui.date.minusDays((ui.date.dayOfWeek.value - 1).toLong())
    Row(Modifier.widthIn(max = ContentMaxWidth).fillMaxWidth().padding(horizontal = Space.Md, vertical = Space.Sm)) {
        for (i in 0 until 7) {
            val d = monday.plusDays(i.toLong())
            val selected = d == ui.date
            val future = d > ui.today
            Column(
                Modifier
                    .weight(1f)
                    .clip(RoundedCornerShape(Radius.Md))
                    .clickable(enabled = !future) { onSelect(d) }
                    .padding(vertical = 4.dp)
                    .testTag("day-$d"),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Text(weekday(d.dayOfWeek).takeLast(1), fontSize = 12.sp, color = palette.muted)
                Box(
                    Modifier.padding(top = 4.dp).size(36.dp).background(if (selected) palette.primary else Color.Transparent, CircleShape),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        d.dayOfMonth.toString(),
                        fontSize = 15.sp,
                        fontWeight = if (selected || d == ui.today) FontWeight.SemiBold else FontWeight.Normal,
                        color =
                            when {
                                selected -> Color.White
                                future -> palette.muted.copy(alpha = 0.45f)
                                d == ui.today -> palette.primaryText
                                else -> palette.text
                            },
                    )
                }
                Box(
                    Modifier.padding(top = 3.dp).size(4.dp).background(
                        if (d in
                            ui.calendarDays
                        ) {
                            palette.primary
                        } else {
                            Color.Transparent
                        },
                        CircleShape,
                    ),
                )
            }
        }
    }
}

/** 月历：标出有录像的日期，没有录像的日期和今天之后的日期不能选（与 Web 的 RecordingCalendar 一致）。 */
@Composable
private fun MonthSheet(
    ui: PlaybackUi,
    onMonth: (YearMonth) -> Unit,
    onSelect: (LocalDate) -> Unit,
    onDismiss: () -> Unit,
) {
    val palette = LocalPalette.current
    val month = ui.month
    AppSheet(onDismiss = onDismiss) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            RoundIconButton(
                R.drawable.ic_chevron_left,
                contentDescription = stringResource(R.string.pb_prev_month),
                onClick = { onMonth(month.minusMonths(1)) },
                modifier = Modifier.testTag("prev-month"),
            )
            Text(
                stringResource(R.string.pb_month, month.year, month.monthValue),
                modifier = Modifier.weight(1f),
                textAlign = TextAlign.Center,
                fontSize = 16.sp,
                fontWeight = FontWeight.SemiBold,
                color = palette.text,
            )
            RoundIconButton(
                R.drawable.ic_chevron_right,
                contentDescription = stringResource(R.string.pb_next_month),
                onClick = { onMonth(month.plusMonths(1)) },
                enabled = month < YearMonth.from(ui.today),
                modifier = Modifier.testTag("next-month"),
            )
        }
        Spacer(Modifier.height(Space.Md))
        Row {
            DayOfWeek.entries.forEach {
                Text(weekday(it).takeLast(1), Modifier.weight(1f), textAlign = TextAlign.Center, fontSize = 12.sp, color = palette.muted)
            }
        }
        Spacer(Modifier.height(Space.Xs))
        val lead = month.atDay(1).dayOfWeek.value - 1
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
                            .padding(3.dp)
                            .clip(CircleShape)
                            .background(if (d != null && d == ui.date) palette.primary else Color.Transparent)
                            .clickable(enabled = has) { d?.let(onSelect) },
                        contentAlignment = Alignment.Center,
                    ) {
                        if (d != null) {
                            Text(
                                d.dayOfMonth.toString(),
                                fontSize = 14.sp,
                                fontWeight = if (has) FontWeight.SemiBold else FontWeight.Normal,
                                color =
                                    when {
                                        d == ui.date -> Color.White
                                        has -> palette.primaryText
                                        else -> palette.muted.copy(alpha = 0.45f)
                                    },
                            )
                        }
                    }
                }
            }
        }
        Spacer(Modifier.height(Space.Sm))
        Text(stringResource(R.string.pb_calendar_hint), fontSize = 12.sp, color = palette.muted)
    }
}

/** 换摄像头：保留当前时刻，方便对照同一时间不同角度的画面 */
@Composable
private fun CameraSheet(
    cameras: List<Pair<Long, String>>,
    current: Long?,
    onSelect: (Long) -> Unit,
    onDismiss: () -> Unit,
) {
    AppSheet(onDismiss = onDismiss, title = stringResource(R.string.pb_pick_camera)) {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            cameras.forEach { (id, name) ->
                OptionRow(
                    name,
                    selected = id == current,
                    onClick = { onSelect(id) },
                    icon = R.drawable.ic_videocam,
                    modifier = Modifier.testTag("pb-cam-$id"),
                )
            }
        }
    }
}

@Composable
private fun Controls(
    state: PlaybackState,
    hasMotion: Boolean,
    onPrev: () -> Unit,
    onNext: () -> Unit,
    onToggle: () -> Unit,
) {
    val palette = LocalPalette.current
    Row(
        Modifier.fillMaxWidth().padding(top = Space.Xs),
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
        val enabled = state != PlaybackState.NO_RECORDING && state != PlaybackState.IDLE
        Box(
            Modifier
                .size(64.dp)
                .alpha(if (enabled) 1f else 0.45f)
                .clip(CircleShape)
                .background(palette.primary)
                .clickable(enabled = enabled, onClick = onToggle)
                .testTag("play"),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                painterResource(if (playing) R.drawable.ic_pause else R.drawable.ic_play),
                contentDescription = stringResource(if (playing) R.string.pb_pause else R.string.pb_play),
                tint = Color.White,
                modifier = Modifier.size(34.dp),
            )
        }
        RoundControl(
            R.drawable.ic_skip_next,
            stringResource(if (hasMotion) R.string.pb_next_motion else R.string.pb_next),
            "next-seg",
            onNext,
        )
    }
}

@Composable
private fun RoundControl(
    @DrawableRes icon: Int,
    label: String,
    tag: String,
    onClick: () -> Unit,
) {
    val palette = LocalPalette.current
    Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.width(96.dp)) {
        Box(
            Modifier
                .padding(top = 6.dp)
                .size(52.dp)
                .clip(CircleShape)
                .background(palette.surface)
                .border(1.dp, palette.line, CircleShape)
                .clickable(onClick = onClick)
                .testTag(tag),
            contentAlignment = Alignment.Center,
        ) {
            Icon(painterResource(icon), contentDescription = null, tint = palette.text, modifier = Modifier.size(26.dp))
        }
        Text(label, fontSize = 12.sp, color = palette.muted, modifier = Modifier.padding(top = 6.dp))
    }
}

/** 倍速（点击依次切换 0.5×、1×、2×、4×，docs/05 §2.4）、截图、声音、全屏 */
@Composable
private fun Tools(
    speed: Float,
    muted: Boolean,
    onSpeed: (Float) -> Unit,
    onSnapshot: () -> Unit,
    onMute: () -> Unit,
    onFullscreen: () -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            ToolTile(
                R.drawable.ic_speed,
                stringResource(R.string.pb_speed_value, speedLabel(speed)),
                { onSpeed(nextSpeed(speed)) },
                Modifier.weight(1f).testTag("speed"),
            )
            ToolTile(
                R.drawable.ic_photo_camera,
                stringResource(R.string.live_snapshot),
                onSnapshot,
                Modifier.weight(1f).testTag("pb-snapshot"),
            )
        }
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            ToolTile(
                if (muted) R.drawable.ic_volume_off else R.drawable.ic_volume_up,
                stringResource(if (muted) R.string.live_muted else R.string.live_sound_on),
                onMute,
                Modifier.weight(1f).testTag("pb-mute"),
                highlighted = !muted,
            )
            ToolTile(
                R.drawable.ic_fullscreen,
                stringResource(R.string.live_fullscreen),
                onFullscreen,
                Modifier.weight(1f).testTag("pb-fullscreen"),
            )
        }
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
    Column(Modifier.fillMaxWidth().background(PlayerPalette.chrome)) {
        Box(Modifier.fillMaxWidth().height(1.dp).background(PlayerPalette.border))
        Row(
            Modifier
                .fillMaxWidth()
                .windowInsetsPadding(
                    WindowInsets.displayCutout.only(WindowInsetsSides.Horizontal),
                ).padding(horizontal = Space.Sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            DockIconButton(R.drawable.ic_skip_previous, stringResource(R.string.pb_prev), onPrev, Modifier.testTag("fs-prev"))
            DockIconButton(
                if (playing) R.drawable.ic_pause else R.drawable.ic_play,
                stringResource(if (playing) R.string.pb_pause else R.string.pb_play),
                onToggle,
                Modifier.testTag("fs-play"),
                enabled = state != PlaybackState.NO_RECORDING && state != PlaybackState.IDLE,
            )
            DockIconButton(R.drawable.ic_skip_next, stringResource(R.string.pb_next), onNext, Modifier.testTag("fs-next"))
            Text(
                clock,
                fontFamily = FontFamily.Monospace,
                fontWeight = FontWeight.SemiBold,
                fontSize = 16.sp,
                color = PlayerPalette.text,
                modifier = Modifier.weight(1f).padding(start = Space.Sm).testTag("fs-clock"),
            )
            val chip = RoundedCornerShape(Radius.Sm)
            Text(
                speedLabel(speed),
                fontSize = 13.sp,
                fontWeight = FontWeight.SemiBold,
                color = PlayerPalette.accentText,
                modifier =
                    Modifier
                        .clip(chip)
                        .background(PlayerPalette.surface)
                        .border(1.dp, PlayerPalette.border, chip)
                        .clickable { onSpeed(nextSpeed(speed)) }
                        .padding(horizontal = 12.dp, vertical = 6.dp)
                        .testTag("fs-speed"),
            )
            Spacer(Modifier.width(Space.Xs))
            DockIconButton(
                R.drawable.ic_fullscreen_exit,
                stringResource(R.string.live_exit_fullscreen),
                onExit,
                Modifier.testTag("fs-exit"),
            )
        }
    }
}

@dagger.hilt.EntryPoint
@dagger.hilt.InstallIn(dagger.hilt.components.SingletonComponent::class)
interface PlaybackEntryPoint {
    fun windowSource(): ServerWindowSource
}
