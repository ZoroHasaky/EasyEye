package com.easyeye.app.playback

import java.util.Locale

/** 一个录像文件（约 15 分钟一段）。删除录像时按它勾选（docs/03 §6.5、docs/05 §3.4）。 */
data class RecordingFile(
    val id: Long,
    val start: Long,
    val end: Long,
    val sizeBytes: Long,
    val status: Status,
) {
    enum class Status { COMPLETE, RECORDING, DAMAGED }

    /** 正在写入的文件录完后才能删 */
    val deletable: Boolean get() = status != Status.RECORDING
}

/** 勾选的录像：段数、合计大小、最早的开始和最晚的结束 */
data class Selection(
    val count: Int,
    val bytes: Long,
    val start: Long,
    val end: Long,
)

/** 删除录像面板的勾选逻辑，与 Web 的 RecordingDeleteDialog 相同。 */
object RecordingSelection {
    /** 打开面板时默认勾上正在播放的那一段 */
    fun preselect(
        files: List<RecordingFile>,
        position: Long?,
    ): Set<Long> = files.firstOrNull { it.deletable && position != null && playing(it, position) }?.let { setOf(it.id) } ?: emptySet()

    fun playing(
        f: RecordingFile,
        position: Long?,
    ) = position != null && position in f.start..f.end

    fun hasMotion(
        f: RecordingFile,
        motion: List<Range>,
    ) = motion.any { it.start < f.end && it.end > f.start }

    /** 勾上或取消一段；正在写入的不能勾 */
    fun toggle(
        files: List<RecordingFile>,
        selected: Set<Long>,
        id: Long,
    ): Set<Long> =
        when {
            id in selected -> selected - id
            files.any { it.id == id && it.deletable } -> selected + id
            else -> selected
        }

    /** 全选：所有能删的 */
    fun all(files: List<RecordingFile>): Set<Long> = files.filter { it.deletable }.map { it.id }.toSet()

    fun allSelected(
        files: List<RecordingFile>,
        selected: Set<Long>,
    ): Boolean {
        val all = all(files)
        return all.isNotEmpty() && selected.containsAll(all)
    }

    fun summary(
        files: List<RecordingFile>,
        selected: Set<Long>,
    ): Selection? {
        val chosen = files.filter { it.id in selected && it.deletable }
        if (chosen.isEmpty()) return null
        return Selection(chosen.size, chosen.sumOf { it.sizeBytes }, chosen.minOf { it.start }, chosen.maxOf { it.end })
    }

    /** 按 1024 进位显示大小，例如 1.1 GB、380 MB，与 Web 和 NAS 系统界面一致 */
    fun bytes(n: Long): String {
        var v = n.toDouble()
        var i = 0
        while (v >= KB && i < UNITS.size - 1) {
            v /= KB
            i++
        }
        val digits = if (v >= 100 || i == 0) 0 else 1
        return "%.${digits}f %s".format(Locale.ROOT, v, UNITS[i])
    }

    private const val KB = 1024.0
    private val UNITS = listOf("B", "KB", "MB", "GB", "TB")
}
