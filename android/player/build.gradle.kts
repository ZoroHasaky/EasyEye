// 播放封装：WebRTC 与 Media3 播放、连接状态机、截图（docs/05 §3.1）。
plugins {
    alias(libs.plugins.android.library)
}

android {
    namespace = "com.easyeye.player"
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        minSdk = 26
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    api(libs.webrtc)
    api(libs.media3.exoplayer)
    api(libs.media3.exoplayer.hls)
    api(libs.media3.ui)
    implementation(libs.media3.datasource.okhttp)
    api(libs.okhttp)
    testImplementation(libs.junit)
}
