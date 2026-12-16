package com.jsnto.dashhome.ui

import androidx.activity.ComponentActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import com.jsnto.dashhome.api.ApiConfig
import com.jsnto.dashhome.api.ApiException
import com.jsnto.dashhome.api.Board
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.Integrations
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.api.ModulesState
import com.jsnto.dashhome.api.WeatherReport
import com.jsnto.dashhome.data.Prefs
import com.jsnto.dashhome.ui.state.ChatState
import com.jsnto.dashhome.ui.theme.DEFAULT_THEME_SET
import com.jsnto.dashhome.ui.theme.currentCardHead
import com.jsnto.dashhome.ui.theme.currentCardInk
import com.jsnto.dashhome.ui.theme.DashhomeTheme
import com.jsnto.dashhome.ui.theme.effectiveTheme
import com.jsnto.dashhome.ui.theme.isThemeSetId
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay

/**
 * App root: a setup screen until a server URL is saved, then the
 * dashboard (the module dashboard, the web's surface) under the app's
 * theme.
 *
 * The theme mirrors the web's useTheme: the user's explicit pick (saved
 * in [Prefs]) wins; while the user has never picked, the OS preference
 * applies and is followed live (a system light/dark change recreates the
 * activity, which re-resolves the theme). The pick flows to the settings
 * page, which persists it.
 *
 * The dashboard is the module surface, as the web's: a dashboard home
 * (one card per enabled module widget, each the shortcut to the
 * module's page) under a bottom menu bar (one entry per installed
 * module plus Settings), one full page per module (Calendar, Home
 * Assistant, Hermes, Immich), and the settings page (the modules
 * overview and the per-module pages with their settings and the
 * per-module enable/disable toggles). Wide displays (tablets,
 * screenWidthDp >= 600) read the same pages in their wide layouts (the
 * two-pane Calendar and Hermes pages, the two-up widget grid).
 *
 * [updateManager] is the app's self-update engine (the settings "Update"
 * area - see [UpdateManager]); a test may pass its own manager (e.g. with
 * a test HTTP client), and `null` builds the production one for the
 * hosting activity.
 */
private const val WIDE_SCREEN_DP = 600

/**
 * The board's weather poll cadence (the web's WEATHER_POLL_MS): the
 * backend caches the upstream fetch for fifteen minutes, so the poll is
 * cheap server-side; the cadence only bounds how soon a condition
 * change reaches the board's effect layer.
 */
private const val WEATHER_POLL_MS = 30 * 60 * 1000L

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DashhomeRoot(updateManager: UpdateManager? = null) {
    val context = LocalContext.current
    // The self-update engine lives at the root (the activity-scoped
    // owner): the settings "Update" area reads its state and the install
    // permission flow hooks into the activity's resume, so the manager
    // outlives any single screen.
    val manager = updateManager
        ?: remember(context as ComponentActivity) {
            UpdateManager(context as ComponentActivity)
        }
    val wide = LocalConfiguration.current.screenWidthDp >= WIDE_SCREEN_DP

    // The theme (the web's useTheme): the persisted pick wins; while the
    // user has never picked one, the OS preference applies and is
    // followed live (a system change recreates the activity and
    // re-resolves this).
    var themeChoice by remember { mutableStateOf(Prefs.theme(context)) }
    val systemDark = isSystemInDarkTheme()
    val dark = effectiveTheme(themeChoice, systemDark)
    val themeName = if (dark) "dark" else "light"
    val pickTheme: (String) -> Unit = { t ->
        Prefs.setTheme(context, t)
        themeChoice = t
    }

    // The theme SET (the board's look, the web's useThemeSet): the
    // persisted pick (or the default set - the current look) selects
    // the palette; every surface renders in the one selected theme. The
    // pick persists in SharedPreferences (this surface's settings
    // persistence).
    var themeSetChoice by remember { mutableStateOf(Prefs.themeSet(context)) }
    val setId = themeSetChoice ?: DEFAULT_THEME_SET
    fun pickThemeSet(id: String) {
        // Registry ids only (the picker offers only those).
        if (!isThemeSetId(id)) return
        Prefs.setThemeSet(context, id)
        themeSetChoice = id
    }

    DashhomeTheme(dark = dark, setId = setId) {
        DashhomeShell(
            context = context,
            wide = wide,
            themeName = themeName,
            onThemePick = pickTheme,
            themeSetId = setId,
            onThemeSetPick = { id -> pickThemeSet(id) },
            updateManager = manager,
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun DashhomeShell(
    context: android.content.Context,
    wide: Boolean,
    themeName: String,
    onThemePick: (String) -> Unit,
    themeSetId: String,
    onThemeSetPick: (String) -> Unit,
    updateManager: UpdateManager,
) {
    var connected by rememberSaveable { mutableStateOf(Prefs.hasServer(context)) }
    if (!connected) {
        SetupScreen(
            onConnected = {
                DashApi.baseUrl = Prefs.base(context)
                connected = true
            },
        )
        return
    }

    // The chat thread and its send scope live at the root, not in the
    // Hermes page, so an in-flight reply lands even when the page
    // leaves composition.
    val chat = remember { ChatState() }
    val chatScope = rememberCoroutineScope()

    // The current board + integration status (adopted after every save,
    // the web's adopt-after-save): the module state, the menu bar, and
    // the pages all derive from it.
    var cfg by remember { mutableStateOf<ApiConfig?>(null) }
    var cfgErr by remember { mutableStateOf<ApiException?>(null) }
    var reloads by rememberSaveable { mutableIntStateOf(0) }
    LaunchedEffect(DashApi.baseUrl, reloads) {
        try {
            cfg = DashApi.getConfig()
            cfgErr = null
        } catch (e: ApiException) {
            cfgErr = e
        }
    }
    var configSaves by remember { mutableIntStateOf(0) }
    val adopt: (Board, Integrations) -> Unit = { board, integrations ->
        cfg = cfg?.copy(board = board, integrations = integrations)
        // A settings save may change the HA URL/token the server assembles
        // the embed URL from (without changing the integration status):
        // the HA page's embed re-fetches in place (the web's configSaves
        // re-fetch).
        configSaves++
    }

    // The dynamic weather theme: the board's current weather, polled
    // for the effect (snowing -> snow on the UI, raining -> rain;
    // everything else - and every degraded state - leaves the selected
    // theme standing). There is no error surface: the fetch is
    // failure-tolerant (a failed poll keeps the previous answer) and
    // the route itself never errors (it answers the degraded state as
    // condition "unknown"). A location save bumps [weatherRefreshes],
    // restarting the poll for an immediate fresh answer.
    var weather by remember { mutableStateOf<WeatherReport?>(null) }
    var weatherRefreshes by remember { mutableIntStateOf(0) }
    LaunchedEffect(DashApi.baseUrl, weatherRefreshes) {
        while (true) {
            try {
                weather = DashApi.getWeather()
            } catch (e: ApiException) {
                // Graceful degradation: the previous answer (or none)
                // stands; the selected static theme shows.
            }
            delay(WEATHER_POLL_MS)
        }
    }

    // The view on screen: "home", a module id, or "settings" (the views
    // are full pages, switched by the bottom menu bar - the web's
    // currentView).
    var view by rememberSaveable { mutableStateOf("home") }

    // The app's one ground paint (the web's body background-color:
    // var(--bg)): every view - the pages, the menu bar, the waiting
    // and error surfaces - composes over the theme's page ground, so
    // no surface ever renders in a different mode than the rest.
    Box(modifier = Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background)) {
        when {
            cfg == null && cfgErr == null -> {
                // The first config load: the friendly waiting surface.
                Column(
                    modifier = Modifier.fillMaxSize(),
                    verticalArrangement = Arrangement.Center,
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    LoadingRow(modifier = Modifier.testTag("dashLoading"))
                }
            }
            cfgErr != null && cfg == null -> {
                Column(
                    modifier = Modifier.fillMaxSize().padding(24.dp),
                    verticalArrangement = Arrangement.Center,
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    ErrorNote(
                        cfgErr!!,
                        modifier = Modifier.fillMaxWidth().testTag("dashError"),
                    )
                    TextButton(
                        onClick = { reloads++ },
                        colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.onTertiaryContainer),
                        modifier = Modifier.testTag("dashRetry"),
                    ) {
                        Text("Try again")
                    }
                }
            }
            else -> {
                val c = cfg!!
                val modules = remember(c.board.modules, c.board.views) {
                    Modules.normalizeModulesState(c.board.modules, c.board.views)
                }
                Box(Modifier.fillMaxSize()) {
                    ModuleShell(
                        cfg = c,
                        modules = modules,
                        view = view,
                        onViewChange = { view = it },
                        wide = wide,
                        themeName = themeName,
                        onThemePick = onThemePick,
                        themeSetId = themeSetId,
                        onThemeSetPick = onThemeSetPick,
                        updateManager = updateManager,
                        chat = chat,
                        chatScope = chatScope,
                        configSaves = configSaves,
                        onSaved = adopt,
                        weather = weather,
                        onWeatherRefresh = { weatherRefreshes++ },
                        onClearServer = {
                            Prefs.clear(context)
                            DashApi.baseUrl = ""
                            view = "home"
                            connected = false
                        },
                    )
                    // The dynamic weather theme's effect layer (the
                    // selected theme's snow/rain, worn on top of every
                    // surface): full-screen and non-interactive, so it
                    // never shifts or obscures content. No effect mounts
                    // when there is nothing to show.
                    WeatherEffectOverlay(effect = weatherEffect(weather?.condition))
                }
            }
        }
    }
}

/**
 * The module dashboard: the current view's full page under the bottom
 * menu bar (one entry for the dashboard home, one per installed module,
 * and Settings). The settings view is its own page like the module
 * pages (the web's settings view).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ModuleShell(
    cfg: ApiConfig,
    modules: ModulesState,
    view: String,
    onViewChange: (String) -> Unit,
    wide: Boolean,
    themeName: String,
    onThemePick: (String) -> Unit,
    themeSetId: String,
    onThemeSetPick: (String) -> Unit,
    updateManager: UpdateManager,
    chat: ChatState,
    chatScope: CoroutineScope,
    configSaves: Int,
    onSaved: (board: Board, integrations: Integrations) -> Unit,
    weather: WeatherReport?,
    onWeatherRefresh: () -> Unit,
    onClearServer: () -> Unit,
) {
    val title = when (view) {
        "home" -> "dashhome"
        "settings" -> "Settings"
        else -> Modules.SPECS[view]?.label ?: "dashhome"
    }
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(title) },
                actions = {
                    IconButton(
                        onClick = { onViewChange("settings") },
                        modifier = Modifier.testTag("topSettings"),
                    ) {
                        Icon(
                            imageVector = Icons.Filled.Settings,
                            contentDescription = "Settings",
                        )
                    }
                },
            )
        },
        bottomBar = {
            MenuBar(
                view = view,
                modules = modules,
                wide = wide,
                onHome = { onViewChange("home") },
                onModule = { onViewChange(it) },
                onSettings = { onViewChange("settings") },
            )
        },
    ) { padding ->
        Surface(modifier = Modifier.fillMaxSize().padding(padding)) {
            when (view) {
                "home" -> DashboardHome(
                    cfg = cfg,
                    modules = modules,
                    chat = chat,
                    wide = wide,
                    onOpenModule = { onViewChange(it) },
                )
                "settings" -> SettingsScreen(
                    onBack = { onViewChange("home") },
                    onClearServer = onClearServer,
                    theme = themeName,
                    onThemePick = onThemePick,
                    themeSetId = themeSetId,
                    onThemeSetPick = onThemeSetPick,
                    weather = weather,
                    onWeatherRefresh = onWeatherRefresh,
                    updateManager = updateManager,
                    modulesState = modules,
                    board = cfg.board,
                    integrations = cfg.integrations,
                    onSaved = onSaved,
                    onClearChat = { chat.clear() },
                )
                "calendar" -> CalendarScreen(
                    wide = wide,
                    calendarMode = cfg.board.views?.calendarMode,
                )
                "home_assistant" -> HomeAssistantPage(
                    board = cfg.board,
                    integrations = cfg.integrations,
                    refreshKey = configSaves,
                    dark = themeName == "dark",
                )
                "hermes" -> HermesScreen(
                    chat = chat,
                    chatScope = chatScope,
                    wide = wide,
                )
                "immich" -> Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(8.dp)
                        .testTag("immichPage"),
                ) {
                    ImmichDeck(
                        configured = cfg.integrations.immich,
                        settings = Modules.effectiveImmichSettings(cfg.board),
                        modifier = Modifier.fillMaxSize(),
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun BackAppBar(title: String, onBack: () -> Unit, actions: @Composable RowScope.() -> Unit = {}) {
    TopAppBar(
        title = { Text(title) },
        navigationIcon = {
            IconButton(onClick = onBack) {
                Icon(
                    imageVector = Icons.AutoMirrored.Filled.ArrowBack,
                    contentDescription = "Back",
                )
            }
        },
        actions = actions,
    )
}

@Composable
fun SectionCard(
    title: String,
    modifier: Modifier = Modifier,
    actions: @Composable () -> Unit = {},
    content: @Composable ColumnScope.() -> Unit,
) {
    MaterialTheme(
        colorScheme = MaterialTheme.colorScheme.copy(surface = MaterialTheme.colorScheme.surfaceVariant),
    ) {
        Surface(
            shape = MaterialTheme.shapes.medium,
            tonalElevation = 0.dp,
            // The web's card text: the cards' ink (the web's --ink,
            // the same value in both themes), not the muted ink the
            // surfaceVariant role carries.
            contentColor = currentCardInk(),
            // The card's default width is the full page width (the web's
            // cards are full-width): a caller's modifier, when given,
            // applies on top of that default (the fillMaxWidth that was
            // the parameter's default, now explicit - the ModifierParameter
            // lint check wants a plain Modifier default).
            modifier = Modifier.fillMaxWidth().then(modifier),
        ) {
            Column(modifier = Modifier.fillMaxSize().padding(12.dp)) {
                Row {
                    Text(
                        text = title,
                        style = MaterialTheme.typography.titleMedium,
                        // The web's card titles: the card-head tone
                        // (the web's --card-head, both themes).
                        color = currentCardHead(),
                        modifier = Modifier.weight(1f),
                    )
                    actions()
                }
                Spacer(Modifier.height(8.dp))
                content()
            }
        }
    }
}
