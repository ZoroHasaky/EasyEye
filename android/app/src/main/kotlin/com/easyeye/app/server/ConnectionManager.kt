package com.easyeye.app.server

import com.easyeye.app.data.ServerStore
import com.easyeye.app.net.CurrentServer
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.onStart
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking

/** 与当前服务器的连接状态。 */
data class Connection(
    val server: ServerRecord? = null,
    val status: Status = Status.LOADING,
    /** 通过身份校验的地址 */
    val address: String? = null,
    val probe: ProbeResult? = null,
    /** 用户自己退出了登录（登录页不显示“会话已失效”） */
    val loggedOut: Boolean = false,
) {
    enum class Status {
        /** 正在读取本地保存的服务器 */
        LOADING,

        /** 还没有添加服务器 */
        NO_SERVER,

        /** 正在选择地址 */
        CONNECTING,
        CONNECTED,

        /** 所有地址都连不上，或都没有通过身份校验 */
        UNREACHABLE,
    }

    val loggedIn: Boolean get() = server?.tokens != null
}

/**
 * 管理当前服务器、地址选择和令牌（docs/05 §3.2）。
 *
 * 在 App 启动、回到前台、网络变化、当前地址请求失败时重新选择地址。重新选择期间先清空当前地址，
 * 新地址通过身份校验前不发出带令牌的请求：网络切换后，原来的局域网地址可能已经是别的设备。
 */
class ConnectionManager(
    private val store: ServerStore,
    private val selector: AddressSelector,
    private val scope: CoroutineScope,
) : CurrentServer {
    private val _state = MutableStateFlow(Connection())
    val state: StateFlow<Connection> = _state.asStateFlow()

    private val triggers = MutableSharedFlow<Unit>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)

    override val address: String? get() = _state.value.address
    override val tokens: Tokens? get() = _state.value.server?.tokens

    fun start() {
        scope.launch {
            val server = store.current()
            _state.value = Connection(server, if (server == null) Connection.Status.NO_SERVER else Connection.Status.CONNECTING)
            triggers.onStart { emit(Unit) }.collectLatest { select() }
        }
    }

    /** 请求重新选择地址。连续触发时只执行最后一次，正在进行的选择被取消。 */
    fun reselect() {
        triggers.tryEmit(Unit)
    }

    private suspend fun select() {
        val server = _state.value.server ?: return
        _state.update { it.copy(status = Connection.Status.CONNECTING, address = null, probe = null) }
        val result = selector.select(server)
        _state.update {
            when {
                it.server?.serverId != server.serverId -> it
                result == null -> it.copy(status = Connection.Status.UNREACHABLE)
                else -> it.copy(status = Connection.Status.CONNECTED, address = result.address, probe = result)
            }
        }
        if (result != null && result.name != server.name) {
            _state.update { it.copy(server = it.server?.copy(name = result.name)) }
            store.update(server.serverId) { it.copy(name = result.name) }
        }
    }

    /** 添加服务器，在登录或注册成功后调用。 */
    suspend fun addServer(server: ServerRecord) {
        store.save(server)
        _state.value = Connection(server, Connection.Status.CONNECTING)
        reselect()
    }

    /** 移除当前服务器（登录页的“更换服务器”）。 */
    suspend fun removeServer() {
        store.clear()
        _state.value = Connection(null, Connection.Status.NO_SERVER)
    }

    override fun onRequestFailed(address: String) {
        if (address == this.address) reselect()
    }

    // 刷新令牌每次使用后轮换，旧的作废，所以写入存储后再返回，避免 App 此时被杀掉后丢失会话
    override fun onTokensRefreshed(tokens: Tokens) {
        val id = _state.value.server?.serverId ?: return
        _state.update { it.copy(server = it.server?.copy(tokens = tokens)) }
        runBlocking { store.setTokens(id, tokens) }
    }

    override fun onSessionRevoked() = clearTokens(loggedOut = false)

    /** 退出登录：服务端的会话已由调用方注销。 */
    fun onLoggedOut() = clearTokens(loggedOut = true)

    private fun clearTokens(loggedOut: Boolean) {
        val id = _state.value.server?.serverId ?: return
        _state.update { it.copy(server = it.server?.copy(tokens = null), loggedOut = loggedOut) }
        scope.launch { store.setTokens(id, null) }
    }
}
