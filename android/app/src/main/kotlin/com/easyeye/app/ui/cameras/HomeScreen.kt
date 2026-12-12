package com.easyeye.app.ui.cameras

import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.easyeye.api.models.Camera
import com.easyeye.app.BuildConfig
import com.easyeye.app.R
import com.easyeye.app.me.Versions
import com.easyeye.app.ui.me.MeScreen
import com.easyeye.app.ui.playback.PlaybackScreen

/** 登录后的主页：底部三个标签（design/mockups app-a1）。 */
@Composable
fun HomeScreen(
    onOpenCamera: (Camera) -> Unit,
    vm: CamerasViewModel = hiltViewModel(),
) {
    var tab by rememberSaveable { mutableIntStateOf(0) }
    // 回放全屏时隐藏底部标签栏，画面和时间轴占满屏幕
    var playbackFullscreen by remember { mutableStateOf(false) }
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

    // App 低于服务器要求的最低版本时提示更新（docs/05 §3.6），每次启动最多提示一次
    var updateDismissed by rememberSaveable { mutableStateOf(false) }
    val probe = conn.probe
    if (!updateDismissed &&
        probe != null &&
        Versions.advice(BuildConfig.VERSION_NAME, probe.version, probe.appVersion, probe.minAppVersion) == Versions.Advice.UPDATE_REQUIRED
    ) {
        val context = LocalContext.current
        AlertDialog(
            onDismissRequest = { updateDismissed = true },
            title = { Text(stringResource(R.string.update_required_title)) },
            text = { Text(stringResource(R.string.update_required_body, probe.minAppVersion.orEmpty(), BuildConfig.VERSION_NAME)) },
            confirmButton = {
                TextButton(onClick = {
                    updateDismissed = true
                    if (probe.appVersion != null) {
                        context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("${probe.address}/download/android")))
                    }
                }) { Text(stringResource(R.string.me_download_update)) }
            },
            dismissButton = { TextButton(onClick = { updateDismissed = true }) { Text(stringResource(R.string.update_later)) } },
        )
    }

    Column(Modifier.fillMaxSize()) {
        Box(Modifier.weight(1f)) {
            when (tab) {
                0 -> {
                    CamerasScreen(
                        list = list,
                        conn = conn,
                        room = room,
                        tick = tick,
                        isAdmin = isAdmin,
                        grid = grid,
                        playing = visible,
                        onGrid = vm::selectGrid,
                        onRoom = vm::selectRoom,
                        onRetry = vm::retry,
                        onOpen = onOpenCamera,
                        webRtcFailed = vm::webRtcFailed,
                        markWebRtcFailed = vm::markWebRtcFailed,
                    )
                }

                1 -> {
                    PlaybackScreen(onBack = null, onFullscreen = { playbackFullscreen = it })
                }

                else -> {
                    MeScreen()
                }
            }
        }
        if (tab == 1 && playbackFullscreen) return@Column
        NavigationBar {
            listOf(
                Triple(R.string.tab_live, R.drawable.ic_videocam, "tab-live"),
                Triple(R.string.tab_playback, R.drawable.ic_history, "tab-playback"),
                Triple(R.string.tab_me, R.drawable.ic_person, "tab-me"),
            ).forEachIndexed { i, (label, icon, tag) ->
                NavigationBarItem(
                    selected = tab == i,
                    onClick = { tab = i },
                    icon = { Icon(painterResource(icon), contentDescription = null) },
                    label = { Text(stringResource(label)) },
                    modifier = Modifier.testTag(tag),
                )
            }
        }
    }
}
