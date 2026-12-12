package com.easyeye.app.ui.components

import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import com.easyeye.app.ui.theme.LocalPalette

/** 状态的语气：决定状态胶囊、提示条、轻提示用哪一组颜色 */
enum class Tone {
    SUCCESS,
    PRIMARY,
    WARNING,
    DANGER,
    MUTED,
    ;

    /** 浅色底和上面的文字、图标的颜色 */
    @Composable
    internal fun colors(): Pair<Color, Color> {
        val p = LocalPalette.current
        return when (this) {
            SUCCESS -> p.successSoft to p.success
            PRIMARY -> p.primarySoft to p.primaryText
            WARNING -> p.warningSoft to p.warning
            DANGER -> p.dangerSoft to p.danger
            MUTED -> p.field to p.muted
        }
    }
}
