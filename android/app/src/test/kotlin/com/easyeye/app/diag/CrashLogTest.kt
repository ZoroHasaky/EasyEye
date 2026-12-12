package com.easyeye.app.diag

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.time.LocalDateTime

class CrashLogTest {
    @get:Rule val tmp = TemporaryFolder()

    @Test
    fun keepsLatestFive() {
        val log = CrashLog(tmp.newFolder("crash"))
        val t0 = LocalDateTime.of(2026, 12, 12, 8, 0)
        repeat(7) { i -> log.write(Thread.currentThread(), IllegalStateException("boom $i"), t0.plusMinutes(i.toLong())) }
        val files = log.files()
        assertEquals(CrashLog.KEEP, files.size)
        // 最新的在前，最早的两次被删掉
        assertTrue(files.first().readText().contains("boom 6"))
        assertTrue(files.last().readText().contains("boom 2"))
        assertTrue(log.combined().contains("IllegalStateException"))
        log.clear()
        assertEquals(0, log.files().size)
    }
}
