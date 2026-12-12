package com.easyeye.app.ui.live

import android.app.Application
import android.net.ConnectivityManager
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.viewModelScope
import androidx.navigation.toRoute
import com.easyeye.api.apis.AuthApi
import com.easyeye.api.apis.CamerasApi
import com.easyeye.api.models.Camera
import com.easyeye.api.models.CameraInput
import com.easyeye.api.models.User
import com.easyeye.app.cameras.CameraList
import com.easyeye.app.cameras.CameraRepository
import com.easyeye.app.live.DecoderCaps
import com.easyeye.app.live.Plan
import com.easyeye.app.live.Playback
import com.easyeye.app.live.Stream
import com.easyeye.app.net.ApiResult
import com.easyeye.app.net.call
import com.easyeye.app.server.Addresses
import com.easyeye.app.server.ConnectionManager
import com.easyeye.app.ui.nav.Live
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import javax.inject.Inject

data class LiveUi(
    val camera: Camera? = null,
    val plan: Plan? = null,
    /** 用户选的码流；null 表示按网络自动选择 */
    val chosen: Stream? = null,
    val muted: Boolean = true,
    val isAdmin: Boolean = false,
    val lan: Boolean = true,
    /** 当前已通过身份校验的地址；重新选择地址期间为 null，此时不发起播放 */
    val address: String? = null,
    val saving: Boolean = false,
)

@HiltViewModel
class LiveViewModel
    @Inject
    constructor(
        app: Application,
        handle: SavedStateHandle,
        private val repo: CameraRepository,
        private val api: CamerasApi,
        private val auth: AuthApi,
        private val connection: ConnectionManager,
    ) : AndroidViewModel(app) {
        private val json = Json { ignoreUnknownKeys = true }
        val cameraId: Long = handle.toRoute<Live>().cameraId

        private val chosen = MutableStateFlow<Stream?>(null)
        private val muted = MutableStateFlow(true)
        private val isAdmin = MutableStateFlow(false)
        private val saving = MutableStateFlow(false)

        /** 切换摄像头列表 */
        val cameras: StateFlow<CameraList> = repo.list

        private val _message = MutableStateFlow<String?>(null)

        /** 一次性的提示（保存失败等），显示后调用 [clearMessage] */
        val message: StateFlow<String?> = _message.asStateFlow()

        val ui: StateFlow<LiveUi> =
            combine(
                repo.list,
                connection.state,
                chosen,
                muted,
                combine(isAdmin, saving) { a, s -> a to s },
            ) { list, conn, ch, m, (admin, sv) ->
                val cam = list.cameras.firstOrNull { it.id == cameraId }
                // 使用移动数据时单画面默认用子码流（docs/05 §3.5）
                val wanted = ch ?: if (metered()) Stream.SUB else Stream.MAIN
                LiveUi(
                    camera = cam,
                    plan = cam?.let { Playback.plan(it, wanted, DecoderCaps.system) },
                    chosen = ch,
                    muted = m,
                    isAdmin = admin,
                    lan = conn.address?.let(Addresses::isLan) ?: true,
                    address = conn.address,
                    saving = sv,
                )
            }.stateIn(viewModelScope, SharingStarted.Eagerly, LiveUi())

        init {
            viewModelScope.launch {
                runCatching { auth.getMe().body() }.getOrNull()?.let { isAdmin.value = it.role == User.Role.ADMIN }
            }
        }

        /** 页面可见时保持列表和状态更新（直接打开预览页、从后台回来时列表页不在前台）。 */
        fun onStart() = repo.start(viewModelScope)

        fun onStop() = repo.stop()

        fun toggleStream() {
            val current = ui.value.plan?.stream ?: Stream.MAIN
            chosen.value = if (current == Stream.MAIN) Stream.SUB else Stream.MAIN
        }

        fun toggleMuted() {
            muted.value = !muted.value
        }

        fun setRecording(on: Boolean) = update(CameraInput(recordEnabled = on))

        fun setMotion(on: Boolean) = update(CameraInput(motionEnabled = on))

        private fun update(input: CameraInput) {
            if (saving.value) return
            saving.value = true
            viewModelScope.launch {
                when (val r = call(json) { api.updateCamera(cameraId, input) }) {
                    is ApiResult.Ok -> repo.refresh()
                    is ApiResult.Err -> _message.value = r.error.code
                }
                saving.value = false
            }
        }

        fun webRtcFailed(address: String?) = connection.webRtcFailed(address)

        fun markWebRtcFailed(address: String) = connection.markWebRtcFailed(address)

        fun reportMessage(code: String) {
            _message.value = code
        }

        fun clearMessage() {
            _message.value = null
        }

        private fun metered(): Boolean =
            getApplication<Application>().getSystemService(ConnectivityManager::class.java)?.isActiveNetworkMetered ?: false
    }
