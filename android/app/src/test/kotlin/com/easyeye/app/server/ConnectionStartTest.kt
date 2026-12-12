package com.easyeye.app.server

import androidx.datastore.core.DataStore
import com.easyeye.app.data.ServerStore
import com.easyeye.app.net.FakeServer
import com.easyeye.app.net.HttpServerClient
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Test

/** 读取时停在 [gate] 前的存储：读到的是开门之前的内容，用来模拟读本地文件期间存储被修改 */
private class SlowRead : DataStore<ServerList> {
    val reading = CompletableDeferred<Unit>()
    val gate = CompletableDeferred<Unit>()
    private val state = MutableStateFlow(ServerList())

    override val data: Flow<ServerList> =
        flow {
            val snapshot = state.value
            reading.complete(Unit)
            gate.await()
            emit(snapshot)
        }

    override suspend fun updateData(transform: suspend (t: ServerList) -> ServerList): ServerList =
        transform(state.value).also { state.value = it }
}

/** 启动时读取本地保存的服务器（docs/05 §3.2）：读取期间的修改不能被读到的旧内容覆盖。 */
class ConnectionStartTest {
    private val json = Json { ignoreUnknownKeys = true }
    private val fake = FakeServer()
    private val web = MockWebServer()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val slow = SlowRead()
    private val store = ServerStore(slow)
    private val client = HttpServerClient(OkHttpClient(), json)
    private val connection = ConnectionManager(store, AddressSelector(client, lanTimeoutMs = 10_000, wanTimeoutMs = 10_000), scope, client)
    private lateinit var address: String

    @Before
    fun setUp() {
        web.dispatcher = fake
        web.start()
        address = web.url("/").toString().removeSuffix("/")
    }

    @After
    fun tearDown() {
        scope.cancel()
        web.close()
    }

    @Test
    fun serverAddedWhileLoadingIsKept() =
        runBlocking {
            connection.start()
            // start() 已经读到“没有服务器”，这时登录完成、添加了服务器
            slow.reading.await()
            connection.addServer(ServerRecord(fake.serverId, "家", fake.publicKey, listOf(address), Tokens("a", "r")))
            slow.gate.complete(Unit)

            val c = withTimeout(15_000) { connection.state.first { it.status == Connection.Status.CONNECTED } }
            assertEquals(address, c.address)
            assertEquals(fake.serverId, c.server?.serverId)
        }

    @Test
    fun serverRemovedWhileLoadingStaysRemoved() =
        runBlocking {
            store.save(ServerRecord(fake.serverId, "家", fake.publicKey, listOf(address), Tokens("a", "r")))
            connection.start()
            // start() 已经读到保存的服务器，这时用户选了“更换服务器”
            slow.reading.await()
            connection.removeServer()
            slow.gate.complete(Unit)

            // 给 start() 留出继续执行的时间：状态保持“没有服务器”，不会连回已移除的服务器
            delay(500)
            assertEquals(Connection.Status.NO_SERVER, connection.state.value.status)
            assertNull(connection.state.value.server)
        }
}
