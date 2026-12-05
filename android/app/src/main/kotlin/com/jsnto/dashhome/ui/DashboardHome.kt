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
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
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
import com.jsnto.dashhome.ui.state.haTileLabel
import com.jsnto.dashhome.ui.state.haTileState
import com.jsnto.dashhome.ui.state.normalizeHATiles
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.LocalTime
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
    var now by remember { mutableStateOf(System.currentTimeMillis()) }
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
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        // The time, big; the seconds, small beside it (a plain Row:
        // this Compose has no Baseline alignment, so the seconds sit
        // centered on the time's body).
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(text = local.format(timeFmt), style = MaterialTheme.typography.titleLarge)
            Text(
                text = ":${local.format(secFmt)}",
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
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
                    if (ok) Color(0xFF4C9F70) else MaterialTheme.colorScheme.surfaceVariant,
                    shape = androidx.compose.foundation.shape.CircleShape,
                ),
        )
        Text(
            text = if (ok) label else "$label — not configured",
            style = MaterialTheme.typography.labelSmall,
            color = if (ok) MaterialTheme.colorScheme.onSurface
            else MaterialTheme.colorScheme.onSurfaceVariant,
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
    val today = remember { LocalDate.now(zone) }
    val start = today.format(DateTimeFormatter.ISO_DATE)
    val end = today.plusDays(14).format(DateTimeFormatter.ISO_DATE)
    var events by remember { mutableStateOf<List<ApiEvent>?>(null) }
    var err by remember { mutableStateOf<ApiException?>(null) }
    var loading by remember { mutableStateOf(true) }

    LaunchedEffect(start, end, refreshSeconds) {
        while (true) {
            try {
                events = DashApi.getEvents(start, end)
                err = null
            } catch (e: ApiException) {
                err = e
            }
            loading = false
            delay(Math.max(5, refreshSeconds).toLong() * 1000L)
        }
    }

    val next = remember(events) {
        (events ?: emptyList())
            // Upcoming: the event has not fully passed (all-day events
            // cover their whole day; timed events run to their end).
            .filter { it.isUpcoming(zone) }
            .sortedBy { it.start }
            .take(5)
    }

    when {
        err != null -> ErrorNote(err!!, modifier = Modifier.padding(vertical = 4.dp))
        loading -> Note(text = "Loading events…", modifier = Modifier.padding(vertical = 4.dp))
        next.isEmpty() -> Note(text = "No upcoming events.", modifier = Modifier.padding(vertical = 4.dp))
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

/** The event is upcoming: not fully in the past (all-day events cover
 *  their whole day - the backend emits the day at local midnight - and
 *  timed events run to their RFC3339 end). */
private fun ApiEvent.isUpcoming(zone: ZoneId): Boolean {
    return runCatching {
        val now = java.time.Instant.now()
        if (allDay) {
            LocalDate.parse(start.take(10)).plusDays(1).atStartOfDay(zone).toInstant() > now
        } else {
            java.time.OffsetDateTime.parse(end).toInstant() > now
        }
    }.getOrDefault(true)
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
        !haOk -> Note(
            text = "Home Assistant is not configured. Set the Home Assistant URL and token in " +
                "the module's Connection settings (Settings → Modules → Home Assistant).",
            modifier = Modifier.padding(vertical = 4.dp),
        )
        tiles.isEmpty() -> Note(
            text = "No Home Assistant tiles yet — add some in Settings → Modules.",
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
                            modifier = Modifier.testTag("widgetHaToggle-${tile.id}"),
                        ) {
                            Text("Toggle")
                        }
                    }
                }
            }
            toggleErr?.let {
                ErrorNote(it, modifier = Modifier.padding(top = 4.dp))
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
        Note(text = "No conversation yet — ask Hermes anything.", modifier = Modifier.padding(vertical = 4.dp))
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
                    color = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.padding(end = 8.dp),
                )
                Text(
                    text = m.content,
                    style = MaterialTheme.typography.bodyMedium,
                    color = if (m.error) MaterialTheme.colorScheme.error
                    else MaterialTheme.colorScheme.onSurface,
                    modifier = Modifier.weight(1f),
                    maxLines = 2,
                )
            }
        }
    }
    TextButton(onClick = onAsk, modifier = Modifier.testTag("widgetHermesAsk")) {
        Text("Ask Hermes")
    }
}
