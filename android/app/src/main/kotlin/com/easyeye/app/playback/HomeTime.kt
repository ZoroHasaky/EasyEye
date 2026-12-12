package com.easyeye.app.playback

import java.time.Instant
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/**
 * 按家庭时区处理日期（docs/05 §1.3、§2.4）：时间轴和日历按家里的时间划分“某一天”，不用手机的时区。
 * 时刻用 UTC 毫秒数。夏令时切换的那天是 23 或 25 小时，由 java.time 处理。
 */
object HomeTime {
    private val CLOCK = DateTimeFormatter.ofPattern("HH:mm:ss")
    private val HM = DateTimeFormatter.ofPattern("HH:mm")

    fun startOfDay(
        date: LocalDate,
        zone: ZoneId,
    ): Long = date.atStartOfDay(zone).toInstant().toEpochMilli()

    fun dayOf(
        ms: Long,
        zone: ZoneId,
    ): LocalDate = Instant.ofEpochMilli(ms).atZone(zone).toLocalDate()

    fun clock(
        ms: Long,
        zone: ZoneId,
    ): String = Instant.ofEpochMilli(ms).atZone(zone).format(CLOCK)

    fun hourMinute(
        ms: Long,
        zone: ZoneId,
    ): String = Instant.ofEpochMilli(ms).atZone(zone).format(HM)

    /** 接口参数：RFC 3339，UTC */
    fun iso(ms: Long): String = Instant.ofEpochMilli(ms).toString()

    fun parse(s: String): Long = OffsetDateTime.parse(s).toInstant().toEpochMilli()

    /** 接口返回的时区名无效时用手机的时区，页面仍然可用 */
    fun zone(name: String?): ZoneId = name?.let { runCatching { ZoneId.of(it) }.getOrNull() } ?: ZoneId.systemDefault()
}
