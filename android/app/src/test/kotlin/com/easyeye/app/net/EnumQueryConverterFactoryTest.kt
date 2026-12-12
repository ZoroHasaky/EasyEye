package com.easyeye.app.net

import com.easyeye.api.apis.RecordingsApi
import org.junit.Assert.assertEquals
import org.junit.Test
import retrofit2.Retrofit

class EnumQueryConverterFactoryTest {
    @Test
    fun usesSerialName() {
        val retrofit =
            Retrofit
                .Builder()
                .baseUrl(ApiHost.BASE_URL)
                .addConverterFactory(EnumQueryConverterFactory())
                .build()

        @Suppress("UNCHECKED_CAST")
        val c =
            retrofit.stringConverter<RecordingsApi.DirectionListMotionEvents>(
                RecordingsApi.DirectionListMotionEvents::class.java,
                emptyArray(),
            )
        assertEquals("backward", c.convert(RecordingsApi.DirectionListMotionEvents.BACKWARD))
        // 其他类型不受影响
        assertEquals("5", retrofit.stringConverter<Int>(Int::class.java, emptyArray()).convert(5))
    }
}
