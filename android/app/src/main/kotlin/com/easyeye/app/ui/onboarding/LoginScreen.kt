package com.easyeye.app.ui.onboarding

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.easyeye.app.R
import com.easyeye.app.server.Connection
import com.easyeye.app.server.ServerIdentity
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

    FormColumn {
        Text(stringResource(R.string.login_title), style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
        Text(
            if (fingerprint != null) stringResource(R.string.login_server, name, fingerprint) else name,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        if (c == null && conn?.server != null && !conn.loggedOut) {
            Text(stringResource(R.string.login_expired), color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        when {
            connecting -> {
                Text(stringResource(R.string.login_connecting))
            }

            unreachable -> {
                Text(stringResource(R.string.login_unreachable), color = MaterialTheme.colorScheme.error)
                TextButton(onClick = onRetry) { Text(stringResource(R.string.retry)) }
            }
        }
        val submit = { if (username.isNotBlank() && password.isNotEmpty()) onLogin(username, password) }
        UsernameField(username, { username = it })
        PasswordField(password, { password = it }, onDone = submit)
        state.error?.let { Text(errorText(it), color = MaterialTheme.colorScheme.error, modifier = Modifier.testTag("error")) }
        SubmitButton(
            stringResource(R.string.login_submit),
            enabled = !state.busy && !connecting && !unreachable && username.isNotBlank() && password.isNotEmpty(),
            busy = state.busy,
            onClick = submit,
        )
        Text(stringResource(R.string.login_forgot), color = MaterialTheme.colorScheme.onSurfaceVariant)
        TextButton(onClick = onChangeServer, modifier = Modifier.testTag("change-server")) {
            Text(stringResource(R.string.login_change_server))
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
    FormColumn {
        Text(
            stringResource(R.string.invite_title, state.invite?.serverName ?: c.name),
            style = MaterialTheme.typography.headlineSmall,
            fontWeight = FontWeight.Bold,
        )
        state.invite?.let { inv ->
            val time =
                runCatching {
                    OffsetDateTime
                        .parse(inv.expiresAt)
                        .atZoneSameInstant(ZoneId.systemDefault())
                        .format(DateTimeFormatter.ofPattern("M月d日 HH:mm"))
                }.getOrDefault(inv.expiresAt)
            Text(stringResource(R.string.invite_expires, time), color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        UsernameField(username, { username = it.lowercase() }, help = stringResource(R.string.invite_username_help))
        OutlinedTextField(
            value = displayName,
            onValueChange = { displayName = it.take(32) },
            label = { Text(stringResource(R.string.invite_display_name)) },
            supportingText = { Text(stringResource(R.string.invite_display_name_help)) },
            singleLine = true,
            modifier = Modifier.fillMaxWidth().testTag("display-name"),
        )
        val submit = { if (username.isNotBlank() && password.isNotEmpty()) onRegister(username, displayName, password) }
        PasswordField(password, { password = it }, onDone = submit)
        state.error?.let { Text(errorText(it), color = MaterialTheme.colorScheme.error, modifier = Modifier.testTag("error")) }
        SubmitButton(
            stringResource(R.string.invite_submit),
            enabled = !state.busy && state.invite != null && username.isNotBlank() && password.isNotEmpty(),
            busy = state.busy,
            onClick = submit,
        )
        TextButton(onClick = onHaveAccount) { Text(stringResource(R.string.invite_have_account)) }
    }
}

@Composable
private fun FormColumn(content: @Composable () -> Unit) {
    Column(
        Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 24.dp, vertical = 32.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Spacer(Modifier.height(24.dp))
        content()
    }
}

@Composable
private fun UsernameField(
    value: String,
    onChange: (String) -> Unit,
    help: String? = null,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        label = { Text(stringResource(R.string.login_username)) },
        supportingText = help?.let { { Text(it) } },
        singleLine = true,
        keyboardOptions =
            KeyboardOptions(
                capitalization = KeyboardCapitalization.None,
                autoCorrectEnabled = false,
                keyboardType = KeyboardType.Ascii,
                imeAction = ImeAction.Next,
            ),
        modifier = Modifier.fillMaxWidth().testTag("username"),
    )
}

@Composable
private fun PasswordField(
    value: String,
    onChange: (String) -> Unit,
    onDone: () -> Unit,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        label = { Text(stringResource(R.string.login_password)) },
        singleLine = true,
        visualTransformation = PasswordVisualTransformation(),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
        keyboardActions = KeyboardActions(onDone = { onDone() }),
        modifier = Modifier.fillMaxWidth().testTag("password"),
    )
}

@Composable
private fun SubmitButton(
    text: String,
    enabled: Boolean,
    busy: Boolean,
    onClick: () -> Unit,
) {
    Button(onClick = onClick, enabled = enabled, modifier = Modifier.fillMaxWidth().height(48.dp).testTag("submit")) {
        if (busy) {
            CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
        } else {
            Text(text)
        }
    }
}
