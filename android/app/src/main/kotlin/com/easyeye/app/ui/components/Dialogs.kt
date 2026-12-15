package com.easyeye.app.ui.components

import android.view.WindowManager.LayoutParams.FLAG_NOT_TOUCHABLE
import androidx.annotation.DrawableRes
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.DialogWindowProvider
import com.easyeye.app.ui.theme.Elevation
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space
import kotlinx.coroutines.flow.StateFlow

private val DestructiveFill = Color(0xFFD1343F)

/**
 * 指纹解锁的锁定页正显示着（docs/05 §3.4）。弹窗和底部面板在单独的窗口里，会盖在锁定页上面，
 * 所以锁定期间先不显示；打开它们的状态还在，解锁后照常出现。
 */
val LocalAppLocked = compositionLocalOf { false }

/** 为 true 时弹窗和底部面板的窗口整个不显示（AppLock.concealed），没有指纹解锁时为 null */
val LocalWindowConcealed = staticCompositionLocalOf<StateFlow<Boolean>?> { null }

/**
 * 按 [LocalWindowConcealed] 把所在的窗口变成全透明、不接收触摸。App 在后台时 Compose 不重组，回到前台后
 * 弹窗的窗口会赶在重组把它移出之前先画出来，盖在锁定页上；窗口属性在后台就能改。
 * 不改 View 的可见性：底部面板的窗口隐藏后再显示，面板会停在收起的位置，只剩一个看不见、却挡住点击的窗口。
 */
@Composable
private fun ConcealWindow() {
    val concealed = LocalWindowConcealed.current ?: return
    val window = (LocalView.current.parent as? DialogWindowProvider)?.window ?: return
    val dim = remember(window) { window.attributes.dimAmount }
    LaunchedEffect(concealed, window) {
        concealed.collect { hidden ->
            window.attributes =
                window.attributes.apply {
                    alpha = if (hidden) 0f else 1f
                    dimAmount = if (hidden) 0f else dim
                    flags = if (hidden) flags or FLAG_NOT_TOUCHABLE else flags and FLAG_NOT_TOUCHABLE.inv()
                }
        }
    }
}

/** 弹窗和底部面板在单独的窗口里，testTag 要在各自的根上再声明一次才能作为 resource-id 暴露 */
@OptIn(ExperimentalComposeUiApi::class)
private fun Modifier.exposeTags() = semantics { testTagsAsResourceId = true }

/**
 * 弹窗：20dp 圆角、细描边的卡片，底部两个等宽按钮（取消在左，确认在右）。[destructive] 时确认按钮是红色。
 * [content] 放在说明文字下方，用于输入框等。
 */
@Composable
fun AppDialog(
    title: String,
    confirmLabel: String,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
    message: String? = null,
    dismissLabel: String? = null,
    confirmEnabled: Boolean = true,
    busy: Boolean = false,
    destructive: Boolean = false,
    @DrawableRes icon: Int? = null,
    confirmTag: String? = null,
    content: (@Composable ColumnScope.() -> Unit)? = null,
) {
    if (LocalAppLocked.current) return
    val palette = LocalPalette.current
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        ConcealWindow()
        Surface(
            modifier =
                Modifier
                    .padding(24.dp)
                    .widthIn(max = if (isTablet()) 440.dp else 360.dp)
                    .fillMaxWidth()
                    .exposeTags(),
            shape = RoundedCornerShape(Radius.Xl),
            color = palette.surface,
            tonalElevation = 0.dp,
            shadowElevation = Elevation.Floating,
            border = BorderStroke(1.dp, palette.line),
        ) {
            Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(Space.Xl)) {
                if (icon != null) {
                    IconBadge(icon, Modifier.align(Alignment.CenterHorizontally), size = 52.dp, iconSize = 26.dp)
                    Spacer(Modifier.height(Space.Md))
                }
                Text(
                    title,
                    fontSize = 17.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = palette.text,
                    textAlign = if (icon != null) TextAlign.Center else TextAlign.Start,
                    modifier = Modifier.fillMaxWidth(),
                )
                if (!message.isNullOrBlank()) {
                    Spacer(Modifier.height(Space.Sm))
                    Text(message, fontSize = 14.sp, lineHeight = 20.sp, color = palette.muted)
                }
                if (content != null) {
                    Spacer(Modifier.height(Space.Md))
                    content()
                }
                Spacer(Modifier.height(Space.Xl))
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    if (dismissLabel != null) {
                        DialogButton(dismissLabel, onDismiss, Modifier.weight(1f), container = palette.field, border = palette.line)
                    }
                    DialogButton(
                        confirmLabel,
                        onConfirm,
                        Modifier.weight(1f).then(if (confirmTag != null) Modifier.testTag(confirmTag) else Modifier),
                        container = if (destructive) DestructiveFill else palette.primary,
                        textColor = Color.White,
                        strong = true,
                        enabled = confirmEnabled && !busy,
                        busy = busy,
                    )
                }
            }
        }
    }
}

@Composable
private fun DialogButton(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    container: Color,
    border: Color? = null,
    textColor: Color = LocalPalette.current.text,
    strong: Boolean = false,
    enabled: Boolean = true,
    busy: Boolean = false,
) {
    val shape = RoundedCornerShape(Radius.Md)
    Row(
        modifier
            .height(44.dp)
            .alpha(if (enabled) 1f else 0.42f)
            .clip(shape)
            .background(container)
            .then(if (border != null) Modifier.border(1.dp, border, shape) else Modifier)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (busy) {
            CircularProgressIndicator(Modifier.size(16.dp), color = textColor, strokeWidth = 2.dp)
            Spacer(Modifier.width(Space.Sm))
        }
        Text(label, fontSize = 14.sp, fontWeight = if (strong) FontWeight.SemiBold else FontWeight.Medium, color = textColor, maxLines = 1)
    }
}

/**
 * 选择面板：手机上从底部弹出，平板上是居中的卡片。用于切换摄像头、选择显示方式、查看服务器等，
 * 代替悬浮的下拉菜单和对话框。
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AppSheet(
    onDismiss: () -> Unit,
    title: String? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    if (LocalAppLocked.current) return
    val palette = LocalPalette.current
    val body: @Composable ColumnScope.() -> Unit = {
        if (title != null) {
            Text(title, fontSize = 18.sp, fontWeight = FontWeight.SemiBold, color = palette.text)
            Spacer(Modifier.height(Space.Md))
        }
        content()
    }
    if (!isWideWindow()) {
        ModalBottomSheet(
            onDismissRequest = onDismiss,
            sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
            shape = RoundedCornerShape(topStart = Radius.Xl, topEnd = Radius.Xl),
            containerColor = palette.surface,
            tonalElevation = 0.dp,
            dragHandle = {
                Box(Modifier.padding(top = 10.dp, bottom = 6.dp).size(32.dp, 4.dp).background(palette.lineStrong, RoundedCornerShape(2.dp)))
            },
        ) {
            ConcealWindow()
            Column(
                Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(start = Space.Lg, end = Space.Lg, top = Space.Sm, bottom = Space.Xl)
                    .exposeTags(),
                content = body,
            )
        }
    } else {
        Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
            ConcealWindow()
            Surface(
                modifier =
                    Modifier
                        .padding(24.dp)
                        .widthIn(max = 480.dp)
                        .fillMaxWidth()
                        .exposeTags(),
                shape = RoundedCornerShape(Radius.Xl),
                color = palette.surface,
                tonalElevation = 0.dp,
                shadowElevation = Elevation.Floating,
                border = BorderStroke(1.dp, palette.line),
            ) {
                Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(Space.Xl), content = body)
            }
        }
    }
}
