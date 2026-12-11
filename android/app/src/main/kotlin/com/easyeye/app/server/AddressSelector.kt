package com.easyeye.app.server

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelChildren
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/** 探测一个地址：请求带 nonce 的 /system/info，返回通过身份校验的结果，失败或校验不通过时返回 null。 */
fun interface InfoProbe {
    suspend fun probe(
        address: String,
        server: ServerRecord,
        timeoutMs: Long,
    ): ProbeResult?
}

data class ProbeResult(
    val address: String,
    /** 服务器当前的名称，可能已在 Web 上修改 */
    val name: String,
    val version: String,
    val apiVersion: Int,
)

/**
 * 选择地址（docs/05 §3.2）：同时探测所有地址，局域网地址超时 1.5 秒，外网地址超时 5 秒；
 * 有可用的局域网地址时优先使用，否则使用最先响应的外网地址。
 */
class AddressSelector(
    private val probe: InfoProbe,
    private val lanTimeoutMs: Long = 1_500,
    private val wanTimeoutMs: Long = 5_000,
) {
    suspend fun select(server: ServerRecord): ProbeResult? =
        coroutineScope {
            val (lan, wan) = server.addresses.partition(Addresses::isLan)
            val firstWan = CompletableDeferred<ProbeResult?>()
            val wanJobs =
                wan.map { addr ->
                    async { probe.probe(addr, server, wanTimeoutMs)?.also { firstWan.complete(it) } }
                }
            // 所有外网地址都失败时，firstWan 以 null 结束
            launch {
                wanJobs.forEach { it.await() }
                firstWan.complete(null)
            }
            // 局域网地址按列表顺序优先（通常只有一个）
            val lanResults = lan.map { addr -> async { probe.probe(addr, server, lanTimeoutMs) } }
            val lanHit = lanResults.firstNotNullOfOrNull { it.await() }
            val result = lanHit ?: withTimeoutOrNull(wanTimeoutMs) { firstWan.await() }
            coroutineContext.cancelChildren()
            result
        }
}
