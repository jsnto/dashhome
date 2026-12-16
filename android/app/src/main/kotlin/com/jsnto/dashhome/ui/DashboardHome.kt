package com.jsnto.dashhome.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.OpenInNew
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.jsnto.dashhome.api.ApiConfig
import com.jsnto.dashhome.api.ApiEvent
import com.jsnto.dashhome.api.ApiException
import com.jsnto.dashhome.api.Board
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.HABoardTile
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.api.ModulesState
import com.jsnto.dashhome.ui.state.ChatState
import com.jsnto.dashhome.ui.state.Schedule
import com.jsnto.dashhome.ui.state.haTileLabel
import com.jsnto.dashhome.ui.state.haTileState
import com.jsnto.dashhome.ui.state.normalizeHATiles
import com.jsnto.dashhome.ui.theme.currentCardInk
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/**
 * The dashboard home (the web's DashboardHome, the app's home view): the
 * wall header - the brand, the quick-view integration status, and the
 * date + clock - over the widget slots: one card per enabled module
 * widget, each card the shortcut to the module's page (which keeps the
 * full view; this page holds the quick view).
 *
 * [onOpenModule] switches the view to a module's page (the menu bar
 * entry's action). On wide displays the widget cards sit two-up; on
 * phones, one per row.
 */
@Composable
fun DashboardHome(
    cfg: ApiConfig,
    modules: ModulesState,
    chat: ChatState,
    wide: Boolean,
    onOpenModule: (String) -> Unit,
) {
    val board = cfg.board
    val anyWidget = Modules.IDS.any { Modules.widgetOn(modules, it) }
    Column(modifier = Modifier.fillMaxSize().padding(horizontal = if (wide) 24.dp else 12.dp)) {
        // The wall header: the brand at the left, the quick-view
        // integration status, and the date + clock.
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 16.dp, bottom = 12.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "dashhome",
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.Bold,
                modifier = Modifier.testTag("homeBrand"),
            )
            IntegrationStatus(cfg, modifier = Modifier.testTag("homeStatus"))
            HomeClock()
        }
        if (anyWidget) {
            val cellCount = if (wide) 2 else 1
            LazyVerticalGrid(
                columns = GridCells.Fixed(cellCount),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
                modifier = Modifier
                    .weight(1f)
                    .padding(bottom = 12.dp)
                    .testTag("homeWidgets"),
            ) {
                if (Modules.widgetOn(modules, "calendar")) {
                    item {
                        WidgetCard(
                            moduleLabel = "Calendar",
                            title = "Upcoming events",
                            onClick = { onOpenModule("calendar") },
                            testTag = "widgetCalendar",
                        ) {
                            CalendarWidgetBody(refreshSeconds = board.refreshSeconds)
                        }
                    }
                }
                if (Modules.widgetOn(modules, "home_assistant")) {
                    item {
                        WidgetCard(
                            moduleLabel = "Home Assistant",
                            title = "Entity tiles",
                            onClick = { onOpenModule("home_assistant") },
                            testTag = "widgetHA",
                        ) {
                            HAWidgetBody(board = board, haOk = cfg.integrations.homeAssistant)
                        }
                    }
                }
                if (Modules.widgetOn(modules, "hermes")) {
                    item {
                        WidgetCard(
                            moduleLabel = "Hermes",
                            title = "Conversation",
                            onClick = { onOpenModule("hermes") },
                            testTag = "widgetHermes",
                        ) {
                            HermesWidgetBody(chat = chat, onAsk = { onOpenModule("hermes") })
                        }
                    }
                }
                if (Modules.widgetOn(modules, "immich")) {
                    item {
                        WidgetCard(
                            moduleLabel = "Immich",
                            title = "Slideshow",
                            onClick = { onOpenModule("immich") },
                            testTag = "widgetImmich",
                        ) {
                            ImmichDeck(
                                configured = cfg.integrations.immich,
                                settings = Modules.effectiveImmichSettings(board),
                                compact = true,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .height(220.dp),
                            )
                        }
                    }
                }
            }
        } else {
            Note(
                text = "No widgets are enabled. Open Settings → Modules to enable one of " +
                    "your modules' widgets on the dashboard home.",
                modifier = Modifier.padding(top = 24.dp),
            )
        }
    }
}

/** The header's date + clock (the 1 Hz tick re-renders only the clock). */
@Composable
private fun HomeClock() {
    // The primitive long state (the AutoboxingStateCreation lint note):
    // same semantics as the boxed mutableStateOf, without the Long
    // allocation on every 1 Hz tick's write.
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) {
        while (true) {
            delay(1000)
            now = System.currentTimeMillis()
        }
    }
    val zone = remember { ZoneId.systemDefault() }
    val local = remember(now) {
        java.time.Instant.ofEpochMilli(now).atZone(zone).toLocalDateTime()
    }
    val dateFmt = remember {
        DateTimeFormatter.ofPattern("EEEE d MMMM", java.util.Locale.getDefault())
    }
    val timeFmt = remember {
        DateTimeFormatter.ofPattern("HH:mm", java.util.Locale.getDefault())
    }
    val secFmt = remember {
        DateTimeFormatter.ofPattern("ss", java.util.Locale.getDefault())
    }
    Column(horizontalAlignment = Alignment.End) {
        Text(
            text = local.format(dateFmt),
            style = MaterialTheme.typography.labelMedium,
            // The clock rides the page ground: the ground-dim tone.
            color = MaterialTheme.colorScheme.onBackground,
        )
        // The time, big; the seconds, small beside it (a plain Row:
        // this Compose has no Baseline alignment, so the seconds sit
        // centered on the time's body).
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(text = local.format(timeFmt), style = MaterialTheme.typography.titleLarge)
            Text(
                text = ":${local.format(secFmt)}",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onBackground,
            )
        }
    }
}

/** The header's quick-view integration status (one dot per integration,
 *  the web's home-status). */
@Composable
private fun IntegrationStatus(cfg: ApiConfig, modifier: Modifier = Modifier) {
    val integrations = cfg.integrations
    Row(modifier = modifier, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        StatusDot("Calendar", integrations.google.configured)
        StatusDot("Home Assistant", integrations.homeAssistant)
        StatusDot("Hermes", integrations.hermesChat)
        StatusDot("Immich", integrations.immich)
    }
}

@Composable
private fun StatusDot(label: String, ok: Boolean) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(
            modifier = Modifier
                .padding(end = 4.dp)
                .size(8.dp)
                .background(
                    // The web's .home-status .dot.ok: the accent tone
                    // (--tile-accent); the off state fills from the web's
                    // --tile-bg (theme-invariant).
                    if (ok) MaterialTheme.colorScheme.primary
                    else MaterialTheme.colorScheme.surfaceContainer,
                    shape = androidx.compose.foundation.shape.CircleShape,
                ),
        )
        Text(
            text = if (ok) label else "$label — not configured",
            style = MaterialTheme.typography.labelSmall,
            // The dots sit on the page ground: the ground's own text
            // tone (the web's home-status labels).
            color = if (ok) MaterialTheme.colorScheme.onSurface
            else MaterialTheme.colorScheme.onBackground,
        )
    }
}

/**
 * One widget card: the module's label + title head (with the open-in
 * module-page affordance) over the quick view. The whole card is the
 * shortcut to the module's page (a press on an inner control - the HA
 * toggles, the Immich media - fires its own action only).
 */
@Composable
private fun WidgetCard(
    moduleLabel: String,
    title: String,
    onClick: () -> Unit,
    testTag: String,
    content: @Composable () -> Unit,
) {
    SectionCard(
        title = title,
        modifier = Modifier
            .fillMaxWidth()
            .testTag(testTag)
            .semantics { contentDescription = "$moduleLabel: $title" }
            .clickable(onClick = onClick),
        actions = {
            Icon(
                imageVector = Icons.Filled.OpenInNew,
                contentDescription = "Open $moduleLabel",
                modifier = Modifier.padding(4.dp),
            )
        },
    ) {
        content()
    }
}

/**
 * The Calendar widget's quick view (the web's CalendarWidget): the next
 * events from the configured calendars (today through two weeks ahead,
 * past events dropped), at most five rows. Polls on the board's
 * configured interval.
 */
@Composable
private fun CalendarWidgetBody(refreshSeconds: Int) {
    val zone = remember { ZoneId.systemDefault() }
    var events by remember { mutableStateOf<List<ApiEvent>?>(null) }
    var err by remember { mutableStateOf<ApiException?>(null) }
    var loading by remember { mutableStateOf(true) }

    LaunchedEffect(refreshSeconds) {
        while (true) {
            // The window is recomputed on every poll (the web recomputes
            // its range on every load): a wall display that stays on the
            // dashboard home across midnight picks up the new day on its
            // next poll.
            val today = LocalDate.now(zone)
            try {
                events = DashApi.getEvents(
                    today.format(DateTimeFormatter.ISO_DATE),
                    today.plusDays(14).format(DateTimeFormatter.ISO_DATE),
                )
                err = null
            } catch (e: ApiException) {
                err = e
            }
            loading = false
            delay(Math.max(5, refreshSeconds).toLong() * 1000L)
        }
    }

    val next = remember(events) {
        val today = LocalDate.now(zone)
        // Upcoming: the shared rule (the web's upcomingEvents, the same
        // filter the module's schedule list uses) - the widget's window
        // always includes today, so the range guard never skips.
        Schedule.upcoming(events ?: emptyList(), today, today.plusDays(14), today, zone)
            .sortedBy { it.start }
            .take(5)
    }

    when {
        err != null -> ErrorNote(
            err!!,
            color = MaterialTheme.colorScheme.error,
            modifier = Modifier.padding(vertical = 4.dp),
        )
        loading -> Note(
            text = "Loading events…",
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(vertical = 4.dp),
        )
        next.isEmpty() -> Note(
            text = "No upcoming events.",
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(vertical = 4.dp),
        )
        else -> {
            next.forEach { e ->
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 2.dp)
                        .testTag("widgetCalEvent"),
                ) {
                    Text(
                        text = e.summary,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.weight(1f),
                        maxLines = 1,
                    )
                    Text(
                        text = eventWhen(e, zone),
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
    }
}

/** The event's when, compactly (the web's fmtWhen: the all-day date, or
 *  the date with the start time). */
private fun eventWhen(e: ApiEvent, zone: ZoneId): String {
    val dateFmt =
        if (e.allDay) {
            DateTimeFormatter.ofPattern("EEE d MMM", java.util.Locale.getDefault())
        } else {
            DateTimeFormatter.ofPattern("EEE d MMM HH:mm", java.util.Locale.getDefault())
        }
    return runCatching {
        if (e.allDay) {
            LocalDate.parse(e.start.take(10)).format(dateFmt)
        } else {
            java.time.OffsetDateTime.parse(e.start).atZoneSameInstant(zone).format(dateFmt)
        }
    }.getOrDefault(e.start.take(10))
}

/**
 * The Home Assistant widget's quick view (the web's HAWidget): a row per
 * board tile (button or visual) with the entity's polled state, and a
 * toggle for button tiles (through the backend's allowlisted service
 * endpoint - a press fires the action only, never the card's shortcut).
 */
@Composable
private fun HAWidgetBody(board: Board, haOk: Boolean) {
    val scope = rememberCoroutineScope()
    val tiles = remember(board) { normalizeHATiles(board.views?.haTiles ?: emptyList()) }
    val ha = haEntitiesPoll(active = haOk, scope = scope)
    var toggleErr by remember { mutableStateOf<ApiException?>(null) }

    when {
        // The widget bodies sit inside the home's cards: the muted
        // card ink (Note's default is the page-ground tone).
        !haOk -> Note(
            text = "Home Assistant is not configured. Set the Home Assistant URL and token in " +
                "the module's Connection settings (Settings → Modules → Home Assistant).",
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(vertical = 4.dp),
        )
        tiles.isEmpty() -> Note(
            text = "No Home Assistant tiles yet — add some in Settings → Modules.",
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(vertical = 4.dp),
        )
        else -> {
            tiles.forEach { tile ->
                val entity = ha.entities[tile.entity]
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 2.dp)
                        .testTag("widgetHaRow-${tile.id}"),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = haTileLabel(tile, entity),
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.weight(1f),
                        maxLines = 1,
                    )
                    Text(
                        text = entity?.let { haTileState(it.state) } ?: "—",
                        style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(end = 8.dp),
                    )
                    if (tile.kind == "button") {
                        TextButton(
                            onClick = {
                                toggleErr = null
                                scope.launch {
                                    try {
                                        DashApi.callHAService(tile.entity, "toggle")
                                        ha.load()
                                    } catch (e: ApiException) {
                                        toggleErr = e
                                    }
                                }
                            },
                            enabled = entity != null,
                            // The widget's card is a cream card: the
                            // card's accent ink (the web's --accent-ink),
                            // not the ground's accent.
                            colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.tertiary),
                            modifier = Modifier.testTag("widgetHaToggle-${tile.id}"),
                        ) {
                            Text(if (entity?.state == "on") "Off" else "On")
                        }
                    }
                }
            }
            toggleErr?.let {
                ErrorNote(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(top = 4.dp))
            }
        }
    }
}

/**
 * The Hermes widget's quick view (the web's HermesWidget): the tail of
 * the shared chat transcript (the conversation the backend is stateless
 * about - the in-memory copy is the only one), at most three messages.
 * No polling of its own: the transcript updates as the conversation
 * does. The card's chat button opens the module's page.
 */
@Composable
private fun HermesWidgetBody(chat: ChatState, onAsk: () -> Unit) {
    val tail = chat.messages.takeLast(3)
    if (tail.isEmpty()) {
        Note(
            text = "No conversation yet — ask Hermes anything.",
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(vertical = 4.dp),
        )
    } else {
        tail.forEach { m ->
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(vertical = 2.dp)
                    .testTag("widgetHermesMsg"),
            ) {
                Text(
                    text = if (m.role == ChatState.Role.USER) "You" else "Hermes",
                    style = MaterialTheme.typography.labelMedium,
                    // The widget's card is a cream card: the card's
                    // accent ink (the web's --accent-ink), not the
                    // ground's accent.
                    color = MaterialTheme.colorScheme.tertiary,
                    modifier = Modifier.padding(end = 8.dp),
                )
                Text(
                    text = m.content,
                    style = MaterialTheme.typography.bodyMedium,
                    // The widget's card is a cream card: the card's ink
                    // (the web's card text), not the ground's text tone.
                    color = if (m.error) MaterialTheme.colorScheme.error
                    else currentCardInk(),
                    modifier = Modifier.weight(1f),
                    maxLines = 2,
                )
            }
        }
    }
    TextButton(
        onClick = onAsk,
        // The widget's card is a cream card: the card's accent ink (the
        // web's --accent-ink), not the ground's accent.
        colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.tertiary),
        modifier = Modifier.testTag("widgetHermesAsk"),
    ) {
        Text("Ask Hermes")
    }
}
