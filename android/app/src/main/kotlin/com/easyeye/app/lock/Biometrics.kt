package com.easyeye.app.lock

import android.app.KeyguardManager
import android.content.Context
import android.os.Build
import androidx.biometric.AuthenticationRequest
import androidx.biometric.AuthenticationRequest.Biometric.Fallback
import androidx.biometric.AuthenticationRequest.Biometric.Strength
import androidx.biometric.BiometricManager
import androidx.biometric.BiometricManager.Authenticators
import androidx.biometric.BiometricPrompt

/**
 * 系统的生物识别验证（androidx.biometric）。Android 11 起要求 Class 3（强）生物识别，多数手机上就是指纹；
 * Android 9、10 不支持“强生物识别 + 锁屏密码”的组合，只能用 Class 2；Android 8 只有指纹。
 */
object Biometrics {
    /** 能否开启指纹解锁 */
    enum class Availability {
        READY,

        /** 有指纹硬件，还没有录入指纹 */
        NOT_ENROLLED,

        /** 没有指纹硬件 */
        UNSUPPORTED,

        /** 暂时不能用：传感器被占用、需要安全更新等 */
        UNAVAILABLE,
    }

    private val strong = Build.VERSION.SDK_INT >= Build.VERSION_CODES.R

    private val biometric = if (strong) Authenticators.BIOMETRIC_STRONG else Authenticators.BIOMETRIC_WEAK

    fun availability(context: Context): Availability =
        when (BiometricManager.from(context).canAuthenticate(biometric)) {
            BiometricManager.BIOMETRIC_SUCCESS -> Availability.READY
            BiometricManager.BIOMETRIC_ERROR_NONE_ENROLLED -> Availability.NOT_ENROLLED
            BiometricManager.BIOMETRIC_ERROR_NO_HARDWARE -> Availability.UNSUPPORTED
            else -> Availability.UNAVAILABLE
        }

    /** 手机设置了锁屏密码。没有锁屏密码时也不可能录入指纹，锁定页无从验证 */
    fun isDeviceSecure(context: Context): Boolean = context.getSystemService(KeyguardManager::class.java).isDeviceSecure

    /** 解锁：指纹认不出或不方便时，可以改用手机的锁屏密码 */
    fun unlockRequest(title: String): AuthenticationRequest =
        AuthenticationRequest.biometricRequest(title, Fallback.DeviceCredential) { setMinStrength(strength()) }

    /** 开启前确认指纹能用：只接受指纹，另一个按钮是“取消” */
    fun confirmRequest(
        title: String,
        subtitle: String,
    ): AuthenticationRequest =
        AuthenticationRequest.biometricRequest(title) {
            setMinStrength(strength())
            setSubtitle(subtitle)
        }

    /** 用户取消（返回、点框外、点“取消”）或系统中断了验证（App 进入后台），这些不用提示 */
    fun isCanceled(errorCode: Int): Boolean =
        errorCode == BiometricPrompt.ERROR_USER_CANCELED ||
            errorCode == BiometricPrompt.ERROR_CANCELED ||
            errorCode == BiometricPrompt.ERROR_NEGATIVE_BUTTON

    private fun strength(): Strength = if (strong) Strength.Class3() else Strength.Class2
}
