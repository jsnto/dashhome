package com.jsnto.dashhome.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import com.jsnto.dashhome.api.ApiException
import com.jsnto.dashhome.api.Board
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.Integrations
import com.jsnto.dashhome.ui.state.normalizeHATiles
import kotlinx.coroutines.launch

/**
 * The Home Assistant module's page (the web's HAPage, the app's HA
 * surface): the board's entity tiles (button and visual, each bound to
 * one entity, states polled through the backend - never stored) and the
 * real HA dashboard embedded in a WebView at the configured url_path.
 *
 * The embed URL comes from /api/ha/embed-url (assembled server-side; the
 * token rides in it only when token_url is enabled), so the HA URL and
 * token never reach the app except through the backend. A module-settings
 * save that changes the HA connection or embed settings re-fetches the
 * URL in place ([refreshKey], the web's configSaves re-fetch).
 */
@Composable
fun HomeAssistantPage(
    board: Board,
    integrations: Integrations,
    refreshKey: Int = 0,
    dark: Boolean = false,
) {
    val scope = rememberCoroutineScope()
    val ha = haEntitiesPoll(active = true, scope = scope)
    val tiles = remember(board) { normalizeHATiles(board.views?.haTiles ?: emptyList()) }
    val haOff = ha.off || !integrations.homeAssistant

    Column(modifier = Modifier.fillMaxSize().padding(horizontal = 12.dp, vertical = 8.dp)) {
        SectionCard(
            title = "Entity tiles",
            modifier = Modifier
                .fillMaxWidth()
                .testTag("haPageTiles"),
        ) {
            Column(modifier = Modifier.fillMaxSize()) {
                when {
                    haOff -> Note(
                        text = "Home Assistant is not configured. Set the Home Assistant " +
                            "URL and token in the module's Connection settings " +
                            "(Settings → Modules → Home Assistant).",
                        // The card's muted ink (Note's default is the
                        // page-ground tone).
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(vertical = 8.dp),
                    )
                    tiles.isEmpty() -> Note(
                        text = "No Home Assistant tiles yet — add some in Settings → Modules.",
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(vertical = 8.dp),
                    )
                    else -> {
                        var tileErr by remember { mutableStateOf<ApiException?>(null) }
                        LazyVerticalGrid(
                            columns = GridCells.Fixed(2),
                            modifier = Modifier.fillMaxSize(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                            contentPadding = PaddingValues(4.dp),
                        ) {
                            items(tiles.size) { i ->
                                val tile = tiles[i]
                                HATileView(
                                    tile = tile,
                                    entity = ha.entities[tile.entity],
                                    haOff = false,
                                    onService = {
                                        scope.launch {
                                            try {
                                                DashApi.callHAService(tile.entity, "toggle")
                                                ha.load()
                                            } catch (e: ApiException) {
                                                tileErr = e
                                            }
                                        }
                                    },
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(96.dp)
                                        .testTag("haPageTile-${tile.id}"),
                                    dark = dark,
                                )
                            }
                        }
                        tileErr?.let {
                            ErrorNote(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(top = 4.dp))
                        }
                    }
                }
            }
        }
        SectionCard(
            title = "Dashboard",
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f)
                .testTag("haPageDashboard"),
        ) {
            Column(modifier = Modifier.fillMaxSize()) {
                HomeScreen(showTitle = false, refreshKey = refreshKey)
            }
        }
    }
}
