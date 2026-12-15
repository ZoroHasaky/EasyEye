package com.easyeye.app.playback

import com.easyeye.app.playback.RecordingFile.Status
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RecordingSelectionTest {
    private val min = 60_000L
    private val mb = 1024L * 1024

    // 三段录完的（第二段损坏）和一段正在录的，每段 15 分钟、300 MB
    private val files =
        listOf(
            RecordingFile(1, 0, 15 * min, 300 * mb, Status.COMPLETE),
            RecordingFile(2, 15 * min, 30 * min, 300 * mb, Status.DAMAGED),
            RecordingFile(3, 30 * min, 45 * min, 300 * mb, Status.COMPLETE),
            RecordingFile(4, 45 * min, 50 * min, 100 * mb, Status.RECORDING),
        )

    @Test
    fun preselectsTheFilePlayingUnlessItIsBeingRecorded() {
        assertEquals(setOf(2L), RecordingSelection.preselect(files, 20 * min))
        assertEquals(emptySet<Long>(), RecordingSelection.preselect(files, 47 * min))
        assertEquals(emptySet<Long>(), RecordingSelection.preselect(files, null))
    }

    @Test
    fun theFileBeingRecordedCannotBeSelected() {
        assertEquals(emptySet<Long>(), RecordingSelection.toggle(files, emptySet(), 4))
        assertEquals(setOf(1L), RecordingSelection.toggle(files, emptySet(), 1))
        assertEquals(emptySet<Long>(), RecordingSelection.toggle(files, setOf(1L), 1))
        assertEquals(setOf(1L, 2L, 3L), RecordingSelection.all(files))
        assertTrue(RecordingSelection.allSelected(files, setOf(1L, 2L, 3L)))
        assertFalse(RecordingSelection.allSelected(files, setOf(1L, 3L)))
        assertFalse(RecordingSelection.allSelected(files.takeLast(1), emptySet()))
    }

    @Test
    fun summarizesTheSelection() {
        assertNull(RecordingSelection.summary(files, emptySet()))
        assertEquals(Selection(2, 600 * mb, 0, 45 * min), RecordingSelection.summary(files, setOf(1L, 3L)))
    }

    @Test
    fun marksFilesWithMotion() {
        val motion = listOf(Range(20 * min, 21 * min, 0.2))
        assertTrue(RecordingSelection.hasMotion(files[1], motion))
        assertFalse(RecordingSelection.hasMotion(files[0], motion))
        assertTrue(RecordingSelection.playing(files[0], 15 * min))
        assertFalse(RecordingSelection.playing(files[0], null))
    }

    @Test
    fun formatsSizesLikeTheWeb() {
        assertEquals("512 B", RecordingSelection.bytes(512))
        assertEquals("300 MB", RecordingSelection.bytes(300 * mb))
        assertEquals("1.5 GB", RecordingSelection.bytes(1536 * mb))
        assertEquals("120 GB", RecordingSelection.bytes(120 * 1024 * mb))
    }
}
