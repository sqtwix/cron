package com.example.cron_android_client

import com.example.cron_android_client.data.DirectoryItem
import com.example.cron_android_client.data.PatternDraft
import com.example.cron_android_client.data.TimeInterval
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class PatternDraftTest {
    private val valid = PatternDraft(
        name = "Job morning",
        stop = DirectoryItem("s1", "Big street"),
        routes = listOf(DirectoryItem("r1", "223"), DirectoryItem("r2", "245")),
        days = setOf(1, 3)
    )

    @Test
    fun validPatternAcceptsMultipleRoutesAndIntervals() {
        assertNull(valid.copy(intervals = listOf(TimeInterval("08:30", "09:30"), TimeInterval("17:00", "18:00"))).validationError())
    }

    @Test
    fun requiredFieldsAndInvalidIntervalsAreRejected() {
        assertNotNull(valid.copy(name = "").validationError())
        assertNotNull(valid.copy(stop = null).validationError())
        assertNotNull(valid.copy(routes = emptyList()).validationError())
        assertNotNull(valid.copy(days = emptySet()).validationError())
        assertNotNull(valid.copy(intervals = listOf(TimeInterval("09:30", "08:30"))).validationError())
        assertNotNull(valid.copy(intervals = listOf(TimeInterval("08:30", "09:30"), TimeInterval("09:00", "10:00"))).validationError())
        assertNotNull(valid.copy(lead = "0").validationError())
    }
}
