package com.jsnto.dashhome.ui.state

import com.jsnto.dashhome.api.ApiConfig
import com.jsnto.dashhome.api.Board
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.Integrations
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.api.ModulesState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.delay

/**
 * The app's board config state, owned at the root (the web's App `cfg`):
 * the latest GET /api/config answer, adopted on every save the settings
 * screens persist (the web's onBoard/onIntegrations), so the dashboard
 * home, the module pages, and the settings always agree. The board
 * layout is never stored locally (it lives in the server's board file),
 * so this holds only the latest server answer.
 *
 * The effective module state (which modules are enabled, which widgets
 * are on) is derived here the same way the web derives it (App.tsx):
 * the board file's modules section repaired, or - on board files
 * predating the section - the first-load derivation from the legacy
 * board.
 */
class DashConfig {

    /** The latest GET /api/config answer; null while the first load runs. */
    var apiConfig by mutableStateOf<ApiConfig?>(null)

    /**
     * How many times a module's settings saved: the server assembles the
     * HA embed URL from the saved HA URL/token, so the HA page re-fetches
     * it on every settings save (the booleans in the integration status
     * may not change, and the secrets never reach the client).
     */
    var configSaves by mutableIntStateOf(0)

    /** The latest saved board (null while the first load runs). */
    val board: com.jsnto.dashhome.api.Board? get() = apiConfig?.board

    /** The integration status (null while the first load runs). */
    val integrations: Integrations? get() = apiConfig?.integrations

    /**
     * The effective module state: the board file's modules section
     * (opaque to the backend) repaired, or - on board files predating
     * the section - derived from the legacy board (every module
     * installed, each widget following what the legacy board was
     * showing).
     */
    val modules: ModulesState
        get() {
            val b = apiConfig?.board ?: return Modules.normalizeModulesState(null, null)
            return Modules.normalizeModulesState(b.modules, b.views)
        }

    /**
     * Adopt the first GET /api/config load (the root load loop keeps
     * retrying while the server is unreachable - the web loads the
     * config on mount and retries while it is missing). The first
     * answer wins: a late duplicate load never replaces a board the
     * writes below have already adopted on top.
     */
    fun load(config: ApiConfig) {
        if (apiConfig == null) apiConfig = config
    }

    /** Drop the adopted config (the app was pointed at a different
     *  server): the next load loop re-fetches from the new one. */
    fun reset() {
        apiConfig = null
        configSaves = 0
    }

    /** Adopt the board a write just persisted server-side (the web's
     *  onBoard). A write before the first load lands is dropped, like
     *  the web's `c ? ... : c` guard. */
    fun adoptBoard(board: Board) {
        apiConfig = apiConfig?.copy(board = board)
    }

    /** Adopt the integration status a module-settings save just changed
     *  (the web's onIntegrations), and count the save (the HA page
     *  re-fetches its embed URL for it). */
    fun adoptIntegrations(integrations: Integrations) {
        apiConfig = apiConfig?.copy(integrations = integrations)
        configSaves++
    }

    /** A module-settings save answer (the saved board and the
     *  integration status): adopt both. */
    fun adoptSave(board: Board, integrations: Integrations) {
        adoptBoard(board)
        adoptIntegrations(integrations)
    }
}

/**
 * The board's GET /api/config load loop, owned at the root: retry every
 * five seconds while the server is unreachable (the web loads the
 * config on mount and retries while it is missing); the root's
 * LaunchedEffect (keyed on the server base, so a server switch drops
 * the previous answer and re-fetches) runs this on its scope.
 */
suspend fun DashConfig.loadLoop() {
    while (apiConfig == null) {
        try {
            load(DashApi.getConfig())
        } catch (e: com.jsnto.dashhome.api.ApiException) {
            delay(5_000)
        }
    }
}
