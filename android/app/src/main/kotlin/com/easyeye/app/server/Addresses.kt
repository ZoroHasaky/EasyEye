package com.easyeye.app.server

import java.net.URI

/** 地址的规整和分类（局域网 / 外网），用于选择地址（docs/05 §3.2）和公网明文 HTTP 提示（docs/04 §6.2）。 */
object Addresses {
    /**
     * 把用户输入或二维码中的地址规整为 scheme://host[:port]。
     * 没写协议时用 http；去掉路径、查询和末尾的斜杠。无法解析时返回 null。
     */
    fun normalize(input: String): String? {
        val s = input.trim().let { if ("://" in it) it else "http://$it" }
        val uri = runCatching { URI(s) }.getOrNull() ?: return null
        val scheme = uri.scheme?.lowercase()
        if (scheme != "http" && scheme != "https") return null
        val host = uri.host ?: return null
        val port = if (uri.port == -1) "" else ":${uri.port}"
        return "$scheme://$host$port"
    }

    fun isLan(address: String): Boolean {
        val host = runCatching { URI(address).host }.getOrNull()?.lowercase()?.removeSurrounding("[", "]") ?: return false
        if (host.endsWith(".local") || host == "localhost") return true
        if (':' in host) return isLanV6(host)
        val parts = host.split('.').map { it.toIntOrNull() ?: return false }
        if (parts.size != 4) return false
        val (a, b) = parts
        return a == 10 ||
            a == 127 ||
            (a == 172 && b in 16..31) ||
            (a == 192 && b == 168) ||
            (a == 169 && b == 254)
        // 100.64.0.0/10 是运营商级 NAT，也是 Tailscale 等组网工具的地址段，按外网处理（超时更长）
    }

    // fc00::/7（ULA）、fe80::/10（链路本地）、::1
    private fun isLanV6(host: String): Boolean {
        if (host == "::1") return true
        val first = host.substringBefore(':').ifEmpty { return false }.toIntOrNull(16) ?: return false
        return (first and 0xfe00) == 0xfc00 || (first and 0xffc0) == 0xfe80
    }
}
