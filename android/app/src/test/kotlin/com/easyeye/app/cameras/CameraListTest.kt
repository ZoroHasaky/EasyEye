package com.easyeye.app.cameras

import com.easyeye.api.models.Camera
import com.easyeye.api.models.CameraStatus
import com.easyeye.api.models.CameraStreamInfo
import com.easyeye.api.models.Room
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class CameraListTest {
    private val json = Json { ignoreUnknownKeys = true }

    private fun cam(
        id: Long,
        room: Long = 0,
        enabled: Boolean = true,
        online: Boolean? = true,
    ) = Camera(
        id = id,
        name = "c$id",
        roomId = room,
        sort = id.toInt(),
        enabled = enabled,
        recordEnabled = true,
        recordAudio = true,
        retentionDays = 7,
        recordingsLimitBytes = 0,
        motionEnabled = false,
        motionSensitivity = 5,
        motionMasks = emptyList(),
        streamInfo = CameraStreamInfo(),
        status = online?.let { CameraStatus(it, false, it, 0, 0) },
    )

    private val list =
        CameraList(
            cameras = listOf(cam(1, room = 10), cam(2, room = 20, online = false), cam(3), cam(4, enabled = false, online = null)),
            rooms = listOf(Room(10, "门口", 0), Room(20, "客厅", 1), Room(30, "空房间", 2)),
            loaded = true,
        )

    @Test
    fun roomsAndCounts() {
        // 没有摄像头的房间不显示
        assertEquals(listOf(10L, 20L), list.usedRooms.map { it.id })
        assertEquals(2, list.onlineCount)
        assertEquals(listOf(2L), list.inRoom(20).map { it.id })
        assertEquals(4, list.inRoom(null).size)
    }

    @Test
    fun statusUpdate() {
        val next = list.withStatus(2, CameraStatus(true, true, true, 1500, 1))!!
        assertEquals(3, next.onlineCount)
        // 停用摄像头的状态推送为 null
        assertNull(list.withStatus(1, null)!!.cameras[0].status)
        // 不认识的摄像头：需要重新拉取列表
        assertNull(list.withStatus(99, null))
    }

    @Test
    fun parseEvents() {
        val status = """{"online":false,"subOnline":false,"recording":false,"bitrateKbps":0,"viewers":0}"""
        val st = WsEvent.parse("""{"type":"camera.status","data":{"id":3,"status":$status}}""", json)
        assertEquals(WsEvent.Status(3, CameraStatus(false, false, false, 0, 0)), st)
        assertEquals(WsEvent.Status(4, null), WsEvent.parse("""{"type":"camera.status","data":{"id":4,"status":null}}""", json))
        assertEquals(WsEvent.SessionRevoked, WsEvent.parse("""{"type":"session.revoked","data":{}}""", json))
        assertEquals(WsEvent.Other, WsEvent.parse("""{"type":"motion.start","data":{"cameraId":1}}""", json))
        assertEquals(WsEvent.Other, WsEvent.parse("not json", json))
    }
}
