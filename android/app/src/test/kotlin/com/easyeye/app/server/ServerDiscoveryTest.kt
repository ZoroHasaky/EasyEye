package com.easyeye.app.server

import org.junit.Assert.assertEquals
import org.junit.Test

class ServerDiscoveryTest {
    @Test
    fun address() {
        assertEquals("http://192.168.1.10:8800", ServerDiscovery.address("192.168.1.10", 8800, v6 = false))
        // IPv6 加方括号，去掉网卡后缀
        assertEquals("http://[fe80::1]:8800", ServerDiscovery.address("fe80::1%wlan0", 8800, v6 = true))
        // 发现的地址能被规整，和手动输入走同一个流程
        assertEquals("http://[fd00::5]:8800", Addresses.normalize(ServerDiscovery.address("fd00::5", 8800, v6 = true)))
    }
}
