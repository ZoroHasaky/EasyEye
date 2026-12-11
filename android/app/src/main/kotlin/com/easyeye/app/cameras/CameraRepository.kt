package com.easyeye.app.cameras

import com.easyeye.api.apis.CamerasApi
import com.easyeye.app.di.ServerHttp
import com.easyeye.app.net.ApiHost
import com.easyeye.app.net.ApiResult
import com.easyeye.app.net.call
import com.easyeye.app.server.ConnectionManager
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import javax.inject.Inject
import javax.inject.Singleton

/**
 * 摄像头列表和实时状态（docs/05 §3.4）。只在 App 位于前台时工作（[run] 由页面在 onStart 启动、onStop 取消）：
 * 连上服务器后拉取摄像头和房间列表，再保持一条 WebSocket 接收状态变化，断开后重连并重新拉取列表。
 */
@Singleton
class CameraRepository
    @Inject
    constructor(
        private val api: CamerasApi,
        private val connection: ConnectionManager,
        @param:ServerHttp private val http: OkHttpClient,
        private val json: Json,
    ) {
        private val _list = MutableStateFlow(CameraList())
        val list: StateFlow<CameraList> = _list.asStateFlow()

        private val _error = MutableStateFlow<String?>(null)
        val error: StateFlow<String?> = _error.asStateFlow()

        private var job: Job? = null

        fun start(scope: CoroutineScope) {
            if (job?.isActive == true) return
            job =
                scope.launch {
                    // 地址变化（重新选择地址）时重新开始
                    connection.state
                        .map { if (it.loggedIn) it.address else null }
                        .distinctUntilChanged()
                        .collectLatest { address -> if (address != null) run() }
                }
        }

        fun stop() {
            job?.cancel()
            job = null
        }

        suspend fun refresh(): Boolean {
            val cams = call(json) { api.listCameras() }
            val rooms = call(json) { api.listRooms() }
            if (cams is ApiResult.Ok && rooms is ApiResult.Ok) {
                _list.value = CameraList(cams.value, rooms.value.sortedBy { it.sort }, loaded = true)
                _error.value = null
                return true
            }
            _error.value = ((cams as? ApiResult.Err) ?: (rooms as? ApiResult.Err))?.error?.code
            return false
        }

        private suspend fun run() {
            var backoff = 1_000L
            while (true) {
                if (refresh()) {
                    events().collect { e ->
                        when (e) {
                            is WsEvent.Status -> {
                                val old = _list.value.cameras.firstOrNull { it.id == e.id }
                                // 新添加的摄像头，或在线状态变了：重新拉取列表。在 Web 上启用、停用摄像头时，
                                // 推送的只是全为 0 的状态，看不出是停用还是离线，要以列表为准
                                if (old == null || (old.status?.online == true) != (e.status?.online == true)) {
                                    refresh()
                                } else {
                                    _list.value = _list.value.withStatus(e.id, e.status) ?: _list.value
                                }
                            }

                            WsEvent.SessionRevoked -> {
                                connection.onSessionRevoked()
                            }

                            WsEvent.Other -> {
                                Unit
                            }
                        }
                        backoff = 1_000L
                    }
                }
                delay(backoff)
                backoff = (backoff * 2).coerceAtMost(30_000L)
            }
        }

        /** 一条 WebSocket 连接的消息；连接关闭或失败时 Flow 结束。 */
        private fun events(): Flow<WsEvent> =
            callbackFlow {
                val request = Request.Builder().url(ApiHost.BASE_URL + "ws").build()
                val ws =
                    http.newWebSocket(
                        request,
                        object : WebSocketListener() {
                            override fun onMessage(
                                webSocket: WebSocket,
                                text: String,
                            ) {
                                trySend(WsEvent.parse(text, json))
                            }

                            override fun onClosed(
                                webSocket: WebSocket,
                                code: Int,
                                reason: String,
                            ) {
                                channel.close()
                            }

                            override fun onFailure(
                                webSocket: WebSocket,
                                t: Throwable,
                                response: Response?,
                            ) {
                                // 握手被拒绝（401）时令牌可能已过期：下一轮 refresh() 走普通请求，会触发刷新令牌
                                channel.close()
                            }
                        },
                    )
                awaitClose { ws.cancel() }
            }

        /** 退出登录后清空，避免下一个账号看到上一个账号的摄像头。 */
        fun clear() {
            _list.update { CameraList() }
        }
    }
