package com.easyeye.app.ui.live

import android.app.Application
import android.net.ConnectivityManager
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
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
    /** 这份状态对应的摄像头。与页面要显示的不一致时，状态还没有更新过来 */
    val cameraId: Long? = null,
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
        private val repo: CameraRepository,
        private val api: CamerasApi,
        private val auth: AuthApi,
        private val connection: ConnectionManager,
    ) : AndroidViewModel(app) {
        private val json = Json { ignoreUnknownKeys = true }
        private val cameraId = MutableStateFlow<Long?>(null)

        private val chosen = MutableStateFlow<Stream?>(null)
        private val muted = MutableStateFlow(true)
        private val isAdmin = MutableStateFlow(false)
        private val saving = MutableStateFlow(false)

        /** 切换摄像头列表 */
        val cameras: StateFlow<CameraList> = repo.list

        private val _message = MutableStateFlow<String?>(null)

        /** 一次性的提示（保存失败等），显示后调用 [clearMessage] */
        val message: StateFlow<String?> = _message.asStateFlow()

        private val ui: StateFlow<LiveUi> =
            combine(
                repo.list,
                connection.state,
                combine(cameraId, chosen, muted) { id, ch, m -> Triple(id, ch, m) },
                combine(isAdmin, saving) { a, s -> a to s },
            ) { list, conn, (id, ch, m), (admin, sv) ->
                val cam = list.cameras.firstOrNull { it.id == id }
                // 使用移动数据时单画面默认用子码流（docs/05 §3.5）
                val wanted = ch ?: if (metered()) Stream.SUB else Stream.MAIN
                LiveUi(
                    cameraId = id,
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

        /**
         * 页面显示 [id] 这台摄像头时的状态。平板双栏时同一个页面里换摄像头（docs/05 §3.4），
         * 换了之后画质和声音回到默认。状态里的 [LiveUi.cameraId] 与 [id] 不一致时，是还没有更新过来的旧状态。
         */
        fun uiFor(id: Long): StateFlow<LiveUi> {
            if (cameraId.value != id) {
                cameraId.value = id
                chosen.value = null
                muted.value = true
            }
            return ui
        }

        /**
         * 页面可见时保持列表和状态更新（直接打开预览页、从后台回来时列表页不在前台）。
         * [ownList] 为 false 时页面嵌在主页里，摄像头列表由主页维护，这里不启动也不停止。
         */
        fun onStart(ownList: Boolean) {
            if (ownList) repo.start(viewModelScope)
        }

        fun onStop(ownList: Boolean) {
            if (ownList) repo.stop()
        }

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
            val id = cameraId.value ?: return
            if (saving.value) return
            saving.value = true
            viewModelScope.launch {
                when (val r = call(json) { api.updateCamera(id, input) }) {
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
