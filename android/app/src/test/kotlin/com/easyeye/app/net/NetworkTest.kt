package com.easyeye.app.net

import com.easyeye.app.server.ServerRecord
import com.easyeye.app.server.Tokens
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import okhttp3.Request
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.util.Base64
import java.util.concurrent.Callable
import java.util.concurrent.Executors

private class FakeCurrent(
    override var address: String?,
    override var tokens: Tokens?,
) : CurrentServer {
    val failed = mutableListOf<String>()
    var revoked = false

    override fun onRequestFailed(address: String) {
        failed += address
    }

    override fun onTokensRefreshed(tokens: Tokens) {
        this.tokens = tokens
    }

    override fun onSessionRevoked() {
        tokens = null
        revoked = true
    }
}

class NetworkTest {
    private val json = Json { ignoreUnknownKeys = true }
    private val fake = FakeServer()
    private val web = MockWebServer()
    private val base = OkHttpClient()
    private lateinit var address: String

    @Before
    fun setUp() {
        web.dispatcher = fake
        web.start()
        address = web.url("/").toString().removeSuffix("/")
    }

    @After
    fun tearDown() {
        web.close()
    }

    private fun client(current: CurrentServer): OkHttpClient {
        val http = HttpServerClient(base, json)
        // 与 App 一致：客户端不跟随重定向，由 ServerInterceptor 只跟随同一服务器内的重定向
        return base
            .newBuilder()
            .followRedirects(false)
            .followSslRedirects(false)
            .addInterceptor(ServerInterceptor(current))
            .authenticator(TokenAuthenticator(current, http))
            .build()
    }

    private fun record(publicKey: String = fake.publicKey) = ServerRecord(fake.serverId, "家", publicKey, listOf(address))

    @Test
    fun probeAcceptsServerWithSavedKey() =
        runBlocking {
            val r = HttpServerClient(base, json).probe(address, record(), 2_000)
            assertNotNull(r)
            assertEquals("我的家", r!!.name)
        }

    @Test
    fun probeRejectsDeviceWithDifferentKey() =
        runBlocking {
            // 另一个网络中占用相同地址的设备：签名用的是它自己的密钥
            val saved = Base64.getEncoder().encodeToString(FakeServer().keys.public.encoded)
            assertNull(HttpServerClient(base, json).probe(address, record(saved), 2_000))
        }

    @Test
    fun probeRejectsDifferentServerId() =
        runBlocking {
            assertNull(HttpServerClient(base, json).probe(address, record().copy(serverId = "other"), 2_000))
        }

    @Test
    fun rewritesPlaceholderHostAndAddsToken() {
        val current = FakeCurrent(address, Tokens("access-1", "refresh-1"))
        client(current).newCall(Request.Builder().url(ApiHost.BASE_URL + "me").build()).execute().use {
            assertEquals(200, it.code)
        }
        val req = web.takeRequest()
        assertEquals("/api/v1/me", req.url.encodedPath)
        assertEquals("Bearer access-1", req.headers["Authorization"])
    }

    @Test
    fun followsSameServerRedirectWithToken() {
        // LL-HLS 播放列表的 cookieCheck 重定向
        val current = FakeCurrent(address, Tokens("access-1", "refresh-1"))
        client(current).newCall(Request.Builder().url(ApiHost.BASE_URL + "media/cameras/1/sub/hls/index.m3u8").build()).execute().use {
            assertEquals(200, it.code)
            assertEquals("1", it.request.url.queryParameter("cookieCheck"))
        }
    }

    @Test
    fun doesNotFollowRedirectToOtherHost() {
        val current = FakeCurrent(address, Tokens("access-1", "refresh-1"))
        client(current).newCall(Request.Builder().url(ApiHost.BASE_URL + "elsewhere").build()).execute().use {
            assertEquals(302, it.code)
        }
        assertEquals(1, web.requestCount)
    }

    @Test
    fun noVerifiedAddressSendsNothing() {
        val current = FakeCurrent(null, Tokens("access-1", "refresh-1"))
        val e = runCatching { client(current).newCall(Request.Builder().url(ApiHost.BASE_URL + "me").build()).execute() }.exceptionOrNull()
        assertTrue(e is NoVerifiedAddressException)
        assertEquals(0, web.requestCount)
    }

    @Test
    fun otherHostsGetNoToken() {
        // 当前地址是别的服务器，发往 MockWebServer 的请求不应带令牌
        val current = FakeCurrent("http://192.0.2.1:8800", Tokens("access-1", "refresh-1"))
        val req =
            Request
                .Builder()
                .url("$address/api/v1/me")
                .header("Authorization", "Bearer leaked")
                .build()
        client(current).newCall(req).execute().close()
        assertNull(web.takeRequest().headers["Authorization"])
    }

    @Test
    fun concurrent401RefreshesOnce() {
        val current = FakeCurrent(address, Tokens("access-1", "refresh-1"))
        fake.validAccess = "access-expired"
        val http = client(current)
        val pool = Executors.newFixedThreadPool(5)
        val codes =
            pool
                .invokeAll(
                    List(5) {
                        Callable { http.newCall(Request.Builder().url(ApiHost.BASE_URL + "me").build()).execute().use { it.code } }
                    },
                ).map { it.get() }
        pool.shutdown()
        assertEquals(List(5) { 200 }, codes)
        assertEquals(1, fake.refreshCalls.get())
        assertEquals(fake.validAccess, current.tokens?.accessToken)
        assertEquals(fake.validRefresh, current.tokens?.refreshToken)
    }

    @Test
    fun revokedSessionClearsTokens() {
        val current = FakeCurrent(address, Tokens("access-1", "refresh-stolen"))
        fake.validAccess = "access-expired"
        client(current).newCall(Request.Builder().url(ApiHost.BASE_URL + "me").build()).execute().use {
            assertEquals(401, it.code)
        }
        assertTrue(current.revoked)
        assertNull(current.tokens)
    }

    @Test
    fun networkErrorTriggersReselect() {
        val dead = "http://127.0.0.1:1"
        val current = FakeCurrent(dead, null)
        runCatching { client(current).newCall(Request.Builder().url(ApiHost.BASE_URL + "me").build()).execute() }
        assertEquals(listOf(dead), current.failed)
        assertFalse(current.revoked)
    }
}
