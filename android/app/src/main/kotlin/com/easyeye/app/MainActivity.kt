package com.easyeye.app

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Scaffold
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import com.easyeye.app.ui.EasyEyeTheme
import com.easyeye.app.ui.nav.AppNav
import dagger.hilt.android.AndroidEntryPoint

// 单 Activity，页面导航用 Navigation Compose（docs/05 §3.1）
@AndroidEntryPoint
class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            EasyEyeTheme {
                // testTag 作为 resource-id 暴露，便于用 uiautomator 在真机和模拟器上做检查（dev/m3）
                Scaffold(modifier = Modifier.fillMaxSize().semantics { testTagsAsResourceId = true }) { padding ->
                    Box(Modifier.padding(padding)) { AppNav() }
                }
            }
        }
    }
}
