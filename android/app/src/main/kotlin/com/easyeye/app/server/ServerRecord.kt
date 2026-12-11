package com.easyeye.app.server

import kotlinx.serialization.Serializable

/**
 * 本地保存的一台服务器（docs/05 §3.2）。v1 只支持添加一个服务器，但数据结构按多服务器设计（01 A-05）。
 * 整份数据加密后保存（[com.easyeye.app.data.ServerStore]）。
 */
@Serializable
data class ServerRecord(
    val serverId: String,
    val name: String,
    /** SPKI DER 的 Base64，首次添加时保存，之后用它验证每个地址 */
    val publicKey: String,
    /** 地址列表，形如 http://192.168.1.10:8800，不含 /api/v1 */
    val addresses: List<String>,
    val tokens: Tokens? = null,
)

@Serializable
data class Tokens(
    val accessToken: String,
    val refreshToken: String,
)

@Serializable
data class ServerList(
    val servers: List<ServerRecord> = emptyList(),
    /** 当前使用的服务器 ID */
    val currentId: String? = null,
) {
    val current: ServerRecord? get() = servers.firstOrNull { it.serverId == currentId }
}
