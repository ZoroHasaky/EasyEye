package com.easyeye.app.ui.onboarding

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyeye.app.R
import com.easyeye.app.server.Candidate
import com.easyeye.app.server.FoundServer
import com.easyeye.app.server.ServerIdentity
import java.net.URI

/** 添加服务器（design/mockups app-a4）：扫码、局域网发现、手动输入。 */
@Composable
fun AddServerScreen(
    state: OnboardingState,
    found: List<FoundServer>,
    onFound: (String) -> Unit,
    onAddress: (String) -> Unit,
    onConnect: () -> Unit,
    onScan: () -> Unit,
    onConfirmFingerprint: (Boolean) -> Unit,
    onConfirmInsecure: (Boolean) -> Unit,
) {
    Column(
        Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp, vertical = 24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(
            Modifier
                .size(76.dp)
                .background(MaterialTheme.colorScheme.primary, RoundedCornerShape(22.dp)),
            contentAlignment = Alignment.Center,
        ) {
            androidx.compose.foundation.Image(
                painterResource(R.drawable.ic_launcher_foreground),
                contentDescription = null,
                modifier = Modifier.size(76.dp),
            )
        }
        Spacer(Modifier.height(20.dp))
        Text(stringResource(R.string.add_headline), style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold)
        Text(
            stringResource(R.string.add_subtitle),
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(top = 6.dp),
        )
        Spacer(Modifier.height(24.dp))

        Surface(
            onClick = onScan,
            color = MaterialTheme.colorScheme.primary,
            shape = RoundedCornerShape(24.dp),
            modifier = Modifier.fillMaxWidth().testTag("scan"),
        ) {
            Row(Modifier.padding(18.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(
                    Modifier.size(44.dp).background(Color.White.copy(alpha = 0.18f), RoundedCornerShape(14.dp)),
                    contentAlignment = Alignment.Center,
                ) { Icon(painterResource(R.drawable.ic_qr_scan), contentDescription = null, tint = Color.White) }
                Column(Modifier.padding(start = 14.dp)) {
                    Text(stringResource(R.string.add_scan), color = Color.White, fontWeight = FontWeight.Bold, fontSize = 17.sp)
                    Text(stringResource(R.string.add_scan_help), color = Color.White.copy(alpha = 0.85f), fontSize = 13.sp)
                }
            }
        }

        // 局域网中发现的服务器（docs/05 §3.3）。服务器在 bridge 网络下不广播，这时列表为空，不显示这一段
        if (found.isNotEmpty()) {
            Text(
                stringResource(R.string.add_found),
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.fillMaxWidth().padding(top = 24.dp, bottom = 8.dp),
            )
            Card(
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                shape = RoundedCornerShape(20.dp),
                modifier = Modifier.fillMaxWidth(),
            ) {
                found.forEachIndexed { i, f ->
                    if (i > 0) HorizontalDivider()
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .clickable(enabled = !state.busy) { onFound(f.address) }
                            .padding(16.dp)
                            .testTag("found-$i"),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(f.name, fontWeight = FontWeight.Bold, fontSize = 17.sp)
                            Text(hostPort(f.address), color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 14.sp)
                        }
                        Text(stringResource(R.string.add_connect), color = MaterialTheme.colorScheme.primary)
                    }
                }
            }
        }

        Text(
            stringResource(R.string.add_manual),
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.fillMaxWidth().padding(top = 24.dp, bottom = 8.dp),
        )
        Card(
            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
            shape = RoundedCornerShape(20.dp),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                OutlinedTextField(
                    value = state.address,
                    onValueChange = onAddress,
                    placeholder = { Text(stringResource(R.string.add_address_hint)) },
                    singleLine = true,
                    isError = state.error != null,
                    supportingText = state.error?.let { { Text(errorText(it)) } },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                    keyboardActions = KeyboardActions(onGo = { onConnect() }),
                    modifier = Modifier.fillMaxWidth().testTag("address"),
                )
                Button(
                    onClick = onConnect,
                    enabled = !state.busy && state.address.isNotBlank(),
                    modifier = Modifier.fillMaxWidth().height(48.dp).testTag("connect"),
                ) {
                    if (state.busy) {
                        CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                    } else {
                        Text(stringResource(R.string.add_connect))
                    }
                }
            }
        }

        Spacer(Modifier.weight(1f).height(32.dp))
        Text(
            stringResource(R.string.add_privacy),
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            fontSize = 13.sp,
            textAlign = TextAlign.Center,
        )
    }

    state.verifying?.let { FingerprintDialog(it, onConfirmFingerprint) }
    state.insecureAddress?.let { InsecureDialog(it, onConfirmInsecure) }
}

/** 首次连接时核对服务器指纹（design/mockups app-a5，docs/05 §3.2）。 */
@Composable
private fun FingerprintDialog(
    c: Candidate,
    onConfirm: (Boolean) -> Unit,
) {
    AlertDialog(
        onDismissRequest = { onConfirm(false) },
        icon = { Text("🛡", fontSize = 28.sp) },
        title = { Text(stringResource(R.string.verify_title), textAlign = TextAlign.Center) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
                Text(stringResource(R.string.verify_body, c.name, hostPort(c.address)))
                Surface(
                    color = MaterialTheme.colorScheme.background,
                    shape = RoundedCornerShape(16.dp),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(
                        ServerIdentity.displayFingerprint(c.fingerprint).uppercase().replace('-', ' '),
                        fontFamily = FontFamily.Monospace,
                        fontWeight = FontWeight.Bold,
                        fontSize = 22.sp,
                        textAlign = TextAlign.Center,
                        modifier = Modifier.padding(vertical = 16.dp).testTag("fingerprint"),
                    )
                }
                Text(stringResource(R.string.verify_note), color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 13.sp)
            }
        },
        confirmButton = {
            Button(
                onClick = { onConfirm(true) },
                modifier = Modifier.testTag("fingerprint-ok"),
            ) { Text(stringResource(R.string.verify_ok)) }
        },
        dismissButton = { TextButton(onClick = { onConfirm(false) }) { Text(stringResource(R.string.cancel)) } },
    )
}

/** 公网地址使用 HTTP 时的安全确认（docs/04 §6.2）。 */
@Composable
private fun InsecureDialog(
    address: String,
    onConfirm: (Boolean) -> Unit,
) {
    AlertDialog(
        onDismissRequest = { onConfirm(false) },
        title = { Text(stringResource(R.string.insecure_title)) },
        text = { Text(stringResource(R.string.insecure_body, hostPort(address))) },
        confirmButton = {
            TextButton(onClick = { onConfirm(true) }, modifier = Modifier.testTag("insecure-ok")) {
                Text(stringResource(R.string.insecure_continue), color = MaterialTheme.colorScheme.error)
            }
        },
        dismissButton = { Button(onClick = { onConfirm(false) }) { Text(stringResource(R.string.cancel)) } },
    )
}

fun hostPort(address: String): String = runCatching { URI(address).authority }.getOrNull() ?: address
