package com.easyeye.app.me

/**
 * 检查更新和版本兼容（docs/05 §3.6）。版本号是 SemVer，比较主、次、修订号；预发布后缀（-dev 等）视为更低。
 */
object Versions {
    enum class Advice {
        /** 已是最新，或服务器没有内置 APK */
        NONE,

        /** 服务器内置了更新的 App */
        UPDATE_AVAILABLE,

        /** App 低于服务器要求的最低版本，必须更新 */
        UPDATE_REQUIRED,

        /** 服务器低于 App 要求的最低版本，请升级服务器 */
        SERVER_TOO_OLD,
    }

    /** App 要求的服务器最低版本。接口有不兼容的改动时提高 */
    const val MIN_SERVER_VERSION = "0.0.0"

    fun advice(
        app: String,
        server: String,
        serverApp: String?,
        minApp: String?,
    ): Advice =
        when {
            // 开发版（0.0.0-dev）不参与版本检查：本地构建的服务器或 App 都是这个版本号
            isDev(app) || isDev(server) -> Advice.NONE
            compare(server, MIN_SERVER_VERSION) < 0 -> Advice.SERVER_TOO_OLD
            minApp != null && compare(app, minApp) < 0 -> Advice.UPDATE_REQUIRED
            serverApp != null && compare(serverApp, app) > 0 -> Advice.UPDATE_AVAILABLE
            else -> Advice.NONE
        }

    fun isDev(v: String) = v.startsWith(DEV)

    private const val DEV = "0.0.0-dev"

    fun compare(
        a: String,
        b: String,
    ): Int {
        val pa = parse(a)
        val pb = parse(b)
        for (i in 0 until PARTS) {
            val c = pa.numbers[i].compareTo(pb.numbers[i])
            if (c != 0) return c
        }
        // 1.0.0-dev < 1.0.0
        return when {
            pa.pre == pb.pre -> 0
            pa.pre -> -1
            else -> 1
        }
    }

    private const val PARTS = 3

    private class Parsed(
        val numbers: List<Int>,
        val pre: Boolean,
    )

    private fun parse(v: String): Parsed {
        val core = v.trim().removePrefix("v").substringBefore('+')
        val main = core.substringBefore('-')
        val nums = main.split('.').map { it.toIntOrNull() ?: 0 }
        return Parsed(List(PARTS) { nums.getOrElse(it) { 0 } }, pre = '-' in core)
    }
}
