package com.easyeye.app.net

import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.RecordedRequest
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.Signature
import java.util.Base64
import java.util.concurrent.atomic.AtomicInteger

/** 模拟 EasyEye 服务器：/system/info 带签名，/auth/refresh 轮换令牌，其他接口只接受当前访问令牌。 */
internal class FakeServer(
    val serverId: String = "6f1c2a9e-3b7d-4e58-9a10-2c4d6e8f0a1b",
    val keys: KeyPair = KeyPairGenerator.getInstance("EC").apply { initialize(256) }.generateKeyPair(),
) : Dispatcher() {
    val publicKey: String = Base64.getEncoder().encodeToString(keys.public.encoded)
    var validAccess = "access-1"
    var validRefresh = "refresh-1"
    val refreshCalls = AtomicInteger()
    var setupRequired = false

    /** /system/info 中的内置 App 版本和 App 最低版本（docs/05 §3.6），为 null 时不返回 */
    var appVersion: String? = null
    var minAppVersion: String? = null

    /** 登录和邀请注册接受的账号；邀请码 */
    var password = "kitchen-window-42"
    var inviteCode: String? = null

    @Suppress("LongMethod", "CyclomaticComplexMethod")
    override fun dispatch(request: RecordedRequest): MockResponse {
        val url = request.url
        return when (url.encodedPath) {
            "/api/v1/system/info" -> {
                val nonce = url.queryParameter("nonce")!!
                val sig =
                    Signature.getInstance("SHA256withECDSA").run {
                        initSign(keys.private)
                        update("easyeye-info-v1|$nonce|$serverId".toByteArray())
                        Base64.getEncoder().encodeToString(sign())
                    }
                json(
                    """{"name":"我的家","version":"1.0.0","apiVersion":1,"setupRequired":$setupRequired,"serverId":"$serverId",
                    "publicKey":"$publicKey","fingerprint":"x","signature":"$sig","connection":{"external":false,"secure":false}
                    ${appVersion?.let { ""","appVersion":"$it"""" } ?: ""}${minAppVersion?.let { ""","minAppVersion":"$it"""" } ?: ""}}""",
                )
            }

            "/api/v1/auth/login" -> {
                val body = request.body!!.utf8()
                when {
                    "\"android\"" !in body -> error(400, "bad_request")
                    "\"$password\"" in body -> tokens()
                    else -> error(401, "invalid_credentials")
                }
            }

            "/api/v1/invites/check" -> {
                if (inviteCode != null && "\"$inviteCode\"" in request.body!!.utf8()) {
                    json("""{"serverName":"我的家","expiresAt":"2026-12-12T08:00:00Z"}""")
                } else {
                    error(404, "invite_invalid")
                }
            }

            "/api/v1/invites/accept" -> {
                val body = request.body!!.utf8()
                when {
                    inviteCode == null || "\"$inviteCode\"" !in body -> error(404, "invite_invalid")
                    "\"12345678\"" in body -> error(400, "weak_password", ""","details":{"reason":"common"}""")
                    else -> tokens().also { inviteCode = null }
                }
            }

            "/api/v1/auth/refresh" -> {
                refreshCalls.incrementAndGet()
                Thread.sleep(100)
                if (request.body!!.utf8().contains("\"$validRefresh\"")) {
                    val n = refreshCalls.get() + 1
                    validAccess = "access-$n"
                    validRefresh = "refresh-$n"
                    json(
                        """{"accessToken":"$validAccess","accessTokenExpiresAt":"2026-12-11T00:00:00Z",
                        "refreshToken":"$validRefresh","sessionExpiresAt":"2027-03-11T00:00:00Z"}""",
                    )
                } else {
                    MockResponse
                        .Builder()
                        .code(401)
                        .body("""{"error":{"code":"unauthorized","message":"x"}}""")
                        .build()
                }
            }

            // LL-HLS 播放列表：第一次请求 302 到带 cookieCheck 的同一地址（与 MediaMTX 相同）
            "/api/v1/media/cameras/1/sub/hls/index.m3u8" -> {
                when {
                    request.headers["Authorization"] != "Bearer $validAccess" -> MockResponse.Builder().code(401).build()
                    url.queryParameter("cookieCheck") == null -> redirect("/api/v1/media/cameras/1/sub/hls/index.m3u8?cookieCheck=1")
                    else ->
                        MockResponse
                            .Builder()
                            .code(200)
                            .body("#EXTM3U")
                            .build()
                }
            }

            "/api/v1/elsewhere" -> {
                redirect(redirectElsewhere)
            }

            else -> {
                if (request.headers["Authorization"] ==
                    "Bearer $validAccess"
                ) {
                    json("""{"ok":true}""")
                } else {
                    MockResponse.Builder().code(401).build()
                }
            }
        }
    }

    /** /api/v1/elsewhere 重定向的目标（其他主机） */
    var redirectElsewhere = "http://192.0.2.1/steal"

    private fun redirect(location: String) =
        MockResponse
            .Builder()
            .code(302)
            .addHeader("Location", location)
            .build()

    private fun tokens() =
        json(
            """{"user":{"id":1,"username":"admin","displayName":"admin","role":"admin"},"tokens":{"accessToken":"$validAccess",
            "accessTokenExpiresAt":"2026-12-11T00:00:00Z","refreshToken":"$validRefresh","sessionExpiresAt":"2027-03-11T00:00:00Z"}}""",
        )

    private fun error(
        code: Int,
        name: String,
        extra: String = "",
    ) = MockResponse
        .Builder()
        .code(code)
        .addHeader("Content-Type", "application/json")
        .body("""{"error":{"code":"$name","message":"x"$extra}}""")
        .build()

    private fun json(body: String) =
        MockResponse
            .Builder()
            .code(200)
            .addHeader("Content-Type", "application/json")
            .body(body)
            .build()
}
