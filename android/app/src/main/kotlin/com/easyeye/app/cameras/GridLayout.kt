package com.easyeye.app.cameras

/**
 * 实况页多画面的布局。[cols]×[rows] 是竖屏时的列数和行数（1×2 是上下两个画面），横屏时行列互换。
 */
enum class GridLayout(
    val cols: Int,
    val rows: Int,
) {
    L1X2(1, 2),
    L1X3(1, 3),
    L2X2(2, 2),
    L2X3(2, 3),
    ;

    val size: Int get() = cols * rows
    val label: String get() = "$cols×$rows"

    /** 屏幕上的列数和行数 */
    fun dims(landscape: Boolean): Pair<Int, Int> = if (landscape) rows to cols else cols to rows

    /** 按每页的格子数分页；没有摄像头时为空 */
    fun <T> pages(items: List<T>): List<List<T>> = items.chunked(size)

    companion object {
        val DEFAULT = L2X2

        fun of(name: String?): GridLayout = entries.firstOrNull { it.name == name } ?: DEFAULT
    }
}
