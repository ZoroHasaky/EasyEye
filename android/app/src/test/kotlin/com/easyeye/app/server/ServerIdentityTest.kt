package com.easyeye.app.server

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Base64

class ServerIdentityTest {
    // 由服务端 internal/identity 生成（identity.New + SignNonce），确认两端的签名格式一致
    private val publicKey =
        "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAExaN/KVYhaQymei8qMySyDOQn8BsfX3Lu3vAeu029P8HITFCnCzifocQ4O9DCx1JfL5G+FbU1NuAOlvMlEuFEMg=="
    private val fingerprint = "31d0e870d5fefcf04a6779543ba2a1b2427f3454eead586acde011ae69b5ac14"
    private val serverId = "6f1c2a9e-3b7d-4e58-9a10-2c4d6e8f0a1b"
    private val nonce = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM"
    private val signature = "MEYCIQDj7DclNOSekYIwx3xXeZZtSyjhIDeWUsN9Fz2ffQCOpgIhAOlNbCYAnUAun1WYJcBEBGoUYjkNPwx1NR1wihfv5GDF"

    @Test
    fun verifiesServerSignature() {
        assertTrue(ServerIdentity.verify(publicKey, nonce, serverId, signature))
    }

    @Test
    fun rejectsOtherNonceOrServerId() {
        assertFalse(ServerIdentity.verify(publicKey, ServerIdentity.newNonce(), serverId, signature))
        assertFalse(ServerIdentity.verify(publicKey, nonce, "another-server", signature))
    }

    @Test
    fun rejectsOtherKey() {
        val other =
            java.security.KeyPairGenerator
                .getInstance("EC")
                .apply { initialize(256) }
                .generateKeyPair()
        val otherKey = Base64.getEncoder().encodeToString(other.public.encoded)
        assertFalse(ServerIdentity.verify(otherKey, nonce, serverId, signature))
    }

    @Test
    fun malformedInputIsRejectedNotThrown() {
        assertFalse(ServerIdentity.verify(publicKey, nonce, serverId, "not base64!"))
        assertFalse(ServerIdentity.verify("AAAA", nonce, serverId, signature))
    }

    @Test
    fun fingerprintMatchesServer() {
        assertEquals(fingerprint, ServerIdentity.fingerprint(publicKey))
        assertEquals("31d0-e870-d5fe-fcf0", ServerIdentity.displayFingerprint(fingerprint))
    }

    @Test
    fun fingerprintFromQrCode() {
        assertTrue(ServerIdentity.fingerprintMatches(publicKey, fingerprint))
        assertTrue(ServerIdentity.fingerprintMatches(publicKey, "31d0-e870-d5fe-fcf0"))
        assertTrue(ServerIdentity.fingerprintMatches(publicKey, "31D0E870D5FEFCF0"))
        assertFalse(ServerIdentity.fingerprintMatches(publicKey, "31d0-e870"))
        assertFalse(ServerIdentity.fingerprintMatches(publicKey, "31d0-e870-d5fe-fcf1"))
    }

    @Test
    fun nonceIsBase64UrlWithinServerLimits() {
        val n = ServerIdentity.newNonce()
        assertFalse(n.contains('=') || n.contains('+') || n.contains('/'))
        assertEquals(20, Base64.getUrlDecoder().decode(n).size)
    }
}
