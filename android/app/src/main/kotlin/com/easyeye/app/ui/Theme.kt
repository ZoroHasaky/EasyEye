package com.easyeye.app.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

// 颜色与渲染图一致（design/mockups/README.md）。不使用动态取色，保持品牌色。
private val Light =
    lightColorScheme(
        primary = Color(0xFF2F6FED),
        primaryContainer = Color(0xFFE3ECFF),
        background = Color(0xFFF3F5F9),
        surface = Color(0xFFFFFFFF),
        onSurface = Color(0xFF181B21),
        onSurfaceVariant = Color(0xFF5B6170),
        error = Color(0xFFE5484D),
    )

private val Dark =
    darkColorScheme(
        primary = Color(0xFF7CA8FF),
        primaryContainer = Color(0xFF1E3A70),
        background = Color(0xFF0D0F13),
        surface = Color(0xFF14171D),
        onSurface = Color(0xFFE8EAEF),
        onSurfaceVariant = Color(0xFFA3AAB8),
        error = Color(0xFFF05252),
    )

@Composable
fun EasyEyeTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    content: @Composable () -> Unit,
) {
    MaterialTheme(colorScheme = if (darkTheme) Dark else Light, content = content)
}
