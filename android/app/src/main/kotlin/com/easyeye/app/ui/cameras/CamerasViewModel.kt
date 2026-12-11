package com.easyeye.app.ui.cameras

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.easyeye.api.apis.AuthApi
import com.easyeye.api.models.User
import com.easyeye.app.cameras.CameraList
import com.easyeye.app.cameras.CameraRepository
import com.easyeye.app.server.Connection
import com.easyeye.app.server.ConnectionManager
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import javax.inject.Inject

@HiltViewModel
class CamerasViewModel
    @Inject
    constructor(
        private val repo: CameraRepository,
        private val connection: ConnectionManager,
        private val auth: AuthApi,
    ) : ViewModel() {
        val list: StateFlow<CameraList> = repo.list
        val error: StateFlow<String?> = repo.error
        val conn: StateFlow<Connection> = connection.state

        private val _isAdmin = MutableStateFlow(false)

        /** 当前用户是否是管理员，决定空列表时的提示 */
        val isAdmin: StateFlow<Boolean> = _isAdmin.asStateFlow()

        private val _room = MutableStateFlow<Long?>(null)

        /** 选中的房间，null 为全部 */
        val room: StateFlow<Long?> = _room.asStateFlow()

        private var ticker: Job? = null

        private val _tick = MutableStateFlow(0)

        /** 缩略图每 60 秒刷新一次（docs/05 §3.4） */
        val tick: StateFlow<Int> = _tick.asStateFlow()

        fun selectRoom(id: Long?) {
            _room.value = id
        }

        /** 页面可见时调用：拉取列表、保持 WebSocket、定时刷新缩略图。 */
        fun onStart() {
            repo.start(viewModelScope)
            viewModelScope.launch {
                runCatching { auth.getMe().body() }.getOrNull()?.let { _isAdmin.value = it.role == User.Role.ADMIN }
            }
            ticker?.cancel()
            ticker =
                viewModelScope.launch {
                    while (isActive) {
                        delay(60_000)
                        _tick.value++
                    }
                }
        }

        /** 进入后台时断开，后台不消耗流量（docs/05 §3.5）。 */
        fun onStop() {
            repo.stop()
            ticker?.cancel()
        }

        fun retry() = connection.reselect()

        /** 退出登录：通知服务器注销会话，再清除本地令牌。服务器连不上时也清除本地令牌。 */
        fun logout() {
            viewModelScope.launch {
                withContext(NonCancellable) {
                    runCatching { auth.logout() }
                    repo.stop()
                    repo.clear()
                    connection.onLoggedOut()
                }
            }
        }
    }
