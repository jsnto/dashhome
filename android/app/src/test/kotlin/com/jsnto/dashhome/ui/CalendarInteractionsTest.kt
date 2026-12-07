package com.jsnto.dashhome.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.ui.state.MonthGrid
import org.junit.After
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/**
 * The calendar month grid's interactions, mirroring the web reference
 * (CalendarSection's active-tab filtered events fetch; MonthGrid's
 * selected-day toggle and '+N more' overflow): the user tabs switch the
 * visible calendar (the selection pill moves and the events refetch is
 * filtered to that calendar's id), a day-cell or event-pill tap selects
 * the day in the detail pane (re-tap deselects), the overflow day still
 * selects, and month navigation re-renders the grid and refetches.
 *
 * Every one of these guards the same root cause: the page's month/tab/
 * day state must be Compose snapshot state, or its writes never
 * invalidate composition and each interaction above does nothing.
 */
@RunWith(RobolectricTestRunner::class)
class CalendarInteractionsTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private lateinit var server: FakeDashServer
    private val zone = ZoneId.systemDefault()

    @After
    fun tearDown() {
        if (::server.isInitialized) server.stop()
    }

    /**
     * Two distinct days in 10..20 of the current month, neither today:
     * mid-month days never fall in the grid's adjacent-month padding
     * and stay inside the displayed month. The test addresses their
     * cells by day key - the day-number text alone collides with the
     * grid's trailing out-of-month cells (the 42-cell grid prints the
     * next month's 1..N in its padding).
     */
    private fun targetDays(): Pair<LocalDate, LocalDate> {
        val today = LocalDate.now(zone)
        val cands = (10..20).filter { it != today.dayOfMonth }
        return LocalDate.of(today.year, today.monthValue, cands[0]) to
            LocalDate.of(today.year, today.monthValue, cands[1])
    }

    /** An RFC3339 instant at [hour] o'clock local on [day] in [zone]. */
    private fun iso(day: LocalDate, hour: Int): String =
        LocalDateTime.of(day.year, day.monthValue, day.dayOfMonth, hour, 0)
            .atZone(zone).toInstant().toString()

    /** The fixture events: four on [d1] (Jason, so the day overflows
     *  the cell's chip limit) and one on [d2] (Zoe). */
    private fun eventsJson(d1: LocalDate, d2: LocalDate): String = """
        [
          {"id": "e1", "calendar_id": "cal-jason", "calendar_label": "Jason", "summary": "Recycle Day", "start": "${iso(d1, 11)}", "end": "${iso(d1, 12)}"},
          {"id": "e2", "calendar_id": "cal-jason", "calendar_label": "Jason", "summary": "Chores", "start": "${iso(d1, 11)}", "end": "${iso(d1, 12)}"},
          {"id": "e3", "calendar_id": "cal-jason", "calendar_label": "Jason", "summary": "Laundry", "start": "${iso(d1, 11)}", "end": "${iso(d1, 12)}"},
          {"id": "e4", "calendar_id": "cal-jason", "calendar_label": "Jason", "summary": "Dentist", "start": "${iso(d1, 11)}", "end": "${iso(d1, 12)}"},
          {"id": "e5", "calendar_id": "cal-zoe", "calendar_label": "Zoe", "summary": "Piano Lesson", "start": "${iso(d2, 11)}", "end": "${iso(d2, 12)}"}
        ]
    """.trimIndent()

    private fun startServer(d1: LocalDate, d2: LocalDate) {
        server = FakeDashServer().also {
            it.calendarsJson = """
                [
                  {"id": "cal-jason", "label": "Jason", "primary": true},
                  {"id": "cal-zoe", "label": "Zoe"}
                ]
            """.trimIndent()
            it.eventsJson = eventsJson(d1, d2)
        }
        DashApi.baseUrl = server.baseUrl
    }

    /** The grid's month title ("MMMM yyyy", the app's monthTitle). */
    private fun monthTitle(day: LocalDate): String =
        LocalDate.of(day.year, day.monthValue, 1).format(DateTimeFormatter.ofPattern("MMMM yyyy"))

    @Config(sdk = [35], qualifiers = "w1200dp-h1000dp")
    @Test
    fun userTabTapMovesThePillAndFiltersEvents() {
        val (d1, d2) = targetDays()
        startServer(d1, d2)
        composeRule.setContent { CalendarScreen(wide = true) }
        composeRule.waitForIdle()

        // Both users' events settle in the summary grid, and the initial
        // fetch is the unfiltered one (the web's Summary tab fetches
        // every calendar: no calendar parameter).
        composeRule.waitUntil(10_000) {
            composeRule.onAllNodesWithText("Recycle Day", substring = true).fetchSemanticsNodes().isNotEmpty() &&
                composeRule.onAllNodesWithText("Piano Lesson", substring = true).fetchSemanticsNodes().isNotEmpty()
        }
        assertTrue(server.eventCalendars.first() == null)
        composeRule.onNodeWithText("Summary").assertIsSelected()

        // A user-tab tap selects that user's calendar: the pill moves and
        // the refetch is filtered to that calendar's id (not null) - assert
        // the fake API actually received the parameter.
        composeRule.onNodeWithText("Jason").performClick()
        composeRule.waitUntil(10_000) { server.eventCalendars.lastOrNull() == "cal-jason" }
        // Wait until the filtered events are actually rendered: Jason's
        // chips present and Zoe's gone. (waitForIdle alone does not wait
        // for the network round-trip, and the loading and summary windows
        // both vacuously satisfy a single-side assertion.)
        composeRule.waitUntil(10_000) {
            composeRule.onAllNodesWithText("Recycle Day", substring = true).fetchSemanticsNodes().isNotEmpty() &&
                composeRule.onAllNodesWithText("Piano Lesson", substring = true).fetchSemanticsNodes().isEmpty()
        }
        composeRule.onNodeWithText("Jason").assertIsSelected()
        composeRule.onNodeWithText("Summary").assertIsNotSelected()
        // Jason's events stay in the grid; Zoe's are filtered out.
        assertTrue(
            "Jason's filtered refetch must keep Jason's events in the grid",
            composeRule.onAllNodesWithText("Recycle Day", substring = true).fetchSemanticsNodes().isNotEmpty(),
        )
        composeRule.onAllNodesWithText("Piano Lesson", substring = true).assertCountEquals(0)
    }

    @Config(sdk = [35], qualifiers = "w1200dp-h1000dp")
    @Test
    fun dayCellAndPillTapSelectTheDayInDetailPane() {
        val (d1, d2) = targetDays()
        startServer(d1, d2)
        composeRule.setContent { CalendarScreen(wide = true) }
        composeRule.waitForIdle()
        composeRule.waitUntil(10_000) {
            composeRule.onAllNodesWithText("Recycle Day", substring = true).fetchSemanticsNodes().isNotEmpty()
        }

        // Wide displays start with today selected (its detail pane).
        val today = LocalDate.now(zone)
        composeRule.onNodeWithText(MonthGrid.fmtLongDate(MonthGrid.dayKey(today), zone)).assertExists()

        val d1Title = MonthGrid.fmtLongDate(MonthGrid.dayKey(d1), zone)

        // A day-cell tap selects the day: the detail pane shows its
        // events (the web's selected-day toggle).
        composeRule.onNodeWithTag("dayCell-${MonthGrid.dayKey(d1)}").performClick()
        composeRule.waitUntil(10_000) {
            composeRule.onAllNodesWithText(d1Title).fetchSemanticsNodes().isNotEmpty()
        }
        // The day's full event list is the identification - including
        // the 4th event that overflowed the cell's chips.
        composeRule.onNodeWithText("Dentist").assertExists()

        // Re-tapping the same day deselects it (the web's
        // setSelected(k === selected ? null : k)).
        composeRule.onNodeWithTag("dayCell-${MonthGrid.dayKey(d1)}").performClick()
        composeRule.waitUntil(10_000) {
            composeRule.onAllNodesWithText("Tap a day in the month grid to see its events here.")
                .fetchSemanticsNodes().isNotEmpty()
        }
        composeRule.onAllNodesWithText(d1Title).assertCountEquals(0)

        // An event-pill tap routes to its day's selection (the web has no
        // independent chip click; the day's detail identifies the tapped
        // event).
        composeRule.onNodeWithText("Jason · 11:00 AM Recycle Day").performClick()
        composeRule.waitUntil(10_000) {
            composeRule.onAllNodesWithText(d1Title).fetchSemanticsNodes().isNotEmpty()
        }
        composeRule.onNodeWithText("Dentist").assertExists()
    }

    @Config(sdk = [35], qualifiers = "w1200dp-h1000dp")
    @Test
    fun overflowDayRendersCountAndStillSelects() {
        val (d1, d2) = targetDays()
        startServer(d1, d2)
        composeRule.setContent { CalendarScreen(wide = true) }
        composeRule.waitForIdle()

        // The 4-event day renders its 3 chips plus the web's '+N more'
        // count.
        val d1Title = MonthGrid.fmtLongDate(MonthGrid.dayKey(d1), zone)
        composeRule.waitUntil(10_000) {
            composeRule.onAllNodesWithText("+1 more").fetchSemanticsNodes().isNotEmpty()
        }

        // The overflow day still selects: the day's detail shows its full
        // event list, including the overflowed 4th event.
        composeRule.onNodeWithText("Jason · 11:00 AM Recycle Day").performClick()
        composeRule.waitUntil(10_000) {
            composeRule.onAllNodesWithText(d1Title).fetchSemanticsNodes().isNotEmpty()
        }
        composeRule.onNodeWithText("Dentist").assertExists()
    }

    @Config(sdk = [35], qualifiers = "w1200dp-h1000dp")
    @Test
    fun monthNavShiftsTheMonthAndRefetches() {
        val (d1, d2) = targetDays()
        startServer(d1, d2)
        composeRule.setContent { CalendarScreen(wide = true) }
        composeRule.waitForIdle()

        val today = LocalDate.now(zone)
        composeRule.waitUntil(10_000) {
            composeRule.onAllNodesWithText(monthTitle(today)).fetchSemanticsNodes().isNotEmpty()
        }
        val before = server.requestsTo("/api/events").size

        composeRule.onNodeWithText("›").performClick()
        val next = today.plusMonths(1)
        // The grid re-renders the next month (the snapshot write
        // invalidated composition - the root cause this guards).
        composeRule.waitUntil(10_000) {
            composeRule.onAllNodesWithText(monthTitle(next)).fetchSemanticsNodes().isNotEmpty()
        }
        // ...and the effect keys refired: a new events fetch for the next
        // month's range (the summary's unfiltered calendar).
        composeRule.waitUntil(10_000) {
            server.requestsTo("/api/events").size > before &&
                server.requestsTo("/api/events").last().query
                    .contains("start=${MonthGrid.dayKey(next.withDayOfMonth(1))}")
        }
    }
}
