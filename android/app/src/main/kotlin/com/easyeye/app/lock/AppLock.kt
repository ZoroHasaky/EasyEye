package com.easyeye.app.lock

import android.app.Activity
import android.app.Application
import android.os.Bundle
import android.os.SystemClock
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * 指纹解锁（docs/05 §3.4）：开启后，冷启动和在后台超过 [GRACE_MS] 后回到前台时先显示锁定页，
 * 验证指纹（或手机的锁屏密码）后才显示内容。
 *
 * 只挡住界面，与令牌的保存无关：令牌本来就用 Keystore 中的密钥加密（docs/04 §4.3）。开关只保存在本机，由 [save] 写入。
 * 都在主线程调用。[now] 是包括休眠时间的单调时钟（毫秒）。
 */
class AppLock(
    enabled: Boolean,
    private val save: (Boolean) -> Unit,
    private val now: () -> Long = SystemClock::elapsedRealtime,
) {
    private val _enabled = MutableStateFlow(enabled)
    val enabled: StateFlow<Boolean> = _enabled.asStateFlow()

    // 冷启动时直接锁定，第一帧就是锁定页
    private val _locked = MutableStateFlow(enabled)
    val locked: StateFlow<Boolean> = _locked.asStateFlow()

    private val _concealed = MutableStateFlow(enabled)

    /**
     * 开启后，从进入后台到回来决定不锁定之前、以及锁定期间为 true。单独窗口里的弹窗和底部面板这时要藏起来：
     * 进入后台时 Compose 不重组，等回来再移除就晚了，窗口管理器会先显示它们上次的内容。
     */
    val concealed: StateFlow<Boolean> = _concealed.asStateFlow()

    /** 页面最近一次暂停（离开前台）的时刻，恢复后为 null */
    private var pausedAt: Long? = null

    /** 进入后台的时刻，在前台时为 null */
    private var backgroundSince: Long? = null

    /** 正在验证。Android 9、10 的锁屏密码页是系统的另一个 Activity，输入密码期间 App 算作进入了后台 */
    private var authenticating = false

    /** 锁定页显示出来时自动弹出一次验证。用户取消后不再自动弹出，点“解锁”再验证 */
    private var autoPrompt = enabled

    fun install(app: Application) {
        ProcessLifecycleOwner.get().lifecycle.addObserver(
            object : DefaultLifecycleObserver {
                override fun onStart(owner: LifecycleOwner) = onForeground()

                override fun onStop(owner: LifecycleOwner) = onBackground()
            },
        )
        app.registerActivityLifecycleCallbacks(
            object : Application.ActivityLifecycleCallbacks {
                override fun onActivityResumed(activity: Activity) = onResumed()

                override fun onActivityPaused(activity: Activity) = onPaused()

                override fun onActivityCreated(
                    activity: Activity,
                    savedInstanceState: Bundle?,
                ) {}

                override fun onActivityStarted(activity: Activity) {}

                override fun onActivityStopped(activity: Activity) {}

                override fun onActivitySaveInstanceState(
                    activity: Activity,
                    outState: Bundle,
                ) {}

                override fun onActivityDestroyed(activity: Activity) {}
            },
        )
    }

    /** 开启。调用前页面已经验证过一次指纹 */
    fun enable() {
        save(true)
        _enabled.value = true
    }

    fun disable() {
        save(false)
        _enabled.value = false
        _locked.value = false
        _concealed.value = false
        autoPrompt = false
    }

    fun onPaused() {
        pausedAt = now()
    }

    fun onResumed() {
        pausedAt = null
    }

    /**
     * 进入后台：ProcessLifecycleOwner 在全部页面不可见约 0.7 秒后才通知，Activity 重建不算。关屏也算。
     * 离开的时刻从页面暂停算起：按 Home 键后，桌面忙（例如动态壁纸）时系统要等最多 10 秒才让 App 停止。
     * 只暂停、没有进入后台（上面盖了系统的权限框等）不算离开。
     */
    fun onBackground() {
        backgroundSince = pausedAt ?: now()
        if (_enabled.value) _concealed.value = true
    }

    /**
     * 回到前台：离开超过 [GRACE_MS] 才锁定，切出去回个消息马上回来不用再验证。
     * ProcessLifecycleOwner 在 Activity 进入 STARTED 之前通知，页面不会先启动一下再停（LockGate）。
     */
    fun onForeground() {
        val since = backgroundSince
        backgroundSince = null
        if (_enabled.value && since != null && now() - since >= GRACE_MS) _locked.value = true
        _concealed.value = _locked.value
        if (_locked.value && !authenticating) autoPrompt = true
    }

    /** 锁定页可见并且窗口拿到焦点时调用：返回 true 表示要自动弹出验证，每次锁定只返回一次 */
    fun takeAutoPrompt(): Boolean = autoPrompt.also { autoPrompt = false }

    fun onAuthStarted() {
        authenticating = true
        autoPrompt = false
    }

    /** 验证结束：成功时解锁，取消或出错时保持锁定 */
    fun onAuthFinished(success: Boolean) {
        authenticating = false
        if (success) {
            _locked.value = false
            _concealed.value = false
        }
    }

    companion object {
        /** 离开多久之后回来要重新验证 */
        const val GRACE_MS = 10_000L
    }
}
