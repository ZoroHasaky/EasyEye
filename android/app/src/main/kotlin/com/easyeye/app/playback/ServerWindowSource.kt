package com.easyeye.app.playback

import com.easyeye.api.apis.RecordingsApi
import com.easyeye.app.di.ServerHttp
import com.easyeye.app.net.ApiHost
import com.easyeye.app.net.ApiResult
import com.easyeye.app.net.await
import com.easyeye.app.net.call
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.IOException
import javax.inject.Inject
import kotlin.math.roundToLong

/** 回放接口：地址用占位主机，由 ServerInterceptor 换成当前地址并带令牌。 */
class ServerWindowSource
    @Inject
    constructor(
        private val api: RecordingsApi,
        @param:ServerHttp private val http: OkHttpClient,
        private val json: Json,
    ) : WindowSource {
        override suspend fun window(
            cameraId: Long,
            at: Long,
        ): ApiResult<Window> =
            when (val r = call(json) { api.getPlayback(cameraId, HomeTime.iso(at)) }) {
                is ApiResult.Err -> {
                    r
                }

                is ApiResult.Ok -> {
                    val w = r.value
                    ApiResult.Ok(
                        Window(
                            start = HomeTime.parse(w.windowStart),
                            end = HomeTime.parse(w.windowEnd),
                            offsetMs = (w.offset * MS).roundToLong(),
                            playlist = url(w.playlist),
                            live = w.live,
                        ),
                    )
                }
            }

        // await 只等到响应头，读响应体也是网络操作，放在 IO 线程
        override suspend fun playlist(url: String): VodPlaylist? =
            withContext(Dispatchers.IO) {
                try {
                    http.newCall(Request.Builder().url(url).build()).await().use { resp ->
                        if (resp.isSuccessful) VodPlaylist.parse(resp.body.string()) else null
                    }
                } catch (_: IOException) {
                    null
                }
            }

        companion object {
            private const val MS = 1000

            /** 接口返回的列表地址以 /api/v1 开头 */
            fun url(path: String) = "http://${ApiHost.PLACEHOLDER_HOST}$path"
        }
    }
