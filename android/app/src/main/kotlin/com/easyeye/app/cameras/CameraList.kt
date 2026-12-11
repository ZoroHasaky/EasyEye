package com.easyeye.app.cameras

import com.easyeye.api.models.Camera
import com.easyeye.api.models.CameraStatus
import com.easyeye.api.models.Room
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long

/** 摄像头列表页的数据（docs/05 §3.4）。 */
data class CameraList(
    val cameras: List<Camera> = emptyList(),
    val rooms: List<Room> = emptyList(),
    val loaded: Boolean = false,
) {
    /** 有摄像头的房间，按房间顺序；不属于任何房间的摄像头不单独成组 */
    val usedRooms: List<Room> get() = rooms.filter { r -> cameras.any { it.roomId == r.id } }

    val onlineCount: Int get() = cameras.count { it.enabled && it.status?.online == true }

    fun inRoom(roomId: Long?): List<Camera> = if (roomId == null) cameras else cameras.filter { it.roomId == roomId }

    /** 用 WebSocket 推送的状态更新某台摄像头；没有这台摄像头时（例如刚添加）返回 null，由调用方重新拉取列表。 */
    fun withStatus(
        id: Long,
        status: CameraStatus?,
    ): CameraList? {
        if (cameras.none { it.id == id }) return null
        return copy(cameras = cameras.map { if (it.id == id) it.copy(status = status) else it })
    }
}

/** 实时推送的消息（docs/03 §9.3）。只解析列表页用到的类型。 */
sealed interface WsEvent {
    data class Status(
        val id: Long,
        val status: CameraStatus?,
    ) : WsEvent

    data object SessionRevoked : WsEvent

    data object Other : WsEvent

    companion object {
        fun parse(
            text: String,
            json: Json,
        ): WsEvent =
            runCatching {
                val obj = json.parseToJsonElement(text).jsonObject
                when (obj["type"]?.jsonPrimitive?.content) {
                    "camera.status" -> {
                        val data = obj["data"]!!.jsonObject
                        val st = (data["status"] as? JsonObject)?.let { json.decodeFromJsonElement<CameraStatus>(it) }
                        Status(data["id"]!!.jsonPrimitive.long, st)
                    }

                    "session.revoked" -> {
                        SessionRevoked
                    }

                    else -> {
                        Other
                    }
                }
            }.getOrDefault(Other)
    }
}
