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
import kotlinx.coroutines.flow.onSubscription
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking

/** 添加地址前的检查结果 */
enum class AddressCheck {
    OK,

    /** 连不上（例如在家时添加外网地址，路由器不支持回环访问），可以选择仍然保存 */
    UNREACHABLE,

    /** 连上了，但不是这台服务器（服务器 ID 或签名不一致），不能保存 */
    OTHER_SERVER,
}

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
 * 还负责地址管理（添加、删除、调整顺序）和按地址记住 WebRTC 是否可用，都围绕当前服务器的地址。
 */
@Suppress("TooManyFunctions")
class ConnectionManager(
    private val store: ServerStore,
    private val selector: AddressSelector,
    private val scope: CoroutineScope,
    private val verifier: AddressVerifier,
) : CurrentServer {
    private val webRtcFailed: MutableSet<String> =
        java.util.concurrent.ConcurrentHashMap
            .newKeySet()

    private val _state = MutableStateFlow(Connection())
    val state: StateFlow<Connection> = _state.asStateFlow()

    private val triggers = MutableSharedFlow<Unit>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)

    override val address: String? get() = _state.value.address
    override val tokens: Tokens? get() = _state.value.server?.tokens

    fun start() {
        scope.launch {
            val server = store.current()
            // 读取期间如果已经添加或移除了服务器，以那次的结果为准：读到的可能是修改之前的内容
            _state.update {
                if (it.status != Connection.Status.LOADING) {
                    it
                } else {
                    Connection(server, if (server == null) Connection.Status.NO_SERVER else Connection.Status.CONNECTING)
                }
            }
            // 先订阅再做第一次选择（onSubscription）：用 onStart 时，第一次选择读完状态之后、订阅生效之前
            // 发出的 reselect() 会丢掉，刚添加的服务器就一直停在“正在连接”
            triggers.onSubscription { emit(Unit) }.collectLatest { select() }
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

    /**
     * 检查要添加的地址（docs/05 §3.2 地址管理）：请求带 nonce 的 /system/info，用已保存的公钥验证签名。
     * 返回 null 表示通过；否则返回连不上或校验不通过的原因。
     */
    suspend fun checkAddress(address: String): AddressCheck {
        val server = _state.value.server ?: return AddressCheck.UNREACHABLE
        return when (verifier.verify(address, server)) {
            InfoProbe.Verdict.OK -> AddressCheck.OK
            InfoProbe.Verdict.UNREACHABLE -> AddressCheck.UNREACHABLE
            InfoProbe.Verdict.MISMATCH -> AddressCheck.OTHER_SERVER
        }
    }

    /** 添加地址到末尾（备选）。已存在时不变。 */
    suspend fun addAddress(address: String) = editAddresses { if (address in it) it else it + address }

    /** 删除地址；至少保留一个。 */
    suspend fun removeAddress(address: String) = editAddresses { if (it.size <= 1) it else it - address }

    /** 调整顺序：同一类地址（局域网 / 外网）中靠前的先用（首选、备选） */
    suspend fun moveAddress(
        address: String,
        up: Boolean,
    ) = editAddresses { list ->
        val i = list.indexOf(address)
        val j = if (up) i - 1 else i + 1
        if (i < 0 || j !in list.indices) list else list.toMutableList().apply { add(j, removeAt(i)) }
    }

    private suspend fun editAddresses(change: (List<String>) -> List<String>) {
        val server = _state.value.server ?: return
        val next = change(server.addresses)
        if (next == server.addresses) return
        _state.update { it.copy(server = it.server?.copy(addresses = next)) }
        store.update(server.serverId) { it.copy(addresses = next) }
        // 当前地址被删掉，或新加的地址可能更好：重新选择
        reselect()
    }

    /** 这个地址上 WebRTC 没能出画面（docs/05 §3.2）：之后在这个地址上直接用 LL-HLS。只记在内存中，App 重启后重新尝试 */
    fun markWebRtcFailed(address: String) {
        webRtcFailed += address
    }

    fun webRtcFailed(address: String?): Boolean = address != null && address in webRtcFailed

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
