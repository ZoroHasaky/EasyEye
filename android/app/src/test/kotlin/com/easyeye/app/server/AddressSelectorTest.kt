package com.easyeye.app.server

import kotlinx.coroutines.delay
import kotlinx.coroutines.test.currentTime
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AddressesTest {
    @Test
    fun normalize() {
        assertEquals("http://192.168.1.10:8800", Addresses.normalize(" 192.168.1.10:8800/ "))
        assertEquals("https://home.example.com", Addresses.normalize("https://home.example.com/api/v1?x=1"))
        assertEquals("http://[fd00::1]:8800", Addresses.normalize("http://[fd00::1]:8800"))
        assertNull(Addresses.normalize("ftp://192.168.1.10"))
        assertNull(Addresses.normalize("http://"))
    }

    @Test
    fun lanAddresses() {
        listOf(
            "http://192.168.1.10:8800",
            "http://10.0.0.2",
            "http://172.16.5.1",
            "http://172.31.255.1",
            "http://169.254.1.1",
            "http://easyeye-1234abcd.local:8800",
            "http://[fd12::1]:8800",
            "http://[fe80::1]",
        ).forEach { assertTrue(it, Addresses.isLan(it)) }
    }

    @Test
    fun wanAddresses() {
        listOf(
            "http://172.32.0.1",
            "http://100.64.1.2",
            "https://home.example.com",
            "http://8.8.8.8",
            "http://[2408:8000::1]:8800",
        ).forEach { assertFalse(it, Addresses.isLan(it)) }
    }
}

class AddressSelectorTest {
    private val server = ServerRecord("id", "家", "key", emptyList())

    /** 每个地址的响应延迟（毫秒）；null 表示失败（在该延迟后）。 */
    private fun selector(vararg spec: Pair<String, Pair<Long, Boolean>>): AddressSelector {
        val map = spec.toMap()
        return AddressSelector({ addr, _, timeout ->
            val (ms, ok) = map.getValue(addr)
            if (ms > timeout) {
                delay(timeout)
                null
            } else {
                delay(ms)
                if (ok) ProbeResult(addr, "家", "1.0.0", 1) else null
            }
        })
    }

    @Test
    fun prefersLanEvenIfWanAnswersFirst() =
        runTest {
            val s = selector("http://192.168.1.10" to (800L to true), "https://home.example.com" to (100L to true))
            val r = s.select(server.copy(addresses = listOf("https://home.example.com", "http://192.168.1.10")))
            assertEquals("http://192.168.1.10", r?.address)
            assertEquals(800, currentTime)
        }

    @Test
    fun fallsBackToFirstWanAfterLanTimeout() =
        runTest {
            val s =
                selector(
                    "http://192.168.1.10" to (10_000L to true),
                    "https://a.example.com" to (3_000L to true),
                    "https://b.example.com" to (2_000L to true),
                )
            val r = s.select(server.copy(addresses = listOf("http://192.168.1.10", "https://a.example.com", "https://b.example.com")))
            assertEquals("https://b.example.com", r?.address)
            assertEquals(2_000, currentTime)
        }

    @Test
    fun lanFailureDoesNotWaitForTimeout() =
        runTest {
            val s = selector("http://192.168.1.10" to (50L to false), "https://a.example.com" to (300L to true))
            val r = s.select(server.copy(addresses = listOf("http://192.168.1.10", "https://a.example.com")))
            assertEquals("https://a.example.com", r?.address)
            assertEquals(300, currentTime)
        }

    @Test
    fun wanTimesOutAfterFiveSeconds() =
        runTest {
            val s = selector("http://192.168.1.10" to (50L to false), "https://a.example.com" to (9_000L to true))
            assertNull(s.select(server.copy(addresses = listOf("http://192.168.1.10", "https://a.example.com"))))
            assertEquals(5_000, currentTime)
        }

    @Test
    fun allFailedReturnsNullImmediately() =
        runTest {
            val s = selector("http://192.168.1.10" to (50L to false), "https://a.example.com" to (100L to false))
            assertNull(s.select(server.copy(addresses = listOf("http://192.168.1.10", "https://a.example.com"))))
            assertEquals(100, currentTime)
        }
}
