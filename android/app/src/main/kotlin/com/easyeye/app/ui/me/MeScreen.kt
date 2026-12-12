@file:Suppress("TooManyFunctions")

package com.easyeye.app.ui.me

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.easyeye.api.models.User
import com.easyeye.app.R
import com.easyeye.app.data.ThemeMode
import com.easyeye.app.me.Versions
import com.easyeye.app.net.ApiError
import com.easyeye.app.server.Addresses
import com.easyeye.app.server.Connection
import com.easyeye.app.ui.components.AppDialog
import com.easyeye.app.ui.components.FlatCard
import com.easyeye.app.ui.components.Hairline
import com.easyeye.app.ui.components.MenuRow
import com.easyeye.app.ui.components.PageTitle
import com.easyeye.app.ui.components.StatusPill
import com.easyeye.app.ui.components.TextLink
import com.easyeye.app.ui.components.Toaster
import com.easyeye.app.ui.components.Tone
import com.easyeye.app.ui.components.VerticalHairline
import com.easyeye.app.ui.onboarding.errorText
import com.easyeye.app.ui.onboarding.hostPort
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Space

/**
 * “我的”页（docs/05 §3.4）：账号和连接状态，下面是进入各二级页的菜单，最后是退出登录。
 * 手机上点菜单进入单独的一页（[onOpenPage]）；[twoPane]（平板横屏）时左边是菜单，右边直接显示 [page]。
 */
@Composable
fun MeScreen(
    twoPane: Boolean,
    page: MePage,
    onOpenPage: (MePage) -> Unit,
    vm: MeViewModel = hiltViewModel(),
) {
    val ui by vm.ui.collectAsStateWithLifecycle()
    val conn by vm.conn.collectAsStateWithLifecycle()
    val theme by vm.themeMode.collectAsStateWithLifecycle()
    LifecycleStartEffect(Unit) {
        vm.onStart()
        onStopOrDispose { vm.onStop() }
    }
    MeMessages(vm)
    var showPassword by remember { mutableStateOf(false) }
    var confirmLogout by remember { mutableStateOf(false) }

    val menu: @Composable (Modifier) -> Unit = { modifier ->
        Column(
            modifier.verticalScroll(rememberScrollState()).padding(horizontal = Space.Lg, vertical = Space.Md),
            verticalArrangement = Arrangement.spacedBy(Space.Md),
        ) {
            PageTitle(stringResource(R.string.tab_me))
            AccountCard(ui.user, conn, onRetry = vm::retryConnection)

            MenuCard {
                MenuRow(
                    R.drawable.ic_dns,
                    stringResource(R.string.me_server),
                    Modifier.testTag("me-server"),
                    selected = twoPane && page == MePage.SERVER,
                    trailingText = conn.server?.name,
                    onClick = { onOpenPage(MePage.SERVER) },
                )
                Hairline()
                MenuRow(
                    R.drawable.ic_devices,
                    stringResource(R.string.me_devices),
                    Modifier.testTag("me-sessions"),
                    selected = twoPane && page == MePage.SESSIONS,
                    trailingText = if (ui.sessions.isNotEmpty()) stringResource(R.string.me_devices_count, ui.sessions.size) else null,
                    onClick = { onOpenPage(MePage.SESSIONS) },
                )
            }

            MenuCard {
                MenuRow(
                    R.drawable.ic_lock,
                    stringResource(R.string.me_change_password),
                    Modifier.testTag("change-password"),
                    onClick = { showPassword = true },
                )
                Hairline()
                MenuRow(
                    R.drawable.ic_settings,
                    stringResource(R.string.me_general),
                    Modifier.testTag("me-general"),
                    selected = twoPane && page == MePage.GENERAL,
                    trailingText = themeLabel(theme),
                    onClick = { onOpenPage(MePage.GENERAL) },
                )
            }

            MenuCard {
                val advice = vm.advice(conn)
                val newVersion =
                    conn.probe?.appVersion?.takeIf {
                        advice == Versions.Advice.UPDATE_AVAILABLE ||
                            advice == Versions.Advice.UPDATE_REQUIRED
                    }
                MenuRow(
                    R.drawable.ic_system_update,
                    stringResource(R.string.me_about),
                    Modifier.testTag("me-about"),
                    selected = twoPane && page == MePage.ABOUT,
                    trailingText = "v${vm.appVersion}",
                    trailing = newVersion?.let { { StatusPill(stringResource(R.string.me_new_version, it), Tone.DANGER) } },
                    onClick = { onOpenPage(MePage.ABOUT) },
                )
            }

            FlatCard(Modifier.fillMaxWidth().testTag("logout"), onClick = { confirmLogout = true }, contentPadding = PaddingValues(0.dp)) {
                Box(Modifier.fillMaxWidth().height(50.dp), contentAlignment = Alignment.Center) {
                    Text(
                        stringResource(R.string.logout),
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Medium,
                        color = LocalPalette.current.danger,
                    )
                }
            }
            Spacer(Modifier.height(Space.Sm))
        }
    }

    if (twoPane) {
        Row(Modifier.fillMaxSize()) {
            menu(
                Modifier.width(360.dp).fillMaxHeight().windowInsetsPadding(
                    WindowInsets.safeDrawing.only(
                        WindowInsetsSides.Vertical + WindowInsetsSides.Start,
                    ),
                ),
            )
            VerticalHairline()
            // 左栏已经让开了起始边
            Box(Modifier.weight(1f).fillMaxHeight().consumeWindowInsets(WindowInsets.safeDrawing.only(WindowInsetsSides.Start))) {
                MeDetail(page, vm, onBack = null)
            }
        }
    } else {
        Box(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing), contentAlignment = Alignment.TopCenter) {
            menu(Modifier.widthIn(max = 640.dp).fillMaxSize())
        }
    }

    if (showPassword) {
        PasswordDialog(
            busy = ui.passwordBusy,
            error = ui.passwordError,
            onSubmit = { current, next -> vm.changePassword(current, next) { showPassword = false } },
            onDismiss = {
                showPassword = false
                vm.clearPasswordError()
            },
        )
    }
    if (confirmLogout) {
        AppDialog(
            title = stringResource(R.string.logout),
            message = stringResource(R.string.logout_confirm),
            confirmLabel = stringResource(R.string.logout),
            onConfirm = {
                confirmLogout = false
                vm.logout()
            },
            dismissLabel = stringResource(R.string.cancel),
            onDismiss = { confirmLogout = false },
            destructive = true,
            confirmTag = "confirm-logout",
        )
    }
}

/** 一次性提示（已注销设备、已修改密码、已添加地址，以及接口错误）用轻提示显示 */
@Composable
internal fun MeMessages(vm: MeViewModel) {
    val message by vm.message.collectAsStateWithLifecycle()
    message?.let {
        val known =
            when (it) {
                MeViewModel.MSG_REVOKED -> R.string.me_revoked
                MeViewModel.MSG_PASSWORD_CHANGED -> R.string.me_password_changed
                MeViewModel.MSG_ADDRESS_ADDED -> R.string.me_address_added
                else -> null
            }
        val text = if (known != null) stringResource(known) else errorText(ApiError(0, it))
        LaunchedEffect(it) {
            Toaster.show(text, if (known != null) Tone.SUCCESS else Tone.DANGER)
            vm.clearMessage()
        }
    }
}

@Composable
internal fun themeLabel(mode: ThemeMode): String =
    stringResource(
        when (mode) {
            ThemeMode.SYSTEM -> R.string.theme_system
            ThemeMode.LIGHT -> R.string.theme_light
            ThemeMode.DARK -> R.string.theme_dark
        },
    )

@Composable
internal fun connectionText(c: Connection): String =
    when (c.status) {
        Connection.Status.CONNECTED -> {
            val a = c.address.orEmpty()
            stringResource(if (Addresses.isLan(a)) R.string.me_conn_lan else R.string.me_conn_wan, hostPort(a))
        }

        Connection.Status.UNREACHABLE -> {
            stringResource(R.string.cams_unreachable)
        }

        else -> {
            stringResource(R.string.cams_connecting)
        }
    }

/** 菜单分组：一张卡片里几行，行与行之间用细线分开 */
@Composable
private fun MenuCard(content: @Composable () -> Unit) {
    FlatCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(horizontal = Space.Lg, vertical = Space.Xs)) { content() }
}

/** 账号和当前的连接方式；连不上时可以重试 */
@Composable
private fun AccountCard(
    user: User?,
    conn: Connection,
    onRetry: () -> Unit,
) {
    val palette = LocalPalette.current
    FlatCard(Modifier.fillMaxWidth()) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(44.dp).background(palette.primarySoft, CircleShape), contentAlignment = Alignment.Center) {
                Icon(painterResource(R.drawable.ic_person), contentDescription = null, tint = palette.primaryText)
            }
            Spacer(Modifier.width(Space.Md))
            Column(Modifier.weight(1f)) {
                Text(
                    user?.let { it.displayName.ifEmpty { it.username } }.orEmpty(),
                    fontSize = 16.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = palette.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (user != null) {
                    val role = stringResource(if (user.role == User.Role.ADMIN) R.string.me_role_admin else R.string.me_role_member)
                    Text(
                        "${user.username} · $role",
                        fontSize = 12.sp,
                        color = palette.muted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
        Spacer(Modifier.height(Space.Md))
        Hairline()
        Spacer(Modifier.height(10.dp))
        Row(verticalAlignment = Alignment.CenterVertically) {
            val connected = conn.status == Connection.Status.CONNECTED
            Icon(
                painterResource(
                    if (connected &&
                        conn.address?.let(Addresses::isLan) == false
                    ) {
                        R.drawable.ic_public
                    } else {
                        R.drawable.ic_sensors
                    },
                ),
                contentDescription = null,
                tint =
                    when (conn.status) {
                        Connection.Status.CONNECTED -> palette.success
                        Connection.Status.UNREACHABLE -> palette.danger
                        else -> palette.muted
                    },
                modifier = Modifier.size(18.dp),
            )
            Spacer(Modifier.width(Space.Sm))
            Text(
                connectionText(conn),
                fontSize = 12.sp,
                color = palette.muted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).testTag("me-connection"),
            )
            if (conn.status == Connection.Status.UNREACHABLE) TextLink(stringResource(R.string.retry), onRetry)
        }
    }
}
