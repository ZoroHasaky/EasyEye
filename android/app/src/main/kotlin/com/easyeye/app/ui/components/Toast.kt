package com.easyeye.app.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.easyeye.app.R
import com.easyeye.app.ui.theme.LocalPalette
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import java.util.concurrent.atomic.AtomicLong

data class ToastMessage(
    val id: Long,
    val text: String,
    val tone: Tone,
)

/**
 * 轻提示：页面顶部的一条横幅，几秒后自动消失，点一下立即消失。代替系统 Toast，样式跟随主题。
 * 同一时间只显示一条，新的替换旧的。
 */
object Toaster {
    private val nextId = AtomicLong(1)
    private val _current = MutableStateFlow<ToastMessage?>(null)
    val current: StateFlow<ToastMessage?> = _current.asStateFlow()

    fun show(
        text: String,
        tone: Tone = Tone.PRIMARY,
    ) {
        if (text.isBlank()) return
        _current.value = ToastMessage(nextId.getAndIncrement(), text.trim(), tone)
    }

    fun dismiss(id: Long) = _current.update { if (it?.id == id) null else it }

    /** 错误和警告多显示一会儿 */
    internal fun durationMs(tone: Tone): Long = if (tone == Tone.DANGER || tone == Tone.WARNING) 3200 else 2400
}

/** 放在页面根部，显示在所有页面之上。 */
@Composable
fun ToastHost(modifier: Modifier = Modifier) {
    val current by Toaster.current.collectAsStateWithLifecycle()
    LaunchedEffect(current?.id) {
        val msg = current ?: return@LaunchedEffect
        delay(Toaster.durationMs(msg.tone))
        Toaster.dismiss(msg.id)
    }
    // 消失动画期间仍要画出上一条的内容
    var last by remember { mutableStateOf<ToastMessage?>(null) }
    current?.let { last = it }
    AnimatedVisibility(
        visible = current != null,
        enter = fadeIn(tween(180)) + slideInVertically(tween(220)) { -it / 2 },
        exit = fadeOut(tween(160)) + slideOutVertically(tween(180)) { -it / 2 },
        modifier = modifier,
    ) {
        val msg = last ?: return@AnimatedVisibility
        Box(
            Modifier.fillMaxWidth().statusBarsPadding().padding(top = 12.dp, start = 16.dp, end = 16.dp),
            contentAlignment = Alignment.TopCenter,
        ) {
            ToastCard(msg)
        }
    }
}

@Composable
private fun ToastCard(msg: ToastMessage) {
    val palette = LocalPalette.current
    val (soft, strong) = msg.tone.colors()
    val icon =
        when (msg.tone) {
            Tone.DANGER -> R.drawable.ic_error_outline
            Tone.SUCCESS -> R.drawable.ic_check_circle
            Tone.WARNING -> R.drawable.ic_warning
            Tone.PRIMARY, Tone.MUTED -> R.drawable.ic_info
        }
    Surface(
        onClick = { Toaster.dismiss(msg.id) },
        modifier = Modifier.widthIn(min = 148.dp, max = 420.dp).testTag("toast"),
        shape = RoundedCornerShape(14.dp),
        color = if (palette.isDark) Color(0xFF1F1F1F) else palette.surface,
        tonalElevation = 0.dp,
        // 轻提示浮在内容上方，是少数有投影的元素
        shadowElevation = 6.dp,
        border = BorderStroke(1.dp, if (msg.tone == Tone.PRIMARY || msg.tone == Tone.MUTED) palette.line else strong.copy(alpha = 0.28f)),
    ) {
        Row(
            Modifier.padding(horizontal = 14.dp, vertical = 11.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Box(Modifier.size(24.dp).background(soft, RoundedCornerShape(8.dp)), contentAlignment = Alignment.Center) {
                Icon(painterResource(icon), contentDescription = null, tint = strong, modifier = Modifier.size(16.dp))
            }
            Text(
                msg.text,
                color = palette.text,
                fontSize = 13.sp,
                lineHeight = 18.sp,
                fontWeight = FontWeight.Medium,
                maxLines = 3,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}
