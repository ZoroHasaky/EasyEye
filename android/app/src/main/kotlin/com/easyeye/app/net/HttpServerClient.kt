package com.easyeye.app.net

import com.easyeye.api.models.RefreshRequest
import com.easyeye.api.models.SystemInfo
import com.easyeye.api.models.TokenPair
import com.easyeye.app.server.AddressVerifier
import com.easyeye.app.server.Addresses
import com.easyeye.app.server.InfoProbe
import com.easyeye.app.server.ProbeResult
import com.easyeye.app.server.ServerIdentity
import com.easyeye.app.server.ServerRecord
import com.easyeye.app.server.Tokens
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/**
 * 不经过 [ServerInterceptor] 的请求：探测地址（/system/info）和刷新令牌。
 * [http] 是不带令牌、不带 Authenticator 的基础客户端。
 */
class HttpServerClient(
    val http: OkHttpClient,
    private val json: Json,
) : InfoProbe,
    TokenRefresher,
    AddressVerifier {
    /** 请求 /system/info?nonce=…。不做身份校验，首次添加服务器（还没有保存公钥）时也用它。 */
    suspend fun fetchInfo(
        address: String,
        nonce: String,
        timeoutMs: Long,
    ): SystemInfo {
        val url =
            "$address/api/v1/system/info"
                .toHttpUrl()
                .newBuilder()
                .addQueryParameter("nonce", nonce)
                .build()
        val client = http.newBuilder().callTimeout(timeoutMs, TimeUnit.MILLISECONDS).build()
        // await 只等到响应头，读响应体也是网络操作，放在 IO 线程
        return withContext(Dispatchers.IO) {
            client.newCall(Request.Builder().url(url).build()).await().use { resp ->
                if (!resp.isSuccessful) throw IOException("system/info: HTTP ${resp.code}")
                json.decodeFromString(SystemInfo.serializer(), resp.body.string())
            }
        }
    }

    override suspend fun probe(
        address: String,
        server: ServerRecord,
        timeoutMs: Long,
    ): ProbeResult? = (check(address, server, timeoutMs) as? Checked.Ok)?.result

    override suspend fun verify(
        address: String,
        server: ServerRecord,
    ): InfoProbe.Verdict =
        when (check(address, server, if (Addresses.isLan(address)) LAN_TIMEOUT_MS else WAN_TIMEOUT_MS)) {
            is Checked.Ok -> InfoProbe.Verdict.OK
            Checked.Unreachable -> InfoProbe.Verdict.UNREACHABLE
            Checked.Mismatch -> InfoProbe.Verdict.MISMATCH
        }

    private sealed interface Checked {
        data class Ok(
            val result: ProbeResult,
        ) : Checked

        data object Unreachable : Checked

        data object Mismatch : Checked
    }

    private suspend fun check(
        address: String,
        server: ServerRecord,
        timeoutMs: Long,
    ): Checked {
        val nonce = ServerIdentity.newNonce()
        val info =
            try {
                fetchInfo(address, nonce, timeoutMs)
            } catch (_: IOException) {
                return Checked.Unreachable
            } catch (_: SerializationException) {
                // 不是易家看服务器（例如反代配错，返回了别的网页）
                return Checked.Mismatch
            } catch (_: IllegalArgumentException) {
                return Checked.Unreachable
            }
        // 用本地保存的公钥验证，不信任响应中的公钥
        val sig = info.signature
        val same = sig != null && info.serverId == server.serverId && ServerIdentity.verify(server.publicKey, nonce, server.serverId, sig)
        if (!same) return Checked.Mismatch
        return Checked.Ok(ProbeResult(address, info.name, info.version, info.apiVersion, info.appVersion, info.minAppVersion))
    }

    override fun refresh(
        address: String,
        refreshToken: String,
    ): RefreshResult {
        val body = json.encodeToString(RefreshRequest.serializer(), RefreshRequest(refreshToken))
        val request =
            Request
                .Builder()
                .url("$address/api/v1/auth/refresh")
                .post(body.toRequestBody(JSON))
                .build()
        return try {
            http.newCall(request).execute().use { resp ->
                when {
                    resp.isSuccessful -> {
                        val pair = json.decodeFromString(TokenPair.serializer(), resp.body.string())
                        RefreshResult.Success(Tokens(pair.accessToken, pair.refreshToken))
                    }

                    resp.code == 401 -> {
                        RefreshResult.Revoked
                    }

                    else -> {
                        RefreshResult.Failed
                    }
                }
            }
        } catch (_: IOException) {
            RefreshResult.Failed
        } catch (_: SerializationException) {
            RefreshResult.Failed
        }
    }

    private companion object {
        val JSON = "application/json".toMediaType()
        const val LAN_TIMEOUT_MS = 1_500L
        const val WAN_TIMEOUT_MS = 5_000L
    }
}

/** 可取消的 OkHttp 调用。 */
suspend fun Call.await(): Response =
    suspendCancellableCoroutine { cont ->
        cont.invokeOnCancellation { cancel() }
        enqueue(
            object : Callback {
                override fun onResponse(
                    call: Call,
                    response: Response,
                ) = cont.resume(response) { _, r, _ -> r.close() }

                override fun onFailure(
                    call: Call,
                    e: IOException,
                ) = cont.resumeWithException(e)
            },
        )
    }
