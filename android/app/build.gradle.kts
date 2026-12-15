// 版本号与服务器镜像相同（docs/07 §1），发布时用 -PappVersion=1.2.3 传入
val appVersion: String = (findProperty("appVersion") as String?) ?: "0.0.0-dev"

/** SemVer 换算成 versionCode：主版本 × 1000000 + 次版本 × 1000 + 修订号；开发版为 1 */
fun appVersionCode(v: String): Int {
    val m = Regex("""^(\d+)\.(\d+)\.(\d+)$""").find(v) ?: return 1
    val (major, minor, patch) = m.destructured
    return maxOf(1, major.toInt() * 1_000_000 + minor.toInt() * 1_000 + patch.toInt())
}

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
    alias(libs.plugins.ksp)
    alias(libs.plugins.hilt)
}

android {
    // 首次公开发布前确认包名，发布后不能再改（否则用户无法覆盖升级）
    namespace = "com.easyeye.app"
    // 最新的 AndroidX（Compose UI 1.13）要求以 37.1 及以上编译；targetSdk 暂保持 36，
    // 升到 37 需要先处理局域网访问权限 ACCESS_LOCAL_NETWORK（docs/05 §3.1）
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        applicationId = "com.easyeye.app"
        minSdk = 26
        targetSdk = 36
        versionCode = appVersionCode(appVersion)
        versionName = appVersion
    }

    // 发布签名（docs/07 §6）：密钥库路径和密码从环境变量读取，不写进仓库。没有配置时 release 包不签名
    val keystore = System.getenv("EASYEYE_KEYSTORE")?.let(::file)?.takeIf { it.exists() }
    signingConfigs {
        if (keystore != null) {
            create("release") {
                storeFile = keystore
                storePassword = System.getenv("EASYEYE_KEYSTORE_PASSWORD")
                keyAlias = System.getenv("EASYEYE_KEY_ALIAS") ?: "easyeye"
                keyPassword = System.getenv("EASYEYE_KEY_PASSWORD") ?: System.getenv("EASYEYE_KEYSTORE_PASSWORD")
            }
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            if (keystore != null) signingConfig = signingConfigs.getByName("release")
        }
    }

    defaultConfig {
        // 只打手机常见的两种 ABI（docs/05 §3.1）。libwebrtc 每种 ABI 6～16 MB，x86 只有模拟器用得到
        ndk { abiFilters += listOf("arm64-v8a", "armeabi-v7a") }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }
}

dependencies {
    implementation(project(":player"))
    implementation(project(":api"))
    implementation(libs.hilt.android)
    ksp(libs.hilt.compiler)
    ksp(libs.kotlin.metadata.jvm)
    implementation(libs.hilt.navigation.compose)
    implementation(libs.androidx.navigation.compose)
    implementation(libs.androidx.datastore)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.lifecycle.process)
    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.camerax.camera2)
    implementation(libs.camerax.lifecycle)
    implementation(libs.camerax.view)
    implementation(libs.androidx.biometric.compose)
    implementation(libs.zxing.core)
    implementation(libs.coil.compose)
    implementation(libs.coil.network.okhttp)
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.lifecycle.runtime.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.compose.ui)
    implementation(libs.androidx.compose.ui.tooling.preview)
    implementation(libs.androidx.compose.material3)
    debugImplementation(libs.androidx.compose.ui.tooling)
    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.test)
    testImplementation(libs.okhttp.mockwebserver)
}
