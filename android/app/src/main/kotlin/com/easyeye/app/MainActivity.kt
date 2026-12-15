package com.easyeye.app

import android.graphics.Color
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.background
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.lifecycleScope
import com.easyeye.app.data.ThemeMode
import com.easyeye.app.data.UiPrefs
import com.easyeye.app.lock.AppLock
import com.easyeye.app.ui.components.ToastHost
import com.easyeye.app.ui.lock.LockGate
import com.easyeye.app.ui.lock.LockScreen
import com.easyeye.app.ui.nav.AppNav
import com.easyeye.app.ui.theme.EasyEyeTheme
import com.easyeye.app.ui.theme.LocalPalette
import dagger.hilt.android.AndroidEntryPoint
import kotlinx.coroutines.launch
import javax.inject.Inject

// 单 Activity，页面导航用 Navigation Compose（docs/05 §3.1）
@AndroidEntryPoint
class MainActivity : ComponentActivity() {
    @Inject lateinit var uiPrefs: UiPrefs

    @Inject lateinit var appLock: AppLock

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        // 开启指纹解锁后，最近任务里不显示页面的截图，回到 App 时也不会先闪出上次的画面（Android 13 起）
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            lifecycleScope.launch { appLock.enabled.collect { setRecentsScreenshotEnabled(!it) } }
        }
        setContent {
            val mode by uiPrefs.themeMode.collectAsStateWithLifecycle()
            // 进入后台时就记下锁定，回到前台的第一帧就是锁定页
            val locked by appLock.locked.collectAsState()
            val dark =
                when (mode) {
                    ThemeMode.SYSTEM -> isSystemInDarkTheme()
                    ThemeMode.LIGHT -> false
                    ThemeMode.DARK -> true
                }
            // 内容画到系统栏下面，各页面自己处理内边距。系统栏图标的深浅跟随 App 的主题，而不是系统的主题
            DisposableEffect(dark) {
                val style = if (dark) SystemBarStyle.dark(Color.TRANSPARENT) else SystemBarStyle.light(Color.TRANSPARENT, Color.TRANSPARENT)
                enableEdgeToEdge(statusBarStyle = style, navigationBarStyle = style)
                onDispose { }
            }
            EasyEyeTheme(darkTheme = dark) {
                // testTag 作为 resource-id 暴露，便于用 uiautomator 在真机和模拟器上做检查（dev/m3）
                Box(Modifier.fillMaxSize().background(LocalPalette.current.canvas).semantics { testTagsAsResourceId = true }) {
                    // 指纹解锁（docs/05 §3.4）：锁定时页面保留但暂停，锁定页盖在上面
                    LockGate(locked) { AppNav() }
                    if (locked) LockScreen(appLock)
                    ToastHost(Modifier.align(Alignment.TopCenter))
                }
            }
        }
    }
}
