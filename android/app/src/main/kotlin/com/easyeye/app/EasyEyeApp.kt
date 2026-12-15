package com.easyeye.app

import android.app.Application
import coil3.ImageLoader
import coil3.PlatformContext
import coil3.SingletonImageLoader
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import com.easyeye.app.di.ServerHttp
import com.easyeye.app.diag.CrashLog
import com.easyeye.app.lock.AppLock
import com.easyeye.app.server.ConnectionManager
import com.easyeye.app.server.ReselectTriggers
import dagger.hilt.android.HiltAndroidApp
import okhttp3.OkHttpClient
import javax.inject.Inject

@HiltAndroidApp
class EasyEyeApp :
    Application(),
    SingletonImageLoader.Factory {
    @Inject lateinit var connection: ConnectionManager

    @Inject @ServerHttp
    lateinit var serverHttp: OkHttpClient

    @Inject lateinit var appLock: AppLock

    override fun onCreate() {
        super.onCreate()
        // 最先安装，之后的初始化出错也能记下来（docs/05 §3.6）
        CrashLog(CrashLog.dir(this)).install()
        connection.start()
        ReselectTriggers(this, connection).install()
        appLock.install(this)
    }

    // 缩略图与接口共用 OkHttp 客户端：地址换成当前已校验的地址，请求自动带令牌（docs/05 §3.1）。
    // 截图只缓存在内存中，不写磁盘
    override fun newImageLoader(context: PlatformContext): ImageLoader =
        ImageLoader
            .Builder(context)
            .components { add(OkHttpNetworkFetcherFactory(callFactory = { serverHttp })) }
            .diskCache(null)
            .build()
}
