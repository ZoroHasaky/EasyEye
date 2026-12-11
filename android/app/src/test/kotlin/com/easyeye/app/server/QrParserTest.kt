package com.easyeye.app.server

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class QrParserTest {
    private val fp = "31d0e870d5fefcf04a6779543ba2a1b2427f3454eead586acde011ae69b5ac14"

    @Test
    fun loginQr() {
        // Web“我的账号 → 关于”中的登录二维码（web/src/views/AccountView.vue）
        val p = QrParser.parse("http://192.168.10.78:8800/?fp=$fp")!!
        assertEquals(listOf("http://192.168.10.78:8800"), p.addresses)
        assertEquals(fp, p.fingerprint)
        assertNull(p.inviteCode)
    }

    @Test
    fun inviteLinkWithAlternatives() {
        val alt = "https%3A%2F%2Fhome.example.com%2Chttp%3A%2F%2F%5B2408%3A8000%3A%3A1%5D%3A8800"
        val p = QrParser.parse("http://192.168.10.78:8800/invite/Ab3_x-9Z?alt=$alt&fp=$fp")!!
        assertEquals(listOf("http://192.168.10.78:8800", "https://home.example.com", "http://[2408:8000::1]:8800"), p.addresses)
        assertEquals("Ab3_x-9Z", p.inviteCode)
    }

    @Test
    fun rejectsOtherCodes() {
        assertNull(QrParser.parse("https://weixin.qq.com/r/abc"))
        assertNull(QrParser.parse("http://192.168.10.78:8800/?fp=short"))
        assertNull(QrParser.parse("WIFI:S:home;T:WPA;P:secret;;"))
        assertNull(QrParser.parse("easyeye://x?fp=$fp"))
    }

    @Test
    fun otherPathsAreNotInvites() {
        assertNull(QrParser.parse("http://192.168.10.78:8800/live/1?fp=$fp")!!.inviteCode)
    }
}
