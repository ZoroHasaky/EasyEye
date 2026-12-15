package com.easyeye.app.ui.playback

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.easyeye.app.R
import com.easyeye.app.net.ApiError
import com.easyeye.app.playback.HomeTime
import com.easyeye.app.playback.RecordingFile
import com.easyeye.app.playback.RecordingSelection
import com.easyeye.app.ui.components.AppDialog
import com.easyeye.app.ui.components.AppSheet
import com.easyeye.app.ui.components.Banner
import com.easyeye.app.ui.components.DangerButton
import com.easyeye.app.ui.components.OptionRow
import com.easyeye.app.ui.components.Tone
import com.easyeye.app.ui.onboarding.errorText
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Space

/**
 * 删除录像（docs/05 §3.4，docs/03 §6.5）：这一天的录像段（约 15 分钟一段）勾选后整段删除，删除前再确认一次。
 * 正在录的那一段不能勾。全选和删除按钮放在列表上面，列表很长时不用滚到底。
 */
@Composable
fun DeleteRecordingsSheet(
    state: DeleteUi,
    camera: String,
    ui: PlaybackUi,
    position: Long?,
    onToggle: (Long) -> Unit,
    onToggleAll: () -> Unit,
    onDelete: () -> Unit,
    onDismiss: () -> Unit,
) {
    val palette = LocalPalette.current
    var confirm by remember { mutableStateOf(false) }
    val summary = RecordingSelection.summary(state.files, state.selected)
    val at = timeLabel(ui)
    AppSheet(onDismiss = onDismiss, title = stringResource(R.string.pb_delete)) {
        val day = stringResource(R.string.pb_day, ui.date.monthValue, ui.date.dayOfMonth, weekday(ui.date.dayOfWeek))
        Text("$camera · $day", fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = palette.text)
        Text(stringResource(R.string.pb_delete_help), fontSize = 12.sp, color = palette.muted, modifier = Modifier.padding(top = 4.dp))
        Spacer(Modifier.height(Space.Md))
        when {
            state.loading ->
                Box(Modifier.fillMaxWidth().padding(vertical = Space.Lg), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(Modifier.size(24.dp), color = palette.primary, strokeWidth = 2.dp)
                }

            state.files.isEmpty() && state.error == null ->
                Text(stringResource(R.string.pb_no_recording_day), fontSize = 14.sp, color = palette.muted)

            else ->
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    val all = state.files.filter { it.deletable }
                    OptionRow(
                        stringResource(R.string.pb_delete_all),
                        selected = RecordingSelection.allSelected(state.files, state.selected),
                        onClick = onToggleAll,
                        subtitle = RecordingSelection.bytes(all.sumOf { it.sizeBytes }),
                        enabled = all.isNotEmpty(),
                        modifier = Modifier.testTag("pb-delete-all"),
                    )
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(
                            summary?.let {
                                stringResource(
                                    R.string.pb_delete_summary,
                                    it.count,
                                    RecordingSelection.bytes(it.bytes),
                                    at(it.start),
                                    at(it.end),
                                )
                            } ?: stringResource(R.string.pb_delete_none),
                            fontSize = 12.sp,
                            color = palette.muted,
                            modifier = Modifier.weight(1f).testTag("pb-delete-summary"),
                        )
                        Spacer(Modifier.size(Space.Sm))
                        DangerButton(
                            stringResource(R.string.pb_delete_action),
                            onClick = { confirm = true },
                            enabled = summary != null && !state.busy,
                            height = 40.dp,
                            modifier = Modifier.testTag("pb-delete-go"),
                        )
                    }
                    state.files.forEach { f ->
                        OptionRow(
                            "${at(f.start)} – ${if (f.deletable) at(f.end) else stringResource(R.string.pb_delete_now)}",
                            selected = f.id in state.selected,
                            onClick = { onToggle(f.id) },
                            subtitle = details(f, ui, position),
                            enabled = f.deletable,
                            modifier = Modifier.testTag("pb-rec-${f.id}"),
                        )
                    }
                }
        }
        state.error?.let {
            Spacer(Modifier.height(Space.Md))
            Banner(errorText(ApiError(0, it)), Tone.DANGER)
        }
    }
    if (confirm && summary != null) {
        AppDialog(
            title = stringResource(R.string.pb_delete),
            message =
                stringResource(
                    R.string.pb_delete_confirm,
                    camera,
                    at(summary.start),
                    at(summary.end),
                    summary.count,
                    RecordingSelection.bytes(summary.bytes),
                ),
            confirmLabel = stringResource(R.string.pb_delete_action),
            dismissLabel = stringResource(R.string.cancel),
            onConfirm = {
                confirm = false
                onDelete()
            },
            onDismiss = { confirm = false },
            destructive = true,
            confirmTag = "pb-delete-ok",
        )
    }
}

/** 时:分；不在这一天的带上日期（前一天晚上开始、跨过零点的录像），这一天结束时写 24:00 */
@Composable
private fun timeLabel(ui: PlaybackUi): (Long) -> String {
    val otherDay = stringResource(R.string.pb_delete_other_day)
    return { ms ->
        val hm = HomeTime.hourMinute(ms, ui.zone)
        val d = HomeTime.dayOf(ms, ui.zone)
        when {
            ms == ui.dayTo -> "24:00"
            d == ui.date -> hm
            else -> otherDay.format(d.monthValue, d.dayOfMonth, hm)
        }
    }
}

/** 大小和标记：正在播放、有移动、已损坏；正在录的那一段说明录完后才能删 */
@Composable
private fun details(
    f: RecordingFile,
    ui: PlaybackUi,
    position: Long?,
): String {
    if (!f.deletable) return stringResource(R.string.pb_delete_recording)
    val parts = mutableListOf(RecordingSelection.bytes(f.sizeBytes))
    if (RecordingSelection.playing(f, position)) parts += stringResource(R.string.pb_delete_playing)
    if (RecordingSelection.hasMotion(f, ui.motion)) parts += stringResource(R.string.pb_delete_motion)
    if (f.status == RecordingFile.Status.DAMAGED) parts += stringResource(R.string.pb_delete_damaged)
    return parts.joinToString(" · ")
}
