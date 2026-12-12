package com.easyeye.app.server

import androidx.datastore.core.DataStore
import com.easyeye.app.data.ServerStore
import com.easyeye.app.net.ApiResult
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
import kotlinx.serialization.json.Json
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.security.KeyPairGenerator
import java.util.Base64

private class MemoryStore : DataStore<ServerList> {
    private val flow = MutableStateFlow(ServerList())
    override val data: Flow<ServerList> = flow

    override suspend fun updateData(transform: suspend (t: ServerList) -> ServerList): ServerList =
        transform(flow.value).also { flow.value = it }
}

class OnboardingTest {
    private val json = Json { ignoreUnknownKeys = true }
    private val fake = FakeServer()
    private val web = MockWebServer()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val store = ServerStore(MemoryStore())
    private val client = HttpServerClient(OkHttpClient(), json)
    private val connection = ConnectionManager(store, AddressSelector(client), scope, client)
    private val onboarding = Onboarding(client, connection, json)
    private lateinit var address: String

    @Before
    fun setUp() {
        web.dispatcher = fake
        web.start()
        address = web.url("/").toString().removeSuffix("/")
        connection.start()
    }

    @After
    fun tearDown() {
        scope.cancel()
        web.close()
    }

    private fun fingerprint() = ServerIdentity.fingerprint(fake.publicKey)

    @Test
    fun manualAddressThenLogin() =
        runBlocking {
            val r = onboarding.inspect(address.removePrefix("http://"))
            assertTrue(r is Onboarding.Inspect.Ok)
            val c = (r as Onboarding.Inspect.Ok).candidate
            assertFalse(c.verifiedByQr)
            assertEquals(fake.serverId, c.serverId)
            assertEquals(fingerprint(), c.fingerprint)

            val err = onboarding.login(c, "admin", "wrong")
            assertEquals("invalid_credentials", (err as ApiResult.Err).error.code)
            assertEquals(null, store.current())

            assertTrue(onboarding.login(c, " admin ", "kitchen-window-42") is ApiResult.Ok)
            val saved = store.current()!!
            assertEquals(fake.publicKey, saved.publicKey)
            assertEquals(listOf(address), saved.addresses)
            assertEquals("access-1", saved.tokens?.accessToken)
            // 保存后自动选择地址并通过签名校验
            val conn = connection.state.first { it.status == Connection.Status.CONNECTED }
            assertEquals(address, conn.address)
        }

    @Test
    fun notInitialized() =
        runBlocking {
            fake.setupRequired = true
            assertEquals(OnboardingError.SETUP_REQUIRED, (onboarding.inspect(address) as Onboarding.Inspect.Err).code)
        }

    @Test
    fun unreachableAndInvalid() =
        runBlocking {
            assertEquals("network", (onboarding.inspect("127.0.0.1:1") as Onboarding.Inspect.Err).code)
            assertEquals(OnboardingError.INVALID_ADDRESS, (onboarding.inspect("ftp://x") as Onboarding.Inspect.Err).code)
        }

    @Test
    fun qrWithMatchingFingerprintPrefersReachableAddress() =
        runBlocking {
            val qr = QrPayload(listOf("http://127.0.0.1:1", address), fingerprint().take(16))
            val c = (onboarding.inspect(qr) as Onboarding.Inspect.Ok).candidate
            assertTrue(c.verifiedByQr)
            assertEquals(address, c.address)
            assertEquals(listOf(address, "http://127.0.0.1:1"), c.addresses)
        }

    @Test
    fun qrWithOtherFingerprintIsRejected() =
        runBlocking {
            val other = KeyPairGenerator.getInstance("EC").apply { initialize(256) }.generateKeyPair()
            val fp = ServerIdentity.fingerprint(Base64.getEncoder().encodeToString(other.public.encoded))
            val r = onboarding.inspect(QrPayload(listOf(address), fp))
            assertEquals(OnboardingError.FINGERPRINT_MISMATCH, (r as Onboarding.Inspect.Err).code)
        }

    @Test
    fun inviteRegistration() =
        runBlocking {
            fake.inviteCode = "Ab3_x-9Z"
            val qr = QrPayload(listOf(address), fingerprint(), "Ab3_x-9Z")
            val c = (onboarding.inspect(qr) as Onboarding.Inspect.Ok).candidate
            assertEquals("我的家", (onboarding.checkInvite(c) as ApiResult.Ok).value.serverName)

            val weak = onboarding.register(c, "grandma", "奶奶", "12345678") as ApiResult.Err
            assertEquals("weak_password", weak.error.code)
            assertEquals("common", weak.error.details["reason"])

            assertTrue(onboarding.register(c, "grandma", "奶奶", "sunny-garden-42") is ApiResult.Ok)
            assertEquals("access-1", store.current()?.tokens?.accessToken)
            // 邀请码只能用一次
            assertEquals("invite_invalid", (onboarding.checkInvite(c) as ApiResult.Err).error.code)
        }
}
