package com.easyeye.app.server

import java.security.KeyFactory
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.Signature
import java.security.spec.X509EncodedKeySpec
import java.util.Base64

/**
 * 服务器身份校验（docs/03 §9.4、docs/05 §3.2）：
 * 连接任何地址前，先请求带 nonce 的 /system/info，用首次添加时保存的公钥验证签名，通过后才发送令牌。
 */
object ServerIdentity {
    private val random = SecureRandom()

    /** 20 字节随机数，Base64URL 编码不带填充（服务端要求 16～64 字节）。 */
    fun newNonce(): String {
        val raw = ByteArray(20).also(random::nextBytes)
        return Base64.getUrlEncoder().withoutPadding().encodeToString(raw)
    }

    /** 公钥指纹：SPKI DER 的 SHA-256，64 位小写十六进制。 */
    fun fingerprint(publicKeyBase64: String): String {
        val der = Base64.getDecoder().decode(publicKeyBase64)
        return MessageDigest.getInstance("SHA-256").digest(der).joinToString("") { "%02x".format(it) }
    }

    /** 界面上显示的形式：前 16 位，每 4 位一组，例如 21a7-baf4-8fd3-b761。 */
    fun displayFingerprint(fingerprint: String): String = fingerprint.take(16).chunked(4).joinToString("-")

    /**
     * 二维码等外部来源给出的指纹与服务器公钥是否一致。
     * 接受完整的 64 位或界面显示的 16 位（带或不带分隔符），不足 16 位的不接受。
     */
    fun fingerprintMatches(
        publicKeyBase64: String,
        given: String,
    ): Boolean {
        val g = given.lowercase().filter { it.isLetterOrDigit() }
        if (g.length < 16) return false
        return fingerprint(publicKeyBase64).startsWith(g)
    }

    /** 验证 /system/info 的签名：对 "easyeye-info-v1|<nonce>|<serverId>" 的 SHA256withECDSA，DER 编码再 Base64。 */
    fun verify(
        publicKeyBase64: String,
        nonce: String,
        serverId: String,
        signatureBase64: String,
    ): Boolean =
        runCatching {
            val key =
                KeyFactory
                    .getInstance("EC")
                    .generatePublic(X509EncodedKeySpec(Base64.getDecoder().decode(publicKeyBase64)))
            Signature.getInstance("SHA256withECDSA").run {
                initVerify(key)
                update("easyeye-info-v1|$nonce|$serverId".toByteArray(Charsets.UTF_8))
                verify(Base64.getDecoder().decode(signatureBase64))
            }
        }.getOrDefault(false)
}
