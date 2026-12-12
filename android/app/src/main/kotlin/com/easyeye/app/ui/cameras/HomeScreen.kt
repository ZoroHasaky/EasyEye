package com.easyeye.app.ui.cameras

import android.content.Intent
import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.NavigationRailItemDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.net.toUri
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.easyeye.app.BuildConfig
import com.easyeye.app.R
import com.easyeye.app.me.Versions
import com.easyeye.app.server.ProbeResult
import com.easyeye.app.ui.components.AppDialog
import com.easyeye.app.ui.components.Hairline
import com.easyeye.app.ui.components.VerticalHairline
import com.easyeye.app.ui.components.WidthClass
import com.easyeye.app.ui.components.isTablet
import com.easyeye.app.ui.components.windowSize
import com.easyeye.app.ui.live.LiveScreen
import com.easyeye.app.ui.me.MePage
import com.easyeye.app.ui.me.MeScreen
import com.easyeye.app.ui.playback.PlaybackScreen
import com.easyeye.app.ui.theme.LocalPalette

private enum class HomeTab(
    @StringRes val label: Int,
    @DrawableRes val icon: Int,
    val tag: String,
) {
    LIVE(R.string.tab_live, R.drawable.ic_videocam, "tab-live"),
    PLAYBACK(R.string.tab_playback, R.drawable.ic_history, "tab-playback"),
    ME(R.string.tab_me, R.drawable.ic_person, "tab-me"),
}

/**
 * 登录后的主页：实况、回放、我的三个标签。手机竖屏时标签在底部；窗口宽度不小于 600dp（平板、手机横屏）时
 * 改成左侧的导航栏。平板横屏时实况页分成两栏：左边是摄像头列表，右边是选中摄像头的实时画面。
 */
@Composable
fun HomeScreen(
    onOpenCamera: (Long) -> Unit,
    onPlayback: (Long) -> Unit,
    onOpenMePage: (MePage) -> Unit,
    vm: CamerasViewModel = hiltViewModel(),
) {
    val palette = LocalPalette.current
    var tab by rememberSaveable { mutableStateOf(HomeTab.LIVE) }
    // 平板双栏时“我的”右栏显示的那一页
    var mePage by rememberSaveable { mutableStateOf(MePage.SERVER) }
    // 回放或右栏的实时画面全屏时隐藏导航栏，画面和时间轴占满屏幕
    var fullscreen by remember { mutableStateOf(false) }
    // 页面可见时保持 WebSocket 和缩略图刷新，进入后台时断开（docs/05 §3.5）；多画面也只在可见时播放
    var visible by remember { mutableStateOf(false) }
    LifecycleStartEffect(Unit) {
        vm.onStart()
        visible = true
        onStopOrDispose {
            visible = false
            vm.onStop()
        }
    }
    val list by vm.list.collectAsStateWithLifecycle()
    val conn by vm.conn.collectAsStateWithLifecycle()
    val room by vm.room.collectAsStateWithLifecycle()
    val tick by vm.tick.collectAsStateWithLifecycle()
    val isAdmin by vm.isAdmin.collectAsStateWithLifecycle()
    val grid by vm.grid.collectAsStateWithLifecycle()

    UpdateRequiredDialog(conn.probe)

    val width = windowSize().width
    val wide = WidthClass.of(width) != WidthClass.COMPACT
    val twoPane = isTablet() && WidthClass.of(width) == WidthClass.EXPANDED
    val rail = wide && !fullscreen
    val bar = !wide && !fullscreen
    // 画面所在的位置不随导航栏的显示、隐藏改变（docs/05 §3.5）：导航栏只是同级的可选项
    Row(Modifier.fillMaxSize().background(palette.canvas)) {
        if (rail) {
            HomeRail(tab) { tab = it }
            VerticalHairline()
        }
        Column(Modifier.weight(1f).fillMaxHeight()) {
            // 导航栏已经让开的系统栏，页面不用再让一次
            val handled =
                when {
                    rail -> WindowInsets.safeDrawing.only(WindowInsetsSides.Start)
                    bar -> WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom)
                    else -> WindowInsets(0, 0, 0, 0)
                }
            Box(Modifier.weight(1f).consumeWindowInsets(handled)) {
                when (tab) {
                    HomeTab.LIVE -> {
                        CamerasScreen(
                            list = list,
                            conn = conn,
                            room = room,
                            tick = tick,
                            isAdmin = isAdmin,
                            grid = grid,
                            playing = visible,
                            twoPane = twoPane,
                            paneFullscreen = fullscreen,
                            onGrid = vm::selectGrid,
                            onRoom = vm::selectRoom,
                            onRetry = vm::retry,
                            onOpen = onOpenCamera,
                            onPlayback = onPlayback,
                            onManageServer = {
                                if (twoPane) {
                                    mePage = MePage.SERVER
                                    tab = HomeTab.ME
                                } else {
                                    onOpenMePage(MePage.SERVER)
                                }
                            },
                            webRtcFailed = vm::webRtcFailed,
                            markWebRtcFailed = vm::markWebRtcFailed,
                        ) { id, select ->
                            LiveScreen(
                                cameraId = id,
                                onBack = null,
                                onSwitch = select,
                                onPlayback = onPlayback,
                                onFullscreen = { fullscreen = it },
                            )
                        }
                    }

                    HomeTab.PLAYBACK -> {
                        PlaybackScreen(onBack = null, onFullscreen = { fullscreen = it })
                    }

                    HomeTab.ME -> {
                        MeScreen(twoPane = twoPane, page = mePage, onOpenPage = { if (twoPane) mePage = it else onOpenMePage(it) })
                    }
                }
            }
            if (bar) HomeBar(tab) { tab = it }
        }
    }
}

@Composable
private fun HomeBar(
    current: HomeTab,
    onSelect: (HomeTab) -> Unit,
) {
    val palette = LocalPalette.current
    Column(Modifier.testTag("nav-bar")) {
        Hairline()
        NavigationBar(containerColor = palette.surface, tonalElevation = 0.dp) {
            HomeTab.entries.forEach { t ->
                val selected = t == current
                NavigationBarItem(
                    selected = selected,
                    onClick = { onSelect(t) },
                    icon = { Icon(painterResource(t.icon), contentDescription = null) },
                    label = { TabLabel(t, selected) },
                    colors =
                        NavigationBarItemDefaults.colors(
                            selectedIconColor = palette.primaryText,
                            selectedTextColor = palette.primaryText,
                            indicatorColor = palette.primarySoft,
                            unselectedIconColor = palette.muted,
                            unselectedTextColor = palette.muted,
                        ),
                    modifier = Modifier.testTag(t.tag),
                )
            }
        }
    }
}

@Composable
private fun HomeRail(
    current: HomeTab,
    onSelect: (HomeTab) -> Unit,
) {
    val palette = LocalPalette.current
    NavigationRail(
        containerColor = palette.surface,
        windowInsets = WindowInsets.safeDrawing.only(WindowInsetsSides.Start + WindowInsetsSides.Vertical),
        modifier = Modifier.width(80.dp).fillMaxHeight(),
    ) {
        Spacer(Modifier.height(12.dp))
        HomeTab.entries.forEach { t ->
            val selected = t == current
            NavigationRailItem(
                selected = selected,
                onClick = { onSelect(t) },
                icon = { Icon(painterResource(t.icon), contentDescription = null) },
                label = { TabLabel(t, selected) },
                colors =
                    NavigationRailItemDefaults.colors(
                        selectedIconColor = palette.primaryText,
                        selectedTextColor = palette.primaryText,
                        indicatorColor = palette.primarySoft,
                        unselectedIconColor = palette.muted,
                        unselectedTextColor = palette.muted,
                    ),
                modifier = Modifier.testTag(t.tag),
            )
            Spacer(Modifier.height(4.dp))
        }
    }
}

@Composable
private fun TabLabel(
    tab: HomeTab,
    selected: Boolean,
) {
    Text(stringResource(tab.label), fontSize = 11.sp, fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal, maxLines = 1)
}

/** App 低于服务器要求的最低版本时提示更新（docs/05 §3.6），每次启动最多提示一次 */
@Composable
private fun UpdateRequiredDialog(probe: ProbeResult?) {
    var dismissed by rememberSaveable { mutableStateOf(false) }
    if (dismissed || probe == null) return
    val advice = Versions.advice(BuildConfig.VERSION_NAME, probe.version, probe.appVersion, probe.minAppVersion)
    if (advice != Versions.Advice.UPDATE_REQUIRED) return
    val context = LocalContext.current
    AppDialog(
        title = stringResource(R.string.update_required_title),
        message = stringResource(R.string.update_required_body, probe.minAppVersion.orEmpty(), BuildConfig.VERSION_NAME),
        confirmLabel = stringResource(R.string.me_download_update),
        onConfirm = {
            dismissed = true
            if (probe.appVersion != null) {
                context.startActivity(Intent(Intent.ACTION_VIEW, "${probe.address}/download/android".toUri()))
            }
        },
        dismissLabel = stringResource(R.string.update_later),
        onDismiss = { dismissed = true },
    )
}
