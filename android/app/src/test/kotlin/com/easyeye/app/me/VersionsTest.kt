package com.easyeye.app.me

import com.easyeye.app.me.Versions.Advice
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class VersionsTest {
    @Test
    fun compare() {
        assertTrue(Versions.compare("1.10.0", "1.9.3") > 0)
        assertTrue(Versions.compare("1.0.0-dev", "1.0.0") < 0)
        assertEquals(0, Versions.compare("v1.2.3", "1.2.3"))
        assertEquals(0, Versions.compare("1.2", "1.2.0"))
        assertTrue(Versions.compare("0.0.0-dev", "0.1.0") < 0)
    }

    @Test
    fun advice() {
        assertEquals(Advice.UPDATE_AVAILABLE, Versions.advice("1.0.0", "1.1.0", "1.1.0", "1.0.0"))
        assertEquals(Advice.NONE, Versions.advice("1.1.0", "1.1.0", "1.1.0", "1.0.0"))
        // 服务器没有内置 APK
        assertEquals(Advice.NONE, Versions.advice("1.0.0", "1.1.0", null, null))
        // 低于服务器要求的最低版本
        assertEquals(Advice.UPDATE_REQUIRED, Versions.advice("0.9.0", "1.1.0", "1.1.0", "1.0.0"))
        // App 比服务器内置的还新（先升级了 App）
        assertEquals(Advice.NONE, Versions.advice("1.2.0", "1.1.0", "1.1.0", "1.0.0"))
        // 开发版不参与检查
        assertEquals(Advice.NONE, Versions.advice("1.0.0", "0.0.0-dev", null, "0.0.0"))
        assertEquals(Advice.NONE, Versions.advice("0.0.0-dev", "1.1.0", "1.1.0", "1.0.0"))
    }
}
