package com.easyeye.app.ui.components

import androidx.activity.compose.LocalActivity
import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.view.WindowCompat
import com.easyeye.app.ui.theme.PlayerPalette

// 画面上和全屏播放时的固定深色控件（docs/05 §3.7），颜色取自 PlayerPalette，不随主题变化。

/**
 * 页面背景是固定的深色（扫码的取景画面）而系统栏还显示着时，把系统栏的图标临时换成浅色，离开页面时恢复。
 * 全屏播放时系统栏是隐藏的，不需要。
 */
@Composable
fun LightSystemBarIcons() {
    val activity = LocalActivity.current ?: return
    DisposableEffect(activity) {
        val bars = WindowCompat.getInsetsController(activity.window, activity.window.decorView)
        val status = bars.isAppearanceLightStatusBars
        val navigation = bars.isAppearanceLightNavigationBars
        bars.isAppearanceLightStatusBars = false
        bars.isAppearanceLightNavigationBars = false
        onDispose {
            bars.isAppearanceLightStatusBars = status
            bars.isAppearanceLightNavigationBars = navigation
        }
    }
}

/**
 * 给画面加圆角和细描边。播放器的 SurfaceView 不受 Compose 裁剪，所以不能用 clip：
 * 在画面之上、四个角的位置画上与页面背景同色的遮片。要放在播放器 View 之后，才会盖在画面上。
 */
@Composable
fun BoxScope.VideoCorners(
    radius: Dp,
    background: Color,
    border: Color,
) {
    Box(
        Modifier.matchParentSize().drawBehind {
            val r = CornerRadius(radius.toPx())
            val bounds = Rect(Offset.Zero, size)
            val corners =
                Path().apply {
                    fillType = PathFillType.EvenOdd
                    addRect(bounds)
                    addRoundRect(RoundRect(bounds, r))
                }
            drawPath(corners, background)
            val w = 1.dp.toPx()
            drawRoundRect(
                border,
                topLeft = Offset(w / 2, w / 2),
                size = Size(size.width - w, size.height - w),
                cornerRadius = r,
                style = Stroke(w),
            )
        },
    )
}

/** 画面上的小标签：半透明黑底、白字，前面可以有一个状态点 */
@Composable
fun OverlayPill(
    text: String,
    modifier: Modifier = Modifier,
    dot: Color? = null,
    mono: Boolean = false,
    fontSize: Int = 11,
) {
    Row(
        modifier.background(Color(0x9E000000), RoundedCornerShape(50)).padding(horizontal = 8.dp, vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        if (dot != null) Box(Modifier.size(6.dp).background(dot, CircleShape))
        Text(
            text,
            fontSize = fontSize.sp,
            lineHeight = (fontSize + 4).sp,
            fontWeight = FontWeight.Medium,
            fontFamily = if (mono) FontFamily.Monospace else null,
            color = Color.White,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** 画面右上角的参数条：等宽字体，显示画质、分辨率、编码和连接方式 */
@Composable
fun HudPill(
    text: String,
    modifier: Modifier = Modifier,
) {
    val shape = RoundedCornerShape(14.dp)
    Text(
        text,
        color = PlayerPalette.text,
        fontFamily = FontFamily.Monospace,
        fontSize = 11.sp,
        lineHeight = 15.sp,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier =
            modifier
                .background(PlayerPalette.chromeElevated.copy(alpha = 0.82f), shape)
                .border(1.dp, PlayerPalette.borderSubtle, shape)
                .padding(horizontal = 10.dp, vertical = 5.dp),
    )
}

/** 画面上的圆形图标按钮（全屏等） */
@Composable
fun OverlayIconButton(
    @DrawableRes icon: Int,
    contentDescription: String?,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier
            .size(40.dp)
            .clip(CircleShape)
            .background(Color(0x8A000000))
            .border(1.dp, PlayerPalette.borderSubtle, CircleShape)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Icon(painterResource(icon), contentDescription = contentDescription, tint = Color.White, modifier = Modifier.size(22.dp))
    }
}

/** 盖在画面上的状态：半透明遮罩，转圈或文字，可以带一个“重试” */
@Composable
fun VideoStatus(
    text: String,
    modifier: Modifier = Modifier,
    loading: Boolean = false,
    scrim: Float = 0.45f,
    compact: Boolean = false,
    textTag: String? = null,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
) {
    Column(
        modifier.fillMaxSize().background(Color.Black.copy(alpha = scrim)),
        verticalArrangement = Arrangement.spacedBy(if (compact) 6.dp else 12.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (loading) CircularProgressIndicator(Modifier.size(if (compact) 22.dp else 30.dp), color = Color.White, strokeWidth = 2.dp)
        if (text.isNotEmpty()) {
            Text(
                text,
                color = Color.White,
                fontSize = if (compact) 12.sp else 14.sp,
                textAlign = TextAlign.Center,
                modifier =
                    Modifier.padding(horizontal = if (compact) 8.dp else 24.dp).then(
                        if (textTag !=
                            null
                        ) {
                            Modifier.testTag(textTag)
                        } else {
                            Modifier
                        },
                    ),
            )
        }
        if (actionLabel != null && onAction != null) {
            Text(
                actionLabel,
                color = Color.White,
                fontSize = 13.sp,
                fontWeight = FontWeight.Medium,
                modifier =
                    Modifier
                        .clip(RoundedCornerShape(50))
                        .background(Color(0x33FFFFFF))
                        .clickable(onClick = onAction)
                        .padding(horizontal = 16.dp, vertical = 7.dp),
            )
        }
    }
}

/** 全屏时画面侧边的一列按钮，纯黑底，用在横屏左右的黑边上；避开刘海 */
@Composable
fun SideDock(
    atEnd: Boolean,
    modifier: Modifier = Modifier,
    content: @Composable ColumnScope.() -> Unit,
) {
    val edge = if (atEnd) WindowInsetsSides.End else WindowInsetsSides.Start
    Row(modifier.fillMaxHeight().background(PlayerPalette.canvas).windowInsetsPadding(WindowInsets.displayCutout.only(edge))) {
        val divider: @Composable () -> Unit = {
            Box(Modifier.width(1.dp).fillMaxHeight().background(PlayerPalette.border.copy(alpha = 0.7f)))
        }
        if (atEnd) divider()
        Column(Modifier.width(68.dp).fillMaxHeight(), content = content)
        if (!atEnd) divider()
    }
}

/** 侧边栏各按钮之间的分隔线 */
@Composable
fun DockDivider() {
    Box(Modifier.fillMaxWidth().height(1.dp).background(PlayerPalette.border.copy(alpha = 0.65f)))
}

/** 深色栏里的按钮：图标在上，文字在下。[active] 时用强调色并加浅底 */
@Composable
fun DockButton(
    @DrawableRes icon: Int,
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    active: Boolean = false,
    enabled: Boolean = true,
) {
    val tint =
        when {
            !enabled -> PlayerPalette.muted.copy(alpha = 0.45f)
            active -> PlayerPalette.accentText
            else -> PlayerPalette.text.copy(alpha = 0.9f)
        }
    Column(
        modifier
            .background(if (active) PlayerPalette.surfaceActive.copy(alpha = 0.48f) else Color.Transparent)
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 4.dp, vertical = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Icon(painterResource(icon), contentDescription = null, tint = tint, modifier = Modifier.size(21.dp))
        Spacer(Modifier.height(5.dp))
        Text(
            label,
            color = if (active) PlayerPalette.accentText else PlayerPalette.muted.copy(alpha = if (enabled) 1f else 0.45f),
            fontSize = 11.sp,
            lineHeight = 14.sp,
            fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            textAlign = TextAlign.Center,
        )
    }
}

/** 深色控制条里只有图标的按钮 */
@Composable
fun DockIconButton(
    @DrawableRes icon: Int,
    contentDescription: String?,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    size: Dp = 44.dp,
) {
    Box(modifier.size(size).clip(CircleShape).clickable(enabled = enabled, onClick = onClick), contentAlignment = Alignment.Center) {
        Icon(
            painterResource(icon),
            contentDescription = contentDescription,
            tint = if (enabled) PlayerPalette.text else PlayerPalette.muted.copy(alpha = 0.45f),
            modifier = Modifier.size(24.dp),
        )
    }
}
