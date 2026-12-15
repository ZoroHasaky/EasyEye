package com.easyeye.app.ui.components

import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyeye.app.R
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space

/** 状态胶囊：浅色底上一个圆点加文字 */
@Composable
fun StatusPill(
    label: String,
    tone: Tone,
    modifier: Modifier = Modifier,
) {
    val (bg, fg) = tone.colors()
    Row(
        modifier.background(bg, RoundedCornerShape(Radius.Pill)).padding(horizontal = 8.dp, vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Box(Modifier.size(6.dp).background(fg, CircleShape))
        Text(label, fontSize = 11.sp, lineHeight = 14.sp, fontWeight = FontWeight.Medium, color = fg, maxLines = 1)
    }
}

/**
 * 设置行：图标、标题，右侧是当前值或状态，最后是箭头。[selected] 用在平板双栏里标出右栏正在显示的一项；
 * [onClick] 为 null 时只显示信息，没有箭头。
 */
@Composable
fun MenuRow(
    @DrawableRes icon: Int,
    title: String,
    modifier: Modifier = Modifier,
    selected: Boolean = false,
    danger: Boolean = false,
    enabled: Boolean = true,
    trailingText: String? = null,
    trailing: (@Composable () -> Unit)? = null,
    onClick: (() -> Unit)? = null,
) {
    val palette = LocalPalette.current
    val accent = if (danger) palette.danger else palette.primaryText
    Row(
        modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp)
            .clip(RoundedCornerShape(Radius.Sm))
            .background(if (selected) palette.primarySoft else Color.Transparent)
            .then(if (onClick != null) Modifier.clickable(enabled = enabled, onClick = onClick) else Modifier)
            .padding(horizontal = if (selected) 8.dp else 0.dp, vertical = 8.dp)
            .alpha(if (enabled) 1f else 0.5f),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(painterResource(icon), contentDescription = null, tint = accent, modifier = Modifier.size(20.dp))
        Spacer(Modifier.width(Space.Md))
        Text(
            title,
            fontSize = 14.sp,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            color =
                when {
                    danger -> palette.danger
                    selected -> palette.primaryText
                    else -> palette.text
                },
            modifier = Modifier.weight(1f),
        )
        if (trailing != null) {
            trailing()
            Spacer(Modifier.width(6.dp))
        } else if (!trailingText.isNullOrBlank()) {
            Text(
                trailingText,
                fontSize = 12.sp,
                color = palette.muted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.widthIn(max = 160.dp),
            )
            Spacer(Modifier.width(6.dp))
        }
        if (onClick != null) {
            Icon(
                painterResource(R.drawable.ic_chevron_right),
                contentDescription = null,
                tint = palette.muted,
                modifier = Modifier.size(18.dp),
            )
        }
    }
}

/** 信息行：左边是灰色的名称，右边是值或自定义内容 */
@Composable
fun InfoRow(
    label: String,
    modifier: Modifier = Modifier,
    @DrawableRes icon: Int? = null,
    value: String? = null,
    mono: Boolean = false,
    trailing: (@Composable () -> Unit)? = null,
) {
    val palette = LocalPalette.current
    Row(
        modifier.fillMaxWidth().defaultMinSize(minHeight = 44.dp).padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) {
            Icon(painterResource(icon), contentDescription = null, tint = palette.muted, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(10.dp))
        }
        Text(label, fontSize = 14.sp, color = palette.muted, modifier = Modifier.weight(1f))
        Spacer(Modifier.width(Space.Md))
        if (trailing != null) {
            trailing()
        } else if (value != null) {
            Text(
                value,
                fontSize = if (mono) 13.sp else 14.sp,
                fontWeight = FontWeight.Medium,
                fontFamily = if (mono) FontFamily.Monospace else null,
                color = palette.text,
                textAlign = TextAlign.End,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/** 快捷操作磁贴：图标底板加名称，两列排布 */
@Composable
fun ToolTile(
    @DrawableRes icon: Int,
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    /** false 时图标用灰色底，表示这一项当前是关着的（例如已静音） */
    highlighted: Boolean = true,
) {
    val palette = LocalPalette.current
    FlatCard(
        modifier = modifier.alpha(if (enabled) 1f else 0.5f),
        onClick = onClick,
        enabled = enabled,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 14.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconBadge(
                icon,
                container = if (highlighted) palette.primarySoft else palette.field,
                tint = if (highlighted) palette.primaryText else palette.muted,
            )
            Spacer(Modifier.width(10.dp))
            Text(
                label,
                fontSize = 14.sp,
                fontWeight = FontWeight.Medium,
                color = palette.text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/** 可选项：选中时浅主色底、主色描边、右侧打勾。用在底部面板的选择列表里。[enabled] 为 false 时变淡、不能点 */
@Composable
fun OptionRow(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    @DrawableRes icon: Int? = null,
    enabled: Boolean = true,
) {
    val palette = LocalPalette.current
    val shape = RoundedCornerShape(Radius.Md)
    Row(
        modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp)
            .alpha(if (enabled) 1f else 0.55f)
            .clip(shape)
            .background(if (selected) palette.primarySoft else palette.field)
            .border(1.dp, if (selected) palette.primary else palette.line, shape)
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) {
            Icon(
                painterResource(icon),
                contentDescription = null,
                tint = if (selected) palette.primaryText else palette.muted,
                modifier = Modifier.size(18.dp),
            )
            Spacer(Modifier.width(10.dp))
        }
        Column(Modifier.weight(1f)) {
            Text(
                label,
                fontSize = 14.sp,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                color = palette.text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (!subtitle.isNullOrBlank()) {
                Text(subtitle, fontSize = 12.sp, color = palette.muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        if (selected) {
            Icon(
                painterResource(R.drawable.ic_check),
                contentDescription = null,
                tint = palette.primaryText,
                modifier = Modifier.size(18.dp),
            )
        }
    }
}

/** 页面内的提示条：错误、警告或说明，右侧可以放一个操作 */
@Composable
fun Banner(
    text: String,
    tone: Tone,
    modifier: Modifier = Modifier,
    action: (@Composable () -> Unit)? = null,
) {
    val (bg, fg) = tone.colors()
    val shape = RoundedCornerShape(Radius.Md)
    Row(
        modifier
            .fillMaxWidth()
            .background(
                bg,
                shape,
            ).border(1.dp, fg.copy(alpha = 0.3f), shape)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            painterResource(if (tone == Tone.DANGER || tone == Tone.WARNING) R.drawable.ic_error_outline else R.drawable.ic_info),
            contentDescription = null,
            tint = fg,
            modifier = Modifier.size(18.dp),
        )
        Spacer(Modifier.width(Space.Sm))
        Text(
            text,
            fontSize = 13.sp,
            lineHeight = 18.sp,
            color =
                if (tone ==
                    Tone.MUTED
                ) {
                    fg
                } else {
                    LocalPalette.current.text
                },
            modifier = Modifier.weight(1f),
        )
        action?.invoke()
    }
}

/** 空状态：居中的卡片，图标、标题、说明，可以带一个按钮 */
@Composable
fun EmptyState(
    @DrawableRes icon: Int,
    title: String,
    modifier: Modifier = Modifier,
    description: String? = null,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null,
    maxWidth: Dp = 420.dp,
) {
    val palette = LocalPalette.current
    Box(modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
        FlatCard(Modifier.widthIn(max = maxWidth).fillMaxWidth()) {
            Column(Modifier.fillMaxWidth().padding(vertical = Space.Sm), horizontalAlignment = Alignment.CenterHorizontally) {
                IconBadge(icon, size = 48.dp, iconSize = 24.dp)
                Spacer(Modifier.height(Space.Md))
                Text(title, fontSize = 16.sp, fontWeight = FontWeight.SemiBold, color = palette.text, textAlign = TextAlign.Center)
                if (!description.isNullOrBlank()) {
                    Spacer(Modifier.height(6.dp))
                    Text(description, fontSize = 13.sp, lineHeight = 18.sp, color = palette.muted, textAlign = TextAlign.Center)
                }
                if (actionLabel != null && onAction != null) {
                    Spacer(Modifier.height(Space.Lg))
                    SecondaryButton(actionLabel, onAction, Modifier.widthIn(max = 260.dp).fillMaxWidth())
                }
            }
        }
    }
}
