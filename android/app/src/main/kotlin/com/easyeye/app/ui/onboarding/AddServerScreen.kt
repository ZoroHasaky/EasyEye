package com.easyeye.app.ui.onboarding

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.defaultMinSize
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
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyeye.app.R
import com.easyeye.app.server.Candidate
import com.easyeye.app.server.FoundServer
import com.easyeye.app.server.ServerIdentity
import com.easyeye.app.ui.components.AppDialog
import com.easyeye.app.ui.components.AppLogo
import com.easyeye.app.ui.components.FlatCard
import com.easyeye.app.ui.components.FormField
import com.easyeye.app.ui.components.Hairline
import com.easyeye.app.ui.components.IconBadge
import com.easyeye.app.ui.components.PrimaryButton
import com.easyeye.app.ui.components.SectionHeader
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space
import java.net.URI

/** 添加服务器（docs/05 §3.3）：扫码、局域网发现、手动输入。 */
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
    val palette = LocalPalette.current
    AuthColumn {
        AuthHeading(stringResource(R.string.add_headline), stringResource(R.string.add_subtitle))

        FlatCard(Modifier.fillMaxWidth().testTag("scan"), onClick = onScan) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                IconBadge(R.drawable.ic_qr_scan, size = 44.dp, iconSize = 22.dp)
                Spacer(Modifier.width(Space.Md))
                Column(Modifier.weight(1f)) {
                    Text(stringResource(R.string.add_scan), fontSize = 15.sp, fontWeight = FontWeight.SemiBold, color = palette.text)
                    Spacer(Modifier.height(2.dp))
                    Text(stringResource(R.string.add_scan_help), fontSize = 12.sp, lineHeight = 17.sp, color = palette.muted)
                }
                Spacer(Modifier.width(Space.Sm))
                Icon(
                    painterResource(R.drawable.ic_chevron_right),
                    contentDescription = null,
                    tint = palette.muted,
                    modifier = Modifier.size(18.dp),
                )
            }
        }

        // 局域网中发现的服务器（docs/05 §3.3）。服务器在 bridge 网络下不广播，这时列表为空，不显示这一段
        if (found.isNotEmpty()) {
            SectionHeader(stringResource(R.string.add_found))
            FlatCard(Modifier.fillMaxWidth(), contentPadding = PaddingValues(horizontal = Space.Lg, vertical = Space.Xs)) {
                found.forEachIndexed { i, f ->
                    if (i > 0) Hairline()
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 56.dp)
                            .clickable(enabled = !state.busy) { onFound(f.address) }
                            .padding(vertical = Space.Sm)
                            .testTag("found-$i"),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        IconBadge(R.drawable.ic_dns, size = 36.dp)
                        Spacer(Modifier.width(Space.Md))
                        Column(Modifier.weight(1f)) {
                            Text(
                                f.name,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = palette.text,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(hostPort(f.address), fontSize = 12.sp, fontFamily = FontFamily.Monospace, color = palette.muted)
                        }
                        Text(
                            stringResource(R.string.add_connect),
                            fontSize = 13.sp,
                            fontWeight = FontWeight.Medium,
                            color = palette.primaryText,
                        )
                    }
                }
            }
        }

        SectionHeader(stringResource(R.string.add_manual))
        FlatCard(Modifier.fillMaxWidth()) {
            FormField(
                value = state.address,
                onValueChange = onAddress,
                placeholder = stringResource(R.string.add_address_hint),
                leadingIcon = R.drawable.ic_link,
                isError = state.error != null,
                supportingText = state.error?.let { errorText(it) },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                keyboardActions = KeyboardActions(onGo = { onConnect() }),
                tag = "address",
            )
            Spacer(Modifier.height(Space.Md))
            PrimaryButton(
                stringResource(R.string.add_connect),
                onConnect,
                Modifier.fillMaxWidth().testTag("connect"),
                enabled = state.address.isNotBlank(),
                busy = state.busy,
            )
        }

        Spacer(Modifier.height(Space.Sm))
        Text(
            stringResource(R.string.add_privacy),
            color = palette.muted,
            fontSize = 12.sp,
            lineHeight = 17.sp,
            textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth().padding(horizontal = Space.Sm),
        )
    }

    state.verifying?.let { FingerprintDialog(it, onConfirmFingerprint) }
    state.insecureAddress?.let { InsecureDialog(it, onConfirmInsecure) }
}

/** 添加服务器、登录、注册共用的页面骨架：内容居中，最宽 480dp，可以滚动，让开系统栏和键盘 */
@Composable
internal fun AuthColumn(
    onBack: (() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val palette = LocalPalette.current
    Column(
        Modifier.fillMaxSize().background(palette.canvas).windowInsetsPadding(WindowInsets.safeDrawing),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Row(Modifier.fillMaxWidth().defaultMinSize(minHeight = 56.dp).padding(horizontal = Space.Sm, vertical = Space.Xs)) {
            if (onBack != null) {
                IconButton(onClick = onBack, modifier = Modifier.size(48.dp).testTag("back")) {
                    Icon(painterResource(R.drawable.ic_arrow_back), contentDescription = stringResource(R.string.back), tint = palette.text)
                }
            }
        }
        Column(
            Modifier
                .weight(1f)
                .widthIn(max = 480.dp)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(start = Space.Xl, end = Space.Xl, bottom = Space.Xxl),
            verticalArrangement = Arrangement.spacedBy(Space.Md),
        ) {
            content()
        }
    }
}

/** 图标、大标题和一行说明 */
@Composable
internal fun AuthHeading(
    title: String,
    subtitle: String?,
) {
    val palette = LocalPalette.current
    Column(Modifier.padding(bottom = Space.Md)) {
        AppLogo(48.dp)
        Spacer(Modifier.height(Space.Lg))
        Text(title, fontSize = 23.sp, lineHeight = 30.sp, fontWeight = FontWeight.Bold, color = palette.text)
        if (!subtitle.isNullOrBlank()) {
            Spacer(Modifier.height(6.dp))
            Text(subtitle, fontSize = 13.sp, lineHeight = 18.sp, color = palette.muted)
        }
    }
}

/** 首次连接时核对服务器指纹（docs/05 §3.2）。 */
@Composable
private fun FingerprintDialog(
    c: Candidate,
    onConfirm: (Boolean) -> Unit,
) {
    val palette = LocalPalette.current
    AppDialog(
        title = stringResource(R.string.verify_title),
        message = stringResource(R.string.verify_body, c.name, hostPort(c.address)),
        confirmLabel = stringResource(R.string.verify_ok),
        onConfirm = { onConfirm(true) },
        dismissLabel = stringResource(R.string.cancel),
        onDismiss = { onConfirm(false) },
        icon = R.drawable.ic_verified_user,
        confirmTag = "fingerprint-ok",
    ) {
        val shape = RoundedCornerShape(Radius.Md)
        Box(
            Modifier
                .fillMaxWidth()
                .background(palette.field, shape)
                .border(1.dp, palette.line, shape)
                .padding(14.dp),
        ) {
            Text(
                ServerIdentity.displayFingerprint(c.fingerprint).uppercase().replace('-', ' '),
                fontFamily = FontFamily.Monospace,
                fontWeight = FontWeight.SemiBold,
                fontSize = 18.sp,
                color = palette.text,
                textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth().testTag("fingerprint"),
            )
        }
        Spacer(Modifier.height(Space.Md))
        Text(stringResource(R.string.verify_note), color = palette.muted, fontSize = 12.sp, lineHeight = 17.sp)
    }
}

/** 公网地址使用 HTTP 时的安全确认（docs/04 §6.2）。 */
@Composable
private fun InsecureDialog(
    address: String,
    onConfirm: (Boolean) -> Unit,
) {
    AppDialog(
        title = stringResource(R.string.insecure_title),
        message = stringResource(R.string.insecure_body, hostPort(address)),
        confirmLabel = stringResource(R.string.insecure_continue),
        onConfirm = { onConfirm(true) },
        dismissLabel = stringResource(R.string.cancel),
        onDismiss = { onConfirm(false) },
        destructive = true,
        confirmTag = "insecure-ok",
    )
}

fun hostPort(address: String): String = runCatching { URI(address).authority }.getOrNull() ?: address
