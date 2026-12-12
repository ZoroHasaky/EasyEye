package com.easyeye.app

import android.graphics.Color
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
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.easyeye.app.data.ThemeMode
import com.easyeye.app.data.UiPrefs
import com.easyeye.app.ui.components.ToastHost
import com.easyeye.app.ui.nav.AppNav
import com.easyeye.app.ui.theme.EasyEyeTheme
import com.easyeye.app.ui.theme.LocalPalette
import dagger.hilt.android.AndroidEntryPoint
import javax.inject.Inject

// 单 Activity，页面导航用 Navigation Compose（docs/05 §3.1）
@AndroidEntryPoint
class MainActivity : ComponentActivity() {
    @Inject lateinit var uiPrefs: UiPrefs

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            val mode by uiPrefs.themeMode.collectAsStateWithLifecycle()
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
                    AppNav()
                    ToastHost(Modifier.align(Alignment.TopCenter))
                }
            }
        }
    }
}
