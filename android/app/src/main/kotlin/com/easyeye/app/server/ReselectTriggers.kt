package com.easyeye.app.server

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner

/**
 * 回到前台和网络变化时重新选择地址（docs/05 §3.2）。
 * 只在前台监听网络：后台不保持连接，也不消耗流量（docs/05 §3.5）。
 */
class ReselectTriggers(
    context: Context,
    private val connection: ConnectionManager,
) : DefaultLifecycleObserver {
    private val cm = context.getSystemService(ConnectivityManager::class.java)

    // 默认网络切换（Wi-Fi ↔ 移动数据）、同一网络的属性变化（例如连上了另一个 Wi-Fi）都会回调。
    // 注册回调时会先回调一次当前网络，与 onStart 中的选择合并（ConnectionManager 只执行最后一次）
    private val callback =
        object : ConnectivityManager.NetworkCallback() {
            private var last: Network? = null

            override fun onAvailable(network: Network) {
                if (network != last) {
                    last = network
                    connection.reselect()
                }
            }

            override fun onLost(network: Network) {
                if (network == last) {
                    last = null
                    connection.reselect()
                }
            }
        }

    fun install() {
        ProcessLifecycleOwner.get().lifecycle.addObserver(this)
    }

    override fun onStart(owner: LifecycleOwner) {
        connection.reselect()
        cm.registerDefaultNetworkCallback(callback)
    }

    override fun onStop(owner: LifecycleOwner) {
        runCatching { cm.unregisterNetworkCallback(callback) }
    }
}
