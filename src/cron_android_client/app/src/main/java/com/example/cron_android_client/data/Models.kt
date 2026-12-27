package com.example.cron_android_client.data

data class DirectoryItem(val id: String, val label: String, val detail: String = "")
data class DirectoryPage(val items: List<DirectoryItem>, val nextOffset: Int?)
data class PatternRoute(val id: String, val label: String, val available: Boolean)
data class TimeInterval(val start: String, val end: String)

data class Pattern(
    val id: Long,
    val name: String,
    val stopId: String,
    val stopName: String,
    val routes: List<PatternRoute>,
    val intervals: List<TimeInterval>,
    val days: List<Int>,
    val lead: Int,
    val active: Boolean
)

data class PatternDraft(
    val name: String = "",
    val stop: DirectoryItem? = null,
    val routes: List<DirectoryItem> = emptyList(),
    val intervals: List<TimeInterval> = listOf(TimeInterval("08:30", "09:30")),
    val days: Set<Int> = emptySet(),
    val lead: String = "5",
    val active: Boolean = true
) {
    fun validationError(): String? {
        val trimmedName = name.trim()
        if (trimmedName.isEmpty() || trimmedName.codePointCount(0, trimmedName.length) > 80) {
            return "Enter a pattern name (1–80 characters)."
        }
        if (stop == null) return "Choose a stop."
        if (routes.isEmpty()) return "Choose at least one route."
        if (days.isEmpty()) return "Choose at least one weekday."
        if (intervals.isEmpty()) return "Add at least one interval."
        val sorted = intervals.sortedBy { it.start }
        if (sorted.any { it.start >= it.end }) return "Each interval must end after it starts."
        if (sorted.zipWithNext().any { (first, second) -> first.end > second.start }) {
            return "Intervals cannot overlap."
        }
        val minutes = lead.toIntOrNull()
        if (minutes == null || minutes !in 1..60) return "Notify before must be 1–60 minutes."
        return null
    }

    companion object {
        fun from(pattern: Pattern) = PatternDraft(
            name = pattern.name,
            stop = DirectoryItem(pattern.stopId, pattern.stopName),
            routes = pattern.routes.map {
                DirectoryItem(it.id, it.label, if (it.available) "" else "Unavailable")
            },
            intervals = pattern.intervals,
            days = pattern.days.toSet(),
            lead = pattern.lead.toString(),
            active = pattern.active
        )
    }
}
