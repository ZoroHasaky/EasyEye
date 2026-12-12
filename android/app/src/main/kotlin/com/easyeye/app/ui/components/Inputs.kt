package com.easyeye.app.ui.components

import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyeye.app.R
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space

/**
 * 输入框：标题在输入框上方，12dp 圆角描边。[isPassword] 时右侧有显示 / 隐藏密码的按钮。
 * [tag] 加在输入框本身上（不是外层），自动化检查按它找到输入框。
 */
@Composable
fun FormField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    label: String? = null,
    @DrawableRes leadingIcon: Int? = null,
    isPassword: Boolean = false,
    enabled: Boolean = true,
    isError: Boolean = false,
    supportingText: String? = null,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
    tag: String? = null,
) {
    val palette = LocalPalette.current
    var visible by remember { mutableStateOf(false) }
    Column(modifier.fillMaxWidth()) {
        if (!label.isNullOrBlank()) {
            Text(label, fontSize = 13.sp, fontWeight = FontWeight.Medium, color = palette.text)
            Spacer(Modifier.height(6.dp))
        }
        OutlinedTextField(
            value = value,
            onValueChange = onValueChange,
            enabled = enabled,
            isError = isError,
            singleLine = true,
            placeholder = { Text(placeholder, color = palette.muted, fontSize = 14.sp) },
            leadingIcon =
                leadingIcon?.let {
                    { Icon(painterResource(it), contentDescription = null, tint = palette.muted, modifier = Modifier.size(20.dp)) }
                },
            trailingIcon =
                if (isPassword) {
                    {
                        IconButton(onClick = { visible = !visible }) {
                            Icon(
                                painterResource(if (visible) R.drawable.ic_visibility else R.drawable.ic_visibility_off),
                                contentDescription = stringResource(if (visible) R.string.hide_password else R.string.show_password),
                                tint = if (visible) palette.primaryText else palette.muted,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }
                } else {
                    null
                },
            visualTransformation = if (isPassword && !visible) PasswordVisualTransformation() else VisualTransformation.None,
            keyboardOptions = if (isPassword) keyboardOptions.copy(keyboardType = KeyboardType.Password) else keyboardOptions,
            keyboardActions = keyboardActions,
            shape = RoundedCornerShape(Radius.Md),
            colors =
                OutlinedTextFieldDefaults.colors(
                    focusedTextColor = palette.text,
                    unfocusedTextColor = palette.text,
                    disabledTextColor = palette.muted,
                    focusedContainerColor = palette.surface,
                    unfocusedContainerColor = if (palette.isDark) palette.field else palette.surfaceSubtle,
                    disabledContainerColor = palette.field,
                    errorContainerColor = palette.surface,
                    focusedBorderColor = palette.primary,
                    unfocusedBorderColor = palette.lineStrong,
                    disabledBorderColor = palette.line,
                    errorBorderColor = palette.danger,
                    cursorColor = palette.primary,
                    errorCursorColor = palette.danger,
                ),
            modifier = Modifier.fillMaxWidth().then(if (tag != null) Modifier.testTag(tag) else Modifier),
        )
        if (!supportingText.isNullOrBlank()) {
            Spacer(Modifier.height(6.dp))
            Text(supportingText, fontSize = 12.sp, lineHeight = 16.sp, color = if (isError) palette.danger else palette.muted)
        }
    }
}

/** 分段控件：2～4 个互斥选项。选中的一格是白底描边，文字用主色。[tagOf] 给每一格加 testTag。 */
@Composable
fun <T> SegmentedControl(
    options: List<T>,
    selected: T,
    label: @Composable (T) -> String,
    onSelect: (T) -> Unit,
    modifier: Modifier = Modifier,
    tagOf: ((T) -> String)? = null,
) {
    val palette = LocalPalette.current
    val track = RoundedCornerShape(Radius.Md)
    val item = RoundedCornerShape(9.dp)
    Row(
        modifier
            .clip(track)
            .background(palette.field)
            .border(1.dp, palette.line, track)
            .padding(3.dp),
        horizontalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        options.forEach { option ->
            val active = option == selected
            Box(
                Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = 40.dp)
                    .clip(item)
                    .background(if (active) palette.surface else Color.Transparent)
                    .then(if (active) Modifier.border(1.dp, palette.lineStrong, item) else Modifier)
                    .clickable { onSelect(option) }
                    .padding(horizontal = Space.Sm, vertical = Space.Sm)
                    .then(if (tagOf != null) Modifier.testTag(tagOf(option)) else Modifier),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    label(option),
                    fontSize = 13.sp,
                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                    color = if (active) palette.primaryText else palette.muted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

/** 开关行：标题、说明、开关，整行可点。[tag] 加在开关上。 */
@Composable
fun SwitchRow(
    title: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    @DrawableRes icon: Int? = null,
    enabled: Boolean = true,
    tag: String? = null,
) {
    val palette = LocalPalette.current
    Row(
        modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp)
            .clickable(enabled = enabled) { onCheckedChange(!checked) }
            .padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (icon != null) {
            Icon(painterResource(icon), contentDescription = null, tint = palette.primaryText, modifier = Modifier.size(20.dp))
            Spacer(Modifier.width(Space.Md))
        }
        Column(Modifier.weight(1f)) {
            Text(title, fontSize = 14.sp, fontWeight = FontWeight.Medium, color = palette.text)
            if (!subtitle.isNullOrBlank()) {
                Spacer(Modifier.height(2.dp))
                Text(subtitle, fontSize = 12.sp, lineHeight = 16.sp, color = palette.muted)
            }
        }
        Spacer(Modifier.width(Space.Md))
        Switch(
            checked = checked,
            onCheckedChange = onCheckedChange,
            enabled = enabled,
            colors =
                SwitchDefaults.colors(
                    checkedThumbColor = Color.White,
                    checkedTrackColor = palette.primary,
                    uncheckedThumbColor = palette.muted,
                    uncheckedTrackColor = palette.field,
                    uncheckedBorderColor = palette.lineStrong,
                ),
            modifier = if (tag != null) Modifier.testTag(tag) else Modifier,
        )
    }
}
