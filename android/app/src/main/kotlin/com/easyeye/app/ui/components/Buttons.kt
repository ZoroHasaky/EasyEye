package com.easyeye.app.ui.components

import androidx.annotation.DrawableRes
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space

private val NoElevation
    @Composable get() = ButtonDefaults.buttonElevation(0.dp, 0.dp, 0.dp, 0.dp, 0.dp)

/** 主按钮：品牌色填充，48dp 高，没有阴影。[busy] 时显示转圈并禁用。 */
@Composable
fun PrimaryButton(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    busy: Boolean = false,
    height: Dp = 48.dp,
    shape: Shape = RoundedCornerShape(Radius.Md),
    @DrawableRes trailingIcon: Int? = null,
) {
    val palette = LocalPalette.current
    Button(
        onClick = onClick,
        enabled = enabled && !busy,
        shape = shape,
        elevation = NoElevation,
        colors =
            ButtonDefaults.buttonColors(
                containerColor = palette.primary,
                contentColor = Color.White,
                disabledContainerColor = palette.line,
                disabledContentColor = palette.muted,
            ),
        modifier = modifier.height(height),
    ) {
        if (busy) {
            CircularProgressIndicator(Modifier.size(18.dp), color = palette.muted, strokeWidth = 2.dp)
            Spacer(Modifier.width(Space.Sm))
        }
        Text(label, fontSize = 15.sp, fontWeight = FontWeight.Medium, maxLines = 1)
        if (trailingIcon != null) {
            Spacer(Modifier.width(6.dp))
            Icon(painterResource(trailingIcon), contentDescription = null, modifier = Modifier.size(18.dp))
        }
    }
}

/** 次按钮：白底加描边 */
@Composable
fun SecondaryButton(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    height: Dp = 48.dp,
    textColor: Color = LocalPalette.current.text,
) {
    val palette = LocalPalette.current
    OutlinedButton(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(Radius.Md),
        border = BorderStroke(1.dp, palette.lineStrong),
        colors =
            ButtonDefaults.outlinedButtonColors(
                containerColor = palette.surface,
                contentColor = textColor,
                disabledContentColor = palette.muted,
            ),
        modifier = modifier.height(height),
    ) {
        Text(label, fontSize = 15.sp, fontWeight = FontWeight.Medium, maxLines = 1)
    }
}

/** 危险操作按钮：浅红底、红字 */
@Composable
fun DangerButton(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    height: Dp = 48.dp,
) {
    val palette = LocalPalette.current
    OutlinedButton(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(Radius.Md),
        border = BorderStroke(1.dp, palette.danger.copy(alpha = 0.35f)),
        colors = ButtonDefaults.outlinedButtonColors(containerColor = palette.dangerSoft, contentColor = palette.danger),
        modifier = modifier.height(height),
    ) {
        Text(label, fontSize = 15.sp, fontWeight = FontWeight.Medium, maxLines = 1)
    }
}

/** 文字链接：主色文字，用在卡片标题右侧或表单下方 */
@Composable
fun TextLink(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    color: Color = LocalPalette.current.primaryText,
    fontSize: Int = 13,
) {
    Text(
        label,
        fontSize = fontSize.sp,
        fontWeight = FontWeight.Medium,
        color = if (enabled) color else LocalPalette.current.muted.copy(alpha = 0.5f),
        modifier =
            modifier
                .clip(RoundedCornerShape(Radius.Sm))
                .clickable(enabled = enabled, onClick = onClick)
                .padding(horizontal = 6.dp, vertical = 4.dp),
    )
}

/** 胶囊：白底描边的小按钮，左侧可以放图标或状态点，右侧可以放一个箭头。用于服务器、摄像头的切换入口。 */
@Composable
fun OutlinePill(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    @DrawableRes icon: Int? = null,
    dot: Color? = null,
    @DrawableRes trailingIcon: Int? = null,
    maxTextWidth: Dp = 160.dp,
) {
    val palette = LocalPalette.current
    val shape = RoundedCornerShape(Radius.Pill)
    Row(
        modifier
            .height(32.dp)
            .clip(shape)
            .background(palette.surface)
            .border(1.dp, palette.line, shape)
            .clickable(onClick = onClick)
            .padding(horizontal = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (dot != null) Box(Modifier.size(7.dp).background(dot, CircleShape))
        if (icon !=
            null
        ) {
            Icon(painterResource(icon), contentDescription = null, tint = palette.primaryText, modifier = Modifier.size(14.dp))
        }
        Text(
            text,
            fontSize = 12.sp,
            lineHeight = 16.sp,
            fontWeight = FontWeight.Medium,
            color = palette.text,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = maxTextWidth),
        )
        if (trailingIcon != null) {
            Icon(painterResource(trailingIcon), contentDescription = null, tint = palette.muted, modifier = Modifier.size(16.dp))
        }
    }
}

/** 筛选标签：选中的是白底描边的胶囊，没选中的只有文字 */
@Composable
fun FilterPill(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val palette = LocalPalette.current
    val shape = RoundedCornerShape(Radius.Pill)
    Box(
        modifier
            .height(30.dp)
            .clip(shape)
            .background(if (selected) palette.surface else Color.Transparent)
            .then(if (selected) Modifier.border(1.dp, palette.lineStrong, shape) else Modifier)
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            label,
            fontSize = 12.sp,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            color = if (selected) palette.text else palette.muted,
            maxLines = 1,
        )
    }
}

/** 圆形图标按钮：白底描边，用在标题栏和卡片里 */
@Composable
fun RoundIconButton(
    @DrawableRes icon: Int,
    contentDescription: String?,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    size: Dp = 32.dp,
    iconSize: Dp = 16.dp,
    enabled: Boolean = true,
    outlined: Boolean = true,
    tint: Color = LocalPalette.current.text,
) {
    val palette = LocalPalette.current
    Box(
        modifier
            .size(size)
            .clip(CircleShape)
            .background(if (outlined) palette.surface else palette.field)
            .then(if (outlined) Modifier.border(1.dp, palette.line, CircleShape) else Modifier)
            .clickable(enabled = enabled, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Icon(
            painterResource(icon),
            contentDescription = contentDescription,
            tint = if (enabled) tint else palette.muted.copy(alpha = 0.4f),
            modifier = Modifier.size(iconSize),
        )
    }
}

/** 小号操作标签：浅灰底加描边，图标加文字。用在摄像头卡片上 */
@Composable
fun ActionChip(
    label: String,
    @DrawableRes icon: Int,
    modifier: Modifier = Modifier,
) {
    val palette = LocalPalette.current
    val shape = RoundedCornerShape(Radius.Sm)
    Row(
        modifier.background(palette.field, shape).border(1.dp, palette.line, shape).padding(horizontal = 8.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        Icon(painterResource(icon), contentDescription = null, tint = palette.primaryText, modifier = Modifier.size(14.dp))
        Text(label, fontSize = 11.sp, lineHeight = 14.sp, fontWeight = FontWeight.Medium, color = palette.text, maxLines = 1)
    }
}
