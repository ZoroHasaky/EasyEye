package com.easyeye.app.lock

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AppLockTest {
    private val saved = mutableListOf<Boolean>()

    private fun lock(enabled: Boolean) = AppLock(enabled) { saved += it }

    @Test
    fun coldStartLocksWhenEnabled() {
        val lock = lock(enabled = true)
        assertTrue(lock.locked.value)
        // 第一次可见时自动弹出验证，只弹一次
        assertTrue(lock.takeAutoPrompt())
        assertFalse(lock.takeAutoPrompt())

        val off = lock(enabled = false)
        off.onBackground()
        off.onForeground()
        assertFalse(off.locked.value)
        assertFalse(off.takeAutoPrompt())
    }

    @Test
    fun locksAgainAfterBackground() {
        val lock = lock(enabled = true)
        lock.onAuthStarted()
        lock.onAuthFinished(success = true)
        assertFalse(lock.locked.value)

        lock.onBackground()
        assertTrue(lock.locked.value)
        lock.onForeground()
        assertTrue(lock.takeAutoPrompt())
    }

    @Test
    fun cancelKeepsLockedWithoutPromptingAgain() {
        val lock = lock(enabled = true)
        assertTrue(lock.takeAutoPrompt())
        lock.onAuthStarted()
        lock.onAuthFinished(success = false)
        assertTrue(lock.locked.value)
        // 用户取消后不再自动弹出，要点“解锁”
        assertFalse(lock.takeAutoPrompt())
    }

    @Test
    fun backgroundDuringAuthenticationDoesNotPromptTwice() {
        // Android 9、10 输入锁屏密码时 App 短暂进入后台，回来后结果才到达
        val lock = lock(enabled = true)
        lock.takeAutoPrompt()
        lock.onAuthStarted()
        lock.onBackground()
        lock.onForeground()
        assertFalse(lock.takeAutoPrompt())
        lock.onAuthFinished(success = true)
        assertFalse(lock.locked.value)
    }

    @Test
    fun enableAndDisableAreSaved() {
        val lock = lock(enabled = false)
        lock.enable()
        assertTrue(lock.enabled.value)
        // 开启时已经在 App 里，不立即锁定
        assertFalse(lock.locked.value)

        lock.onBackground()
        lock.onForeground()
        assertTrue(lock.locked.value)
        // 手机去掉锁屏密码后无从验证，锁定页直接关闭指纹解锁
        lock.disable()
        assertFalse(lock.enabled.value)
        assertFalse(lock.locked.value)
        assertFalse(lock.takeAutoPrompt())
        assertEquals(listOf(true, false), saved)
    }
}
