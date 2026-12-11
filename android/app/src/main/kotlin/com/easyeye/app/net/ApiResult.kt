package com.easyeye.app.net

import com.easyeye.api.models.ErrorResponse
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonPrimitive
import retrofit2.Response
import java.io.IOException

/** 接口错误（docs/03 §9.1）。界面按 [code] 显示本地化文案，不显示服务端的英文 message。 */
data class ApiError(
    val status: Int,
    val code: String,
    val details: Map<String, String> = emptyMap(),
) {
    fun intDetail(key: String): Int? = details[key]?.toIntOrNull()

    companion object {
        /** 网络错误、超时等，没有拿到服务器的响应 */
        const val NETWORK = "network"
        const val UNKNOWN = "unknown"

        fun from(
            resp: Response<*>,
            json: Json,
        ): ApiError {
            val body = runCatching { resp.errorBody()?.string() }.getOrNull()
            val err = body?.let { runCatching { json.decodeFromString(ErrorResponse.serializer(), it).error }.getOrNull() }
            val details =
                err
                    ?.details
                    ?.mapNotNull { (k, v) ->
                        runCatching { v.jsonPrimitive.contentOrNull ?: v.jsonPrimitive.intOrNull?.toString() }.getOrNull()?.let {
                            k to
                                it
                        }
                    }?.toMap()
                    .orEmpty()
            return ApiError(resp.code(), err?.code ?: UNKNOWN, details)
        }
    }
}

sealed interface ApiResult<out T> {
    data class Ok<T>(
        val value: T,
    ) : ApiResult<T>

    data class Err(
        val error: ApiError,
    ) : ApiResult<Nothing>
}

/** 调用生成的 Retrofit 接口，把 HTTP 错误和网络错误统一成 [ApiResult]。 */
suspend fun <T> call(
    json: Json,
    block: suspend () -> Response<T>,
): ApiResult<T> =
    try {
        val resp = block()
        val body = resp.body()
        @Suppress("UNCHECKED_CAST")
        when {
            !resp.isSuccessful -> ApiResult.Err(ApiError.from(resp, json))
            body != null -> ApiResult.Ok(body)
            // 204 等没有响应体的成功响应
            else -> ApiResult.Ok(Unit as T)
        }
    } catch (_: IOException) {
        ApiResult.Err(ApiError(0, ApiError.NETWORK))
    }
