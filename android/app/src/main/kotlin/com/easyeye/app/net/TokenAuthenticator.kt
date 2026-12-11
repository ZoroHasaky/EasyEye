package com.easyeye.app.net

import com.easyeye.app.server.Tokens
import okhttp3.Authenticator
import okhttp3.Request
import okhttp3.Response
import okhttp3.Route

/** 刷新令牌的结果。 */
sealed interface RefreshResult {
    data class Success(
        val tokens: Tokens,
    ) : RefreshResult

    /** 服务器明确拒绝（401）：会话已被注销或刷新令牌被盗用 */
    data object Revoked : RefreshResult

    /** 网络错误等，令牌保持不变，下次请求再试 */
    data object Failed : RefreshResult
}

fun interface TokenRefresher {
    /** 同步调用，在 OkHttp 的线程上执行。 */
    fun refresh(
        address: String,
        refreshToken: String,
    ): RefreshResult
}

/**
 * 收到 401 时用刷新令牌换新令牌，再重试原请求（docs/05 §3.2）。
 * 多个请求同时收到 401 时只刷新一次：后到的请求发现令牌已经换过，直接用新令牌重试。
 * 刷新被拒绝时通知注销，界面回到登录页。
 */
class TokenAuthenticator(
    private val current: CurrentServer,
    private val refresher: TokenRefresher,
) : Authenticator {
    private val lock = Any()

    override fun authenticate(
        route: Route?,
        response: Response,
    ): Request? {
        val request = response.request
        val used = request.header(ServerInterceptor.AUTHORIZATION)?.removePrefix("Bearer ") ?: return null
        // 换了新令牌仍然 401，不再重试
        if (response.priorResponse != null) return null
        synchronized(lock) {
            val tokens = current.tokens ?: return null
            if (tokens.accessToken != used) return request.withToken(tokens.accessToken)
            // 只向当前已通过身份校验的地址刷新
            val address = current.address?.takeIf { it == ServerInterceptor.origin(request.url.toString()) } ?: return null
            return when (val r = refresher.refresh(address, tokens.refreshToken)) {
                is RefreshResult.Success -> {
                    current.onTokensRefreshed(r.tokens)
                    request.withToken(r.tokens.accessToken)
                }

                RefreshResult.Revoked -> {
                    current.onSessionRevoked()
                    null
                }

                RefreshResult.Failed -> {
                    null
                }
            }
        }
    }

    private fun Request.withToken(token: String) = newBuilder().header(ServerInterceptor.AUTHORIZATION, "Bearer $token").build()
}
