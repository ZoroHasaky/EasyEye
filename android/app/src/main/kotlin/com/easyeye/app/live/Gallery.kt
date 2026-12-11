package com.easyeye.app.live

import android.content.ContentValues
import android.content.Context
import android.graphics.Bitmap
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import java.io.File
import java.io.FileOutputStream
import java.io.IOException

/**
 * 截图保存到相册（docs/05 §3.5、docs/04 §8）。Android 10 及以上通过 MediaStore 写入，不需要权限；
 * Android 8～9 需要 WRITE_EXTERNAL_STORAGE，由调用方先申请。保存在“图片/易家看”中。
 */
object Gallery {
    const val ALBUM = "易家看"

    val needsPermission: Boolean get() = Build.VERSION.SDK_INT < Build.VERSION_CODES.Q

    fun save(
        context: Context,
        bitmap: Bitmap,
        name: String,
    ): Boolean =
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) saveMediaStore(context, bitmap, name) else saveLegacy(context, bitmap, name)
            true
        } catch (_: IOException) {
            false
        } catch (_: SecurityException) {
            false
        }

    private fun saveMediaStore(
        context: Context,
        bitmap: Bitmap,
        name: String,
    ) {
        val values =
            ContentValues().apply {
                put(MediaStore.Images.Media.DISPLAY_NAME, "$name.jpg")
                put(MediaStore.Images.Media.MIME_TYPE, "image/jpeg")
                put(MediaStore.Images.Media.RELATIVE_PATH, "${Environment.DIRECTORY_PICTURES}/$ALBUM")
                put(MediaStore.Images.Media.IS_PENDING, 1)
            }
        val resolver = context.contentResolver
        val uri = resolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, values) ?: throw IOException("insert failed")
        // 写入失败时删掉占位的条目，相册中不留空图片
        val written =
            runCatching {
                resolver
                    .openOutputStream(
                        uri,
                    )?.use { bitmap.compress(Bitmap.CompressFormat.JPEG, 92, it) }
            }.getOrNull()
        if (written != true) {
            resolver.delete(uri, null, null)
            throw IOException("write failed")
        }
        values.clear()
        values.put(MediaStore.Images.Media.IS_PENDING, 0)
        resolver.update(uri, values, null, null)
    }

    @Suppress("DEPRECATION")
    private fun saveLegacy(
        context: Context,
        bitmap: Bitmap,
        name: String,
    ) {
        val dir = File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_PICTURES), ALBUM)
        if (!dir.isDirectory && !dir.mkdirs()) throw IOException("mkdir failed")
        val file = File(dir, "$name.jpg")
        FileOutputStream(file).use { bitmap.compress(Bitmap.CompressFormat.JPEG, 92, it) }
        val values =
            ContentValues().apply {
                put(MediaStore.Images.Media.DATA, file.absolutePath)
                put(MediaStore.Images.Media.MIME_TYPE, "image/jpeg")
            }
        context.contentResolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, values)
    }
}
