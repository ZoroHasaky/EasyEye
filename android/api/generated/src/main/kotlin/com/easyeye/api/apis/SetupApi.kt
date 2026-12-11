package com.easyeye.api.apis

import com.easyeye.api.infrastructure.CollectionFormats.*
import retrofit2.http.*
import retrofit2.Response
import okhttp3.RequestBody
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

import com.easyeye.api.models.ErrorResponse
import com.easyeye.api.models.SetupRequest
import com.easyeye.api.models.SetupStatus

interface SetupApi {
    /**
     * GET setup/status
     * 初始化向导需要的信息
     * 无需登录。已初始化后仍可调用，但只返回 setupRequired&#x3D;false，不再暴露录像目录和磁盘空间。
     * Responses:
     *  - 200: 初始化状态
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [SetupStatus]
     */
    @GET("setup/status")
    suspend fun getSetupStatus(): Response<SetupStatus>

    /**
     * POST setup
     * 初始化：创建管理员
     * 需要容器日志中的一次性初始化码，连续输错 10 次后作废（docs/04 §3）。成功后用同一账号调用登录接口。 业务错误码：setup_code_invalid（400，details.remainingAttempts）、setup_code_locked（403）、 already_setup（409）、invalid_username（400）、weak_password（400，details.reason 为 too_short、too_long、common、same_as_username）。 
     * Responses:
     *  - 204: 初始化完成
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param setupRequest 
     * @return [Unit]
     */
    @POST("setup")
    suspend fun setup(@Body setupRequest: SetupRequest): Response<Unit>

}
