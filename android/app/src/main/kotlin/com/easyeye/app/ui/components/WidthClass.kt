package com.easyeye.app.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp

/** 窗口宽度分档：手机竖屏是 COMPACT；600dp 起是 MEDIUM（小平板、折叠屏）；840dp 起是 EXPANDED（平板横屏、手机横屏） */
enum class WidthClass {
    COMPACT,
    MEDIUM,
    EXPANDED,
    ;

    companion object {
        fun of(width: Dp): WidthClass =
            when {
                width < 600.dp -> COMPACT
                width < 840.dp -> MEDIUM
                else -> EXPANDED
            }
    }
}

/** 窗口尺寸（含系统栏占用的部分） */
@Composable
fun windowSize(): DpSize {
    val px = LocalWindowInfo.current.containerSize
    return with(LocalDensity.current) { DpSize(px.width.toDp(), px.height.toDp()) }
}

/** 窗口宽度不小于 600dp：底部面板改成居中的卡片，主页用侧边导航栏 */
@Composable
fun isWideWindow(): Boolean = windowSize().width >= 600.dp

/** 设备是平板（最短边不小于 600dp），与窗口当前的方向无关 */
@Composable
fun isTablet(): Boolean = LocalConfiguration.current.smallestScreenWidthDp >= 600
