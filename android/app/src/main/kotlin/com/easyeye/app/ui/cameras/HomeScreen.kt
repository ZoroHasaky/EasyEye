package com.easyeye.app.ui.cameras

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.easyeye.api.models.Camera
import com.easyeye.app.R
import com.easyeye.app.ui.playback.PlaybackScreen

/** 登录后的主页：底部三个标签（design/mockups app-a1）。“我的”在 M3-A6 加入。 */
@Composable
fun HomeScreen(
    onOpenCamera: (Camera) -> Unit,
    vm: CamerasViewModel = hiltViewModel(),
) {
    var tab by rememberSaveable { mutableIntStateOf(0) }
    // 页面可见时保持 WebSocket 和缩略图刷新，进入后台时断开（docs/05 §3.5）
    LifecycleStartEffect(Unit) {
        vm.onStart()
        onStopOrDispose { vm.onStop() }
    }
    val list by vm.list.collectAsStateWithLifecycle()
    val conn by vm.conn.collectAsStateWithLifecycle()
    val room by vm.room.collectAsStateWithLifecycle()
    val tick by vm.tick.collectAsStateWithLifecycle()
    val isAdmin by vm.isAdmin.collectAsStateWithLifecycle()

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
                        onRoom = vm::selectRoom,
                        onRetry = vm::retry,
                        onLogout = vm::logout,
                        onOpen = onOpenCamera,
                    )
                }

                1 -> {
                    PlaybackScreen(onBack = null)
                }

                else -> {
                    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        Text(stringResource(R.string.coming_soon), color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }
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
