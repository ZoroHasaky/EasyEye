package com.easyeye.app

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Scaffold
import androidx.compose.ui.Modifier
import com.easyeye.app.lab.LabScreen
import com.easyeye.app.ui.EasyEyeTheme

// M0 阶段只有播放验证页面。M3-A2 起替换为“添加服务器”和摄像头列表。
class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            EasyEyeTheme {
                Scaffold(modifier = Modifier.fillMaxSize()) { padding ->
                    androidx.compose.foundation.layout.Box(Modifier.padding(padding)) { LabScreen() }
                }
            }
        }
    }
}
