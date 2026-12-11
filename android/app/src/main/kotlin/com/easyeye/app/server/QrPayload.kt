package com.easyeye.app.server

import java.net.URI
import java.net.URLDecoder

/**
 * 二维码中的服务器信息（docs/05 §3.3、§4）：
 * - 登录二维码：`http://192.168.1.10:8800/?fp=<指纹>`，只有地址和指纹，不含凭据；
 * - 邀请链接：`http://192.168.1.10:8800/invite/<邀请码>?alt=<其他地址，逗号分隔>&fp=<指纹>`。
 */
data class QrPayload(
    /** 第一个是二维码的主地址 */
    val addresses: List<String>,
    val fingerprint: String,
    val inviteCode: String? = null,
)

object QrParser {
    /** 不是易家看的二维码（没有指纹，或地址无法解析）时返回 null。 */
    fun parse(text: String): QrPayload? {
        val uri = runCatching { URI(text.trim()) }.getOrNull() ?: return null
        val main = Addresses.normalize(text) ?: return null
        if (uri.scheme?.lowercase() !in setOf("http", "https")) return null
        val query = parseQuery(uri.rawQuery)
        val fp = query["fp"]?.lowercase()?.takeIf { it.length >= 16 && it.all(Char::isLetterOrDigit) } ?: return null
        val alt =
            query["alt"]
                ?.split(',')
                ?.mapNotNull { Addresses.normalize(it) }
                .orEmpty()
        val code =
            uri.rawPath
                ?.removePrefix("/")
                ?.split('/')
                ?.takeIf { it.size == 2 && it[0] == "invite" && it[1].isNotEmpty() }
                ?.let { URLDecoder.decode(it[1], "UTF-8") }
        return QrPayload((listOf(main) + alt).distinct(), fp, code)
    }

    private fun parseQuery(raw: String?): Map<String, String> =
        raw
            .orEmpty()
            .split('&')
            .filter { '=' in it }
            .associate {
                val (k, v) = it.split('=', limit = 2)
                URLDecoder.decode(k, "UTF-8") to URLDecoder.decode(v, "UTF-8")
            }
}
