package com.easyeye.app.ui.cameras

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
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
import coil3.compose.SubcomposeAsyncImage
import coil3.request.ImageRequest
import coil3.request.crossfade
import com.easyeye.api.models.Camera
import com.easyeye.app.R
import com.easyeye.app.cameras.CameraList
import com.easyeye.app.cameras.GridLayout
import com.easyeye.app.net.ApiHost
import com.easyeye.app.server.Addresses
import com.easyeye.app.server.Connection

private val RecordingRed = Color(0xFFE5484D)
private val WaitingOrange = Color(0xFFF09A0E)
private val OnlineGreen = Color(0xFF2E9E5B)
private val TileDark = Color(0xFF0D0F13)

/** 摄像头列表（design/mockups app-a1）：按房间筛选，卡片显示缩略图、名称、状态；也可以切换为多画面同时播放。 */
@Composable
fun CamerasScreen(
    list: CameraList,
    conn: Connection,
    room: Long?,
    tick: Int,
    isAdmin: Boolean,
    grid: GridLayout?,
    playing: Boolean,
    onGrid: (GridLayout?) -> Unit,
    onRoom: (Long?) -> Unit,
    onRetry: () -> Unit,
    onOpen: (Camera) -> Unit,
    webRtcFailed: (String?) -> Boolean,
    markWebRtcFailed: (String) -> Unit,
) {
    Column(Modifier.fillMaxSize()) {
        Header(list, conn, grid, onGrid, onRetry)
        val rooms = list.usedRooms
        if (rooms.isNotEmpty()) {
            LazyRow(
                contentPadding = PaddingValues(horizontal = 16.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier.padding(bottom = 8.dp),
            ) {
                item { FilterChip(room == null, { onRoom(null) }, label = { Text(stringResource(R.string.cams_all)) }) }
                items(rooms, key = { it.id }) { r ->
                    FilterChip(room == r.id, { onRoom(r.id) }, label = { Text(r.name) }, modifier = Modifier.testTag("room-${r.id}"))
                }
            }
        }
        when {
            !list.loaded -> {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            }

            list.cameras.isEmpty() -> {
                Empty(isAdmin)
            }

            grid != null -> {
                val config = LocalConfiguration.current
                MultiView(
                    cameras = list.inRoom(room),
                    layout = grid,
                    landscape = config.screenWidthDp > config.screenHeightDp,
                    address = conn.address.takeIf { conn.status == Connection.Status.CONNECTED },
                    lan = conn.address?.let(Addresses::isLan) ?: true,
                    playing = playing,
                    webRtcFailed = webRtcFailed,
                    markWebRtcFailed = markWebRtcFailed,
                    onOpen = onOpen,
                )
            }

            else -> {
                // 手机竖屏两列，平板和横屏按宽度增加列数
                val columns = (LocalConfiguration.current.screenWidthDp / 200).coerceIn(2, 6)
                LazyVerticalGrid(
                    columns = GridCells.Fixed(columns),
                    contentPadding = PaddingValues(16.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                    modifier = Modifier.testTag("camera-grid"),
                ) {
                    items(list.inRoom(room), key = { it.id }) { cam -> CameraCard(cam, tick, onClick = { onOpen(cam) }) }
                }
            }
        }
    }
}

@Composable
private fun Header(
    list: CameraList,
    conn: Connection,
    grid: GridLayout?,
    onGrid: (GridLayout?) -> Unit,
    onRetry: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp, top = 12.dp, bottom = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(
                conn.server?.name.orEmpty(),
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.Bold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 4.dp)) {
                ConnectionBadge(conn, onRetry)
                if (list.loaded) {
                    Text(
                        stringResource(R.string.cams_online, list.onlineCount, list.cameras.size),
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        fontSize = 14.sp,
                        modifier = Modifier.padding(start = 10.dp),
                    )
                }
            }
        }
        ViewMenu(grid, onGrid)
    }
}

/** 显示方式：缩略图列表，或几种多画面布局（docs/05 §3.4） */
@Composable
private fun ViewMenu(
    grid: GridLayout?,
    onGrid: (GridLayout?) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }, modifier = Modifier.testTag("view-menu")) {
            Icon(painterResource(R.drawable.ic_grid_view), contentDescription = stringResource(R.string.cams_view))
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            val choose = { g: GridLayout? ->
                open = false
                onGrid(g)
            }
            DropdownMenuItem(
                text = { MenuText(stringResource(R.string.cams_view_thumbs), grid == null) },
                onClick = { choose(null) },
                modifier = Modifier.testTag("view-thumbs"),
            )
            GridLayout.entries.forEach { g ->
                DropdownMenuItem(
                    text = { MenuText(stringResource(R.string.cams_view_grid, g.label), grid == g) },
                    onClick = { choose(g) },
                    modifier = Modifier.testTag("view-${g.name}"),
                )
            }
        }
    }
}

@Composable
private fun MenuText(
    text: String,
    selected: Boolean,
) = Text(
    text,
    color = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface,
    fontWeight = if (selected) FontWeight.Bold else FontWeight.Normal,
)

/** 当前连接方式：局域网直连 / 外网连接（docs/05 §3.4 “我的”中显示当前地址，列表页只显示类型）。 */
@Composable
private fun ConnectionBadge(
    conn: Connection,
    onRetry: () -> Unit,
) {
    val (text, color) =
        when (conn.status) {
            Connection.Status.CONNECTED -> {
                if (conn.address?.let(Addresses::isLan) == true) {
                    stringResource(R.string.cams_lan) to OnlineGreen
                } else {
                    stringResource(R.string.cams_wan) to MaterialTheme.colorScheme.primary
                }
            }

            Connection.Status.UNREACHABLE -> {
                stringResource(R.string.cams_unreachable) to MaterialTheme.colorScheme.error
            }

            else -> {
                stringResource(R.string.cams_connecting) to WaitingOrange
            }
        }
    Surface(
        color = color.copy(alpha = 0.12f),
        shape = RoundedCornerShape(50),
        onClick = onRetry,
        enabled = conn.status == Connection.Status.UNREACHABLE,
        modifier = Modifier.testTag("connection"),
    ) {
        Row(Modifier.padding(horizontal = 10.dp, vertical = 3.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(7.dp).background(color, CircleShape))
            Text(text, color = color, fontSize = 14.sp, modifier = Modifier.padding(start = 6.dp))
        }
    }
}

private enum class CardState { DISABLED, WAITING, OFFLINE, RECORDING, ONLINE }

private fun Camera.cardState(): CardState {
    val st = status
    return when {
        !enabled -> CardState.DISABLED
        // 刚启动还没有采集到状态
        st == null -> CardState.WAITING
        !st.online -> CardState.OFFLINE
        st.recording -> CardState.RECORDING
        else -> CardState.ONLINE
    }
}

@Composable
private fun CameraCard(
    cam: Camera,
    tick: Int,
    onClick: () -> Unit,
) {
    val state = cam.cardState()
    Card(
        onClick = onClick,
        shape = RoundedCornerShape(18.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
        modifier = Modifier.testTag("camera-${cam.id}"),
    ) {
        Box(
            Modifier
                .fillMaxWidth()
                .aspectRatio(16f / 9f)
                .clip(RoundedCornerShape(topStart = 18.dp, topEnd = 18.dp))
                .background(TileDark),
        ) {
            when (state) {
                CardState.RECORDING, CardState.ONLINE -> Thumbnail(cam.id, tick)
                CardState.WAITING -> TileMessage(stringResource(R.string.cams_waiting), loading = true)
                CardState.OFFLINE -> TileMessage(stringResource(R.string.cams_offline_tile))
                CardState.DISABLED -> TileMessage(stringResource(R.string.cams_disabled_tile))
            }
        }
        Column(Modifier.padding(horizontal = 14.dp, vertical = 10.dp)) {
            Text(cam.name, fontWeight = FontWeight.Bold, fontSize = 17.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val (text, color) =
                when (state) {
                    CardState.RECORDING -> stringResource(R.string.cams_recording) to RecordingRed
                    CardState.ONLINE -> stringResource(R.string.cams_online_not_recording) to OnlineGreen
                    CardState.WAITING -> stringResource(R.string.cams_waiting) to WaitingOrange
                    CardState.OFFLINE -> stringResource(R.string.cams_offline) to Color.Gray
                    CardState.DISABLED -> stringResource(R.string.cams_disabled) to Color.Gray
                }
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 4.dp)) {
                Box(Modifier.size(7.dp).background(color, CircleShape))
                Text(
                    text,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    fontSize = 14.sp,
                    modifier = Modifier.padding(start = 6.dp).testTag("status-${cam.id}"),
                )
            }
        }
    }
}

/** 截图缩略图。[tick] 变化时换一个地址参数重新请求（服务端缓存 60 秒）；新图到达前保留旧图。 */
@Composable
private fun Thumbnail(
    id: Long,
    tick: Int,
) {
    val context = LocalContext.current
    val request =
        remember(id, tick) {
            ImageRequest
                .Builder(context)
                .data("${ApiHost.BASE_URL}cameras/$id/snapshot?t=$tick")
                .memoryCacheKey("snapshot-$id-$tick")
                .placeholderMemoryCacheKey(if (tick > 0) "snapshot-$id-${tick - 1}" else null)
                .crossfade(true)
                .build()
        }
    SubcomposeAsyncImage(
        model = request,
        contentDescription = null,
        contentScale = ContentScale.Crop,
        loading = { Box(Modifier.fillMaxSize()) },
        error = { TileMessage("") },
        modifier = Modifier.fillMaxSize().testTag("thumb-$id"),
    )
}

@Composable
private fun TileMessage(
    text: String,
    loading: Boolean = false,
) {
    Column(
        Modifier.fillMaxSize(),
        verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (loading) CircularProgressIndicator(Modifier.size(28.dp), color = Color.White, strokeWidth = 2.5.dp)
        if (text.isNotEmpty()) Text(text, color = Color.White.copy(alpha = 0.85f), fontSize = 14.sp)
    }
}

@Composable
private fun Empty(isAdmin: Boolean) {
    Column(
        Modifier.fillMaxSize().padding(32.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(stringResource(R.string.cams_empty), fontWeight = FontWeight.Bold, fontSize = 17.sp)
        Text(
            stringResource(if (isAdmin) R.string.cams_empty_admin else R.string.cams_empty_member),
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
        )
    }
}
