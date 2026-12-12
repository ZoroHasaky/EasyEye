package com.easyeye.app.diag

import android.content.Context
import android.os.Build
import com.easyeye.app.BuildConfig
import java.io.File
import java.io.PrintWriter
import java.io.StringWriter
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter

/**
 * 本地崩溃日志（docs/05 §3.6）：未捕获的异常写成文件，只保存在本机，保留最近 5 次，
 * 用户在“我的”页通过系统分享导出。不上传，日志中不写令牌和地址。
 */
class CrashLog(
    private val dir: File,
) {
    fun install() {
        val previous = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { thread, e ->
            runCatching { write(thread, e) }
            previous?.uncaughtException(thread, e)
        }
    }

    fun files(): List<File> = dir.listFiles { f -> f.name.endsWith(SUFFIX) }?.sortedByDescending { it.name } ?: emptyList()

    /** 合并成一个文本，用于分享 */
    fun combined(): String = files().joinToString("\n\n") { it.readText() }

    fun clear() = files().forEach { it.delete() }

    internal fun write(
        thread: Thread,
        e: Throwable,
        now: LocalDateTime = LocalDateTime.now(),
    ) {
        dir.mkdirs()
        val trace = StringWriter().also { e.printStackTrace(PrintWriter(it)) }
        val text =
            buildString {
                appendLine("时间: ${now.format(DateTimeFormatter.ISO_LOCAL_DATE_TIME)}")
                appendLine("App: ${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})")
                appendLine("设备: ${Build.MANUFACTURER} ${Build.MODEL}, Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})")
                appendLine("线程: ${thread.name}")
                append(trace)
            }
        File(dir, now.format(NAME) + SUFFIX).writeText(text)
        files().drop(KEEP).forEach { it.delete() }
    }

    companion object {
        const val KEEP = 5
        private const val SUFFIX = ".txt"
        private val NAME = DateTimeFormatter.ofPattern("yyyyMMdd-HHmmss-SSS")

        fun dir(context: Context) = File(context.filesDir, "crash")
    }
}
