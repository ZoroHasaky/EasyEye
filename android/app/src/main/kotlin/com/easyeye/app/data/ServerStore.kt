package com.easyeye.app.data

import android.util.Log
import androidx.datastore.core.CorruptionException
import androidx.datastore.core.DataStore
import androidx.datastore.core.Serializer
import com.easyeye.app.server.ServerList
import com.easyeye.app.server.ServerRecord
import com.easyeye.app.server.Tokens
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.serialization.json.Json
import java.io.InputStream
import java.io.OutputStream
import java.security.GeneralSecurityException

/**
 * 服务器列表的 DataStore 序列化：整份 JSON 用 [TokenCipher] 加密后写入。
 * 文件在 files/datastore 下，已在 data_extraction_rules.xml 中排除，不参与备份和设备迁移。
 */
class ServerListSerializer(
    private val cipher: TokenCipher,
    private val json: Json,
) : Serializer<ServerList> {
    override val defaultValue = ServerList()

    override suspend fun readFrom(input: InputStream): ServerList {
        val bytes = input.readBytes()
        if (bytes.isEmpty()) return defaultValue
        val plain =
            try {
                cipher.decrypt(bytes)
            } catch (e: GeneralSecurityException) {
                // Keystore 密钥丢失（例如系统清除了锁屏凭据）时无法解密，只能重新添加服务器
                throw CorruptionException("cannot decrypt server list", e)
            }
        return json.decodeFromString(ServerList.serializer(), plain.decodeToString())
    }

    override suspend fun writeTo(
        t: ServerList,
        output: OutputStream,
    ) {
        output.write(cipher.encrypt(json.encodeToString(ServerList.serializer(), t).encodeToByteArray()))
    }
}

/** 本地保存的服务器和令牌。 */
class ServerStore(
    private val store: DataStore<ServerList>,
) {
    val servers: Flow<ServerList> = store.data

    suspend fun current(): ServerRecord? = store.data.first().current

    /** 添加或替换服务器（按服务器 ID），并设为当前服务器。v1 只保留这一台。 */
    suspend fun save(server: ServerRecord) {
        store.updateData { ServerList(servers = listOf(server), currentId = server.serverId) }
    }

    suspend fun clear() {
        store.updateData { ServerList() }
    }

    suspend fun update(
        serverId: String,
        change: (ServerRecord) -> ServerRecord,
    ) {
        store.updateData { list ->
            list.copy(servers = list.servers.map { if (it.serverId == serverId) change(it) else it })
        }
    }

    suspend fun setTokens(
        serverId: String,
        tokens: Tokens?,
    ) = update(serverId) { it.copy(tokens = tokens) }

    companion object {
        const val FILE_NAME = "servers.bin"

        fun corruptionHandler(e: CorruptionException): ServerList {
            Log.w("ServerStore", "server list unreadable, starting empty", e)
            return ServerList()
        }
    }
}
