package com.easyeye.app.server

import android.os.Build
import com.easyeye.api.apis.AuthApi
import com.easyeye.api.apis.UsersApi
import com.easyeye.api.models.AcceptInviteRequest
import com.easyeye.api.models.InviteCode
import com.easyeye.api.models.InviteInfo
import com.easyeye.api.models.LoginRequest
import com.easyeye.api.models.LoginResponse
import com.easyeye.app.net.ApiError
import com.easyeye.app.net.ApiResult
import com.easyeye.app.net.HttpServerClient
import com.easyeye.app.net.call
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import okhttp3.MediaType.Companion.toMediaType
import retrofit2.Retrofit
import retrofit2.converter.kotlinx.serialization.asConverterFactory
import java.io.IOException

/** 准备添加的服务器：已确认对方持有 [publicKey] 对应的私钥，还没有保存。 */
data class Candidate(
    val serverId: String,
    val name: String,
    val version: String,
    val publicKey: String,
    /** 本次连接使用的地址 */
    val address: String,
    /** 保存的全部地址，[address] 在内 */
    val addresses: List<String>,
    /** 二维码中的指纹已与公钥核对；为 false 时需要用户对照 Web 页面确认（首次使用信任） */
    val verifiedByQr: Boolean,
    val inviteCode: String? = null,
) {
    val fingerprint: String get() = ServerIdentity.fingerprint(publicKey)
}

/** 添加服务器过程中的错误，界面按 code 显示文案。 */
object OnboardingError {
    const val INVALID_ADDRESS = "invalid_address"
    const val NOT_EASYEYE = "not_easyeye"
    const val SETUP_REQUIRED = "setup_required"
    const val FINGERPRINT_MISMATCH = "fingerprint_mismatch"
    const val BAD_SIGNATURE = "bad_signature"
    const val INCOMPATIBLE = "incompatible"
    const val NOT_EASYEYE_QR = "not_easyeye_qr"
}

/**
 * 添加服务器和登录（docs/05 §3.3）。这些请求发生在服务器保存之前，不经过 [com.easyeye.app.net.ServerInterceptor]，
 * 直接发往刚通过签名校验的地址。
 */
class Onboarding(
    private val client: HttpServerClient,
    private val connection: ConnectionManager,
    private val json: Json,
) {
    sealed interface Inspect {
        data class Ok(
            val candidate: Candidate,
        ) : Inspect

        data class Err(
            val code: String,
        ) : Inspect
    }

    /** 手动输入地址：取服务器信息，确认签名与公钥一致。指纹由用户核对。 */
    suspend fun inspect(input: String): Inspect {
        val address = Addresses.normalize(input) ?: return Inspect.Err(OnboardingError.INVALID_ADDRESS)
        return fetch(
            address,
            if (Addresses.isLan(address)) LAN_TIMEOUT_MS else WAN_TIMEOUT_MS,
            null,
        ).toInspect(listOf(address), null, fromQr = false)
    }

    /** 扫码：同时尝试二维码中的全部地址，局域网地址优先；公钥必须与二维码中的指纹一致。 */
    suspend fun inspect(qr: QrPayload): Inspect =
        coroutineScope {
            val results =
                qr.addresses
                    .map { addr ->
                        async { addr to fetch(addr, if (Addresses.isLan(addr)) LAN_TIMEOUT_MS else WAN_TIMEOUT_MS, qr.fingerprint) }
                    }.awaitAll()
            val ok = results.filter { it.second is Fetch.Ok }
            val chosen = ok.firstOrNull { Addresses.isLan(it.first) } ?: ok.firstOrNull()
            // 都失败时报告第一个地址的错误
            val (_, fetch) = chosen ?: results.first()
            fetch.toInspect(qr.addresses, qr.inviteCode, fromQr = true)
        }

    private sealed interface Fetch {
        data class Ok(
            val address: String,
            val serverId: String,
            val name: String,
            val version: String,
            val publicKey: String,
        ) : Fetch

        data class Err(
            val code: String,
        ) : Fetch
    }

    private suspend fun fetch(
        address: String,
        timeoutMs: Long,
        fingerprint: String?,
    ): Fetch {
        val nonce = ServerIdentity.newNonce()
        val info =
            try {
                client.fetchInfo(address, nonce, timeoutMs)
            } catch (_: IOException) {
                return Fetch.Err(ApiError.NETWORK)
            } catch (_: SerializationException) {
                return Fetch.Err(OnboardingError.NOT_EASYEYE)
            } catch (_: IllegalArgumentException) {
                return Fetch.Err(OnboardingError.INVALID_ADDRESS)
            }
        return when {
            fingerprint != null && !ServerIdentity.fingerprintMatches(info.publicKey, fingerprint) -> {
                Fetch.Err(OnboardingError.FINGERPRINT_MISMATCH)
            }

            info.signature == null || !ServerIdentity.verify(info.publicKey, nonce, info.serverId, info.signature!!) -> {
                Fetch.Err(OnboardingError.BAD_SIGNATURE)
            }

            info.apiVersion != API_VERSION -> {
                Fetch.Err(OnboardingError.INCOMPATIBLE)
            }

            info.setupRequired -> {
                Fetch.Err(OnboardingError.SETUP_REQUIRED)
            }

            else -> {
                Fetch.Ok(address, info.serverId, info.name, info.version, info.publicKey)
            }
        }
    }

    private fun Fetch.toInspect(
        addresses: List<String>,
        inviteCode: String?,
        fromQr: Boolean,
    ): Inspect =
        when (this) {
            is Fetch.Err -> {
                Inspect.Err(code)
            }

            is Fetch.Ok -> {
                Inspect.Ok(
                    Candidate(
                        serverId = serverId,
                        name = name,
                        version = version,
                        publicKey = publicKey,
                        address = address,
                        addresses = (listOf(address) + addresses).distinct(),
                        verifiedByQr = fromQr,
                        inviteCode = inviteCode,
                    ),
                )
            }
        }

    /** 已保存的服务器重新登录（会话被注销后）：用当前已通过校验的地址。 */
    fun candidateForSaved(): Candidate? {
        val state = connection.state.value
        val server = state.server ?: return null
        val address = state.address ?: return null
        return Candidate(server.serverId, server.name, state.probe?.version.orEmpty(), server.publicKey, address, server.addresses, true)
    }

    suspend fun login(
        candidate: Candidate,
        username: String,
        password: String,
    ): ApiResult<Unit> {
        val req = LoginRequest(username.trim(), password, LoginRequest.Client.ANDROID, deviceName())
        return save(candidate, call(json) { api<AuthApi>(candidate.address).login(req) })
    }

    suspend fun checkInvite(candidate: Candidate): ApiResult<InviteInfo> =
        call(json) { api<UsersApi>(candidate.address).checkInvite(InviteCode(candidate.inviteCode.orEmpty())) }

    suspend fun register(
        candidate: Candidate,
        username: String,
        displayName: String,
        password: String,
    ): ApiResult<Unit> {
        val req =
            AcceptInviteRequest(
                code = candidate.inviteCode.orEmpty(),
                username = username.trim(),
                password = password,
                client = AcceptInviteRequest.Client.ANDROID,
                displayName = displayName.trim().ifEmpty { null },
                deviceName = deviceName(),
            )
        return save(candidate, call(json) { api<UsersApi>(candidate.address).acceptInvite(req) })
    }

    private suspend fun save(
        candidate: Candidate,
        result: ApiResult<LoginResponse>,
    ): ApiResult<Unit> {
        if (result is ApiResult.Err) return result
        val tokens = (result as ApiResult.Ok).value.tokens ?: return ApiResult.Err(ApiError(200, ApiError.UNKNOWN))
        // 已保存的同一台服务器：保留原有地址，加上这次的地址
        val existing =
            connection.state.value.server
                ?.takeIf { it.serverId == candidate.serverId }
        connection.addServer(
            ServerRecord(
                serverId = candidate.serverId,
                name = candidate.name,
                publicKey = existing?.publicKey ?: candidate.publicKey,
                addresses = ((existing?.addresses ?: emptyList()) + candidate.addresses).distinct(),
                tokens = Tokens(tokens.accessToken, tokens.refreshToken),
            ),
        )
        return ApiResult.Ok(Unit)
    }

    private inline fun <reified T> api(address: String): T =
        Retrofit
            .Builder()
            .baseUrl("$address/api/v1/")
            .client(client.http)
            .addConverterFactory(json.asConverterFactory("application/json".toMediaType()))
            .build()
            .create(T::class.java)

    companion object {
        const val API_VERSION = 1
        const val LAN_TIMEOUT_MS = 3_000L
        const val WAN_TIMEOUT_MS = 8_000L

        /** 显示在“我的设备”中，例如 Xiaomi 23127PN0CC。 */
        fun deviceName(): String {
            val maker = Build.MANUFACTURER.orEmpty().replaceFirstChar { it.uppercase() }
            val model = Build.MODEL.orEmpty()
            val name = if (model.startsWith(maker, ignoreCase = true)) model else "$maker $model".trim()
            return name.ifEmpty { "Android" }.take(64)
        }
    }
}
