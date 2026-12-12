package com.easyeye.app.ui.onboarding

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyeye.app.R
import com.easyeye.app.server.Connection
import com.easyeye.app.server.ServerIdentity
import com.easyeye.app.ui.components.Banner
import com.easyeye.app.ui.components.FormField
import com.easyeye.app.ui.components.PrimaryButton
import com.easyeye.app.ui.components.TextLink
import com.easyeye.app.ui.components.Tone
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Space
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/**
 * 登录。两种情况：添加服务器时（[OnboardingState.candidate] 是刚核对过的服务器），
 * 或已保存的服务器会话失效后（[conn] 是当前服务器，需要先连上）。
 */
@Composable
fun LoginScreen(
    state: OnboardingState,
    conn: Connection?,
    onLogin: (String, String) -> Unit,
    onChangeServer: () -> Unit,
    onRetry: () -> Unit,
) {
    var username by rememberSaveable { mutableStateOf("") }
    var password by rememberSaveable { mutableStateOf("") }
    val c = state.candidate
    val name = c?.name ?: conn?.server?.name.orEmpty()
    val fingerprint = (c?.publicKey ?: conn?.server?.publicKey)?.let { ServerIdentity.displayFingerprint(ServerIdentity.fingerprint(it)) }
    val connecting = c == null && conn?.status == Connection.Status.CONNECTING
    val unreachable = c == null && conn?.status == Connection.Status.UNREACHABLE

    // 添加服务器时可以返回上一步；会话失效后的登录页是根页面，没有返回
    AuthColumn(onBack = if (conn == null) onChangeServer else null) {
        AuthHeading(
            stringResource(R.string.login_title),
            if (fingerprint != null) stringResource(R.string.login_server, name, fingerprint.uppercase()) else name,
        )
        if (c == null && conn?.server != null && !conn.loggedOut) Banner(stringResource(R.string.login_expired), Tone.WARNING)
        when {
            connecting -> {
                Banner(stringResource(R.string.login_connecting), Tone.PRIMARY)
            }

            unreachable -> {
                Banner(stringResource(R.string.login_unreachable), Tone.DANGER) { TextLink(stringResource(R.string.retry), onRetry) }
            }
        }
        val submit = { if (username.isNotBlank() && password.isNotEmpty()) onLogin(username, password) }
        UsernameField(username, { username = it })
        PasswordField(password, { password = it }, onDone = submit)
        state.error?.let { Banner(errorText(it), Tone.DANGER, Modifier.testTag("error")) }
        Spacer(Modifier.height(Space.Xs))
        PrimaryButton(
            stringResource(R.string.login_submit),
            submit,
            Modifier.fillMaxWidth().testTag("submit"),
            enabled = !connecting && !unreachable && username.isNotBlank() && password.isNotEmpty(),
            busy = state.busy,
            height = 50.dp,
        )
        Footnote(stringResource(R.string.login_forgot))
        Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
            TextLink(stringResource(R.string.login_change_server), onChangeServer, Modifier.testTag("change-server"))
        }
    }
}

/** 扫描邀请二维码后注册（docs/05 §3.3）。 */
@Composable
fun RegisterScreen(
    state: OnboardingState,
    onRegister: (String, String, String) -> Unit,
    onHaveAccount: () -> Unit,
) {
    var username by rememberSaveable { mutableStateOf("") }
    var displayName by rememberSaveable { mutableStateOf("") }
    var password by rememberSaveable { mutableStateOf("") }
    val c = state.candidate ?: return
    AuthColumn {
        val expires =
            state.invite?.let { inv ->
                val time =
                    runCatching {
                        OffsetDateTime
                            .parse(inv.expiresAt)
                            .atZoneSameInstant(ZoneId.systemDefault())
                            .format(DateTimeFormatter.ofPattern("M月d日 HH:mm"))
                    }.getOrDefault(inv.expiresAt)
                stringResource(R.string.invite_expires, time)
            }
        AuthHeading(stringResource(R.string.invite_title, state.invite?.serverName ?: c.name), expires)
        UsernameField(username, { username = it.lowercase() }, help = stringResource(R.string.invite_username_help))
        FormField(
            value = displayName,
            onValueChange = { displayName = it.take(32) },
            placeholder = stringResource(R.string.invite_display_name_help),
            label = stringResource(R.string.invite_display_name),
            leadingIcon = R.drawable.ic_badge,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Next),
            tag = "display-name",
        )
        val submit = { if (username.isNotBlank() && password.isNotEmpty()) onRegister(username, displayName, password) }
        PasswordField(password, { password = it }, onDone = submit)
        state.error?.let { Banner(errorText(it), Tone.DANGER, Modifier.testTag("error")) }
        Spacer(Modifier.height(Space.Xs))
        PrimaryButton(
            stringResource(R.string.invite_submit),
            submit,
            Modifier.fillMaxWidth().testTag("submit"),
            enabled = state.invite != null && username.isNotBlank() && password.isNotEmpty(),
            busy = state.busy,
            height = 50.dp,
        )
        Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
            TextLink(stringResource(R.string.invite_have_account), onHaveAccount)
        }
    }
}

@Composable
private fun Footnote(text: String) {
    Text(
        text,
        fontSize = 13.sp,
        lineHeight = 18.sp,
        color = LocalPalette.current.muted,
        textAlign = TextAlign.Center,
        modifier = Modifier.fillMaxWidth(),
    )
}

@Composable
private fun UsernameField(
    value: String,
    onChange: (String) -> Unit,
    help: String? = null,
) {
    FormField(
        value = value,
        onValueChange = onChange,
        placeholder = stringResource(R.string.login_username_hint),
        label = stringResource(R.string.login_username),
        leadingIcon = R.drawable.ic_person,
        supportingText = help,
        keyboardOptions =
            KeyboardOptions(
                capitalization = KeyboardCapitalization.None,
                autoCorrectEnabled = false,
                keyboardType = KeyboardType.Ascii,
                imeAction = ImeAction.Next,
            ),
        tag = "username",
    )
}

@Composable
private fun PasswordField(
    value: String,
    onChange: (String) -> Unit,
    onDone: () -> Unit,
) {
    FormField(
        value = value,
        onValueChange = onChange,
        placeholder = stringResource(R.string.login_password_hint),
        label = stringResource(R.string.login_password),
        leadingIcon = R.drawable.ic_key,
        isPassword = true,
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
        keyboardActions = KeyboardActions(onDone = { onDone() }),
        tag = "password",
    )
}
