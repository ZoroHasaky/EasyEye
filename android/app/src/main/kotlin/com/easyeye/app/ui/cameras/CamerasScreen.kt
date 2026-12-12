@file:Suppress("TooManyFunctions")

package com.easyeye.app.ui.cameras

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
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
import com.easyeye.app.ui.components.ActionChip
import com.easyeye.app.ui.components.AppSheet
import com.easyeye.app.ui.components.EmptyState
import com.easyeye.app.ui.components.FilterPill
import com.easyeye.app.ui.components.FlatCard
import com.easyeye.app.ui.components.Hairline
import com.easyeye.app.ui.components.IconBadge
import com.easyeye.app.ui.components.InfoRow
import com.easyeye.app.ui.components.OptionRow
import com.easyeye.app.ui.components.OutlinePill
import com.easyeye.app.ui.components.OverlayPill
import com.easyeye.app.ui.components.PageTitle
import com.easyeye.app.ui.components.PrimaryButton
import com.easyeye.app.ui.components.RoundIconButton
import com.easyeye.app.ui.components.SecondaryButton
import com.easyeye.app.ui.components.StatusPill
import com.easyeye.app.ui.components.Tone
import com.easyeye.app.ui.components.VerticalHairline
import com.easyeye.app.ui.onboarding.hostPort
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space
import com.easyeye.app.ui.theme.StatusColor

/**
 * 实况页（docs/05 §3.4）：标题右侧是服务器和连接方式，下面按房间筛选；摄像头卡片左边是缩略图，
 * 右边是名称和操作。可以切换为多画面同时播放。[twoPane]（平板横屏）时左边是列表，右边的 [detail] 是选中摄像头的实时画面。
 */
@Composable
fun CamerasScreen(
    list: CameraList,
    conn: Connection,
    room: Long?,
    tick: Int,
    isAdmin: Boolean,
    grid: GridLayout?,
    playing: Boolean,
    twoPane: Boolean,
    paneFullscreen: Boolean,
    onGrid: (GridLayout?) -> Unit,
    onRoom: (Long?) -> Unit,
    onRetry: () -> Unit,
    onOpen: (Long) -> Unit,
    onPlayback: (Long) -> Unit,
    onManageServer: () -> Unit,
    webRtcFailed: (String?) -> Boolean,
    markWebRtcFailed: (String) -> Unit,
    detail: @Composable (cameraId: Long, select: (Long) -> Unit) -> Unit,
) {
    val cameras = list.inRoom(room)
    // 多画面占满整页，只有卡片列表分两栏
    val split = twoPane && grid == null && list.cameras.isNotEmpty()
    var selected by rememberSaveable { mutableStateOf<Long?>(null) }
    val current =
        cameras.firstOrNull { it.id == selected } ?: cameras.firstOrNull { it.enabled && it.status?.online == true }
            ?: cameras.firstOrNull()
    var showServer by remember { mutableStateOf(false) }
    var showView by remember { mutableStateOf(false) }

    // 右栏的画面在组合树中的位置不随全屏改变：全屏时只是不显示左栏
    Row(Modifier.fillMaxSize()) {
        if (!(split && paneFullscreen)) {
            val sides =
                if (split) {
                    WindowInsetsSides.Vertical + WindowInsetsSides.Start
                } else {
                    WindowInsetsSides.Vertical +
                        WindowInsetsSides.Horizontal
                }
            Column(
                (if (split) Modifier.width(380.dp) else Modifier.weight(1f))
                    .fillMaxHeight()
                    .windowInsetsPadding(WindowInsets.safeDrawing.only(sides)),
            ) {
                Header(conn) { showServer = true }
                if (list.loaded && list.cameras.isNotEmpty()) Filters(list, room, grid, onRoom) { showView = true }
                when {
                    !list.loaded -> {
                        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                            CircularProgressIndicator(Modifier.size(28.dp), color = LocalPalette.current.primary, strokeWidth = 2.5.dp)
                        }
                    }

                    list.cameras.isEmpty() -> {
                        EmptyState(
                            R.drawable.ic_videocam,
                            stringResource(R.string.cams_empty),
                            Modifier.padding(Space.Lg),
                            description = stringResource(if (isAdmin) R.string.cams_empty_admin else R.string.cams_empty_member),
                        )
                    }

                    grid != null -> {
                        // 横屏时行列互换：按可用区域的宽高判断，而不是屏幕方向（平板上还有侧边导航栏）
                        BoxWithConstraints(Modifier.fillMaxSize()) {
                            MultiView(
                                cameras = cameras,
                                layout = grid,
                                landscape = maxWidth > maxHeight,
                                address = conn.address.takeIf { conn.status == Connection.Status.CONNECTED },
                                lan = conn.address?.let(Addresses::isLan) ?: true,
                                playing = playing,
                                webRtcFailed = webRtcFailed,
                                markWebRtcFailed = markWebRtcFailed,
                                onOpen = { onOpen(it.id) },
                            )
                        }
                    }

                    else -> {
                        val rooms = remember(list.rooms) { list.rooms.associate { it.id to it.name } }
                        LazyVerticalGrid(
                            // 手机竖屏一列，横屏和平板按宽度增加列数
                            columns = GridCells.Adaptive(300.dp),
                            contentPadding = PaddingValues(start = Space.Lg, end = Space.Lg, top = Space.Sm, bottom = Space.Xl),
                            horizontalArrangement = Arrangement.spacedBy(Space.Md),
                            verticalArrangement = Arrangement.spacedBy(Space.Md),
                            modifier = Modifier.fillMaxSize().testTag("camera-grid"),
                        ) {
                            items(cameras, key = { it.id }) { cam ->
                                CameraCard(
                                    cam = cam,
                                    room = rooms[cam.roomId],
                                    tick = tick,
                                    selected = split && cam.id == current?.id,
                                    onOpen = { if (split) selected = cam.id else onOpen(cam.id) },
                                    onPlayback = { onPlayback(cam.id) },
                                )
                            }
                        }
                    }
                }
            }
            if (split) VerticalHairline()
        }
        if (split && current != null) {
            Box(Modifier.weight(1f).fillMaxHeight()) {
                key(current.id) { detail(current.id) { selected = it } }
            }
        }
    }

    if (showServer) {
        ServerSheet(
            list = list,
            conn = conn,
            onRetry = onRetry,
            onManage = {
                showServer = false
                onManageServer()
            },
            onDismiss = { showServer = false },
        )
    }
    if (showView) {
        ViewSheet(grid, onDismiss = { showView = false }) {
            showView = false
            onGrid(it)
        }
    }
}

@Composable
private fun Header(
    conn: Connection,
    onServer: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().padding(start = Space.Lg, end = Space.Lg, top = Space.Md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        PageTitle(stringResource(R.string.tab_live), Modifier.weight(1f))
        Spacer(Modifier.width(Space.Md))
        val (label, dot) = connectionBrief(conn)
        OutlinePill(
            text = stringResource(R.string.cams_server_pill, conn.server?.name.orEmpty(), label),
            onClick = onServer,
            dot = dot,
            trailingIcon = R.drawable.ic_expand_more,
            modifier = Modifier.testTag("connection"),
        )
    }
}

/** 连接方式的简称和状态点的颜色（docs/05 §3.2）：局域网、外网、连接中、连不上 */
@Composable
private fun connectionBrief(conn: Connection): Pair<String, Color> =
    when (conn.status) {
        Connection.Status.CONNECTED -> {
            if (conn.address?.let(Addresses::isLan) == true) {
                stringResource(R.string.cams_lan_short) to StatusColor.Online
            } else {
                stringResource(R.string.cams_wan_short) to LocalPalette.current.primary
            }
        }

        Connection.Status.UNREACHABLE -> {
            stringResource(R.string.cams_unreachable_short) to StatusColor.Recording
        }

        else -> {
            stringResource(R.string.cams_connecting_short) to StatusColor.Waiting
        }
    }

@Composable
private fun Filters(
    list: CameraList,
    room: Long?,
    grid: GridLayout?,
    onRoom: (Long?) -> Unit,
    onView: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().padding(start = Space.Lg, end = Space.Lg, top = Space.Md, bottom = Space.Xs),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(Modifier.weight(1f).horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(Space.Sm)) {
            FilterPill(stringResource(R.string.cams_all_count, list.cameras.size), room == null, { onRoom(null) })
            list.usedRooms.forEach { r ->
                FilterPill(
                    stringResource(R.string.cams_room_count, r.name, list.inRoom(r.id).size),
                    room == r.id,
                    { onRoom(r.id) },
                    Modifier.testTag("room-${r.id}"),
                )
            }
        }
        Spacer(Modifier.width(Space.Sm))
        RoundIconButton(
            if (grid == null) R.drawable.ic_view_agenda else R.drawable.ic_grid_view,
            contentDescription = stringResource(R.string.cams_view),
            onClick = onView,
            modifier = Modifier.testTag("view-menu"),
        )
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

/** 主码流的分辨率，例如 2560×1440；没有连接测试结果时为 null */
internal fun Camera.resolution(): String? = streamInfo.main?.video?.let { "${it.width}×${it.height}" }

@Composable
private fun CameraCard(
    cam: Camera,
    room: String?,
    tick: Int,
    selected: Boolean,
    onOpen: () -> Unit,
    onPlayback: () -> Unit,
) {
    val palette = LocalPalette.current
    val state = cam.cardState()
    val live = state == CardState.RECORDING || state == CardState.ONLINE
    FlatCard(
        onClick = onOpen,
        borderColor = if (selected) palette.primary else palette.line,
        contentPadding = PaddingValues(0.dp),
        modifier = Modifier.fillMaxWidth().testTag("camera-${cam.id}"),
    ) {
        Row(Modifier.fillMaxWidth().height(98.dp)) {
            Box(
                Modifier
                    .fillMaxHeight()
                    .aspectRatio(16f / 9f)
                    .clip(RoundedCornerShape(topStart = Radius.Lg, bottomStart = Radius.Lg))
                    .background(palette.stage),
                contentAlignment = Alignment.Center,
            ) {
                when {
                    live -> {
                        Thumbnail(cam.id, tick)
                    }

                    state == CardState.WAITING -> {
                        CircularProgressIndicator(Modifier.size(22.dp), color = Color.White.copy(alpha = 0.8f), strokeWidth = 2.dp)
                    }

                    else -> {
                        Icon(
                            painterResource(R.drawable.ic_videocam_off),
                            contentDescription = null,
                            tint = Color(0xFFA3A3A3),
                            modifier = Modifier.size(26.dp).alpha(0.55f),
                        )
                    }
                }
                val (label, dot) =
                    when (state) {
                        CardState.RECORDING -> stringResource(R.string.cams_recording) to StatusColor.Recording
                        CardState.ONLINE -> stringResource(R.string.cams_online_not_recording) to StatusColor.Online
                        CardState.WAITING -> stringResource(R.string.cams_waiting) to StatusColor.Waiting
                        CardState.OFFLINE -> stringResource(R.string.cams_offline) to StatusColor.Idle
                        CardState.DISABLED -> stringResource(R.string.cams_disabled) to StatusColor.Idle
                    }
                OverlayPill(label, Modifier.align(Alignment.TopStart).padding(6.dp).testTag("status-${cam.id}"), dot = dot, fontSize = 10)
            }
            Column(Modifier.weight(1f).fillMaxHeight().padding(horizontal = 12.dp, vertical = 9.dp)) {
                Text(
                    cam.name,
                    fontSize = 15.sp,
                    lineHeight = 19.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = palette.text,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(3.dp))
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    Icon(
                        painterResource(if (room != null) R.drawable.ic_room else R.drawable.ic_videocam),
                        contentDescription = null,
                        tint = palette.muted,
                        modifier = Modifier.size(13.dp),
                    )
                    Text(
                        listOfNotNull(room, cam.resolution()).joinToString(" · ").ifEmpty { stringResource(R.string.cams_camera) },
                        fontSize = 12.sp,
                        lineHeight = 16.sp,
                        color = palette.muted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Spacer(Modifier.weight(1f))
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    if (live) {
                        ActionChip(stringResource(R.string.cams_watch), R.drawable.ic_play)
                    } else {
                        Text(
                            stringResource(
                                when (state) {
                                    CardState.WAITING -> R.string.cams_waiting
                                    CardState.DISABLED -> R.string.cams_disabled_tile
                                    else -> R.string.cams_offline_tile
                                },
                            ),
                            fontSize = 11.sp,
                            lineHeight = 14.sp,
                            color = palette.muted.copy(alpha = 0.85f),
                            maxLines = 1,
                        )
                    }
                    Spacer(Modifier.weight(1f))
                    RoundIconButton(
                        R.drawable.ic_history,
                        contentDescription = stringResource(R.string.live_playback),
                        onClick = onPlayback,
                        size = 28.dp,
                        iconSize = 16.dp,
                        outlined = false,
                        tint = palette.muted,
                        modifier = Modifier.testTag("camera-${cam.id}-playback"),
                    )
                }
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
        error = { Box(Modifier.fillMaxSize()) },
        modifier = Modifier.fillMaxSize().testTag("thumb-$id"),
    )
}

/** 点标题右侧的服务器胶囊：当前连接方式、地址和在线数；连不上时可以重试 */
@Composable
private fun ServerSheet(
    list: CameraList,
    conn: Connection,
    onRetry: () -> Unit,
    onManage: () -> Unit,
    onDismiss: () -> Unit,
) {
    val palette = LocalPalette.current
    AppSheet(onDismiss = onDismiss, title = stringResource(R.string.me_server)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconBadge(R.drawable.ic_dns, size = 44.dp, iconSize = 22.dp)
            Spacer(Modifier.width(Space.Md))
            Column(Modifier.weight(1f)) {
                Text(
                    conn.server?.name.orEmpty(),
                    fontSize = 16.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = palette.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(4.dp))
                val (label, tone) =
                    when (conn.status) {
                        Connection.Status.CONNECTED -> {
                            if (conn.address?.let(Addresses::isLan) == true) {
                                stringResource(R.string.cams_lan) to Tone.SUCCESS
                            } else {
                                stringResource(R.string.cams_wan) to Tone.PRIMARY
                            }
                        }

                        Connection.Status.UNREACHABLE -> {
                            stringResource(R.string.cams_unreachable) to Tone.DANGER
                        }

                        else -> {
                            stringResource(R.string.cams_connecting) to Tone.WARNING
                        }
                    }
                StatusPill(label, tone)
            }
        }
        Spacer(Modifier.height(Space.Md))
        Hairline()
        InfoRow(stringResource(R.string.server_address), value = conn.address?.let(::hostPort) ?: "—", mono = true)
        if (list.loaded) {
            Hairline()
            InfoRow(
                stringResource(R.string.server_cameras),
                value = stringResource(R.string.cams_online, list.onlineCount, list.cameras.size),
            )
        }
        Spacer(Modifier.height(Space.Lg))
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            if (conn.status == Connection.Status.UNREACHABLE) {
                PrimaryButton(stringResource(R.string.retry), onRetry, Modifier.weight(1f).testTag("server-retry"))
            }
            SecondaryButton(stringResource(R.string.server_manage), onManage, Modifier.weight(1f).testTag("server-manage"))
        }
    }
}

/** 显示方式：卡片列表，或几种多画面布局（docs/05 §3.4） */
@Composable
private fun ViewSheet(
    grid: GridLayout?,
    onDismiss: () -> Unit,
    onSelect: (GridLayout?) -> Unit,
) {
    AppSheet(onDismiss = onDismiss, title = stringResource(R.string.cams_view)) {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            OptionRow(
                stringResource(R.string.cams_view_thumbs),
                selected = grid == null,
                onClick = { onSelect(null) },
                icon = R.drawable.ic_view_agenda,
                modifier = Modifier.testTag("view-thumbs"),
            )
            GridLayout.entries.forEach { g ->
                OptionRow(
                    stringResource(R.string.cams_view_grid, g.label),
                    selected = grid == g,
                    onClick = { onSelect(g) },
                    icon = R.drawable.ic_grid_view,
                    modifier = Modifier.testTag("view-${g.name}"),
                )
            }
        }
    }
}
