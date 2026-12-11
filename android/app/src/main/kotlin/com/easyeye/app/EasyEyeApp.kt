package com.easyeye.app

import android.app.Application
import com.easyeye.app.server.ConnectionManager
import com.easyeye.app.server.ReselectTriggers
import dagger.hilt.android.HiltAndroidApp
import javax.inject.Inject

@HiltAndroidApp
class EasyEyeApp : Application() {
    @Inject lateinit var connection: ConnectionManager

    override fun onCreate() {
        super.onCreate()
        connection.start()
        ReselectTriggers(this, connection).install()
    }
}
