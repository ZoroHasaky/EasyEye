package com.easyeye.app.di

import android.content.Context
import androidx.core.content.edit
import androidx.datastore.core.DataStore
import androidx.datastore.core.DataStoreFactory
import androidx.datastore.core.handlers.ReplaceFileCorruptionHandler
import androidx.datastore.dataStoreFile
import com.easyeye.api.apis.AuthApi
import com.easyeye.api.apis.CamerasApi
import com.easyeye.api.apis.RecordingsApi
import com.easyeye.api.apis.SystemApi
import com.easyeye.api.apis.UsersApi
import com.easyeye.app.data.KeystoreTokenCipher
import com.easyeye.app.data.ServerListSerializer
import com.easyeye.app.data.ServerStore
import com.easyeye.app.lock.AppLock
import com.easyeye.app.net.ApiHost
import com.easyeye.app.net.EnumQueryConverterFactory
import com.easyeye.app.net.HttpServerClient
import com.easyeye.app.net.ServerInterceptor
import com.easyeye.app.net.TokenAuthenticator
import com.easyeye.app.server.AddressSelector
import com.easyeye.app.server.ConnectionManager
import com.easyeye.app.server.Onboarding
import com.easyeye.app.server.ServerList
import dagger.Module
import dagger.Provides
import dagger.hilt.EntryPoint
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.serialization.json.Json
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import retrofit2.Retrofit
import retrofit2.converter.kotlinx.serialization.asConverterFactory
import java.util.concurrent.TimeUnit
import javax.inject.Qualifier
import javax.inject.Singleton

/** 不带令牌的基础客户端：探测地址、刷新令牌。 */
@Qualifier
@Retention(AnnotationRetention.BINARY)
annotation class BaseHttp

/** 访问当前服务器的客户端：自动换成当前地址、带令牌、401 时刷新。接口、截图（Coil）、播放器共用。 */
@Qualifier
@Retention(AnnotationRetention.BINARY)
annotation class ServerHttp

@Qualifier
@Retention(AnnotationRetention.BINARY)
annotation class AppScope

/** 不经过构造函数注入的地方（Compose 中创建的播放器）取服务器客户端。 */
@EntryPoint
@InstallIn(SingletonComponent::class)
interface ServerHttpEntryPoint {
    @ServerHttp
    fun serverHttp(): OkHttpClient
}

@Module
@InstallIn(SingletonComponent::class)
object AppModule {
    @Provides
    @Singleton
    fun json(): Json =
        Json {
            ignoreUnknownKeys = true
            explicitNulls = false
        }

    @Provides
    @Singleton
    @AppScope
    fun appScope(): CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    @Provides
    @Singleton
    fun serverListStore(
        @ApplicationContext context: Context,
        json: Json,
    ): DataStore<ServerList> =
        DataStoreFactory.create(
            serializer = ServerListSerializer(KeystoreTokenCipher(), json),
            corruptionHandler = ReplaceFileCorruptionHandler(ServerStore::corruptionHandler),
            produceFile = { context.dataStoreFile(ServerStore.FILE_NAME) },
        )

    @Provides
    @Singleton
    fun serverStore(store: DataStore<ServerList>) = ServerStore(store)

    @Provides
    @Singleton
    @BaseHttp
    fun baseHttp(): OkHttpClient =
        OkHttpClient
            .Builder()
            .connectTimeout(5, TimeUnit.SECONDS)
            .readTimeout(15, TimeUnit.SECONDS)
            // 跟随重定向会把请求带到别的主机，令牌只发给通过身份校验的地址，所以不跟随
            .followRedirects(false)
            .followSslRedirects(false)
            .build()

    @Provides
    @Singleton
    fun httpServerClient(
        @BaseHttp http: OkHttpClient,
        json: Json,
    ) = HttpServerClient(http, json)

    @Provides
    @Singleton
    fun connectionManager(
        store: ServerStore,
        client: HttpServerClient,
        @AppScope scope: CoroutineScope,
    ) = ConnectionManager(store, AddressSelector(client), scope, client)

    @Provides
    @Singleton
    fun onboarding(
        client: HttpServerClient,
        connection: ConnectionManager,
        json: Json,
    ) = Onboarding(client, connection, json)

    /** 指纹解锁的开关只保存在本机，启动时同步读出：冷启动的第一帧就要决定是否显示锁定页 */
    @Provides
    @Singleton
    fun appLock(
        @ApplicationContext context: Context,
    ): AppLock {
        val prefs = context.getSharedPreferences("lock", Context.MODE_PRIVATE)
        return AppLock(prefs.getBoolean("enabled", false), save = { on -> prefs.edit { putBoolean("enabled", on) } })
    }

    @Provides
    @Singleton
    @ServerHttp
    fun serverHttp(
        @BaseHttp base: OkHttpClient,
        connection: ConnectionManager,
        client: HttpServerClient,
    ): OkHttpClient =
        base
            .newBuilder()
            .addInterceptor(ServerInterceptor(connection))
            .authenticator(TokenAuthenticator(connection, client))
            .build()

    @Provides
    @Singleton
    fun retrofit(
        @ServerHttp http: OkHttpClient,
        json: Json,
    ): Retrofit =
        Retrofit
            .Builder()
            .baseUrl(ApiHost.BASE_URL)
            .client(http)
            .addConverterFactory(EnumQueryConverterFactory())
            .addConverterFactory(json.asConverterFactory("application/json".toMediaType()))
            .build()

    @Provides
    fun systemApi(retrofit: Retrofit): SystemApi = retrofit.create(SystemApi::class.java)

    @Provides
    fun authApi(retrofit: Retrofit): AuthApi = retrofit.create(AuthApi::class.java)

    @Provides
    fun camerasApi(retrofit: Retrofit): CamerasApi = retrofit.create(CamerasApi::class.java)

    @Provides
    fun recordingsApi(retrofit: Retrofit): RecordingsApi = retrofit.create(RecordingsApi::class.java)

    @Provides
    fun usersApi(retrofit: Retrofit): UsersApi = retrofit.create(UsersApi::class.java)
}
