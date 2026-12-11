package com.easyeye.app.net

import com.easyeye.app.server.Tokens
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.Interceptor
import okhttp3.Request
import okhttp3.Response
import java.io.IOException

/** 接口客户端（Retrofit）使用的占位地址，实际请求时换成当前已通过身份校验的地址。 */
object ApiHost {
    const val PLACEHOLDER_HOST = "easyeye.invalid"
    const val BASE_URL = "http://$PLACEHOLDER_HOST/api/v1/"
}

/** 拦截器和 Authenticator 需要的当前连接信息，由 [com.easyeye.app.server.ConnectionManager] 实现。 */
interface CurrentServer {
    /** 当前地址，形如 http://192.168.1.10:8800；只有通过身份校验后才有值 */
    val address: String?
    val tokens: Tokens?

    fun onRequestFailed(address: String)

    fun onTokensRefreshed(tokens: Tokens)

    fun onSessionRevoked()
}

/** 没有通过身份校验的地址时，请求直接失败，不发出任何数据。 */
class NoVerifiedAddressException : IOException("no verified server address")

/**
 * 把占位地址换成当前地址，并只对当前地址带上访问令牌（docs/05 §3.2：先验证签名，通过后才发送令牌）。
 * 网络错误时通知重新选择地址。
 */
class ServerInterceptor(
    private val current: CurrentServer,
) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        var request = chain.request()
        if (request.url.host == ApiHost.PLACEHOLDER_HOST) {
            val address = current.address ?: throw NoVerifiedAddressException()
            val target = address.toHttpUrl()
            val url =
                request.url
                    .newBuilder()
                    .scheme(target.scheme)
                    .host(target.host)
                    .port(target.port)
                    .build()
            request = request.newBuilder().url(url).build()
        }
        val address = current.address
        val sameOrigin = address != null && origin(request.url.toString()) == address
        if (!sameOrigin) {
            // 非当前服务器的请求不带令牌，也不改写。已有的 Authorization 头去掉，防止误发
            return chain.proceed(request.newBuilder().removeHeader(AUTHORIZATION).build())
        }
        val token = current.tokens?.accessToken
        if (token != null && request.header(AUTHORIZATION) == null) {
            request = request.newBuilder().header(AUTHORIZATION, "Bearer $token").build()
        }
        return try {
            followSameOrigin(chain, request, address)
        } catch (e: IOException) {
            current.onRequestFailed(address)
            throw e
        }
    }

    /**
     * 客户端不跟随重定向（重定向可能把令牌带到别的主机）。唯一合法的重定向是 LL-HLS 的播放列表：
     * MediaMTX 第一次请求时 302 到带 cookieCheck 参数的同一地址（docs/03 §8.2），这里只跟随同一服务器内的重定向。
     */
    private fun followSameOrigin(
        chain: Interceptor.Chain,
        first: Request,
        address: String,
    ): Response {
        var request = first
        repeat(MAX_REDIRECTS) {
            val resp = chain.proceed(request)
            if (!resp.isRedirect) return resp
            val next = resp.header("Location")?.let { request.url.resolve(it) }
            if (next == null || origin(next.toString()) != address) return resp
            resp.close()
            request = request.newBuilder().url(next).build()
        }
        return chain.proceed(request)
    }

    companion object {
        const val AUTHORIZATION = "Authorization"
        private const val MAX_REDIRECTS = 3

        fun origin(url: String): String {
            val u = url.toHttpUrl()
            val defaultPort = if (u.scheme == "https") 443 else 80
            return if (u.port == defaultPort) "${u.scheme}://${u.host}" else "${u.scheme}://${u.host}:${u.port}"
        }
    }
}
