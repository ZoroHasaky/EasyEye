package com.easyeye.app.ui.lock

import androidx.activity.compose.LocalActivity
import androidx.biometric.compose.rememberAuthenticationLauncher
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.view.WindowCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.compose.currentStateAsState
import com.easyeye.app.R
import com.easyeye.app.lock.AppLock
import com.easyeye.app.lock.Biometrics
import com.easyeye.app.ui.components.AppLogo
import com.easyeye.app.ui.components.LocalAppLocked
import com.easyeye.app.ui.components.LocalWindowConcealed
import com.easyeye.app.ui.components.Toaster
import com.easyeye.app.ui.components.Tone
import com.easyeye.app.ui.theme.LocalPalette
import com.easyeye.app.ui.theme.Radius
import com.easyeye.app.ui.theme.Space

/**
 * 锁定期间的页面（docs/05 §3.4）：仍在组合中，导航位置和页面状态都保留，但
 * - 看到的生命周期最多到 CREATED，画面、轮询、扫码都按“不可见”停下，解锁后照常恢复；
 * - 弹窗和底部面板先不显示（[LocalAppLocked]），无障碍服务也读不到这些页面；离开后它们的窗口就藏起来
 *   （[LocalWindowConcealed]），回来时不会先闪出上次的内容；
 * - 清掉输入焦点，回到前台时不会在锁定页上弹出键盘。
 *
 * 生命周期直接读 [AppLock.locked] 的当前值：回到前台时 AppLock 在 Activity 进入 STARTED 之前就决定了是否锁定，
 * 等到重组才知道的话，页面会先启动一下再停下。
 */
@Composable
fun LockGate(
    lock: AppLock,
    content: @Composable () -> Unit,
) {
    val locked by lock.locked.collectAsStateWithLifecycle()
    val parent = LocalLifecycleOwner.current
    val gate = remember(parent, lock) { GateLifecycleOwner(parent.lifecycle) { lock.locked.value } }
    DisposableEffect(gate) { onDispose { gate.detach() } }
    // 解锁没有生命周期事件，重组时再同步一次
    SideEffect { gate.sync() }
    val focus = LocalFocusManager.current
    DisposableEffect(locked) {
        if (locked) focus.clearFocus(force = true)
        onDispose { }
    }
    CompositionLocalProvider(
        LocalLifecycleOwner provides gate,
        LocalAppLocked provides locked,
        LocalWindowConcealed provides lock.concealed,
    ) {
        Box(if (locked) Modifier.fillMaxSize().clearAndSetSemantics { } else Modifier.fillMaxSize()) { content() }
    }
}

/**
 * 锁定页：盖在页面上面，挡住画面和点击。窗口拿到焦点后自动弹出一次系统的验证框，取消后点“解锁”再验证。
 * 手机已经没有锁屏密码时无从验证（这时也不会有指纹），直接关闭指纹解锁。
 */
@Composable
fun LockScreen(lock: AppLock) {
    val palette = LocalPalette.current
    val context = LocalContext.current
    val title = stringResource(R.string.lock_prompt_title)
    val turnedOff = stringResource(R.string.lock_turned_off)
    var error by remember { mutableStateOf<String?>(null) }
    val launcher =
        rememberAuthenticationLauncher { result ->
            lock.onAuthFinished(result.isSuccess())
            val e = result.error()
            // 认不出、尝试次数过多等用系统给的说明；取消不用提示
            error = if (e == null || Biometrics.isCanceled(e.errorCode)) null else e.errString.toString()
        }
    val unlock = {
        if (Biometrics.isDeviceSecure(context)) {
            error = null
            lock.onAuthStarted()
            launcher.launch(Biometrics.unlockRequest(title))
        } else {
            lock.disable()
            Toaster.show(turnedOff, Tone.WARNING)
        }
    }
    // 回到前台后自动弹出一次验证。等窗口拿到焦点再弹：页面刚恢复时系统可能还不认为 App 在前台，验证框会被立即取消
    val state by LocalLifecycleOwner.current.lifecycle.currentStateAsState()
    val resumed = state.isAtLeast(Lifecycle.State.RESUMED)
    val focused = LocalWindowInfo.current.isWindowFocused
    LaunchedEffect(resumed, focused) {
        if (resumed && focused && lock.takeAutoPrompt()) unlock()
    }
    SystemBarIcons(dark = palette.isDark)

    Box(
        Modifier
            .fillMaxSize()
            .background(palette.canvas)
            // 挡住下面页面的点击和滑动
            .pointerInput(Unit) { awaitPointerEventScope { while (true) awaitPointerEvent().changes.forEach { it.consume() } } }
            .windowInsetsPadding(WindowInsets.safeDrawing)
            .testTag("lock-screen"),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            Modifier.verticalScroll(rememberScrollState()).padding(Space.Xxl).widthIn(max = 360.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            AppLogo(64.dp)
            Spacer(Modifier.height(Space.Lg))
            Text(stringResource(R.string.app_name), fontSize = 20.sp, fontWeight = FontWeight.SemiBold, color = palette.text)
            Spacer(Modifier.height(6.dp))
            Text(stringResource(R.string.lock_hint), fontSize = 13.sp, color = palette.muted, textAlign = TextAlign.Center)
            Spacer(Modifier.height(40.dp))
            Column(
                Modifier
                    .clip(RoundedCornerShape(Radius.Lg))
                    .clickable(role = Role.Button, onClick = unlock)
                    .padding(horizontal = Space.Xl, vertical = Space.Md)
                    .testTag("unlock"),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Box(Modifier.size(64.dp).background(palette.primarySoft, CircleShape), contentAlignment = Alignment.Center) {
                    Icon(
                        painterResource(R.drawable.ic_fingerprint),
                        contentDescription = null,
                        tint = palette.primaryText,
                        modifier = Modifier.size(34.dp),
                    )
                }
                Spacer(Modifier.height(Space.Sm))
                Text(stringResource(R.string.lock_unlock), fontSize = 14.sp, fontWeight = FontWeight.Medium, color = palette.primaryText)
            }
            error?.let {
                Spacer(Modifier.height(Space.Md))
                Text(it, fontSize = 13.sp, color = palette.danger, textAlign = TextAlign.Center, modifier = Modifier.testTag("lock-error"))
            }
        }
    }
}

/** 下面的页面可能把系统栏图标换成了浅色（扫码页）。锁定页按主题设置，解锁后恢复 */
@Composable
private fun SystemBarIcons(dark: Boolean) {
    val activity = LocalActivity.current ?: return
    DisposableEffect(activity, dark) {
        val bars = WindowCompat.getInsetsController(activity.window, activity.window.decorView)
        val status = bars.isAppearanceLightStatusBars
        val navigation = bars.isAppearanceLightNavigationBars
        bars.isAppearanceLightStatusBars = !dark
        bars.isAppearanceLightNavigationBars = !dark
        onDispose {
            bars.isAppearanceLightStatusBars = status
            bars.isAppearanceLightNavigationBars = navigation
        }
    }
}

/** 跟随 [parent] 的生命周期，[closed] 时最多到 CREATED */
private class GateLifecycleOwner(
    private val parent: Lifecycle,
    private val closed: () -> Boolean,
) : LifecycleOwner {
    private val registry = LifecycleRegistry(this)
    override val lifecycle: Lifecycle get() = registry

    private val observer = LifecycleEventObserver { _, _ -> sync() }

    init {
        parent.addObserver(observer)
    }

    fun detach() = parent.removeObserver(observer)

    fun sync() {
        val state = parent.currentState
        registry.currentState = if (closed() && state.isAtLeast(Lifecycle.State.STARTED)) Lifecycle.State.CREATED else state
    }
}
