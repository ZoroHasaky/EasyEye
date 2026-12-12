@file:Suppress("TooManyFunctions")

package com.easyeye.app.ui.me

import android.content.Intent
import android.net.Uri
import android.widget.Toast
import androidx.annotation.StringRes
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.easyeye.api.models.Session
import com.easyeye.api.models.User
import com.easyeye.app.R
import com.easyeye.app.me.Versions
import com.easyeye.app.net.ApiError
import com.easyeye.app.server.AddressCheck
import com.easyeye.app.server.Addresses
import com.easyeye.app.server.Connection
import com.easyeye.app.server.ServerIdentity
import com.easyeye.app.ui.onboarding.errorText
import kotlinx.coroutines.launch
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter

private val TIME = DateTimeFormatter.ofPattern("M月d日 HH:mm")

/** “我的”页（docs/05 §3.4）：服务器信息和地址管理、我的设备、修改密码、检查更新、崩溃日志、退出登录。 */
@Suppress("LongMethod")
@Composable
fun MeScreen(vm: MeViewModel = hiltViewModel()) {
    val ui by vm.ui.collectAsStateWithLifecycle()
    val conn by vm.conn.collectAsStateWithLifecycle()
    val message by vm.message.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    LifecycleStartEffect(Unit) {
        vm.onStart()
        onStopOrDispose { }
    }
    message?.let {
        val text = messageText(it)
        LaunchedEffect(it) {
            Toast.makeText(context, text, Toast.LENGTH_SHORT).show()
            vm.clearMessage()
        }
    }
    val crashSubject = stringResource(R.string.me_crash_subject)
    var showPassword by remember { mutableStateOf(false) }
    var confirmLogout by remember { mutableStateOf(false) }
    var removing by remember { mutableStateOf<String?>(null) }

    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(bottom = 24.dp)) {
        Text(
            stringResource(R.string.tab_me),
            style = MaterialTheme.typography.headlineSmall,
            fontWeight = FontWeight.Bold,
            modifier = Modifier.padding(start = 20.dp, top = 20.dp, bottom = 12.dp),
        )
        ui.user?.let { UserCard(it) }

        Section(R.string.me_server)
        Card {
            val server = conn.server
            Row(Modifier.padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(server?.name.orEmpty(), fontSize = 17.sp, fontWeight = FontWeight.Bold)
                    Text(
                        connectionText(conn),
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        fontSize = 14.sp,
                        modifier = Modifier.testTag("me-connection"),
                    )
                }
                if (conn.status == Connection.Status.UNREACHABLE) {
                    TextButton(onClick = vm::retryConnection) { Text(stringResource(R.string.retry)) }
                }
            }
            server?.let {
                HorizontalDivider()
                Text(
                    stringResource(
                        R.string.me_fingerprint,
                        ServerIdentity.displayFingerprint(ServerIdentity.fingerprint(it.publicKey)).uppercase(),
                    ),
                    fontFamily = FontFamily.Monospace,
                    fontSize = 13.sp,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(16.dp),
                )
            }
        }

        Section(R.string.me_addresses)
        Card {
            val addresses = conn.server?.addresses.orEmpty()
            addresses.forEachIndexed { i, a ->
                if (i > 0) HorizontalDivider()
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
            HorizontalDivider()
            ActionRow(R.string.me_add_address, "add-address", onClick = vm::startAdd)
        }
        Text(
            stringResource(R.string.me_addresses_help),
            fontSize = 13.sp,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 20.dp, vertical = 8.dp),
        )

        Section(R.string.me_devices)
        Card {
            ui.sessionsError?.let {
                Text(errorText(ApiError(0, it)), color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(16.dp))
            }
            ui.sessions.forEachIndexed { i, s ->
                if (i > 0) HorizontalDivider()
                SessionRow(s, onRevoke = { vm.revoke(s) })
            }
        }

        Section(R.string.me_app)
        Card {
            val advice = vm.advice(conn)
            val update = conn.probe?.appVersion
            InfoRow(
                stringResource(R.string.me_version),
                when (advice) {
                    Versions.Advice.UPDATE_AVAILABLE, Versions.Advice.UPDATE_REQUIRED ->
                        stringResource(R.string.me_update_available, vm.appVersion, update.orEmpty())
                    Versions.Advice.SERVER_TOO_OLD -> stringResource(R.string.me_server_too_old, vm.appVersion)
                    Versions.Advice.NONE -> stringResource(R.string.me_up_to_date, vm.appVersion)
                },
                tag = "me-version",
            )
            if (advice == Versions.Advice.UPDATE_AVAILABLE || advice == Versions.Advice.UPDATE_REQUIRED) {
                HorizontalDivider()
                // 用浏览器下载并安装，App 不申请“安装未知应用”权限（docs/05 §3.6）
                ActionRow(R.string.me_download_update, "download-update") {
                    conn.address?.let { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("$it/download/android"))) }
                }
            }
            HorizontalDivider()
            ActionRow(R.string.me_change_password, "change-password") { showPassword = true }
            HorizontalDivider()
            ActionRow(
                if (ui.crashCount > 0) R.string.me_crash_export else R.string.me_crash_none,
                "crash-export",
                enabled = ui.crashCount > 0,
                trailing = if (ui.crashCount > 0) ui.crashCount.toString() else null,
            ) {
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
        }

        Card(Modifier.padding(top = 20.dp)) {
            Text(
                stringResource(R.string.logout),
                color = MaterialTheme.colorScheme.error,
                fontSize = 17.sp,
                modifier =
                    Modifier
                        .fillMaxWidth()
                        .clickable { confirmLogout = true }
                        .padding(16.dp)
                        .testTag("logout"),
            )
        }
    }

    ui.add?.let { AddAddressDialog(it, vm) }
    if (showPassword) {
        PasswordDialog(ui.passwordBusy, ui.passwordError, onSubmit = {
            c,
            n,
            ->
            vm.changePassword(c, n) { showPassword = false }
        }, onDismiss = {
            showPassword = false
            vm.clearPasswordError()
        })
    }
    removing?.let { a ->
        AlertDialog(
            onDismissRequest = { removing = null },
            title = { Text(stringResource(R.string.me_remove_address)) },
            text = { Text(stringResource(R.string.me_remove_address_body, a)) },
            confirmButton = {
                TextButton(onClick = {
                    vm.removeAddress(a)
                    removing = null
                }, modifier = Modifier.testTag("confirm-remove")) { Text(stringResource(R.string.me_remove)) }
            },
            dismissButton = { TextButton(onClick = { removing = null }) { Text(stringResource(R.string.cancel)) } },
        )
    }
    if (confirmLogout) {
        AlertDialog(
            onDismissRequest = { confirmLogout = false },
            title = { Text(stringResource(R.string.logout)) },
            text = { Text(stringResource(R.string.logout_confirm)) },
            confirmButton = {
                TextButton(onClick = {
                    confirmLogout = false
                    vm.logout()
                }, modifier = Modifier.testTag("confirm-logout")) { Text(stringResource(R.string.logout)) }
            },
            dismissButton = { TextButton(onClick = { confirmLogout = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

@Composable
private fun messageText(code: String): String =
    when (code) {
        MeViewModel.MSG_REVOKED -> stringResource(R.string.me_revoked)
        MeViewModel.MSG_PASSWORD_CHANGED -> stringResource(R.string.me_password_changed)
        MeViewModel.MSG_ADDRESS_ADDED -> stringResource(R.string.me_address_added)
        else -> errorText(ApiError(0, code))
    }

@Composable
private fun connectionText(c: Connection): String =
    when (c.status) {
        Connection.Status.CONNECTED -> {
            val a = c.address.orEmpty()
            stringResource(if (Addresses.isLan(a)) R.string.me_conn_lan else R.string.me_conn_wan, a)
        }
        Connection.Status.UNREACHABLE -> stringResource(R.string.cams_unreachable)
        else -> stringResource(R.string.cams_connecting)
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
private fun UserCard(u: User) {
    Card {
        Column(Modifier.padding(16.dp)) {
            Text(u.displayName.ifEmpty { u.username }, fontSize = 20.sp, fontWeight = FontWeight.Bold)
            Text(
                "${u.username} · ${stringResource(if (u.role == User.Role.ADMIN) R.string.me_role_admin else R.string.me_role_member)}",
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun Section(
    @StringRes title: Int,
) {
    Text(
        stringResource(title),
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 20.dp, top = 20.dp, bottom = 8.dp),
    )
}

@Composable
private fun Card(
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    Surface(
        shape = RoundedCornerShape(20.dp),
        color = MaterialTheme.colorScheme.surface,
        modifier = modifier.padding(horizontal = 16.dp).fillMaxWidth(),
    ) { Column { content() } }
}

@Suppress("LongParameterList")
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
    Row(
        Modifier.padding(start = 16.dp, end = 4.dp, top = 8.dp, bottom = 8.dp).testTag(tag),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(address, fontSize = 16.sp, fontWeight = if (current) FontWeight.Bold else FontWeight.Normal)
            Text(
                if (current) "$label · ${stringResource(R.string.me_in_use)}" else label,
                fontSize = 13.sp,
                color = if (current) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        TextButton(onClick = onUp, enabled = canUp, modifier = Modifier.testTag("$tag-up")) { Text("↑") }
        TextButton(onClick = onDown, enabled = canDown, modifier = Modifier.testTag("$tag-down")) { Text("↓") }
        TextButton(onClick = onRemove, enabled = canRemove, modifier = Modifier.testTag("$tag-remove")) {
            Text(stringResource(R.string.me_remove))
        }
    }
}

@Composable
private fun SessionRow(
    s: Session,
    onRevoke: () -> Unit,
) {
    Row(Modifier.padding(start = 16.dp, end = 4.dp, top = 10.dp, bottom = 10.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(
                s.deviceName.ifEmpty { s.client.value } + if (s.current) " · " + stringResource(R.string.me_this_device) else "",
                fontSize = 16.sp,
                fontWeight = if (s.current) FontWeight.Bold else FontWeight.Normal,
            )
            val seen =
                runCatching { OffsetDateTime.parse(s.lastSeenAt).atZoneSameInstant(ZoneId.systemDefault()).format(TIME) }.getOrDefault("")
            Text(
                stringResource(R.string.me_session_sub, if (s.client == Session.Client.ANDROID) "App" else "Web", seen, s.ip),
                fontSize = 13.sp,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (!s.current) {
            TextButton(
                onClick = onRevoke,
                modifier = Modifier.testTag("revoke-${s.id}"),
            ) { Text(stringResource(R.string.me_revoke)) }
        }
    }
}

@Composable
private fun InfoRow(
    title: String,
    value: String,
    tag: String,
) {
    Column(Modifier.padding(16.dp)) {
        Text(title, fontSize = 17.sp)
        Text(value, fontSize = 14.sp, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.testTag(tag))
    }
}

@Composable
private fun ActionRow(
    @StringRes title: Int,
    tag: String,
    enabled: Boolean = true,
    trailing: String? = null,
    onClick: () -> Unit,
) {
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(enabled = enabled, onClick = onClick)
            .padding(16.dp)
            .testTag(tag),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            stringResource(title),
            fontSize = 17.sp,
            color = if (enabled) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f),
        )
        trailing?.let { Text(it, color = MaterialTheme.colorScheme.onSurfaceVariant) }
    }
}

@Composable
private fun AddAddressDialog(
    add: AddAddress,
    vm: MeViewModel,
) {
    if (add.confirmInsecure) {
        // 公网明文 HTTP：先确认（docs/04 §6.2）
        AlertDialog(
            onDismissRequest = vm::cancelAdd,
            title = { Text(stringResource(R.string.insecure_title)) },
            text = { Text(stringResource(R.string.insecure_body, add.address.orEmpty())) },
            confirmButton = {
                TextButton(onClick = { vm.submitAdd(insecureConfirmed = true) }, modifier = Modifier.testTag("confirm-insecure")) {
                    Text(stringResource(R.string.insecure_continue))
                }
            },
            dismissButton = { TextButton(onClick = vm::cancelAdd) { Text(stringResource(R.string.cancel)) } },
        )
        return
    }
    AlertDialog(
        onDismissRequest = vm::cancelAdd,
        title = { Text(stringResource(R.string.me_add_address)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                OutlinedTextField(
                    value = add.input,
                    onValueChange = vm::setAddInput,
                    singleLine = true,
                    enabled = !add.checking,
                    placeholder = { Text(stringResource(R.string.me_add_address_hint)) },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                    modifier = Modifier.fillMaxWidth().testTag("new-address"),
                )
                Text(stringResource(R.string.me_add_address_help), fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                when {
                    add.checking ->
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            CircularProgressIndicator(Modifier.padding(end = 8.dp).size(20.dp), strokeWidth = 2.dp)
                            Text(stringResource(R.string.me_checking))
                        }
                    add.invalid -> Text(stringResource(R.string.err_invalid_address), color = MaterialTheme.colorScheme.error)
                    add.result == AddressCheck.UNREACHABLE ->
                        Text(
                            stringResource(R.string.me_add_unreachable),
                            color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.testTag("add-error"),
                        )
                    add.result == AddressCheck.OTHER_SERVER ->
                        Text(
                            stringResource(R.string.me_add_other_server),
                            color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.testTag("add-error"),
                        )
                }
            }
        },
        confirmButton = {
            if (add.result == AddressCheck.UNREACHABLE) {
                TextButton(
                    onClick = vm::saveAnyway,
                    modifier = Modifier.testTag("save-anyway"),
                ) { Text(stringResource(R.string.me_save_anyway)) }
            } else {
                TextButton(
                    onClick = { vm.submitAdd() },
                    enabled = !add.checking && add.input.isNotBlank() && add.result != AddressCheck.OTHER_SERVER,
                    modifier = Modifier.testTag("submit-address"),
                ) { Text(stringResource(R.string.me_add)) }
            }
        },
        dismissButton = { TextButton(onClick = vm::cancelAdd) { Text(stringResource(R.string.cancel)) } },
    )
}

@Composable
private fun PasswordDialog(
    busy: Boolean,
    error: String?,
    onSubmit: (String, String) -> Unit,
    onDismiss: () -> Unit,
) {
    var current by remember { mutableStateOf("") }
    var next by remember { mutableStateOf("") }
    var again by remember { mutableStateOf("") }
    val mismatch = again.isNotEmpty() && again != next
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.me_change_password)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                PasswordField(current, { current = it }, R.string.me_current_password, "current-password")
                PasswordField(next, { next = it }, R.string.me_new_password, "new-password")
                PasswordField(again, { again = it }, R.string.me_new_password_again, "new-password-again")
                Text(stringResource(R.string.me_password_help), fontSize = 13.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                when {
                    mismatch -> Text(stringResource(R.string.me_password_mismatch), color = MaterialTheme.colorScheme.error)
                    error != null ->
                        Text(
                            errorText(ApiError(0, error)),
                            color = MaterialTheme.colorScheme.error,
                            modifier = Modifier.testTag("password-error"),
                        )
                }
            }
        },
        confirmButton = {
            TextButton(
                onClick = { onSubmit(current, next) },
                enabled = !busy && current.isNotEmpty() && next.length >= Password.MIN_LENGTH && next == again,
                modifier = Modifier.testTag("submit-password"),
            ) { Text(stringResource(R.string.me_save)) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
    )
}

private object Password {
    /** 与服务端一致（docs/04 §4） */
    const val MIN_LENGTH = 8
}

@Composable
private fun PasswordField(
    value: String,
    onChange: (String) -> Unit,
    @StringRes label: Int,
    tag: String,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        singleLine = true,
        label = { Text(stringResource(label)) },
        visualTransformation = PasswordVisualTransformation(),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
        modifier = Modifier.fillMaxWidth().testTag(tag),
    )
}
