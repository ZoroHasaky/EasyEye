package com.easyeye.app.ui.cameras

import android.content.Context
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.easyeye.api.apis.AuthApi
import com.easyeye.api.models.User
import com.easyeye.app.cameras.CameraList
import com.easyeye.app.cameras.CameraRepository
import com.easyeye.app.cameras.GridLayout
import com.easyeye.app.server.Connection
import com.easyeye.app.server.ConnectionManager
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import javax.inject.Inject

@HiltViewModel
class CamerasViewModel
    @Inject
    constructor(
        @ApplicationContext context: Context,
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

        private val prefs = context.getSharedPreferences("cameras", Context.MODE_PRIVATE)

        private val _grid = MutableStateFlow(prefs.getString(KEY_VIEW, null)?.let { GridLayout.of(it) })

        /** 多画面布局；null 为缩略图列表。选择保存在本机 */
        val grid: StateFlow<GridLayout?> = _grid.asStateFlow()

        fun selectGrid(layout: GridLayout?) {
            _grid.value = layout
            prefs.edit().putString(KEY_VIEW, layout?.name).apply()
        }

        fun webRtcFailed(address: String?) = connection.webRtcFailed(address)

        fun markWebRtcFailed(address: String) = connection.markWebRtcFailed(address)

        private companion object {
            const val KEY_VIEW = "view"
        }
    }
