package com.jsnto.dashhome.ui.state

import com.jsnto.dashhome.api.ApiEvent
import org.junit.Assert.assertEquals
import org.junit.Test
import java.time.LocalDate
import java.time.ZoneOffset

/**
 * The schedule's upcoming filter (Schedule.upcoming, the shared boundary
 * the dashboard-home calendar widget and the module's schedule list use)
 * against the web's upcomingEvents rule (frontend/src/utils.ts): when
 * the loaded range includes today, an all-day event stays while its
 * exclusive end date is after today (date-space compare, the backend
 * emits all-day ends as midnight of the day after the last real day),
 * and a timed event stays while its end instant is at or after today's
 * start. The multi-day all-day cases are the regression the widget's
 * old in-range filter dropped: an in-progress multi-day event vanished
 * from the widget's rows.
 */
class ScheduleUpcomingTest {

    private val utc = ZoneOffset.UTC
    private val today = LocalDate.of(2026, 1, 15)

    private fun ev(id: String, start: String, end: String, allDay: Boolean) =
        ApiEvent(
            calendarId = "a",
            calendarLabel = "Cal A",
            id = id,
            summary = id,
            start = start,
            end = end,
            allDay = allDay,
        )

    /** The widget's call shape: the today..+14 window, which always
     *  includes today. */
    private fun widgetWindow(events: List<ApiEvent>) =
        Schedule.upcoming(events, today, today.plusDays(14), today, utc)

    @Test
    fun `a multiday all-day event still in progress stays upcoming`() {
        // Runs 2026-01-12 through 2026-01-16 (the exclusive end 2026-01-17
        // is after today): the web's date compare keeps it, so does the
        // filter.
        val e = ev("in-progress", "2026-01-12", "2026-01-17T00:00:00Z", allDay = true)
        assertEquals(listOf("in-progress"), widgetWindow(listOf(e)).map { it.id })
    }

    @Test
    fun `a multiday all-day event whose exclusive end is today has ended`() {
        // End 2026-01-15 (today, exclusive) means the last real day was
        // yesterday: the web's end-date > today compare drops it.
        val e = ev("ended-yesterday", "2026-01-12", "2026-01-15T00:00:00Z", allDay = true)
        assertEquals(emptyList<String>(), widgetWindow(listOf(e)).map { it.id })
    }

    @Test
    fun `a multiday all-day event that ended before today drops`() {
        val e = ev("ended-earlier", "2026-01-10", "2026-01-14T00:00:00Z", allDay = true)
        assertEquals(emptyList<String>(), widgetWindow(listOf(e)).map { it.id })
    }

    @Test
    fun `a single all-day event ending tomorrow stays and one ending today drops`() {
        val stays = ev("today-all-day", "2026-01-15", "2026-01-16T00:00:00Z", allDay = true)
        val drops = ev("yesterday-all-day", "2026-01-14", "2026-01-15T00:00:00Z", allDay = true)
        val out = widgetWindow(listOf(stays, drops))
        assertEquals(listOf("today-all-day"), out.map { it.id })
    }

    @Test
    fun `timed events stay while their end instant is at or after today's start`() {
        // The web's timed branch is an absolute-time compare (>=): an end
        // exactly at today's start (UTC) is kept, an end earlier today is
        // kept, an end yesterday is dropped.
        val atStart = ev("ends-at-todays-start", "2026-01-14T09:00:00Z", "2026-01-15T00:00:00Z", allDay = false)
        val earlierToday = ev("ended-earlier-today", "2026-01-15T01:00:00Z", "2026-01-15T03:00:00Z", allDay = false)
        val yesterday = ev("ended-yesterday", "2026-01-14T01:00:00Z", "2026-01-14T03:00:00Z", allDay = false)
        val later = ev("ends-later", "2026-01-16T09:00:00Z", "2026-01-16T10:00:00Z", allDay = false)
        val out = widgetWindow(listOf(atStart, earlierToday, yesterday, later))
        assertEquals(listOf("ends-at-todays-start", "ended-earlier-today", "ends-later"), out.map { it.id })
    }

    @Test
    fun `a loaded range that does not include today lists its full range`() {
        // The web's includesToday guard: a navigated-to past month lists
        // its full month, unfiltered.
        val past = ev("past-month", "2026-01-02T09:00:00Z", "2026-01-03T09:00:00Z", allDay = false)
        val out = Schedule.upcoming(listOf(past), today.minusDays(21), today.minusDays(14), today, utc)
        assertEquals(listOf("past-month"), out.map { it.id })
    }
}
