package com.easyeye.app.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.text.selection.LocalTextSelectionColors
import androidx.compose.foundation.text.selection.TextSelectionColors
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// 视觉规范（docs/05 §3.7）：扁平层级，卡片不用阴影，靠 1dp 细描边与画布区分；颜色只从这里的语义色取，页面里不写色值。

/** 间距，4dp 网格 */
object Space {
    val Xs = 4.dp
    val Sm = 8.dp
    val Md = 12.dp
    val Lg = 16.dp
    val Xl = 20.dp
    val Xxl = 24.dp
}

/** 圆角：小标签 8，按钮和输入框 12，卡片 16，主卡片和弹层 20 */
object Radius {
    val Sm = 8.dp
    val Md = 12.dp
    val Lg = 16.dp
    val Xl = 20.dp
    val Pill = 999.dp
}

/** 阴影：卡片没有阴影，只有浮层（弹窗、底部面板）有很弱的投影 */
object Elevation {
    val Card = 0.dp
    val Floating = 2.dp
}

@Immutable
data class Palette(
    val isDark: Boolean,
    /** 主按钮填充、选中描边 */
    val primary: Color,
    /** 链接、选中的图标和文字（在浅底和深底上都够清楚） */
    val primaryText: Color,
    /** 选中态浅底、图标底色 */
    val primarySoft: Color,
    /** 页面画布 */
    val canvas: Color,
    /** 卡片、导航栏、弹层 */
    val surface: Color,
    val surfaceSubtle: Color,
    /** 输入框、分段控件的轨道 */
    val field: Color,
    /** 卡片描边、分割线 */
    val line: Color,
    val lineStrong: Color,
    val text: Color,
    /** 次要说明 */
    val muted: Color,
    val success: Color,
    val successSoft: Color,
    val warning: Color,
    val warningSoft: Color,
    val danger: Color,
    val dangerSoft: Color,
    /** 缩略图、画面的底色，两种主题下都是深色 */
    val stage: Color,
)

private val LightPalette =
    Palette(
        isDark = false,
        primary = Color(0xFF3370FF),
        primaryText = Color(0xFF285EDB),
        primarySoft = Color(0xFFEEF3FF),
        canvas = Color(0xFFF5F5F5),
        surface = Color(0xFFFFFFFF),
        surfaceSubtle = Color(0xFFFAFAFA),
        field = Color(0xFFF5F5F5),
        line = Color(0xFFE5E5E5),
        lineStrong = Color(0xFFD4D4D4),
        text = Color(0xFF171717),
        muted = Color(0xFF737373),
        success = Color(0xFF156B41),
        successSoft = Color(0xFFE7F6EE),
        warning = Color(0xFFB45309),
        warningSoft = Color(0xFFFEF3C7),
        danger = Color(0xFFB92530),
        dangerSoft = Color(0xFFFCECEE),
        stage = Color(0xFF141414),
    )

private val DarkPalette =
    Palette(
        isDark = true,
        primary = Color(0xFF3370FF),
        primaryText = Color(0xFF6B9BFF),
        primarySoft = Color(0xFF262626),
        canvas = Color(0xFF0A0A0A),
        surface = Color(0xFF161616),
        surfaceSubtle = Color(0xFF1C1C1C),
        field = Color(0xFF222222),
        line = Color(0xFF292929),
        lineStrong = Color(0xFF3A3A3A),
        text = Color(0xFFF5F5F5),
        muted = Color(0xFF9E9E9E),
        success = Color(0xFF6EE7B7),
        successSoft = Color(0xFF133126),
        warning = Color(0xFFFBBF24),
        warningSoft = Color(0xFF332510),
        danger = Color(0xFFFF8E96),
        dangerSoft = Color(0xFF3A1A20),
        stage = Color(0xFF0A0A0A),
    )

/** 全屏播放时的固定深色界面，不随主题变化 */
object PlayerPalette {
    val canvas = Color(0xFF000000)
    val chrome = Color(0xFF121212)
    val chromeElevated = Color(0xFF1A1A1A)
    val surface = Color(0xFF222222)
    val surfaceActive = Color(0xFF2E2E2E)
    val border = Color(0xFF2B2B2B)
    val borderSubtle = Color(0x26FFFFFF)
    val text = Color(0xFFF5F5F5)
    val muted = Color(0xFFA3A3A3)
    val accent = Color(0xFF3370FF)
    val accentText = Color(0xFF6B9BFF)
    val scrim = Color(0x99000000)
}

/** 状态点的颜色。画在缩略图和画面上，两种主题下相同 */
object StatusColor {
    val Recording = Color(0xFFEF4444)
    val Online = Color(0xFF34D399)
    val Waiting = Color(0xFFFBBF24)
    val Idle = Color(0xFF9E9E9E)

    /** 时间轴上的移动片段 */
    val Motion = Color(0xFFF59E0B)
}

val LocalPalette = staticCompositionLocalOf { LightPalette }

private fun Palette.toColorScheme() =
    if (isDark) {
        darkColorScheme(
            primary = primary,
            onPrimary = Color.White,
            primaryContainer = primarySoft,
            onPrimaryContainer = primaryText,
            secondaryContainer = primarySoft,
            onSecondaryContainer = text,
            background = canvas,
            onBackground = text,
            surface = surface,
            onSurface = text,
            surfaceVariant = field,
            onSurfaceVariant = muted,
            surfaceContainerLowest = canvas,
            surfaceContainerLow = surface,
            surfaceContainer = surface,
            surfaceContainerHigh = surfaceSubtle,
            surfaceContainerHighest = field,
            surfaceTint = Color.Transparent,
            outline = line,
            outlineVariant = lineStrong,
            error = danger,
            onError = dangerSoft,
        )
    } else {
        lightColorScheme(
            primary = primary,
            onPrimary = Color.White,
            primaryContainer = primarySoft,
            onPrimaryContainer = primaryText,
            secondaryContainer = primarySoft,
            onSecondaryContainer = text,
            background = canvas,
            onBackground = text,
            surface = surface,
            onSurface = text,
            surfaceVariant = field,
            onSurfaceVariant = muted,
            surfaceContainerLowest = surface,
            surfaceContainerLow = surfaceSubtle,
            surfaceContainer = surface,
            surfaceContainerHigh = field,
            surfaceContainerHighest = line,
            surfaceTint = Color.Transparent,
            outline = line,
            outlineVariant = lineStrong,
            error = danger,
            onError = Color.White,
        )
    }

// 页面大标题 24sp，弹层和区块标题 18sp，卡片标题 15sp，正文 14～15sp，辅助说明 12sp
private val AppTypography =
    Typography(
        headlineMedium = TextStyle(fontSize = 24.sp, lineHeight = 32.sp, fontWeight = FontWeight.SemiBold, letterSpacing = (-0.2).sp),
        titleLarge = TextStyle(fontSize = 18.sp, lineHeight = 26.sp, fontWeight = FontWeight.SemiBold),
        titleMedium = TextStyle(fontSize = 15.sp, lineHeight = 22.sp, fontWeight = FontWeight.SemiBold),
        bodyLarge = TextStyle(fontSize = 15.sp, lineHeight = 22.sp, fontWeight = FontWeight.Normal),
        bodyMedium = TextStyle(fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight.Normal),
        bodySmall = TextStyle(fontSize = 12.sp, lineHeight = 16.sp, fontWeight = FontWeight.Normal),
        labelLarge = TextStyle(fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight.Medium),
        labelMedium = TextStyle(fontSize = 12.sp, lineHeight = 16.sp, fontWeight = FontWeight.Medium),
    )

/** 不使用动态取色，保持品牌色；Material 组件的容器色都映射到中性色，不出现默认的紫色调。 */
@Composable
fun EasyEyeTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    content: @Composable () -> Unit,
) {
    val palette = if (darkTheme) DarkPalette else LightPalette
    val selection = TextSelectionColors(handleColor = palette.primary, backgroundColor = palette.primary.copy(alpha = 0.22f))
    CompositionLocalProvider(LocalPalette provides palette, LocalTextSelectionColors provides selection) {
        MaterialTheme(colorScheme = palette.toColorScheme(), typography = AppTypography, content = content)
    }
}
