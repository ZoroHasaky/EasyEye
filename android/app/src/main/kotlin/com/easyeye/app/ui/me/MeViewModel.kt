package com.easyeye.app.ui.me

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.easyeye.api.apis.AuthApi
import com.easyeye.api.models.ChangePasswordRequest
import com.easyeye.api.models.Session
import com.easyeye.api.models.User
import com.easyeye.app.BuildConfig
import com.easyeye.app.cameras.CameraRepository
import com.easyeye.app.data.ThemeMode
import com.easyeye.app.data.UiPrefs
import com.easyeye.app.diag.CrashLog
import com.easyeye.app.lock.AppLock
import com.easyeye.app.me.Versions
import com.easyeye.app.net.ApiResult
import com.easyeye.app.net.call
import com.easyeye.app.server.AddressCheck
import com.easyeye.app.server.Addresses
import com.easyeye.app.server.Connection
import com.easyeye.app.server.ConnectionManager
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import java.net.URI
import javax.inject.Inject

/** 添加地址对话框的状态 */
data class AddAddress(
    val input: String = "",
    val checking: Boolean = false,
    /** 规整后的地址；校验没通过或需要确认时有值 */
    val address: String? = null,
    val result: AddressCheck? = null,
    /** 公网 HTTP 地址，先确认（docs/04 §6.2） */
    val confirmInsecure: Boolean = false,
    val invalid: Boolean = false,
)

data class MeUi(
    val user: User? = null,
    val sessions: List<Session> = emptyList(),
    val sessionsError: String? = null,
    val add: AddAddress? = null,
    val crashCount: Int = 0,
    val passwordBusy: Boolean = false,
    val passwordError: String? = null,
)

// “我的”和各二级页共用这一个 ViewModel，依赖都由 Hilt 注入
@HiltViewModel
class MeViewModel
    @Suppress("LongParameterList")
    @Inject
    constructor(
        app: Application,
        private val connection: ConnectionManager,
        private val auth: AuthApi,
        private val repo: CameraRepository,
        private val json: Json,
        private val uiPrefs: UiPrefs,
        private val lock: AppLock,
    ) : AndroidViewModel(app) {
        val conn: StateFlow<Connection> = connection.state

        /** 外观主题：跟随系统、浅色、深色 */
        val themeMode: StateFlow<ThemeMode> = uiPrefs.themeMode

        fun setThemeMode(mode: ThemeMode) = uiPrefs.setThemeMode(mode)

        /** 指纹解锁（docs/05 §3.4）。开启前页面先验证一次指纹 */
        val appLock: StateFlow<Boolean> = lock.enabled

        fun setAppLock(on: Boolean) = if (on) lock.enable() else lock.disable()

        private val _ui = MutableStateFlow(MeUi())
        val ui: StateFlow<MeUi> = _ui.asStateFlow()

        private val _message = MutableStateFlow<String?>(null)

        /** 一次性提示：已修改密码、已注销设备等 */
        val message: StateFlow<String?> = _message.asStateFlow()

        private val crashLog = CrashLog(CrashLog.dir(app))

        val appVersion: String = BuildConfig.VERSION_NAME

        private var loadJob: Job? = null

        /**
         * 页面可见时加载账号和设备列表，并跟随当前地址（与摄像头列表相同）：App 刚启动、回到前台时正在
         * 重新选择地址，这时发出的请求会直接失败。地址选好或换了之后再加载。
         */
        fun onStart() {
            if (loadJob?.isActive != true) {
                loadJob =
                    viewModelScope.launch {
                        connection.state
                            .map { if (it.loggedIn) it.address else null }
                            .distinctUntilChanged()
                            .collectLatest { address ->
                                if (address != null) {
                                    (call(json) { auth.getMe() } as? ApiResult.Ok)?.let { r -> _ui.update { it.copy(user = r.value) } }
                                    fetchSessions()
                                }
                            }
                    }
            }
            refreshCrashCount()
        }

        fun onStop() {
            loadJob?.cancel()
        }

        fun clearMessage() {
            _message.value = null
        }

        /** 根据当前地址返回的版本信息判断是否需要更新（docs/05 §3.6） */
        fun advice(c: Connection): Versions.Advice {
            val p = c.probe ?: return Versions.Advice.NONE
            return Versions.advice(appVersion, p.version, p.appVersion, p.minAppVersion)
        }

        // 我的设备

        fun loadSessions() {
            viewModelScope.launch { fetchSessions() }
        }

        private suspend fun fetchSessions() {
            when (val r = call(json) { auth.listMySessions() }) {
                is ApiResult.Ok -> _ui.update { it.copy(sessions = r.value, sessionsError = null) }
                is ApiResult.Err -> _ui.update { it.copy(sessionsError = r.error.code) }
            }
        }

        fun revoke(s: Session) {
            if (s.current) return logout()
            viewModelScope.launch {
                when (val r = call(json) { auth.deleteMySession(s.id) }) {
                    is ApiResult.Ok -> {
                        _message.value = MSG_REVOKED
                        loadSessions()
                    }

                    is ApiResult.Err -> {
                        _message.value = r.error.code
                    }
                }
            }
        }

        // 修改密码：服务端注销自己的其他设备，当前会话保留

        fun changePassword(
            current: String,
            next: String,
            onDone: () -> Unit,
        ) {
            if (_ui.value.passwordBusy) return
            _ui.update { it.copy(passwordBusy = true, passwordError = null) }
            viewModelScope.launch {
                when (val r = call(json) { auth.changePassword(ChangePasswordRequest(current, next)) }) {
                    is ApiResult.Ok -> {
                        _ui.update { it.copy(passwordBusy = false) }
                        _message.value = MSG_PASSWORD_CHANGED
                        loadSessions()
                        onDone()
                    }

                    is ApiResult.Err -> {
                        _ui.update { it.copy(passwordBusy = false, passwordError = r.error.code) }
                    }
                }
            }
        }

        fun clearPasswordError() = _ui.update { it.copy(passwordError = null) }

        // 地址管理（docs/05 §3.2）

        fun startAdd() = _ui.update { it.copy(add = AddAddress()) }

        fun cancelAdd() = _ui.update { it.copy(add = null) }

        fun setAddInput(s: String) = _ui.update { it.copy(add = it.add?.copy(input = s, invalid = false, result = null, address = null)) }

        /** 检查新地址：先规整，公网 HTTP 先确认，再用已保存的公钥验证签名，通过才保存 */
        fun submitAdd(insecureConfirmed: Boolean = false) {
            val add = _ui.value.add ?: return
            val address = Addresses.normalize(add.input)
            if (address == null) {
                _ui.update { it.copy(add = add.copy(invalid = true)) }
                return
            }
            if (address in (conn.value.server?.addresses ?: emptyList())) {
                _ui.update { it.copy(add = null) }
                return
            }
            if (!insecureConfirmed && isInsecurePublic(address)) {
                _ui.update { it.copy(add = add.copy(address = address, confirmInsecure = true)) }
                return
            }
            _ui.update { it.copy(add = add.copy(address = address, checking = true, confirmInsecure = false)) }
            viewModelScope.launch {
                val r = connection.checkAddress(address)
                if (r == AddressCheck.OK) {
                    connection.addAddress(address)
                    _ui.update { it.copy(add = null) }
                    _message.value = MSG_ADDRESS_ADDED
                } else {
                    _ui.update { it.copy(add = it.add?.copy(checking = false, result = r)) }
                }
            }
        }

        /** 连不上时仍然保存：之后同样要校验通过才会使用 */
        fun saveAnyway() {
            val address = _ui.value.add?.address ?: return
            if (_ui.value.add?.result != AddressCheck.UNREACHABLE) return
            viewModelScope.launch {
                connection.addAddress(address)
                _ui.update { it.copy(add = null) }
                _message.value = MSG_ADDRESS_ADDED
            }
        }

        fun removeAddress(address: String) {
            viewModelScope.launch { connection.removeAddress(address) }
        }

        fun moveAddress(
            address: String,
            up: Boolean,
        ) {
            viewModelScope.launch { connection.moveAddress(address, up) }
        }

        fun retryConnection() = connection.reselect()

        // 崩溃日志（docs/05 §3.6）

        private fun refreshCrashCount() {
            viewModelScope.launch {
                val n = withContext(Dispatchers.IO) { crashLog.files().size }
                _ui.update { it.copy(crashCount = n) }
            }
        }

        suspend fun crashText(): String = withContext(Dispatchers.IO) { crashLog.combined() }

        fun clearCrashes() {
            viewModelScope.launch {
                withContext(Dispatchers.IO) { crashLog.clear() }
                refreshCrashCount()
            }
        }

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

        companion object {
            const val MSG_REVOKED = "revoked"
            const val MSG_PASSWORD_CHANGED = "password_changed"
            const val MSG_ADDRESS_ADDED = "address_added"

            fun isInsecurePublic(address: String) = URI(address).scheme == "http" && !Addresses.isLan(address)
        }
    }
