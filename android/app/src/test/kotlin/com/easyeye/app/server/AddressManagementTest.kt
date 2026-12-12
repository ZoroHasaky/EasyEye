package com.easyeye.app.server

import androidx.datastore.core.DataStore
import com.easyeye.app.data.ServerStore
import com.easyeye.app.net.FakeServer
import com.easyeye.app.net.HttpServerClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

private class Memory : DataStore<ServerList> {
    private val flow = MutableStateFlow(ServerList())
    override val data: Flow<ServerList> = flow

    override suspend fun updateData(transform: suspend (t: ServerList) -> ServerList): ServerList =
        transform(flow.value).also { flow.value = it }
}

/** “我的”页的地址管理（docs/05 §3.2）：新地址用已保存的公钥校验，通过才保存。 */
class AddressManagementTest {
    private val json = Json { ignoreUnknownKeys = true }
    private val fake = FakeServer()
    private val other = FakeServer(serverId = "11111111-2222-3333-4444-555555555555")
    private val web = MockWebServer()
    private val otherWeb = MockWebServer()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val store = ServerStore(Memory())
    private val client = HttpServerClient(OkHttpClient(), json)

    // CI 机器刚启动时第一次请求较慢，探测超时放宽，避免偶尔超时
    private val connection = ConnectionManager(store, AddressSelector(client, lanTimeoutMs = 10_000, wanTimeoutMs = 10_000), scope, client)
    private lateinit var address: String

    @Before
    fun setUp() {
        runBlocking {
            web.dispatcher = fake
            web.start()
            otherWeb.dispatcher = other
            otherWeb.start()
            address = web.url("/").toString().removeSuffix("/")
            connection.start()
            connection.addServer(ServerRecord(fake.serverId, "家", fake.publicKey, listOf(address), Tokens("a", "r")))
            awaitConnected()
        }
    }

    @After
    fun tearDown() {
        scope.cancel()
        web.close()
        otherWeb.close()
    }

    private suspend fun awaitConnected() = withTimeout(15_000) { connection.state.first { it.status == Connection.Status.CONNECTED } }

    private suspend fun saved() = store.current()!!.addresses

    @Test
    fun verifiesBeforeSaving() =
        runBlocking {
            // 同一台服务器的另一个地址（用 localhost 和 127.0.0.1 模拟两个地址）
            val second = address.replace("localhost", "127.0.0.1")
            assertEquals(AddressCheck.OK, connection.checkAddress(second))
            // 另一台服务器：签名用的是别的密钥，不能保存
            assertEquals(AddressCheck.OTHER_SERVER, connection.checkAddress(otherWeb.url("/").toString().removeSuffix("/")))
            // 连不上：端口 1 没有服务
            assertEquals(AddressCheck.UNREACHABLE, connection.checkAddress("http://127.0.0.1:1"))

            connection.addAddress(second)
            assertEquals(listOf(address, second), saved())
            // 重复添加不变
            connection.addAddress(second)
            assertEquals(listOf(address, second), saved())
        }

    @Test
    fun reorderAndRemoveKeepsOne() =
        runBlocking {
            val b = "https://cam.example.com"
            connection.addAddress(b)
            connection.moveAddress(b, up = true)
            assertEquals(listOf(b, address), saved())
            // 已在最前，不能再往上
            connection.moveAddress(b, up = true)
            assertEquals(listOf(b, address), saved())
            connection.removeAddress(b)
            assertEquals(listOf(address), saved())
            // 至少保留一个地址
            connection.removeAddress(address)
            assertEquals(listOf(address), saved())
            awaitConnected()
            assertEquals(address, connection.state.value.address)
        }

    @Test
    fun probeReportsAppVersions() =
        runBlocking {
            fake.appVersion = "1.2.0"
            fake.minAppVersion = "1.0.0"
            connection.reselect()
            val c = withTimeout(15_000) { connection.state.first { it.probe?.appVersion != null } }
            assertEquals("1.2.0", c.probe?.appVersion)
            assertEquals("1.0.0", c.probe?.minAppVersion)
        }

    @Test
    fun remembersWebRtcFailurePerAddress() {
        assertFalse(connection.webRtcFailed(address))
        connection.markWebRtcFailed(address)
        assertTrue(connection.webRtcFailed(address))
        assertFalse(connection.webRtcFailed("http://192.168.1.10:8800"))
        assertFalse(connection.webRtcFailed(null))
    }
}
