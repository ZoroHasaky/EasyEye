package com.easyeye.app.net

import com.easyeye.api.apis.AuthApi
import com.easyeye.api.models.LoginRequest
import com.easyeye.app.server.AddressSelector
import com.easyeye.app.server.ServerIdentity
import com.easyeye.app.server.ServerRecord
import com.easyeye.app.server.Tokens
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import retrofit2.Retrofit
import retrofit2.converter.kotlinx.serialization.asConverterFactory

/**
 * 对真实服务器的联调（不在 CI 中运行）：设置 EASYEYE_A1_URL、EASYEYE_A1_USER、EASYEYE_A1_PASS 后执行
 * ./gradlew :app:testDebugUnitTest --tests '*LiveServerTest*'。服务器用 dev/m3/a1.sh 在 fn 上启动。
 */
class LiveServerTest {
    private val url = System.getenv("EASYEYE_A1_URL")
    private val json = Json { ignoreUnknownKeys = true }
    private val base = OkHttpClient()

    private class Current(
        override var address: String?,
    ) : CurrentServer {
        override var tokens: Tokens? = null
        var revoked = false

        override fun onRequestFailed(address: String) = Unit

        override fun onTokensRefreshed(tokens: Tokens) {
            this.tokens = tokens
        }

        override fun onSessionRevoked() {
            tokens = null
            revoked = true
        }
    }

    @Test
    fun fullFlow() =
        runBlocking {
            assumeTrue(url != null)
            val address = url!!
            val http = HttpServerClient(base, json)

            // 首次添加：取公钥（M3-A2 中由用户核对指纹），保存
            val nonce = ServerIdentity.newNonce()
            val info = http.fetchInfo(address, nonce, 3_000)
            assertTrue(ServerIdentity.verify(info.publicKey, nonce, info.serverId, info.signature!!))
            assertEquals(info.fingerprint, ServerIdentity.fingerprint(info.publicKey))
            val record = ServerRecord(info.serverId, info.name, info.publicKey, listOf(address, "http://192.0.2.1:8800"))

            // 选择地址：192.0.2.1 不可达，选中真实服务器；换一把公钥则全部不通过
            val selected = AddressSelector(http).select(record)
            assertEquals(address, selected?.address)
            val wrongKey = record.copy(publicKey = FAKE_KEY)
            assertNull(AddressSelector(http).select(wrongKey))

            val current = Current(address)
            val client =
                base
                    .newBuilder()
                    .addInterceptor(ServerInterceptor(current))
                    .authenticator(TokenAuthenticator(current, http))
                    .build()
            val auth =
                Retrofit
                    .Builder()
                    .baseUrl(ApiHost.BASE_URL)
                    .client(client)
                    .addConverterFactory(json.asConverterFactory("application/json".toMediaType()))
                    .build()
                    .create(AuthApi::class.java)

            val user = System.getenv("EASYEYE_A1_USER")
            val pass = System.getenv("EASYEYE_A1_PASS")
            val login = auth.login(LoginRequest(user, pass, LoginRequest.Client.ANDROID, "JVM test"))
            assertEquals(200, login.code())
            val tokens = login.body()!!.tokens!!
            current.tokens = Tokens(tokens.accessToken, tokens.refreshToken)
            assertEquals("admin", auth.getMe().body()?.username)

            // 访问令牌失效（模拟过期）：Authenticator 用刷新令牌换新令牌后重试成功
            current.tokens = Tokens("expired-access-token", tokens.refreshToken)
            assertEquals("admin", auth.getMe().body()?.username)
            assertNotEquals(tokens.refreshToken, current.tokens?.refreshToken)
            val sessions = auth.listMySessions().body()
            assertNotNull(sessions?.firstOrNull { it.current })

            // 注销后刷新被拒绝，本地令牌清除
            assertEquals(204, auth.logout().code())
            current.tokens = current.tokens?.copy(accessToken = "expired-access-token")
            val after = client.newCall(Request.Builder().url(ApiHost.BASE_URL + "me").build()).execute()
            assertEquals(401, after.code)
            after.close()
            assertTrue(current.revoked)
            assertNull(current.tokens)
        }

    private companion object {
        // 随便一把 P-256 公钥，与服务器的不同
        const val FAKE_KEY =
            "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAExaN/KVYhaQymei8qMySyDOQn8BsfX3Lu3vAeu029P8HITFCnCzifocQ4O9DCx1JfL5G+FbU1NuAOlvMlEuFEMg=="
    }
}
