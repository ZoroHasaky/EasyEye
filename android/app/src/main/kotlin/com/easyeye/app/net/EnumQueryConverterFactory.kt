package com.easyeye.app.net

import kotlinx.serialization.SerialName
import retrofit2.Converter
import retrofit2.Retrofit
import java.lang.reflect.Type

/**
 * 生成的接口中，查询参数的枚举（例如 direction=forward）用 `@SerialName` 标注取值。
 * Retrofit 默认对查询参数调用 toString()，得到的是枚举名（FORWARD），这里改用 `@SerialName` 的值。
 */
class EnumQueryConverterFactory : Converter.Factory() {
    override fun stringConverter(
        type: Type,
        annotations: Array<out Annotation>,
        retrofit: Retrofit,
    ): Converter<*, String>? {
        val cls = type as? Class<*> ?: return null
        if (!cls.isEnum) return null
        return Converter<Enum<*>, String> { value ->
            cls.getField(value.name).getAnnotation(SerialName::class.java)?.value ?: value.name
        }
    }
}
