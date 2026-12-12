package com.easyeye.app.ui.onboarding

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.easyeye.api.models.InviteInfo
import com.easyeye.app.net.ApiError
import com.easyeye.app.net.ApiResult
import com.easyeye.app.server.Addresses
import com.easyeye.app.server.Candidate
import com.easyeye.app.server.ConnectionManager
import com.easyeye.app.server.Onboarding
import com.easyeye.app.server.OnboardingError
import com.easyeye.app.server.QrParser
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.net.URI
import javax.inject.Inject

/** 添加服务器、登录、邀请注册的界面状态（docs/05 §3.3）。 */
data class OnboardingState(
    val address: String = "",
    val busy: Boolean = false,
    val error: ApiError? = null,
    /** 公网 HTTP 地址，等待用户确认（docs/04 §6.2） */
    val insecureAddress: String? = null,
    /** 扫码得到的服务器，所选地址是公网 HTTP，确认后继续 */
    val insecureCandidate: Candidate? = null,
    /** 手动输入的地址，等待用户核对指纹 */
    val verifying: Candidate? = null,
    /** 已确认的服务器，进入登录或注册 */
    val candidate: Candidate? = null,
    val invite: InviteInfo? = null,
    /** 递增时界面跳到登录或注册页 */
    val proceed: Int = 0,
)

@HiltViewModel
class OnboardingViewModel
    @Inject
    constructor(
        private val onboarding: Onboarding,
        private val connection: ConnectionManager,
    ) : ViewModel() {
        private val _state = MutableStateFlow(OnboardingState())
        val state: StateFlow<OnboardingState> = _state.asStateFlow()

        fun setAddress(value: String) = _state.update { it.copy(address = value, error = null) }

        /** 点击局域网中发现的服务器：与手动输入地址相同，仍要核对指纹（docs/05 §3.3） */
        fun connectFound(address: String) {
            _state.update { it.copy(address = address, error = null) }
            connect()
        }

        fun clearError() = _state.update { it.copy(error = null) }

        /** 手动输入地址后点“连接”。 */
        fun connect() {
            val address = Addresses.normalize(_state.value.address)
            if (address == null) {
                _state.update { it.copy(error = ApiError(0, OnboardingError.INVALID_ADDRESS)) }
                return
            }
            if (isInsecurePublic(address)) {
                _state.update { it.copy(insecureAddress = address) }
                return
            }
            inspect(address)
        }

        fun confirmInsecure(ok: Boolean) {
            val s = _state.value
            _state.update { it.copy(insecureAddress = null, insecureCandidate = null) }
            if (!ok) return
            when {
                s.insecureCandidate != null -> run { proceedWith(s.insecureCandidate) }
                s.insecureAddress != null -> inspect(s.insecureAddress)
            }
        }

        private fun inspect(address: String) =
            run {
                when (val r = onboarding.inspect(address)) {
                    is Onboarding.Inspect.Ok -> _state.update { it.copy(verifying = r.candidate) }
                    is Onboarding.Inspect.Err -> _state.update { it.copy(error = ApiError(0, r.code)) }
                }
            }

        /** 用户核对指纹后确认（首次使用信任）。 */
        fun confirmFingerprint(ok: Boolean) {
            val c = _state.value.verifying ?: return
            _state.update { it.copy(verifying = null) }
            if (ok) run { proceedWith(c) }
        }

        /** 扫码结果。二维码中的指纹已与公钥核对，不需要用户再确认。 */
        fun onScanned(text: String) {
            val qr = QrParser.parse(text)
            if (qr == null) {
                _state.update { it.copy(error = ApiError(0, OnboardingError.NOT_EASYEYE_QR)) }
                return
            }
            run {
                when (val r = onboarding.inspect(qr)) {
                    is Onboarding.Inspect.Ok -> {
                        // 局域网地址都连不上、选中了公网 HTTP 地址时，登录前同样要用户确认
                        if (isInsecurePublic(r.candidate.address)) {
                            _state.update { it.copy(insecureAddress = r.candidate.address, insecureCandidate = r.candidate) }
                        } else {
                            proceedWith(r.candidate)
                        }
                    }

                    is Onboarding.Inspect.Err -> {
                        _state.update { it.copy(error = ApiError(0, r.code)) }
                    }
                }
            }
        }

        private suspend fun proceedWith(c: Candidate) {
            var invite: InviteInfo? = null
            if (c.inviteCode != null) {
                when (val r = onboarding.checkInvite(c)) {
                    is ApiResult.Ok -> invite = r.value
                    is ApiResult.Err -> _state.update { it.copy(error = r.error) }
                }
            }
            _state.update { it.copy(candidate = c, invite = invite, proceed = it.proceed + 1) }
        }

        /** 已保存的服务器重新登录（会话失效后），使用当前已通过校验的地址。 */
        fun useSavedServer(): Boolean {
            val c = onboarding.candidateForSaved() ?: return false
            _state.update { it.copy(candidate = c, invite = null) }
            return true
        }

        fun login(
            username: String,
            password: String,
        ) {
            val c = _state.value.candidate ?: return
            run {
                val r = onboarding.login(c, username, password)
                if (r is ApiResult.Err) _state.update { it.copy(error = r.error) }
            }
        }

        fun register(
            username: String,
            displayName: String,
            password: String,
        ) {
            val c = _state.value.candidate ?: return
            run {
                val r = onboarding.register(c, username, displayName, password)
                if (r is ApiResult.Err) _state.update { it.copy(error = r.error) }
            }
        }

        /** 不注册，用已有账号登录：邀请码不再使用。 */
        fun skipInvite() = _state.update { it.copy(candidate = it.candidate?.copy(inviteCode = null), invite = null) }

        fun changeServer() {
            viewModelScope.launch { connection.removeServer() }
            _state.value = OnboardingState()
        }

        fun retryConnection() = connection.reselect()

        private fun run(block: suspend () -> Unit) {
            if (_state.value.busy) return
            _state.update { it.copy(busy = true, error = null) }
            viewModelScope.launch {
                try {
                    block()
                } finally {
                    _state.update { it.copy(busy = false) }
                }
            }
        }

        private companion object {
            fun isInsecurePublic(address: String) = URI(address).scheme == "http" && !Addresses.isLan(address)
        }
    }
