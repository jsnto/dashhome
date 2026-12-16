package com.jsnto.dashhome.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.jsnto.dashhome.api.ApiException
import com.jsnto.dashhome.api.Board
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.Integrations
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.api.ModuleState
import com.jsnto.dashhome.api.ModulesState
import com.jsnto.dashhome.api.WeatherReport
import com.jsnto.dashhome.ui.theme.currentCardInk
import kotlinx.coroutines.launch

private const val SECTION_MODULES = "Modules"
private const val SECTION_APPEARANCE = "Appearance"
private const val SECTION_SERVER = "Server"
private const val SECTION_UPDATES = "Updates"
private const val SECTION_APP_UPDATE = "Update"
private const val SECTION_DANGER = "Danger zone"

/**
 * The settings page (the web's SettingsPage, the app's settings view):
 * the modules section - the overview (one row per installed module:
 * its display name and its enable switch; tapping a row opens the
 * module's page, where the enable switch and the per-widget toggles
 * sit above the module's own settings form) - plus the app's own
 * sections (Appearance, Server, the live-update interval, the app's
 * self-update, and the danger zone).
 *
 * The module state (which modules are enabled, which widgets are on)
 * persists through PUT /api/config/modules; the module's settings forms
 * persist through their own endpoints. Every answer is adopted by the
 * caller (the web's adopt-after-save), so the forms re-derive their
 * drafts from the saved board while the page is open.
 *
 * [modulesState] is the dashboard's current module state (from the
 * board, normalized), [board] and [integrations] the current board
 * and integration status (the forms' seeds), and [onSaved] the adopt
 * callback (a save's answer board + integrations). [onClearChat]
 * clears the Hermes conversation (the app's in-memory chat state),
 * when the caller supplies it.
 */
@Composable
fun SettingsScreen(
    onBack: () -> Unit,
    onClearServer: () -> Unit,
    theme: String,
    onThemePick: (String) -> Unit,
    themeSetId: String,
    onThemeSetPick: (String) -> Unit,
    weather: WeatherReport?,
    onWeatherRefresh: () -> Unit,
    updateManager: UpdateManager,
    modulesState: ModulesState,
    board: Board,
    integrations: Integrations,
    onSaved: (board: Board, integrations: Integrations) -> Unit,
    onClearChat: (() -> Unit)? = null,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    BackHandler(onBack = onBack)
    var section by remember { mutableStateOf(SECTION_MODULES) }
    // The settings page's module drill: the module's page within the
    // page (null = the modules overview).
    var modulePage by remember { mutableStateOf<String?>(null) }

    var url by remember { mutableStateOf(DashApi.baseUrl) }
    var urlMsg by remember { mutableStateOf<String?>(null) }

    var seconds by remember { mutableStateOf(board.refreshSeconds.toString()) }
    var secMsg by remember { mutableStateOf<String?>(null) }
    var saving by remember { mutableStateOf(false) }

    // The app's self-update (the "Update" area).
    val updateState by updateManager.state.collectAsState(UpdateState.Idle)
    val updateProgress by updateManager.progress.collectAsState(0f)

    // The module state's local copy: a toggle optimistically flips it,
    // the save persists it, an error reverts it (the server's state).
    var state by remember { mutableStateOf(modulesState) }
    LaunchedEffect(modulesState) { state = modulesState }
    var modulesErr by remember { mutableStateOf<ApiException?>(null) }
    var modulesBusy by remember { mutableStateOf(false) }

    fun saveModules(next: ModulesState) {
        if (modulesBusy) return
        state = next
        modulesErr = null
        modulesBusy = true
        scope.launch {
            try {
                val res = DashApi.setModules(Modules.modulesPayload(next))
                onSaved(res, integrations)
            } catch (e: ApiException) {
                state = modulesState // the server's state, unchanged
                modulesErr = e
            } finally {
                modulesBusy = false
            }
        }
    }

    fun setModuleEnabled(id: String, enabled: Boolean) {
        val current = state.byId.getValue(id)
        saveModules(
            state.copy(
                byId = state.byId + (id to current.copy(enabled = enabled)),
            ),
        )
    }

    fun setModuleWidget(id: String, key: String, on: Boolean) {
        val current = state.byId.getValue(id)
        saveModules(
            state.copy(
                byId = state.byId + (id to current.copy(widgets = current.widgets + (key to on))),
            ),
        )
    }

    Scaffold(
        topBar = { BackAppBar(title = "Settings", onBack = onBack) },
    ) { padding ->
        Box(modifier = Modifier.fillMaxSize().padding(padding)) {
            Column(
                // Centered, width-capped column: on a tablet the form
                // reads as a proper panel instead of a full-width stretch.
                modifier = Modifier
                    .align(Alignment.CenterStart)
                    .fillMaxSize()
                    .widthIn(max = 560.dp)
                    .verticalScroll(rememberScrollState())
                    .padding(16.dp),
            ) {
                // The settings section nav: the sections are switched,
                // not stacked.
                Row(
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState())
                        .padding(bottom = 16.dp),
                ) {
                    listOf(
                        SECTION_MODULES,
                        SECTION_APPEARANCE,
                        SECTION_SERVER,
                        SECTION_UPDATES,
                        SECTION_APP_UPDATE,
                        SECTION_DANGER,
                    ).forEach { s ->
                        TabChip(
                            label = s,
                            selected = section == s,
                            onClick = {
                                section = s
                                modulePage = null
                            },
                        )
                    }
                }

                when (section) {
                    SECTION_MODULES -> {
                        if (modulePage == null) {
                            SectionHeader(SECTION_MODULES)
                            Text(
                                text = "The dashboard's modules: enable a module to add its " +
                                    "page to the menu bar, and toggle its widget to show it on " +
                                    "the dashboard home.",
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onBackground,
                                modifier = Modifier.padding(bottom = 8.dp),
                            )
                            modulesErr?.let {
                                ErrorNote(it, modifier = Modifier.padding(bottom = 8.dp))
                            }
                            Modules.IDS.forEach { id ->
                                val spec = Modules.SPECS.getValue(id)
                                val s = state.byId.getValue(id)
                                ModuleRow(
                                    label = spec.label,
                                    desc = spec.description,
                                    enabled = s.enabled,
                                    busy = modulesBusy,
                                    onClick = { modulePage = id },
                                    onToggle = { setModuleEnabled(id, it) },
                                    testTag = "moduleRow-$id",
                                )
                            }                        } else {
                            val id = modulePage!!
                            val spec = Modules.SPECS.getValue(id)
                            val s = state.byId.getValue(id)
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                modifier = Modifier.padding(bottom = 8.dp),
                            ) {
                                IconButton(
                                    onClick = { modulePage = null },
                                    modifier = Modifier.testTag("moduleBack"),
                                ) {
                                    Icon(
                                        imageVector = Icons.AutoMirrored.Filled.ArrowBack,
                                        contentDescription = "Back to modules",
                                    )
                                }
                                Text(
                                    text = spec.label,
                                    style = MaterialTheme.typography.titleMedium,
                                    fontWeight = FontWeight.Bold,
                                    modifier = Modifier.testTag("modulePage-$id"),
                                )
                            }
                            modulesErr?.let {
                                ErrorNote(it, modifier = Modifier.padding(bottom = 8.dp))
                            }
                            ModuleRow(
                                label = "Enabled",
                                desc = spec.description,
                                enabled = s.enabled,
                                busy = modulesBusy,
                                onClick = null,
                                onToggle = { setModuleEnabled(id, it) },
                                testTag = "moduleEnabled-$id",
                            )
                            val widget = spec.widget
                            ModuleRow(
                                label = widget.label,
                                desc = widget.description,
                                enabled = s.widgets[widget.key] == true,
                                busy = modulesBusy,
                                onClick = null,
                                onToggle = { setModuleWidget(id, widget.key, it) },
                                testTag = "moduleWidget-$id",
                            )
                            HorizontalDivider(
                                modifier = Modifier.padding(vertical = 12.dp),
                            )
                            when (id) {
                                "calendar" -> CalendarModuleSettings(
                                    board = board,
                                    google = integrations.google,
                                    busy = modulesBusy,
                                    scope = scope,
                                    onBoard = { b -> onSaved(b, integrations) },
                                    onIntegrations = onSaved,
                                )
                                "home_assistant" -> HAModuleSettings(
                                    board = board,
                                    haConfigured = integrations.homeAssistant,
                                    busy = modulesBusy,
                                    scope = scope,
                                    onBoard = { b -> onSaved(b, integrations) },
                                    onIntegrations = onSaved,
                                )
                                "hermes" -> HermesModuleSettings(
                                    board = board,
                                    hermesChat = integrations.hermesChat,
                                    hermesPush = integrations.hermesPush,
                                    busy = modulesBusy,
                                    scope = scope,
                                    onIntegrations = onSaved,
                                    onClearConversation = onClearChat,
                                )
                                "immich" -> ImmichModuleSettings(
                                    board = board,
                                    immichConfigured = integrations.immich,
                                    busy = modulesBusy,
                                    scope = scope,
                                    onIntegrations = onSaved,
                                )
                            }
                        }
                    }
                    SECTION_APPEARANCE -> {
                        SectionHeader(SECTION_APPEARANCE)
                        AppearanceSection(
                            theme = theme,
                            onThemePick = onThemePick,
                            themeSetId = themeSetId,
                            onThemeSetPick = onThemeSetPick,
                            board = board,
                            weather = weather,
                            integrations = integrations,
                            onSaved = onSaved,
                            onWeatherRefresh = onWeatherRefresh,
                            scope = scope,
                        )
                    }
                    SECTION_SERVER -> {
                        SectionHeader(SECTION_SERVER)
                        ServerSection(
                            url = url,
                            urlMsg = urlMsg,
                            cfgErr = null,
                            context = context,
                            scope = scope,
                            onSaved = { v, msg ->
                                url = v
                                urlMsg = msg
                            },
                        )
                    }
                    SECTION_UPDATES -> {
                        SectionHeader(SECTION_UPDATES)
                        UpdatesSection(
                            seconds = seconds,
                            secMsg = secMsg,
                            saving = saving,
                            onSecondsChange = { seconds = it; secMsg = null },
                            onSave = { n ->
                                val v = n.trim().toIntOrNull()
                                if (v == null) {
                                    secMsg = "Enter a whole number of seconds."
                                    return@UpdatesSection
                                }
                                saving = true
                                secMsg = null
                                scope.launch {
                                    try {
                                        val saved = DashApi.setRefreshSeconds(v)
                                        onSaved(saved, integrations)
                                        seconds = saved.refreshSeconds.toString()
                                        secMsg = "Saved — the calendar widget now refreshes every ${saved.refreshSeconds} seconds."
                                    } catch (e: ApiException) {
                                        secMsg = if (e.detail.isNullOrBlank()) e.code else "${e.code} — ${e.detail}"
                                    } finally {
                                        saving = false
                                    }
                                }
                            },
                        )
                    }
                    SECTION_DANGER -> {
                        SectionHeader(SECTION_DANGER)
                        OutlinedButton(
                            onClick = onClearServer,
                            colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.onTertiaryContainer),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text("Forget this server")
                        }
                    }
                    SECTION_APP_UPDATE -> {
                        SectionHeader(SECTION_APP_UPDATE)
                        AppUpdateSection(
                            state = updateState,
                            progress = updateProgress,
                            onCheck = updateManager::checkForLatest,
                            onDownload = updateManager::updateToLatest,
                            onInstall = updateManager::requestInstall,
                        )
                    }
                }
            }
        }
    }
}

/** One module's settings row: the label and description on the left,
 *  the enable/widget switch on the right; tapping the row opens the
 *  module's page (the overview's rows), or does nothing (the module
 *  page's own rows). */
@Composable
private fun ModuleRow(
    label: String,
    desc: String?,
    enabled: Boolean,
    busy: Boolean,
    onClick: (() -> Unit)?,
    onToggle: (Boolean) -> Unit,
    testTag: String,
) {
    Surface(
        tonalElevation = 0.dp,
        // The web's .module row: its full card tint (the web's
        // --bg-card-2, mapped to the card's carried tint - the
        // app's surfaceVariant, the web's --bg-card) with the
        // card's ink.
        color = MaterialTheme.colorScheme.surfaceVariant,
        modifier = Modifier
            .fillMaxWidth()
            .testTag(testTag)
            .clickable(enabled = onClick != null) { onClick?.invoke() },
    ) {
        ModuleRowContent(label = label, desc = desc, enabled = enabled, busy = busy, onToggle = onToggle, testTag = testTag)
    }
}

@Composable
private fun ModuleRowContent(
    label: String,
    desc: String?,
    enabled: Boolean,
    busy: Boolean,
    onToggle: (Boolean) -> Unit,
    testTag: String,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            // The web's .module-name / .module-desc: the card's ink
            // (the row's surface is the card's tint).
            Text(
                text = label,
                style = MaterialTheme.typography.bodyLarge,
                color = currentCardInk(),
            )
            if (desc != null) {
                Text(
                    text = desc,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        Switch(
            checked = enabled,
            onCheckedChange = onToggle,
            enabled = !busy,
            modifier = Modifier
                .testTag("${testTag}-toggle")
                .semantics { contentDescription = "Enable $label" },
        )
    }
}

@Composable
private fun SectionHeader(title: String) {
    Text(
        text = title,
        style = MaterialTheme.typography.titleMedium,
        fontWeight = FontWeight.Bold,
        modifier = Modifier.padding(bottom = 6.dp),
    )
}
