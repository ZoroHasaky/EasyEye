package com.easyeye.app.cameras

import org.junit.Assert.assertEquals
import org.junit.Test

class GridLayoutTest {
    @Test
    fun pagesSplitBySize() {
        val pages = GridLayout.L2X2.pages((1..9).toList())
        assertEquals(listOf(listOf(1, 2, 3, 4), listOf(5, 6, 7, 8), listOf(9)), pages)
        assertEquals(emptyList<List<Int>>(), GridLayout.L1X3.pages(emptyList<Int>()))
    }

    @Test
    fun landscapeSwapsRowsAndColumns() {
        assertEquals(1 to 2, GridLayout.L1X2.dims(landscape = false))
        assertEquals(2 to 1, GridLayout.L1X2.dims(landscape = true))
        assertEquals(3 to 2, GridLayout.L2X3.dims(landscape = true))
    }

    @Test
    fun unknownNameFallsBackToDefault() {
        assertEquals(GridLayout.L1X3, GridLayout.of("L1X3"))
        assertEquals(GridLayout.DEFAULT, GridLayout.of(null))
        assertEquals(GridLayout.DEFAULT, GridLayout.of("L4X4"))
    }
}
