package com.easyeye.api.apis

import com.easyeye.api.infrastructure.CollectionFormats.*
import retrofit2.http.*
import retrofit2.Response
import okhttp3.RequestBody
import okhttp3.ResponseBody
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

import com.easyeye.api.models.Brand
import com.easyeye.api.models.Camera
import com.easyeye.api.models.CameraInput
import com.easyeye.api.models.DiscoveredCamera
import com.easyeye.api.models.ErrorResponse
import com.easyeye.api.models.IdList
import com.easyeye.api.models.MotionMasksInput
import com.easyeye.api.models.OnvifProbeRequest
import com.easyeye.api.models.OnvifProbeResult
import com.easyeye.api.models.ProbeRequest
import com.easyeye.api.models.ProbeResult
import com.easyeye.api.models.Room
import com.easyeye.api.models.RoomInput

interface CamerasApi {
    /**
     * POST cameras
     * 添加摄像头（管理员）
     * 地址中带的账号密码会被拆出来单独保存。先调用 POST /cameras/probe 测试连接，10 分钟内添加时测试结果会一并保存。 业务错误码：invalid_stream_url（400，details.field 和 details.reason）。 
     * Responses:
     *  - 201: 已添加
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param cameraInput 
     * @return [Camera]
     */
    @POST("cameras")
    suspend fun createCamera(@Body cameraInput: CameraInput): Response<Camera>

    /**
     * POST rooms
     * 新建房间（管理员）
     * 业务错误码：room_name_taken（409）。
     * Responses:
     *  - 201: 已创建
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param roomInput 
     * @return [Room]
     */
    @POST("rooms")
    suspend fun createRoom(@Body roomInput: RoomInput): Response<Room>

    /**
     * DELETE cameras/{id}
     * 删除摄像头（管理员）
     * 默认保留已有的录像，按删除时的保留天数和容量上限自动清理，也可以用 POST /recordings/clear 删除。 deleteRecordings 为 true 时同时删除它的录像；删除时正在写入的文件几秒后录完，在下一次清理时（10 分钟内）删除 （docs/03 §6.5）。 
     * Responses:
     *  - 204: 已删除
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param deleteRecordings  (optional, default to false)
     * @return [Unit]
     */
    @DELETE("cameras/{id}")
    suspend fun deleteCamera(@Path("id") id: kotlin.Long, @Query("deleteRecordings") deleteRecordings: kotlin.Boolean? = false): Response<Unit>

    /**
     * DELETE rooms/{id}
     * 删除房间（管理员）
     * 房间里的摄像头变为不属于任何房间。
     * Responses:
     *  - 204: 已删除
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @return [Unit]
     */
    @DELETE("rooms/{id}")
    suspend fun deleteRoom(@Path("id") id: kotlin.Long): Response<Unit>

    /**
     * POST onvif/discover
     * 局域网发现 ONVIF 摄像头（管理员）
     * 组播 WS-Discovery，收集 3 秒内的响应（docs/03 §3.3）。需要 host 网络；bridge 网络下收不到响应，返回空列表， 界面应提示改为输入 IP。已经添加过的摄像头（主码流地址的主机相同）added 为 true。 
     * Responses:
     *  - 200: 发现的摄像头，按 IP 排序
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [kotlin.collections.List<DiscoveredCamera>]
     */
    @POST("onvif/discover")
    suspend fun discoverOnvif(): Response<kotlin.collections.List<DiscoveredCamera>>

    /**
     * GET cameras/{id}
     * 摄像头详情
     * 
     * Responses:
     *  - 200: 摄像头
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @return [Camera]
     */
    @GET("cameras/{id}")
    suspend fun getCamera(@Path("id") id: kotlin.Long): Response<Camera>

    /**
     * GET cameras/{id}/snapshot
     * 摄像头截图（需要 live 权限）
     * 用于摄像头列表的缩略图（docs/03 §8.3）。从子码流（没有子码流时从主码流）解码一帧，宽度不超过 1280。 结果缓存 60 秒，缓存过期时先返回旧图，后台刷新。摄像头已停用或离线时返回 camera_offline（404）。 
     * Responses:
     *  - 200: JPEG 图片
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param fresh 为 true 时不使用缓存，用于屏蔽区域编辑器的底图 (optional)
     * @return [ResponseBody]
     */
    @GET("cameras/{id}/snapshot")
    suspend fun getCameraSnapshot(@Path("id") id: kotlin.Long, @Query("fresh") fresh: kotlin.Boolean? = null): Response<ResponseBody>

    /**
     * GET brands
     * 品牌 RTSP 地址模板（管理员）
     * 地址中的 {host} 换成摄像头的 IP（docs/03 §3.4）。
     * Responses:
     *  - 200: 品牌模板
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [kotlin.collections.List<Brand>]
     */
    @GET("brands")
    suspend fun listBrands(): Response<kotlin.collections.List<Brand>>

    /**
     * GET cameras
     * 摄像头列表
     * 按排序返回当前用户有权限的摄像头，包括已停用的。
     * Responses:
     *  - 200: 摄像头列表
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [kotlin.collections.List<Camera>]
     */
    @GET("cameras")
    suspend fun listCameras(): Response<kotlin.collections.List<Camera>>

    /**
     * GET rooms
     * 房间列表
     * 
     * Responses:
     *  - 200: 按排序返回
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @return [kotlin.collections.List<Room>]
     */
    @GET("rooms")
    suspend fun listRooms(): Response<kotlin.collections.List<Room>>

    /**
     * POST cameras/probe
     * 测试摄像头连接（管理员）
     * 连接摄像头，最多读取 10 秒或 2 个关键帧，返回编码、分辨率、帧率、关键帧间隔、是否有 B 帧和音频编码（docs/03 §3.2）。 地址不合规时整个请求返回 400；摄像头连不上等结果放在各码流的 error 中，请求本身返回 200。 修改已有摄像头时传 cameraId，没有填写的账号密码取已保存的。新地址换到了别的主机时必须重新填写密码， 否则返回 camera_password_required（400）。 
     * Responses:
     *  - 200: 测试结果
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param probeRequest 
     * @return [ProbeResult]
     */
    @POST("cameras/probe")
    suspend fun probeCamera(@Body probeRequest: ProbeRequest): Response<ProbeResult>

    /**
     * POST onvif/probe
     * 按 IP 用 ONVIF 读取码流地址（管理员）
     * 读取设备信息、Profiles 和流地址（docs/03 §3.3）。没有指定端口时依次尝试 80、2020、8000、8080、8899。 分辨率最高的作为主码流，其余中优先选 H.264 作为子码流。返回的地址不含账号密码，主机已换成请求中的地址。 错误：onvif_unreachable（这个地址上没有 ONVIF 服务）、camera_unauthorized、onvif_no_stream、onvif_error（502）； 地址不合规返回 bad_request。 
     * Responses:
     *  - 200: 设备信息和码流
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param onvifProbeRequest 
     * @return [OnvifProbeResult]
     */
    @POST("onvif/probe")
    suspend fun probeOnvif(@Body onvifProbeRequest: OnvifProbeRequest): Response<OnvifProbeResult>

    /**
     * PUT cameras/order
     * 调整摄像头顺序（管理员）
     * 
     * Responses:
     *  - 204: 已保存
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param idList 
     * @return [Unit]
     */
    @PUT("cameras/order")
    suspend fun reorderCameras(@Body idList: IdList): Response<Unit>

    /**
     * PUT rooms/order
     * 调整房间顺序（管理员）
     * 
     * Responses:
     *  - 204: 已保存
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param idList 
     * @return [Unit]
     */
    @PUT("rooms/order")
    suspend fun reorderRooms(@Body idList: IdList): Response<Unit>

    /**
     * PUT cameras/{id}/motion-masks
     * 设置屏蔽区域（管理员）
     * 整体替换摄像头的屏蔽区域（docs/03 §7.2）。屏蔽区域内的变化不算移动。最多 16 个多边形，每个 3～32 个顶点， 坐标是 0～1 的比例，原点在画面左上角。空数组表示不屏蔽。保存后移动侦测在几秒内按新区域重新开始。 
     * Responses:
     *  - 200: 修改后的摄像头
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param motionMasksInput 
     * @return [Camera]
     */
    @PUT("cameras/{id}/motion-masks")
    suspend fun setMotionMasks(@Path("id") id: kotlin.Long, @Body motionMasksInput: MotionMasksInput): Response<Camera>

    /**
     * PATCH cameras/{id}
     * 修改摄像头（管理员）
     * 只修改请求中出现的字段。地址换到了别的主机时必须重新填写密码，否则返回 camera_password_required（400）。 
     * Responses:
     *  - 200: 修改后的摄像头
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param cameraInput 
     * @return [Camera]
     */
    @PATCH("cameras/{id}")
    suspend fun updateCamera(@Path("id") id: kotlin.Long, @Body cameraInput: CameraInput): Response<Camera>

    /**
     * PATCH rooms/{id}
     * 重命名房间（管理员）
     * 
     * Responses:
     *  - 200: 修改后的房间
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param roomInput 
     * @return [Room]
     */
    @PATCH("rooms/{id}")
    suspend fun updateRoom(@Path("id") id: kotlin.Long, @Body roomInput: RoomInput): Response<Room>

}
