package com.easyeye.api.apis

import com.easyeye.api.infrastructure.CollectionFormats.*
import retrofit2.http.*
import retrofit2.Response
import okhttp3.RequestBody
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

import com.easyeye.api.models.Calendar
import com.easyeye.api.models.ErrorResponse
import com.easyeye.api.models.MotionEvent
import com.easyeye.api.models.PlaybackWindow
import com.easyeye.api.models.Timeline

interface RecordingsApi {
    /**
     * GET cameras/{id}/calendar
     * 有录像的日期（需要 playback 权限）
     * 按家庭时区列出某个月中有录像的日期。
     * Responses:
     *  - 200: 日历
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param month 月份，例如 2026-12
     * @return [Calendar]
     */
    @GET("cameras/{id}/calendar")
    suspend fun getCalendar(@Path("id") id: kotlin.Long, @Query("month") month: kotlin.String): Response<Calendar>


    /**
    * enum for parameter direction
    */
    @Serializable
    enum class DirectionGetPlayback(val value: kotlin.String) {
        @SerialName(value = "forward") FORWARD("forward"),
        @SerialName(value = "backward") BACKWARD("backward")
    }

    /**
     * GET cameras/{id}/playback
     * 开始回放（需要 playback 权限）
     * 找到包含 at 的连续录像，返回回放窗口和 HLS 点播列表地址（docs/03 §5.1）。at 没有录像时， direction&#x3D;forward 取之后的第一段，backward 取之前的最后一段；都没有时返回 no_recording（404）。 窗口最长 1 小时，并在编码参数变化处断开；播到 windowEnd 时以它为 at 再次请求。 窗口包含正在写入的录像时 live 为 true，列表类型为 EVENT，播放器需要定期刷新列表。 
     * Responses:
     *  - 200: 回放窗口
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param at 
     * @param direction  (optional, default to Direction.FORWARD)
     * @return [PlaybackWindow]
     */
    @GET("cameras/{id}/playback")
    suspend fun getPlayback(@Path("id") id: kotlin.Long, @Query("at") at: kotlin.String, @Query("direction") direction: DirectionGetPlayback? = DirectionGetPlayback.FORWARD): Response<PlaybackWindow>

    /**
     * GET cameras/{id}/timeline
     * 时间轴（需要 playback 权限）
     * 返回 [from, to) 内有录像的时间段（docs/03 §4.4）。相邻录像文件间隔不超过 2 秒的合并为一段。 正在写入的录像，结束时间最多滞后约 10 秒。范围最长 48 小时，否则返回 bad_request。 motionEvents 是与 [from, to) 重叠的移动片段，不裁剪（docs/03 §7.3）；进行中的片段 end 为当前时刻、ongoing 为 true。 
     * Responses:
     *  - 200: 时间轴
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param from 
     * @param to 
     * @return [Timeline]
     */
    @GET("cameras/{id}/timeline")
    suspend fun getTimeline(@Path("id") id: kotlin.Long, @Query("from") from: kotlin.String, @Query("to") to: kotlin.String): Response<Timeline>


    /**
    * enum for parameter direction
    */
    @Serializable
    enum class DirectionListMotionEvents(val value: kotlin.String) {
        @SerialName(value = "forward") FORWARD("forward"),
        @SerialName(value = "backward") BACKWARD("backward")
    }

    /**
     * GET cameras/{id}/motion-events
     * 上一个、下一个移动片段（需要 playback 权限）
     * direction&#x3D;forward 返回开始时间晚于 at 的片段，按时间先后排序；backward 返回开始时间早于 at 的片段， 从近到远排序。用于“上一个 / 下一个移动片段”。没有时返回空数组。 
     * Responses:
     *  - 200: 移动片段
     *  - 0: 错误。客户端按 code 显示本地化文案，不直接显示 message。
     *
     * @param id 
     * @param at 
     * @param direction 
     * @param limit  (optional, default to 1)
     * @return [kotlin.collections.List<MotionEvent>]
     */
    @GET("cameras/{id}/motion-events")
    suspend fun listMotionEvents(@Path("id") id: kotlin.Long, @Query("at") at: kotlin.String, @Query("direction") direction: DirectionListMotionEvents, @Query("limit") limit: kotlin.Int? = 1): Response<kotlin.collections.List<MotionEvent>>

}
