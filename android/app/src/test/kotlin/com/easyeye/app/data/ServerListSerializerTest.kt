package com.easyeye.app.data

import androidx.datastore.core.CorruptionException
import com.easyeye.app.server.ServerList
import com.easyeye.app.server.ServerRecord
import com.easyeye.app.server.Tokens
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import javax.crypto.AEADBadTagException
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.spec.GCMParameterSpec

/** 与 KeystoreTokenCipher 相同的 AES-GCM 格式，密钥在内存中（JVM 测试中没有 Android Keystore）。 */
private class MemoryCipher : TokenCipher {
    private val key = KeyGenerator.getInstance("AES").apply { init(256) }.generateKey()

    override fun encrypt(plain: ByteArray): ByteArray {
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, key) }
        return c.iv + c.doFinal(plain)
    }

    override fun decrypt(data: ByteArray): ByteArray {
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, data, 0, 12)) }
        return c.doFinal(data, 12, data.size - 12)
    }
}

class ServerListSerializerTest {
    private val json = Json { ignoreUnknownKeys = true }
    private val list =
        ServerList(
            servers =
                listOf(
                    ServerRecord("id-1", "我的家", "pubkey", listOf("http://192.168.1.10:8800"), Tokens("secret-access", "secret-refresh")),
                ),
            currentId = "id-1",
        )

    @Test
    fun roundTripIsEncrypted() =
        runBlocking {
            val s = ServerListSerializer(MemoryCipher(), json)
            val out = ByteArrayOutputStream()
            s.writeTo(list, out)
            val bytes = out.toByteArray()
            assertFalse(String(bytes, Charsets.ISO_8859_1).contains("secret"))
            assertEquals(list, s.readFrom(ByteArrayInputStream(bytes)))
            assertEquals("我的家", s.readFrom(ByteArrayInputStream(bytes)).current?.name)
        }

    @Test
    fun emptyFileIsDefault() =
        runBlocking {
            assertEquals(ServerList(), ServerListSerializer(MemoryCipher(), json).readFrom(ByteArrayInputStream(ByteArray(0))))
        }

    @Test
    fun undecryptableFileIsCorruption() =
        runBlocking {
            val out = ByteArrayOutputStream()
            ServerListSerializer(MemoryCipher(), json).writeTo(list, out)
            // 换了密钥（例如 Keystore 被清空），无法解密
            val e =
                runCatching {
                    ServerListSerializer(
                        MemoryCipher(),
                        json,
                    ).readFrom(ByteArrayInputStream(out.toByteArray()))
                }.exceptionOrNull()
            assertTrue(e is CorruptionException)
            assertTrue(e!!.cause is AEADBadTagException)
        }
}
