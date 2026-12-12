package com.easyeye.app.server

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.Handler
import android.os.Looper
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.callbackFlow
import java.net.Inet6Address

/** 局域网中发现的服务器（mDNS 的 TXT 记录，docs/03 §9.4）。 */
data class FoundServer(
    val id: String,
    val name: String,
    /** 形如 http://192.168.1.10:8800 */
    val address: String,
)

/**
 * 局域网发现（docs/05 §3.3）：用 NsdManager 搜索 `_easyeye._tcp` 服务，逐个解析出地址。
 * 只是列出候选，点击后仍按手动输入的流程核对指纹，发现的结果本身不可信（任何设备都能广播同样的名称）。
 * 只在添加服务器页面可见时搜索。
 */
class ServerDiscovery(
    context: Context,
) {
    private val nsd = context.getSystemService(NsdManager::class.java)

    fun servers(): Flow<List<FoundServer>> =
        callbackFlow {
            val main = Handler(Looper.getMainLooper())
            val found = linkedMapOf<String, FoundServer>()
            // Android 13 及以下同一时间只能解析一个服务，排队逐个解析
            val queue = ArrayDeque<NsdServiceInfo>()
            var resolving = false

            fun next() {
                if (resolving) return
                val info = queue.removeFirstOrNull() ?: return
                resolving = true
                @Suppress("DEPRECATION")
                nsd.resolveService(
                    info,
                    object : NsdManager.ResolveListener {
                        override fun onResolveFailed(
                            s: NsdServiceInfo,
                            errorCode: Int,
                        ) {
                            main.post {
                                resolving = false
                                next()
                            }
                        }

                        override fun onServiceResolved(s: NsdServiceInfo) {
                            main.post {
                                resolving = false
                                parse(s)?.let {
                                    found[it.id] = it
                                    trySend(found.values.toList())
                                }
                                next()
                            }
                        }
                    },
                )
            }

            val listener =
                object : NsdManager.DiscoveryListener {
                    override fun onDiscoveryStarted(serviceType: String) = Unit

                    override fun onDiscoveryStopped(serviceType: String) = Unit

                    override fun onStartDiscoveryFailed(
                        serviceType: String,
                        errorCode: Int,
                    ) = Unit

                    override fun onStopDiscoveryFailed(
                        serviceType: String,
                        errorCode: Int,
                    ) = Unit

                    override fun onServiceFound(info: NsdServiceInfo) {
                        main.post {
                            queue.addLast(info)
                            next()
                        }
                    }

                    override fun onServiceLost(info: NsdServiceInfo) {
                        main.post {
                            // 实例名是“服务器名称 (ID 前 8 位)”，按名称去掉
                            if (found.values.removeAll { info.serviceName.endsWith("(${it.id.take(ID_PREFIX)})") }) {
                                trySend(found.values.toList())
                            }
                        }
                    }
                }
            trySend(emptyList())
            nsd.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, listener)
            awaitClose { runCatching { nsd.stopServiceDiscovery(listener) } }
        }

    companion object {
        const val SERVICE_TYPE = "_easyeye._tcp"
        private const val ID_PREFIX = 8

        internal fun parse(s: NsdServiceInfo): FoundServer? {
            @Suppress("DEPRECATION")
            val host = s.host ?: return null
            val id = s.attributes["id"]?.decodeToString() ?: return null
            val name = s.attributes["name"]?.decodeToString() ?: s.serviceName
            return FoundServer(id, name, address(host.hostAddress ?: return null, s.port, host is Inet6Address))
        }

        /** 拼出地址；IPv6 加方括号，去掉 %网卡 后缀 */
        fun address(
            host: String,
            port: Int,
            v6: Boolean,
        ): String = if (v6) "http://[${host.substringBefore('%')}]:$port" else "http://$host:$port"
    }
}
