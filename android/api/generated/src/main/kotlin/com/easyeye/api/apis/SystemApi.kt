package com.easyeye.api.apis

import com.easyeye.api.infrastructure.CollectionFormats.*
import retrofit2.http.*
import retrofit2.Response
import okhttp3.RequestBody
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

import com.easyeye.api.models.ErrorResponse
import com.easyeye.api.models.StorageSettings
import com.easyeye.api.models.StorageSettingsInput
import com.easyeye.api.models.SystemInfo
import com.easyeye.api.models.SystemStatus

interface SystemApi {
    /**
     * GET system/storage
     * 录像存储设置（管理员）
     * 
     * Responses:
     *  - 200: 存储设置
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [StorageSettings]
     */
    @GET("system/storage")
    suspend fun getStorageSettings(): Response<StorageSettings>

    /**
     * GET system/info
     * 服务器基本信息
     * 无需登录。App 据此判断能否连接这台服务器、服务器是否已初始化，并用 nonce 签名确认服务器身份（docs/03 §9.4）。 
     * Responses:
     *  - 200: 服务器信息
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param nonce 16～64 字节的随机数，Base64URL 编码（不带填充）。提供时响应中附带 signature (optional)
     * @return [SystemInfo]
     */
    @GET("system/info")
    suspend fun getSystemInfo(@Query("nonce") nonce: kotlin.String? = null): Response<SystemInfo>

    /**
     * GET system/status
     * 系统状态
     * 系统状态页的数据（D-03）。CPU 和内存是宿主机的数值，只在 Linux 上提供；CPU 是最近 5 秒的平均值。 成员只能看到有权限的摄像头；存储用量和录像目录只返回给管理员。 
     * Responses:
     *  - 200: 系统状态
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [SystemStatus]
     */
    @GET("system/status")
    suspend fun getSystemStatus(): Response<SystemStatus>

    /**
     * PUT system/storage
     * 修改录像存储设置（管理员）
     * 修改后立即按新设置检查一次（docs/03 §6.2、§6.4）。thresholdBytes 超出 [minThresholdBytes, maxThresholdBytes]、 limitBytes 超出 [minLimitBytes, maxLimitBytes] 时返回 bad_request（details.field 为字段名，details.min、details.max）。 
     * Responses:
     *  - 200: 修改后的存储设置
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param storageSettingsInput 
     * @return [StorageSettings]
     */
    @PUT("system/storage")
    suspend fun updateStorageSettings(@Body storageSettingsInput: StorageSettingsInput): Response<StorageSettings>

}
