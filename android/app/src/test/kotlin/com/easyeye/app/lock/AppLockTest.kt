package com.easyeye.app.lock

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AppLockTest {
    private val saved = mutableListOf<Boolean>()
    private var clock = 1_000_000L

    private fun lock(enabled: Boolean) = AppLock(enabled, save = { saved += it }, now = { clock })

    /** 在后台待 [millis] 毫秒再回来 */
    private fun AppLock.away(millis: Long) {
        onPaused()
        onBackground()
        clock += millis
        onForeground()
        onResumed()
    }

    @Test
    fun coldStartLocksWhenEnabled() {
        val lock = lock(enabled = true)
        assertTrue(lock.locked.value)
        assertTrue(lock.concealed.value)
        // 第一次可见时自动弹出验证，只弹一次
        assertTrue(lock.takeAutoPrompt())
        assertFalse(lock.takeAutoPrompt())

        val off = lock(enabled = false)
        off.onBackground()
        assertFalse(off.concealed.value)
        clock += AppLock.GRACE_MS * 10
        off.onForeground()
        assertFalse(off.locked.value)
        assertFalse(off.takeAutoPrompt())
    }

    @Test
    fun locksOnlyAfterGracePeriod() {
        val lock = lock(enabled = true)
        lock.onAuthStarted()
        lock.onAuthFinished(success = true)
        assertFalse(lock.locked.value)
        assertFalse(lock.concealed.value)

        // 切出去马上回来不用再验证；离开期间不锁定，但弹窗的窗口先藏起来
        lock.onBackground()
        assertFalse(lock.locked.value)
        assertTrue(lock.concealed.value)
        clock += AppLock.GRACE_MS - 1
        lock.onForeground()
        assertFalse(lock.locked.value)
        assertFalse(lock.concealed.value)
        assertFalse(lock.takeAutoPrompt())

        // 每次离开重新计时，不累加
        lock.away(AppLock.GRACE_MS - 1)
        assertFalse(lock.locked.value)

        lock.away(AppLock.GRACE_MS)
        assertTrue(lock.locked.value)
        assertTrue(lock.concealed.value)
        assertTrue(lock.takeAutoPrompt())
        lock.onAuthStarted()
        lock.onAuthFinished(success = true)
        assertFalse(lock.concealed.value)
    }

    @Test
    fun awayTimeCountsFromPause() {
        val lock = lock(enabled = false)
        lock.enable()
        // 只暂停（上面盖了系统的权限框）不算离开
        lock.onPaused()
        clock += AppLock.GRACE_MS * 2
        lock.onResumed()
        assertFalse(lock.locked.value)

        // 按 Home 键后桌面忙，系统过了几秒才让 App 停止：从页面暂停算起
        lock.onPaused()
        clock += 8_000
        lock.onBackground()
        clock += 3_000
        lock.onForeground()
        assertTrue(lock.locked.value)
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
        // 锁着的时候离开再回来，不论多久都再自动弹出一次
        lock.away(1)
        assertTrue(lock.takeAutoPrompt())
    }

    @Test
    fun backgroundDuringAuthenticationDoesNotPromptTwice() {
        // Android 9、10 输入锁屏密码时 App 进入后台，回来后结果才到达
        val lock = lock(enabled = true)
        lock.takeAutoPrompt()
        lock.onAuthStarted()
        lock.away(AppLock.GRACE_MS * 3)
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

        lock.away(AppLock.GRACE_MS)
        assertTrue(lock.locked.value)
        // 手机去掉锁屏密码后无从验证，锁定页直接关闭指纹解锁
        lock.disable()
        assertFalse(lock.enabled.value)
        assertFalse(lock.locked.value)
        assertFalse(lock.concealed.value)
        assertFalse(lock.takeAutoPrompt())
        assertEquals(listOf(true, false), saved)
    }
}
