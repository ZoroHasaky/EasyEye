package com.easyeye.api.apis

import com.easyeye.api.infrastructure.CollectionFormats.*
import retrofit2.http.*
import retrofit2.Response
import okhttp3.RequestBody
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

import com.easyeye.api.models.ChangePasswordRequest
import com.easyeye.api.models.ErrorResponse
import com.easyeye.api.models.LoginRequest
import com.easyeye.api.models.LoginResponse
import com.easyeye.api.models.RefreshRequest
import com.easyeye.api.models.Session
import com.easyeye.api.models.TokenPair
import com.easyeye.api.models.User

interface AuthApi {
    /**
     * PUT me/password
     * 修改自己的密码
     * 校验当前密码，修改后注销自己的其他设备，当前会话保留。业务错误码：wrong_password（400）、weak_password（400，details.reason）。 
     * Responses:
     *  - 204: 已修改
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param changePasswordRequest 
     * @return [Unit]
     */
    @PUT("me/password")
    suspend fun changePassword(@Body changePasswordRequest: ChangePasswordRequest): Response<Unit>

    /**
     * DELETE me/sessions/{id}
     * 注销自己的一台设备
     * 也可以注销当前会话，效果与 logout 相同，但不清除 Cookie。
     * Responses:
     *  - 204: 已注销
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @return [Unit]
     */
    @DELETE("me/sessions/{id}")
    suspend fun deleteMySession(@Path("id") id: kotlin.Long): Response<Unit>

    /**
     * GET me
     * 当前用户
     * 
     * Responses:
     *  - 200: 当前用户
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [User]
     */
    @GET("me")
    suspend fun getMe(): Response<User>

    /**
     * GET me/sessions
     * 我的设备
     * 
     * Responses:
     *  - 200: 未过期的会话，最近活跃的在前
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [kotlin.collections.List<Session>]
     */
    @GET("me/sessions")
    suspend fun listMySessions(): Response<kotlin.collections.List<Session>>

    /**
     * POST auth/login
     * 登录
     * client 为 web 时，令牌写入 Cookie，响应体中没有 tokens；为 android 时，响应体中返回访问令牌和刷新令牌。 业务错误码：invalid_credentials（401）；失败次数过多时返回 rate_limited（429，details.retryAfterSeconds）。 
     * Responses:
     *  - 200: 登录成功
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param loginRequest 
     * @return [LoginResponse]
     */
    @POST("auth/login")
    suspend fun login(@Body loginRequest: LoginRequest): Response<LoginResponse>

    /**
     * POST auth/logout
     * 注销当前会话
     * 
     * Responses:
     *  - 204: 已注销。Web 的 Cookie 同时被清除
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [Unit]
     */
    @POST("auth/logout")
    suspend fun logout(): Response<Unit>

    /**
     * POST auth/refresh
     * 用刷新令牌换取新令牌（Android）
     * 刷新令牌每次使用后轮换，旧令牌作废。已轮换的旧令牌在 60 秒内再次出现时按网络重试处理； 超过 60 秒后再出现，视为被盗用，整个会话被注销，返回 401。 
     * Responses:
     *  - 200: 新令牌
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param refreshRequest 
     * @return [TokenPair]
     */
    @POST("auth/refresh")
    suspend fun refreshToken(@Body refreshRequest: RefreshRequest): Response<TokenPair>

}
