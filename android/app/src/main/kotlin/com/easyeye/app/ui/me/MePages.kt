@file:Suppress("TooManyFunctions")

package com.easyeye.app.ui.me

import android.content.Intent
import androidx.biometric.AuthenticationResult
import androidx.biometric.compose.rememberAuthenticationLauncher
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.net.toUri
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.easyeye.api.models.Session
import com.easyeye.app.R
import com.easyeye.app.data.ThemeMode
import com.easyeye.app.lock.Biometrics
import com.easyeye.app.me.Versions
import com.easyeye.app.net.ApiError
import com.easyeye.app.server.AddressCheck
import com.easyeye.app.server.Addresses
import com.easyeye.app.server.Connection
import com.easyeye.app.server.ServerIdentity
import com.easyeye.app.ui.components.AppDialog
import com.easyeye.app.ui.components.AppLogo
import com.easyeye.app.ui.components.Banner
import com.easyeye.app.ui.components.FlatCard
import com.easyeye.app.ui.components.FormField
import com.easyeye.app.ui.components.Hairline
import com.easyeye.app.ui.components.IconBadge
import com.easyeye.app.ui.components.InfoRow
import com.easyeye.app.ui.components.MenuRow
import com.easyeye.app.ui.components.RoundIconButton
import com.easyeye.app.ui.components.SectionHeader
import com.easyeye.app.ui.components.SegmentedControl
import com.easyeye.app.ui.components.StatusPill
import com.easyeye.app.ui.components.SwitchRow
import com.easyeye.app.ui.components.TextLink
import com.easyeye.app.ui.components.Toaster
import com.easyeye.app.ui.components.Tone
import com.easyeye.app.ui.components.TopBar
import com.easyeye.app.ui.onboarding.errorText
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space
import kotlinx.coroutines.launch
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter

private val TIME = DateTimeFormatter.ofPattern("M月d日 HH:mm")

/** 手机上“我的”的二级页，单独一页，有返回按钮。 */
@Composable
fun MeDetailScreen(
    page: MePage,
    onBack: () -> Unit,
    vm: MeViewModel = hiltViewModel(),
) {
    LifecycleStartEffect(Unit) {
        vm.onStart()
        onStopOrDispose { vm.onStop() }
    }
    MeMessages(vm)
    MeDetail(page, vm, onBack)
}

/** 二级页的内容。[onBack] 为 null 时嵌在“我的”右栏里（平板双栏），顶栏没有返回按钮。 */
@Composable
internal fun MeDetail(
    page: MePage,
    vm: MeViewModel,
    onBack: (() -> Unit)?,
) {
    when (page) {
        MePage.SERVER -> ServerPage(vm, onBack)
        MePage.SESSIONS -> SessionsPage(vm, onBack)
        MePage.GENERAL -> GeneralPage(vm, onBack)
        MePage.ABOUT -> AboutPage(vm, onBack)
    }
}

/** 二级页的骨架：顶栏加一列卡片，平板上内容居中、限制宽度 */
@Composable
private fun PageScaffold(
    title: String,
    onBack: (() -> Unit)?,
    content: @Composable ColumnScope.() -> Unit,
) {
    Column(
        Modifier.fillMaxSize().background(LocalPalette.current.canvas).windowInsetsPadding(WindowInsets.safeDrawing),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        TopBar(title, onBack = onBack)
        Column(
            Modifier
                .weight(1f)
                .widthIn(max = 720.dp)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = Space.Lg, vertical = Space.Md),
            verticalArrangement = Arrangement.spacedBy(Space.Md),
            content = content,
        )
    }
}

@Composable
private fun RowCard(content: @Composable ColumnScope.() -> Unit) {
    FlatCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(horizontal = Space.Lg, vertical = Space.Xs), content = content)
}

// 服务器与地址管理（docs/05 §3.2）

@Composable
private fun ServerPage(
    vm: MeViewModel,
    onBack: (() -> Unit)?,
) {
    val palette = LocalPalette.current
    val ui by vm.ui.collectAsStateWithLifecycle()
    val conn by vm.conn.collectAsStateWithLifecycle()
    var removing by remember { mutableStateOf<String?>(null) }
    val server = conn.server

    PageScaffold(stringResource(R.string.me_server), onBack) {
        FlatCard(Modifier.fillMaxWidth()) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                IconBadge(R.drawable.ic_dns, size = 44.dp, iconSize = 22.dp)
                Spacer(Modifier.width(Space.Md))
                Column(Modifier.weight(1f)) {
                    Text(
                        server?.name.orEmpty(),
                        fontSize = 16.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = palette.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        connectionText(conn),
                        fontSize = 12.sp,
                        color = palette.muted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.testTag("server-connection"),
                    )
                }
                if (conn.status == Connection.Status.UNREACHABLE) TextLink(stringResource(R.string.retry), vm::retryConnection)
            }
            if (server != null) {
                Spacer(Modifier.height(Space.Md))
                Hairline()
                InfoRow(
                    stringResource(R.string.me_fingerprint),
                    icon = R.drawable.ic_verified_user,
                    value = ServerIdentity.displayFingerprint(ServerIdentity.fingerprint(server.publicKey)).uppercase(),
                    mono = true,
                )
            }
        }

        SectionHeader(stringResource(R.string.me_addresses))
        RowCard {
            val addresses = server?.addresses.orEmpty()
            addresses.forEachIndexed { i, a ->
                if (i > 0) Hairline()
                AddressRow(
                    address = a,
                    current = a == conn.address,
                    label = addressLabel(addresses, i),
                    canUp = i > 0,
                    canDown = i < addresses.lastIndex,
                    canRemove = addresses.size > 1,
                    onUp = { vm.moveAddress(a, up = true) },
                    onDown = { vm.moveAddress(a, up = false) },
                    onRemove = { removing = a },
                    tag = "address-$i",
                )
            }
            Hairline()
            MenuRow(R.drawable.ic_add, stringResource(R.string.me_add_address), Modifier.testTag("add-address"), onClick = vm::startAdd)
        }
        Text(
            stringResource(R.string.me_addresses_help),
            fontSize = 12.sp,
            lineHeight = 17.sp,
            color = palette.muted,
            modifier = Modifier.padding(horizontal = 4.dp),
        )
    }

    ui.add?.let { AddAddressDialog(it, vm) }
    removing?.let { a ->
        AppDialog(
            title = stringResource(R.string.me_remove_address),
            message = stringResource(R.string.me_remove_address_body, a),
            confirmLabel = stringResource(R.string.me_remove),
            onConfirm = {
                vm.removeAddress(a)
                removing = null
            },
            dismissLabel = stringResource(R.string.cancel),
            onDismiss = { removing = null },
            destructive = true,
            confirmTag = "confirm-remove",
        )
    }
}

/** 同一类地址（局域网 / 外网）中，第一个是首选，其余是备选（docs/05 §3.2） */
@Composable
private fun addressLabel(
    list: List<String>,
    i: Int,
): String {
    val lan = Addresses.isLan(list[i])
    val first = list.indexOfFirst { Addresses.isLan(it) == lan } == i
    return stringResource(
        when {
            lan && first -> R.string.me_lan_primary
            lan -> R.string.me_lan_backup
            first -> R.string.me_wan_primary
            else -> R.string.me_wan_backup
        },
    )
}

@Composable
private fun AddressRow(
    address: String,
    current: Boolean,
    label: String,
    canUp: Boolean,
    canDown: Boolean,
    canRemove: Boolean,
    onUp: () -> Unit,
    onDown: () -> Unit,
    onRemove: () -> Unit,
    tag: String,
) {
    val palette = LocalPalette.current
    Row(
        Modifier.fillMaxWidth().padding(vertical = 10.dp).testTag(tag),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Column(Modifier.weight(1f)) {
            Text(
                address,
                fontSize = 14.sp,
                fontWeight = if (current) FontWeight.SemiBold else FontWeight.Medium,
                color = palette.text,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.height(2.dp))
            Text(
                if (current) "$label · ${stringResource(R.string.me_in_use)}" else label,
                fontSize = 12.sp,
                color = if (current) palette.primaryText else palette.muted,
            )
        }
        RoundIconButton(
            R.drawable.ic_arrow_upward,
            contentDescription = stringResource(R.string.me_move_up),
            onClick = onUp,
            enabled = canUp,
            modifier = Modifier.testTag("$tag-up"),
        )
        RoundIconButton(
            R.drawable.ic_arrow_downward,
            contentDescription = stringResource(R.string.me_move_down),
            onClick = onDown,
            enabled = canDown,
            modifier = Modifier.testTag("$tag-down"),
        )
        RoundIconButton(
            R.drawable.ic_delete,
            contentDescription = stringResource(R.string.me_remove),
            onClick = onRemove,
            enabled = canRemove,
            tint = palette.danger,
            modifier = Modifier.testTag("$tag-remove"),
        )
    }
}

@Composable
private fun AddAddressDialog(
    add: AddAddress,
    vm: MeViewModel,
) {
    val palette = LocalPalette.current
    if (add.confirmInsecure) {
        // 公网明文 HTTP：先确认（docs/04 §6.2）
        AppDialog(
            title = stringResource(R.string.insecure_title),
            message = stringResource(R.string.insecure_body, add.address.orEmpty()),
            confirmLabel = stringResource(R.string.insecure_continue),
            onConfirm = { vm.submitAdd(insecureConfirmed = true) },
            dismissLabel = stringResource(R.string.cancel),
            onDismiss = vm::cancelAdd,
            destructive = true,
            confirmTag = "confirm-insecure",
        )
        return
    }
    val unreachable = add.result == AddressCheck.UNREACHABLE
    AppDialog(
        title = stringResource(R.string.me_add_address),
        confirmLabel = stringResource(if (unreachable) R.string.me_save_anyway else R.string.me_add),
        onConfirm = { if (unreachable) vm.saveAnyway() else vm.submitAdd() },
        dismissLabel = stringResource(R.string.cancel),
        onDismiss = vm::cancelAdd,
        confirmEnabled = unreachable || (add.input.isNotBlank() && add.result != AddressCheck.OTHER_SERVER),
        busy = add.checking,
        confirmTag = if (unreachable) "save-anyway" else "submit-address",
    ) {
        val error =
            when {
                add.invalid -> stringResource(R.string.err_invalid_address)
                unreachable -> stringResource(R.string.me_add_unreachable)
                add.result == AddressCheck.OTHER_SERVER -> stringResource(R.string.me_add_other_server)
                else -> null
            }
        FormField(
            value = add.input,
            onValueChange = vm::setAddInput,
            placeholder = stringResource(R.string.me_add_address_hint),
            enabled = !add.checking,
            isError = error != null,
            supportingText = if (add.checking) stringResource(R.string.me_checking) else stringResource(R.string.me_add_address_help),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            tag = "new-address",
        )
        if (error != null) {
            Spacer(Modifier.height(Space.Sm))
            Text(error, fontSize = 13.sp, lineHeight = 18.sp, color = palette.danger, modifier = Modifier.testTag("add-error"))
        }
    }
}

// 我的设备：列出会话，注销其他设备

@Composable
private fun SessionsPage(
    vm: MeViewModel,
    onBack: (() -> Unit)?,
) {
    val palette = LocalPalette.current
    val ui by vm.ui.collectAsStateWithLifecycle()
    val conn by vm.conn.collectAsStateWithLifecycle()
    PageScaffold(stringResource(R.string.me_devices), onBack) {
        // 连不上服务器时不去加载（MeViewModel.onStart），在这里说明原因；连上之后列表自己加载出来
        if (conn.status == Connection.Status.UNREACHABLE) {
            Banner(stringResource(R.string.cams_unreachable), Tone.DANGER, Modifier.testTag("sessions-unreachable")) {
                TextLink(stringResource(R.string.retry), vm::retryConnection)
            }
        } else {
            ui.sessionsError?.let { Banner(errorText(ApiError(0, it)), Tone.DANGER) }
        }
        if (ui.sessions.isNotEmpty()) {
            RowCard {
                ui.sessions.forEachIndexed { i, s ->
                    if (i > 0) Hairline()
                    SessionRow(s, onRevoke = { vm.revoke(s) })
                }
            }
        }
        Text(
            stringResource(R.string.me_devices_help),
            fontSize = 12.sp,
            lineHeight = 17.sp,
            color = palette.muted,
            modifier = Modifier.padding(horizontal = 4.dp),
        )
    }
}

@Composable
private fun SessionRow(
    s: Session,
    onRevoke: () -> Unit,
) {
    val palette = LocalPalette.current
    val app = s.client == Session.Client.ANDROID
    Row(Modifier.fillMaxWidth().padding(vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
        IconBadge(if (app) R.drawable.ic_smartphone else R.drawable.ic_computer, size = 36.dp)
        Spacer(Modifier.width(Space.Md))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    s.deviceName.ifEmpty { s.client.value },
                    fontSize = 14.sp,
                    fontWeight = if (s.current) FontWeight.SemiBold else FontWeight.Medium,
                    color = palette.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (s.current) StatusPill(stringResource(R.string.me_this_device), Tone.PRIMARY)
            }
            Spacer(Modifier.height(2.dp))
            val seen =
                runCatching {
                    OffsetDateTime
                        .parse(
                            s.lastSeenAt,
                        ).atZoneSameInstant(ZoneId.systemDefault())
                        .format(TIME)
                }.getOrDefault("")
            Text(
                stringResource(R.string.me_session_sub, if (app) "App" else "Web", seen, s.ip),
                fontSize = 12.sp,
                color = palette.muted,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (!s.current) TextLink(stringResource(R.string.me_revoke), onRevoke, Modifier.testTag("revoke-${s.id}"), color = palette.danger)
    }
}

// 通用设置：外观主题、指纹解锁

@Composable
private fun GeneralPage(
    vm: MeViewModel,
    onBack: (() -> Unit)?,
) {
    val palette = LocalPalette.current
    val theme by vm.themeMode.collectAsStateWithLifecycle()
    PageScaffold(stringResource(R.string.me_general), onBack) {
        FlatCard(Modifier.fillMaxWidth()) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Space.Sm)) {
                Icon(
                    painterResource(R.drawable.ic_dark_mode),
                    contentDescription = null,
                    tint = palette.primaryText,
                    modifier = Modifier.size(18.dp),
                )
                Text(stringResource(R.string.me_theme), fontSize = 15.sp, fontWeight = FontWeight.SemiBold, color = palette.text)
            }
            Spacer(Modifier.height(6.dp))
            Text(stringResource(R.string.me_theme_help), fontSize = 12.sp, color = palette.muted)
            Spacer(Modifier.height(Space.Md))
            SegmentedControl(
                options = ThemeMode.entries,
                selected = theme,
                label = { themeLabel(it) },
                onSelect = vm::setThemeMode,
                modifier = Modifier.fillMaxWidth(),
                tagOf = { "theme-${it.name}" },
            )
        }
        AppLockCard(vm)
    }
}

/** 指纹解锁（docs/05 §3.4）：开启前先验证一次指纹，确认能认出来；关闭不用验证 */
@Composable
private fun AppLockCard(vm: MeViewModel) {
    val context = LocalContext.current
    val on by vm.appLock.collectAsStateWithLifecycle()
    // 回到这一页时重新检查：可能刚去系统设置里录入了指纹
    var availability by remember { mutableStateOf(Biometrics.availability(context)) }
    LifecycleResumeEffect(Unit) {
        availability = Biometrics.availability(context)
        onPauseOrDispose { }
    }
    val turnedOn = stringResource(R.string.me_app_lock_on)
    val launcher =
        rememberAuthenticationLauncher { result ->
            when (result) {
                is AuthenticationResult.Success -> {
                    vm.setAppLock(true)
                    Toaster.show(turnedOn, Tone.SUCCESS)
                }

                is AuthenticationResult.Error -> {
                    if (!Biometrics.isCanceled(result.errorCode)) Toaster.show(result.errString.toString(), Tone.DANGER)
                }

                is AuthenticationResult.CustomFallbackSelected -> {}
            }
        }
    val confirmTitle = stringResource(R.string.me_app_lock_confirm_title)
    val confirmSub = stringResource(R.string.me_app_lock_confirm_sub)
    val notEnrolled = stringResource(R.string.me_app_lock_not_enrolled)
    val unavailable = stringResource(R.string.me_app_lock_unavailable)
    val unsupported = !on && availability == Biometrics.Availability.UNSUPPORTED
    RowCard {
        SwitchRow(
            stringResource(R.string.me_app_lock),
            on,
            onCheckedChange = { checked ->
                if (!checked) {
                    vm.setAppLock(false)
                } else {
                    availability = Biometrics.availability(context)
                    when (availability) {
                        Biometrics.Availability.READY -> launcher.launch(Biometrics.confirmRequest(confirmTitle, confirmSub))
                        Biometrics.Availability.NOT_ENROLLED -> Toaster.show(notEnrolled, Tone.WARNING)
                        else -> Toaster.show(unavailable, Tone.WARNING)
                    }
                }
            },
            subtitle = stringResource(if (unsupported) R.string.me_app_lock_unsupported else R.string.me_app_lock_help),
            icon = R.drawable.ic_fingerprint,
            enabled = !unsupported,
            tag = "app-lock",
        )
    }
}

// 版本与更新、崩溃日志（docs/05 §3.6）

@Composable
private fun AboutPage(
    vm: MeViewModel,
    onBack: (() -> Unit)?,
) {
    val palette = LocalPalette.current
    val ui by vm.ui.collectAsStateWithLifecycle()
    val conn by vm.conn.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val crashSubject = stringResource(R.string.me_crash_subject)
    PageScaffold(stringResource(R.string.me_about), onBack) {
        FlatCard(Modifier.fillMaxWidth()) {
            Column(Modifier.fillMaxWidth().padding(vertical = Space.Sm), horizontalAlignment = Alignment.CenterHorizontally) {
                AppLogo(56.dp)
                Spacer(Modifier.height(Space.Md))
                Text(stringResource(R.string.app_name), fontSize = 19.sp, fontWeight = FontWeight.SemiBold, color = palette.text)
                Spacer(Modifier.height(6.dp))
                Text(
                    "v${vm.appVersion}",
                    fontSize = 12.sp,
                    fontFamily = FontFamily.Monospace,
                    color = palette.muted,
                    modifier =
                        Modifier
                            .background(palette.field, RoundedCornerShape(Radius.Pill))
                            .padding(horizontal = 10.dp, vertical = 3.dp),
                )
                Spacer(Modifier.height(10.dp))
                Text(stringResource(R.string.me_tagline), fontSize = 13.sp, color = palette.muted)
            }
        }
        RowCard {
            val advice = vm.advice(conn)
            val update = conn.probe?.appVersion
            InfoRow(
                stringResource(R.string.me_version),
                value =
                    when (advice) {
                        Versions.Advice.UPDATE_AVAILABLE, Versions.Advice.UPDATE_REQUIRED ->
                            stringResource(R.string.me_update_available, vm.appVersion, update.orEmpty())
                        Versions.Advice.SERVER_TOO_OLD -> stringResource(R.string.me_server_too_old, vm.appVersion)
                        Versions.Advice.NONE -> stringResource(R.string.me_up_to_date, vm.appVersion)
                    },
                modifier = Modifier.testTag("me-version"),
            )
            if (advice == Versions.Advice.UPDATE_AVAILABLE || advice == Versions.Advice.UPDATE_REQUIRED) {
                Hairline()
                // 用浏览器下载并安装，App 不申请“安装未知应用”权限（docs/05 §3.6）
                MenuRow(
                    R.drawable.ic_download,
                    stringResource(
                        R.string.me_download_update,
                    ),
                    Modifier.testTag("download-update"),
                    onClick = {
                        conn.address?.let { context.startActivity(Intent(Intent.ACTION_VIEW, "$it/download/android".toUri())) }
                    },
                )
            }
            conn.probe?.version?.let {
                Hairline()
                InfoRow(stringResource(R.string.me_server_version), value = it)
            }
        }
        RowCard {
            MenuRow(
                R.drawable.ic_bug_report,
                stringResource(if (ui.crashCount > 0) R.string.me_crash_export else R.string.me_crash_none),
                Modifier.testTag("crash-export"),
                enabled = ui.crashCount > 0,
                trailingText = if (ui.crashCount > 0) ui.crashCount.toString() else null,
                // 没有日志时这一行只是说明，不能点，也不显示箭头
                onClick =
                    if (ui.crashCount > 0) {
                        {
                            scope.launch {
                                val text = vm.crashText()
                                val send =
                                    Intent(Intent.ACTION_SEND).apply {
                                        type = "text/plain"
                                        putExtra(Intent.EXTRA_SUBJECT, crashSubject)
                                        putExtra(Intent.EXTRA_TEXT, text)
                                    }
                                context.startActivity(Intent.createChooser(send, null))
                            }
                        }
                    } else {
                        null
                    },
            )
        }
    }
}

// 修改密码：服务端注销其他设备，当前会话保留

private object Password {
    /** 与服务端一致（docs/04 §4） */
    const val MIN_LENGTH = 8
}

@Composable
internal fun PasswordDialog(
    busy: Boolean,
    error: String?,
    onSubmit: (String, String) -> Unit,
    onDismiss: () -> Unit,
) {
    val palette = LocalPalette.current
    var current by remember { mutableStateOf("") }
    var next by remember { mutableStateOf("") }
    var again by remember { mutableStateOf("") }
    val mismatch = again.isNotEmpty() && again != next
    AppDialog(
        title = stringResource(R.string.me_change_password),
        confirmLabel = stringResource(R.string.me_save),
        onConfirm = { onSubmit(current, next) },
        dismissLabel = stringResource(R.string.cancel),
        onDismiss = onDismiss,
        confirmEnabled = current.isNotEmpty() && next.length >= Password.MIN_LENGTH && next == again,
        busy = busy,
        confirmTag = "submit-password",
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(Space.Md)) {
            FormField(
                current,
                { current = it },
                "",
                label = stringResource(R.string.me_current_password),
                isPassword = true,
                tag = "current-password",
            )
            FormField(next, { next = it }, "", label = stringResource(R.string.me_new_password), isPassword = true, tag = "new-password")
            FormField(
                again,
                { again = it },
                "",
                label = stringResource(R.string.me_new_password_again),
                isPassword = true,
                isError = mismatch,
                supportingText = stringResource(if (mismatch) R.string.me_password_mismatch else R.string.me_password_help),
                tag = "new-password-again",
            )
            if (error != null) {
                Text(errorText(ApiError(0, error)), fontSize = 13.sp, color = palette.danger, modifier = Modifier.testTag("password-error"))
            }
        }
    }
}
