package com.jsnto.dashhome.ui

import android.content.Intent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.jsnto.dashhome.api.ApiException
import com.jsnto.dashhome.api.Board
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.HABoardTile
import com.jsnto.dashhome.api.HAEntity
import com.jsnto.dashhome.api.HADashboard
import com.jsnto.dashhome.api.HermesSettingsUpdate
import com.jsnto.dashhome.api.HomeAssistantSettingsUpdate
import com.jsnto.dashhome.api.GoogleSettingsUpdate
import com.jsnto.dashhome.api.GoogleStatus
import com.jsnto.dashhome.api.ImmichAlbum
import com.jsnto.dashhome.api.ImmichSettingsUpdate
import com.jsnto.dashhome.api.Integrations
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.ui.state.normalizeHATiles
import com.jsnto.dashhome.ui.state.nextHATileId
import com.jsnto.dashhome.ui.state.tileName
import kotlinx.coroutines.launch

/** A set/keep/clear secret field's draft: the typed value and whether it
 *  has been touched (an untouched secret sends null and keeps the stored
 *  value; a touched one sends its value - "" clears). */
private data class SecretDraft(var value: String = "", var dirty: Boolean = false)

/** One settings row: the label and description on the left, the input on
 *  the right (the web's settings-row). */
@Composable
private fun SettingRow(
    label: String,
    desc: String?,
    content: @Composable RowScope.() -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f).padding(end = 8.dp)) {
            Text(text = label, style = MaterialTheme.typography.bodyLarge)
            if (desc != null) {
                Text(
                    text = desc,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onBackground,
                )
            }
        }
        Row(content = content, verticalAlignment = Alignment.CenterVertically)
    }
}

/** The set/keep/clear secret field: the Set/Not-set pill (the board
 *  surface reports only whether a value is stored), the password input
 *  (a typed value replaces the stored one on save), and Clear (while one
 *  is stored: sends the empty string back to the environment fallback).
 */
@Composable
private fun SecretField(
    modifier: Modifier = Modifier,
    set: Boolean,
    draft: SecretDraft,
    disabled: Boolean,
    placeholder: String,
    onValue: (String) -> Unit,
    onClear: () -> Unit,
    fieldTag: String? = null,
) {
    Row(
        modifier = modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Text(
            text = if (set) "Set" else "Not set",
            style = MaterialTheme.typography.labelMedium,
            color = if (set) MaterialTheme.colorScheme.onTertiaryContainer
            else MaterialTheme.colorScheme.onBackground,
        )
        OutlinedTextField(
            value = draft.value,
            onValueChange = { onValue(it) },
            placeholder = { Text(placeholder) },
            singleLine = true,
            enabled = !disabled,
            visualTransformation = PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
            modifier = Modifier.weight(1f).then(fieldTag?.let { Modifier.testTag(it) } ?: Modifier),
        )
        if (set) {
            OutlinedButton(
                onClick = onClear,
                enabled = !disabled,
                colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.onTertiaryContainer),
            ) {
                Text("Clear")
            }
        }
    }
}

@Composable
private fun FormHeading(text: String) {
    Text(
        text = text,
        style = MaterialTheme.typography.titleSmall,
        fontWeight = FontWeight.Bold,
        modifier = Modifier.padding(top = 16.dp, bottom = 2.dp),
    )
}

@Composable
private fun FormNote(text: String) {
    Text(
        text = text,
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onBackground,
        modifier = Modifier.padding(bottom = 6.dp),
    )
}

/**
 * The Home Assistant module's settings form (the web's HAModuleConfig):
 * the connection settings (board.home_assistant - the server URL and the
 * long-lived access token, a set/keep/clear field held server-side
 * only), the entity tiles (board.views.ha_tiles - a full-list
 * replacement, each tile bound to one entity picked from the entity
 * list), and the dashboard embed (board.ha_embed - which HA dashboard
 * the module's page embeds and whether the token rides in the embed
 * URL). A save carries the answer's board (and integrations, for the
 * connection save) to the caller, which adopts it.
 */
@Composable
fun HAModuleSettings(
    board: Board,
    haConfigured: Boolean,
    busy: Boolean,
    scope: kotlinx.coroutines.CoroutineScope,
    onBoard: (Board) -> Unit,
    onIntegrations: (Board, Integrations) -> Unit,
) {
    var err by remember { mutableStateOf<ApiException?>(null) }
    var saving by remember { mutableStateOf(false) }
    var connSaving by remember { mutableStateOf(false) }
    val stored = board.homeAssistant

    // The connection settings' draft (the URL value; the token is a
    // set/keep/clear field).
    var connUrl by remember(stored) { mutableStateOf(stored?.url ?: "") }
    var connToken by remember(stored) { mutableStateOf(SecretDraft()) }
    val connDirty = connUrl.trim() != (stored?.url ?: "") || connToken.dirty

    // The entity picker's source (and the honest "not configured" note).
    var entities by remember { mutableStateOf<List<HAEntity>?>(null) }
    var haOff by remember { mutableStateOf(false) }
    LaunchedEffect(haConfigured) {
        try {
            entities = DashApi.getHAEntities()
            haOff = false
        } catch (e: ApiException) {
            if (e.code == "homeassistant_not_configured") haOff = true
        }
    }

    // The embed dashboard picker's options (metadata only; a failure
    // just leaves the freehand field usable).
    var dashboards by remember { mutableStateOf<List<HADashboard>>(emptyList()) }
    LaunchedEffect(Unit) {
        try {
            dashboards = DashApi.getHADashboards().filter { !it.requireAdmin }
        } catch (e: ApiException) {
            dashboards = emptyList()
        }
    }

    var embedPath by remember(board) { mutableStateOf(board.haEmbedUrlPath ?: "") }
    var embedToken by remember(board) { mutableStateOf(board.haEmbedTokenUrl) }
    val embedDirty =
        (board.haEmbedUrlPath ?: "") != embedPath.trim() || board.haEmbedTokenUrl != embedToken

    val tiles = remember(board) { normalizeHATiles(board.views?.haTiles ?: emptyList()) }
    var entity by remember { mutableStateOf("") }
    var kind by remember { mutableStateOf("button") }
    var label by remember { mutableStateOf("") }
    var entityMenu by remember { mutableStateOf(false) }

    // Persist the full ha_tiles list (the endpoint replaces the list).
    fun persistTiles(next: List<HABoardTile>) {
        if (busy || saving) return
        err = null
        saving = true
        scope.launch {
            try {
                onBoard(DashApi.setViews(haTiles = normalizeHATiles(next)))
                entity = ""
                label = ""
            } catch (e: ApiException) {
                err = e
            } finally {
                saving = false
            }
        }
    }

    FormHeading("Connection")
    FormNote(
        "Stored in the dashboard config file, where they override the .env values. " +
            "Changes are live on the next request. The token shows only whether a value is " +
            "stored; saving a new value replaces the stored one.",
    )
    SettingRow(
        label = "Server URL",
        desc = "Base URL of the Home Assistant server, e.g. https://ha.example.com.",
    ) {
        OutlinedTextField(
            value = connUrl,
            onValueChange = { connUrl = it },
            placeholder = { Text("https://ha.example.com") },
            singleLine = true,
            enabled = !busy && !connSaving,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            modifier = Modifier.weight(1f).testTag("haConnUrl"),
        )
    }
    SettingRow(
        label = "Access token",
        desc = "Long-lived access token (HA → Profile → Security). Entering a token " +
            "replaces the stored one, Clear removes it, leaving the field untouched keeps it.",
    ) {
        SecretField(
            set = stored?.tokenSet == true,
            draft = connToken,
            disabled = busy || connSaving,
            placeholder = "Access token",
            onValue = { connToken = SecretDraft(it, dirty = true) },
            onClear = { connToken = SecretDraft("", dirty = true) },
            modifier = Modifier.testTag("haConnToken"),
        )
    }
    Button(
        onClick = {
            if (busy || connSaving || !connDirty) return@Button
            err = null
            connSaving = true
            scope.launch {
                try {
                    val res = DashApi.setHomeAssistant(
                        HomeAssistantSettingsUpdate(
                            url = connUrl.trim(),
                            token = if (connToken.dirty) connToken.value else null,
                        ),
                    )
                    connToken = SecretDraft()
                    onIntegrations(res.board, res.integrations)
                } catch (e: ApiException) {
                    err = e
                } finally {
                    connSaving = false
                }
            }
        },
        enabled = !busy && !connSaving && connDirty,
        modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag("haSaveConn"),
    ) {
        Text(if (busy || connSaving) "Saving…" else "Save connection")
    }

    FormHeading("Entity tiles")
    FormNote(
        "A button tile fires the allowlisted action (toggle) on its entity, a visual tile " +
            "shows the entity's state. Each tile binds to exactly one entity; states are " +
            "polled, never stored.",
    )
    if (tiles.isNotEmpty()) {
        Column(modifier = Modifier.testTag("haTileList")) {
            tiles.forEach { t ->
                val name = tileName(t.id, tiles)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(Modifier.weight(1f)) {
                        Text(text = name, style = MaterialTheme.typography.bodyLarge)
                        Text(
                            text = "${t.entity} · ${t.kind}",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onBackground,
                        )
                    }
                    OutlinedButton(
                        onClick = { persistTiles(tiles.filter { it.id != t.id }) },
                        enabled = !busy && !saving,
                        colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.onTertiaryContainer),
                        modifier = Modifier.testTag("haRemove-${t.id}"),
                    ) {
                        Text("Remove")
                    }
                }
            }
        }
    }
    if (haOff || !haConfigured) {
        FormNote(
            "Home Assistant is not configured. Set the Home Assistant URL and token in the " +
                "Connection settings above to add tiles.",
        )
    } else {
        SettingRow(label = "Entity", desc = "The HA entity this tile binds to (tap Pick to choose from the entity list).") {
            OutlinedTextField(
                value = entity,
                onValueChange = { entity = it },
                placeholder = { Text("light.kitchen") },
                singleLine = true,
                enabled = !busy && !saving,
                modifier = Modifier
                    .weight(1f)
                    .testTag("haAddEntity")
                    .semantics { contentDescription = "Home Assistant entity" },
            )
            TextButton(
                onClick = { entityMenu = true },
                enabled = !busy && !saving,
                colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.onTertiaryContainer),
                modifier = Modifier.testTag("haEntityPick"),
            ) {
                Text("Pick")
            }
            DropdownMenu(
                expanded = entityMenu && !busy && !saving,
                onDismissRequest = { entityMenu = false },
            ) {
                (entities ?: emptyList())
                    .filter { it.entityId.startsWith(entity.trim(), ignoreCase = true) }
                    .take(20)
                    .forEach { e ->
                        DropdownMenuItem(
                            text = { Text(if (e.label.isNotEmpty()) e.label else e.entityId) },
                            onClick = {
                                entity = e.entityId
                                entityMenu = false
                            },
                        )
                    }
                if ((entities ?: emptyList()).isEmpty()) {
                    DropdownMenuItem(
                        text = { Text("No entities") },
                        onClick = { entityMenu = false },
                    )
                }
            }
        }
        Text("Tile kind", style = MaterialTheme.typography.bodyLarge, modifier = Modifier.padding(vertical = 4.dp))
        Row(verticalAlignment = Alignment.CenterVertically) {
            TabChip(
                label = "Button",
                selected = kind == "button",
                onClick = { kind = "button" },
                modifier = Modifier.testTag("haAddKind-button"),
            )
            TabChip(
                label = "Visual",
                selected = kind == "visual",
                onClick = { kind = "visual" },
                modifier = Modifier.testTag("haAddKind-visual"),
            )
        }
        SettingRow(label = "Label (optional)", desc = "Shown on the tile instead of the entity's own label.") {
            OutlinedTextField(
                value = label,
                onValueChange = { label = it },
                placeholder = { Text("Kitchen") },
                singleLine = true,
                enabled = !busy && !saving,
                modifier = Modifier.weight(1f).testTag("haAddLabel"),
            )
        }
        Button(
            onClick = {
                val entityId = entity.trim()
                if (entityId.isEmpty()) return@Button
                val id = nextHATileId(tiles)
                persistTiles(
                    tiles + HABoardTile(
                        id = id,
                        entity = entityId,
                        label = label.trim().ifEmpty { null },
                        kind = kind,
                    ),
                )
            },
            enabled = !busy && !saving && entity.trim().isNotEmpty(),
            modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag("haAddTile"),
        ) {
            Text(if (busy || saving) "Saving…" else "Add tile")
        }
    }

    FormHeading("Dashboard embed")
    FormNote(
        "The Home Assistant dashboard the module's page embeds. An empty path embeds HA's " +
            "default dashboard; when the token is passed in the URL, the token is added " +
            "server-side and never reaches the app.",
    )
    SettingRow(label = "Dashboard", desc = "The dashboard's url_path (tap to search the instance's dashboards).") {
        OutlinedTextField(
            value = embedPath,
            onValueChange = { embedPath = it },
            placeholder = { Text("Default dashboard") },
            singleLine = true,
            enabled = !busy && !saving && haConfigured,
            modifier = Modifier.weight(1f).testTag("haEmbedPath"),
        )
    }
    SettingRow(
        label = "Pass the token in the URL",
        desc = "Off: the embed relies on the browser's HA session. On: the embed URL carries " +
            "the long-lived token, assembled server-side.",
    ) {
        Switch(
            checked = embedToken,
            onCheckedChange = { embedToken = it },
            enabled = !busy && !saving && haConfigured,
            modifier = Modifier.testTag("haEmbedToken"),
        )
    }
    Button(
        onClick = {
            if (busy || saving || !embedDirty || !haConfigured) return@Button
            err = null
            saving = true
            scope.launch {
                try {
                    val path = embedPath.trim()
                    onBoard(DashApi.setHAAEmbed(if (path.isEmpty()) null else path, embedToken))
                } catch (e: ApiException) {
                    err = e
                } finally {
                    saving = false
                }
            }
        },
        enabled = !busy && !saving && embedDirty && haConfigured,
        modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag("haSaveEmbed"),
    ) {
        Text(if (busy || saving) "Saving…" else "Save embed settings")
    }

    err?.let { ErrorNote(it, modifier = Modifier.padding(top = 8.dp)) }
}

/**
 * The Calendar module's settings form (the web's CalendarModuleConfig):
 * the Google credentials (board.google - the credential fields, the
 * secrets set/keep/clear and held server-side only), the module's
 * Google login state (from the integration status), the page's render
 * (board.views.calendar_mode), and the calendars the module shows
 * (board.calendars - an empty list shows every calendar visible to the
 * credentials).
 */
@Composable
fun CalendarModuleSettings(
    board: Board,
    google: GoogleStatus,
    busy: Boolean,
    scope: kotlinx.coroutines.CoroutineScope,
    onBoard: (Board) -> Unit,
    onIntegrations: (Board, Integrations) -> Unit,
) {
    val context = androidx.compose.ui.platform.LocalContext.current
    var err by remember { mutableStateOf<ApiException?>(null) }
    var saving by remember { mutableStateOf(false) }
    var googleSaving by remember { mutableStateOf(false) }
    val stored = board.google

    // The credentials' draft: non-secret fields carry their stored
    // value; secret fields start empty (a typed value replaces the
    // stored one on save, an untouched one keeps it).
    var serviceAccountFile by remember(stored) { mutableStateOf(stored?.serviceAccountFile ?: "") }
    var domain by remember(stored) { mutableStateOf(stored?.domain ?: "") }
    var clientId by remember(stored) { mutableStateOf(stored?.clientId ?: "") }
    var clientSecret by remember(stored) { mutableStateOf(SecretDraft()) }
    var redirectUri by remember(stored) { mutableStateOf(stored?.redirectUri ?: "") }
    var tokenCache by remember(stored) { mutableStateOf(stored?.tokenCache ?: "") }
    var accessToken by remember(stored) { mutableStateOf(SecretDraft()) }
    var endpoint by remember(stored) { mutableStateOf(stored?.endpoint ?: "") }
    val googleDirty =
        serviceAccountFile.trim() != (stored?.serviceAccountFile ?: "") ||
            domain.trim() != (stored?.domain ?: "") ||
            clientId.trim() != (stored?.clientId ?: "") ||
            redirectUri.trim() != (stored?.redirectUri ?: "") ||
            tokenCache.trim() != (stored?.tokenCache ?: "") ||
            endpoint.trim() != (stored?.endpoint ?: "") ||
            clientSecret.dirty ||
            accessToken.dirty

    val calendars = remember(board) { board.calendars }
    var calId by remember { mutableStateOf("") }
    var calLabel by remember { mutableStateOf("") }
    val mode = if (board.views?.calendarMode == "schedule") "schedule" else "month"

    FormHeading("Google credentials")
    FormNote(
        "Stored in the dashboard config file, where they override the .env values. Changes " +
            "are live on the next request. The secrets show only whether a value is stored; " +
            "saving a new value replaces the stored one.",
    )
    // The module's Google login state and credential mode (the
    // integration status).
    SettingRow(label = "Status", desc = null) {
        Column(horizontalAlignment = Alignment.End) {
            Text(
                text = when {
                    !google.configured -> "Not configured"
                    google.loginRequired -> "Login required"
                    else -> "Configured${google.mode?.let { " · $it" } ?: ""}"
                },
                style = MaterialTheme.typography.labelMedium,
                color = if (google.configured && !google.loginRequired)
                    MaterialTheme.colorScheme.onTertiaryContainer
                else MaterialTheme.colorScheme.onBackground,
                modifier = Modifier.testTag("googleStatus"),
            )
            google.loginUrl?.let { loginUrl ->
                TextButton(
                    onClick = {
                        runCatching {
                            context.startActivity(
                                Intent(Intent.ACTION_VIEW, android.net.Uri.parse(loginUrl)),
                            )
                        }
                    },
                    enabled = google.loginRequired,
                    colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.onTertiaryContainer),
                    modifier = Modifier.testTag("googleLogin"),
                ) {
                    Text("Log in")
                }
            }
        }
    }
    SettingRow(label = "Service account file", desc = "Path to the service account JSON (service-account mode).") {
        OutlinedTextField(
            value = serviceAccountFile,
            onValueChange = { serviceAccountFile = it },
            singleLine = true,
            enabled = !busy && !googleSaving,
            modifier = Modifier.weight(1f).testTag("googleField-service_account_file"),
        )
    }
    SettingRow(label = "Domain", desc = "The Google Workspace domain (OAuth mode).") {
        OutlinedTextField(
            value = domain,
            onValueChange = { domain = it },
            singleLine = true,
            enabled = !busy && !googleSaving,
            modifier = Modifier.weight(1f).testTag("googleField-domain"),
        )
    }
    SettingRow(label = "Client ID", desc = "The OAuth client ID (OAuth mode).") {
        OutlinedTextField(
            value = clientId,
            onValueChange = { clientId = it },
            singleLine = true,
            enabled = !busy && !googleSaving,
            modifier = Modifier.weight(1f).testTag("googleField-client_id"),
        )
    }
    SettingRow(
        label = "Client secret",
        desc = "The OAuth client secret. Entering one replaces the stored value; Clear removes it.",
    ) {
        SecretField(
            set = stored?.clientSecretSet == true,
            draft = clientSecret,
            disabled = busy || googleSaving,
            placeholder = "Client secret",
            onValue = { clientSecret = SecretDraft(it, dirty = true) },
            onClear = { clientSecret = SecretDraft("", dirty = true) },
            modifier = Modifier.testTag("googleField-client_secret"),
        )
    }
    SettingRow(label = "Redirect URI", desc = "The OAuth redirect URI (OAuth mode).") {
        OutlinedTextField(
            value = redirectUri,
            onValueChange = { redirectUri = it },
            singleLine = true,
            enabled = !busy && !googleSaving,
            modifier = Modifier.weight(1f).testTag("googleField-redirect_uri"),
        )
    }
    SettingRow(label = "Token cache", desc = "The OAuth token cache path (OAuth mode).") {
        OutlinedTextField(
            value = tokenCache,
            onValueChange = { tokenCache = it },
            singleLine = true,
            enabled = !busy && !googleSaving,
            modifier = Modifier.weight(1f).testTag("googleField-token_cache"),
        )
    }
    SettingRow(
        label = "Static access token",
        desc = "A pre-issued access token (token mode). Entering one replaces the stored value; Clear removes it.",
    ) {
        SecretField(
            set = stored?.accessTokenSet == true,
            draft = accessToken,
            disabled = busy || googleSaving,
            placeholder = "Access token",
            onValue = { accessToken = SecretDraft(it, dirty = true) },
            onClear = { accessToken = SecretDraft("", dirty = true) },
            modifier = Modifier.testTag("googleField-access_token"),
        )
    }
    SettingRow(label = "Endpoint", desc = "An alternate Calendar API endpoint.") {
        OutlinedTextField(
            value = endpoint,
            onValueChange = { endpoint = it },
            singleLine = true,
            enabled = !busy && !googleSaving,
            modifier = Modifier.weight(1f).testTag("googleField-endpoint"),
        )
    }
    Button(
        onClick = {
            if (busy || googleSaving || !googleDirty) return@Button
            err = null
            googleSaving = true
            scope.launch {
                try {
                    val res = DashApi.setGoogle(
                        GoogleSettingsUpdate(
                            serviceAccountFile = serviceAccountFile.trim(),
                            domain = domain.trim(),
                            clientId = clientId.trim(),
                            clientSecret = if (clientSecret.dirty) clientSecret.value else null,
                            redirectUri = redirectUri.trim(),
                            tokenCache = tokenCache.trim(),
                            accessToken = if (accessToken.dirty) accessToken.value else null,
                            endpoint = endpoint.trim(),
                        ),
                    )
                    clientSecret = SecretDraft()
                    accessToken = SecretDraft()
                    onIntegrations(res.board, res.integrations)
                } catch (e: ApiException) {
                    err = e
                } finally {
                    googleSaving = false
                }
            }
        },
        enabled = !busy && !googleSaving && googleDirty,
        modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag("calSaveGoogle"),
    ) {
        Text(if (busy || googleSaving) "Saving…" else "Save Google credentials")
    }

    FormHeading("Page view")
    Text(
        text = "Render",
        style = MaterialTheme.typography.bodyLarge,
        modifier = Modifier.padding(vertical = 4.dp),
    )
    Row(verticalAlignment = Alignment.CenterVertically) {
        TabChip(
            label = "Month",
            selected = mode == "month",
            onClick = {
                if (busy || saving || mode == "month") return@TabChip
                err = null
                saving = true
                scope.launch {
                    try {
                        onBoard(DashApi.setViews(calendarMode = "month"))
                    } catch (e: ApiException) {
                        err = e
                    } finally {
                        saving = false
                    }
                }
            },
            modifier = Modifier.testTag("calRender-month"),
        )
        TabChip(
            label = "Schedule",
            selected = mode == "schedule",
            onClick = {
                if (busy || saving || mode == "schedule") return@TabChip
                err = null
                saving = true
                scope.launch {
                    try {
                        onBoard(DashApi.setViews(calendarMode = "schedule"))
                    } catch (e: ApiException) {
                        err = e
                    } finally {
                        saving = false
                    }
                }
            },
            modifier = Modifier.testTag("calRender-schedule"),
        )
    }
    Text(
        text = "Calendars",
        style = MaterialTheme.typography.bodyLarge,
        modifier = Modifier.padding(top = 12.dp, bottom = 2.dp),
    )
    FormNote(
        "The calendars the module shows. An empty list shows every calendar visible to the " +
            "credentials.",
    )
    Column(modifier = Modifier.testTag("calList")) {
        calendars.forEach { c ->
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(
                        text = if (c.label.isNotBlank()) c.label else c.id,
                        style = MaterialTheme.typography.bodyLarge,
                    )
                    Text(
                        text = c.id,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onBackground,
                    )
                }
                OutlinedButton(
                    onClick = {
                        if (busy || saving) return@OutlinedButton
                        err = null
                        saving = true
                        scope.launch {
                            try {
                                onBoard(DashApi.setCalendars(calendars.filter { it.id != c.id }))
                            } catch (e: ApiException) {
                                err = e
                            } finally {
                                saving = false
                            }
                        }
                    },
                    enabled = !busy && !saving,
                    colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.onTertiaryContainer),
                    modifier = Modifier.testTag("calRemove-${c.id}"),
                ) {
                    Text("Remove")
                }
            }
        }
        if (calendars.isEmpty()) {
            Text(
                text = "Every calendar visible to the credentials.",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onBackground,
            )
        }
    }
    SettingRow(label = "Calendar id", desc = "The Google calendar's id (the calendar's URL carries it).") {
        OutlinedTextField(
            value = calId,
            onValueChange = { calId = it },
            placeholder = { Text("calendar-id@group.calendar.google.com") },
            singleLine = true,
            enabled = !busy && !saving,
            modifier = Modifier.weight(1f).testTag("calAddId"),
        )
    }
    SettingRow(label = "Calendar label (optional)", desc = "Shown in the module's calendar tabs.") {
        OutlinedTextField(
            value = calLabel,
            onValueChange = { calLabel = it },
            placeholder = { Text("Work") },
            singleLine = true,
            enabled = !busy && !saving,
            modifier = Modifier.weight(1f).testTag("calAddLabel"),
        )
    }
    Button(
        onClick = {
            val id = calId.trim()
            if (id.isEmpty() || busy || saving) return@Button
            err = null
            saving = true
            scope.launch {
                try {
                    onBoard(
                        DashApi.setCalendars(calendars + com.jsnto.dashhome.api.CalendarRef(id, calLabel.trim())),
                    )
                    calId = ""
                    calLabel = ""
                } catch (e: ApiException) {
                    err = e
                } finally {
                    saving = false
                }
            }
        },
        enabled = !busy && !saving && calId.trim().isNotEmpty(),
        modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag("calAddButton"),
    ) {
        Text(if (busy || saving) "Saving…" else "Add calendar")
    }

    err?.let { ErrorNote(it, modifier = Modifier.padding(top = 8.dp)) }
}

/**
 * The Hermes module's settings form (the web's HermesModuleConfig): the
 * connection settings (board.hermes - the chat connection fields and the
 * auth value and push token as set/keep/clear fields held server-side
 * only) and the conversation's client-side clear.
 */
@Composable
fun HermesModuleSettings(
    board: Board,
    hermesChat: Boolean,
    hermesPush: Boolean,
    busy: Boolean,
    scope: kotlinx.coroutines.CoroutineScope,
    onIntegrations: (Board, Integrations) -> Unit,
    onClearConversation: (() -> Unit)? = null,
) {
    var err by remember { mutableStateOf<ApiException?>(null) }
    var saving by remember { mutableStateOf(false) }
    val stored = board.hermes

    var baseUrl by remember(stored) { mutableStateOf(stored?.baseUrl ?: "") }
    var chatPath by remember(stored) { mutableStateOf(stored?.chatPath ?: "") }
    var authHeader by remember(stored) { mutableStateOf(stored?.authHeader ?: "") }
    var authValue by remember(stored) { mutableStateOf(SecretDraft()) }
    var pushToken by remember(stored) { mutableStateOf(SecretDraft()) }
    val dirty =
        baseUrl.trim() != (stored?.baseUrl ?: "") ||
            chatPath.trim() != (stored?.chatPath ?: "") ||
            authHeader.trim() != (stored?.authHeader ?: "") ||
            authValue.dirty ||
            pushToken.dirty

    FormHeading("Connection")
    FormNote(
        "Stored in the dashboard config file, where they override the .env values. Changes " +
            "are live on the next request. The secrets show only whether a value is stored; " +
            "saving a new value replaces the stored one.",
    )
    SettingRow(label = "Chat status", desc = null) {
        Text(
            text = if (hermesChat) "Configured" else "Not configured",
            style = MaterialTheme.typography.labelMedium,
            color = if (hermesChat) MaterialTheme.colorScheme.onTertiaryContainer
            else MaterialTheme.colorScheme.onBackground,
            modifier = Modifier.testTag("hermesChatStatus"),
        )
    }
    SettingRow(label = "Base URL", desc = "The Hermes API's base URL.") {
        OutlinedTextField(
            value = baseUrl,
            onValueChange = { baseUrl = it },
            placeholder = { Text("http://hermes:9000") },
            singleLine = true,
            enabled = !busy && !saving,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            modifier = Modifier.weight(1f).testTag("hermesBaseUrl"),
        )
    }
    SettingRow(label = "Chat path", desc = "The chat endpoint's path.") {
        OutlinedTextField(
            value = chatPath,
            onValueChange = { chatPath = it },
            placeholder = { Text("/api/chat") },
            singleLine = true,
            enabled = !busy && !saving,
            modifier = Modifier.weight(1f).testTag("hermesChatPath"),
        )
    }
    SettingRow(label = "Auth header", desc = "The auth header name (blank = none).") {
        OutlinedTextField(
            value = authHeader,
            onValueChange = { authHeader = it },
            placeholder = { Text("Authorization") },
            singleLine = true,
            enabled = !busy && !saving,
            modifier = Modifier.weight(1f).testTag("hermesAuthHeader"),
        )
    }
    SettingRow(
        label = "Auth value",
        desc = "The auth header's value. Entering one replaces the stored value; Clear removes it.",
    ) {
        SecretField(
            set = stored?.authValueSet == true,
            draft = authValue,
            disabled = busy || saving,
            placeholder = "Auth value",
            onValue = { authValue = SecretDraft(it, dirty = true) },
            onClear = { authValue = SecretDraft("", dirty = true) },
            modifier = Modifier.testTag("hermesAuthValue"),
        )
    }
    SettingRow(
        label = "Push token",
        desc = "The token the push feed accepts. Entering one replaces the stored value; Clear removes it.",
    ) {
        SecretField(
            set = stored?.pushTokenSet == true,
            draft = pushToken,
            disabled = busy || saving,
            placeholder = "Push token",
            onValue = { pushToken = SecretDraft(it, dirty = true) },
            onClear = { pushToken = SecretDraft("", dirty = true) },
            modifier = Modifier.testTag("hermesPushToken"),
        )
    }
    SettingRow(label = "Push status", desc = null) {
        Text(
            text = if (hermesPush) "Configured" else "Not configured",
            style = MaterialTheme.typography.labelMedium,
            color = if (hermesPush) MaterialTheme.colorScheme.onTertiaryContainer
            else MaterialTheme.colorScheme.onBackground,
            modifier = Modifier.testTag("hermesPushStatus"),
        )
    }
    Button(
        onClick = {
            if (busy || saving || !dirty) return@Button
            err = null
            saving = true
            scope.launch {
                try {
                    val res = DashApi.setHermes(
                        HermesSettingsUpdate(
                            baseUrl = baseUrl.trim(),
                            chatPath = chatPath.trim(),
                            authHeader = authHeader.trim(),
                            authValue = if (authValue.dirty) authValue.value else null,
                            pushToken = if (pushToken.dirty) pushToken.value else null,
                        ),
                    )
                    authValue = SecretDraft()
                    pushToken = SecretDraft()
                    onIntegrations(res.board, res.integrations)
                } catch (e: ApiException) {
                    err = e
                } finally {
                    saving = false
                }
            }
        },
        enabled = !busy && !saving && dirty,
        modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag("hermesSave"),
    ) {
        Text(if (busy || saving) "Saving…" else "Save connection")
    }

    if (onClearConversation != null) {
        FormHeading("Conversation")
        Text(
            text = "Clear",
            style = MaterialTheme.typography.bodyLarge,
            modifier = Modifier.padding(vertical = 4.dp),
        )
        FormNote("Forget the chat's in-memory conversation (the backend stores none).")
        Button(
            onClick = onClearConversation,
            modifier = Modifier.fillMaxWidth().testTag("hermesClearConversation"),
        ) {
            Text("Clear conversation")
        }
    }

    err?.let { ErrorNote(it, modifier = Modifier.padding(top = 8.dp)) }
}

/**
 * The Immich module's settings form (the web's ImmichModuleConfig): the
 * connection (board.immich - the server address and the API key as a
 * set/keep/clear field held server-side only), the slideshow's source
 * (all photos and videos, or one album - the album picker lists the
 * server's albums), the interval, the shuffle, the videos mix, and the
 * media source (the server's pre-generated versions, or the originals).
 * One save persists the whole section.
 */
@Composable
fun ImmichModuleSettings(
    board: Board,
    immichConfigured: Boolean,
    busy: Boolean,
    scope: kotlinx.coroutines.CoroutineScope,
    onIntegrations: (Board, Integrations) -> Unit,
) {
    var err by remember { mutableStateOf<ApiException?>(null) }
    var saving by remember { mutableStateOf(false) }
    val stored = board.immich

    var url by remember(stored) { mutableStateOf(stored?.url ?: "") }
    var apiKey by remember(stored) { mutableStateOf(SecretDraft()) }
    var source by remember(stored) { mutableStateOf(stored?.source ?: "all") }
    var albumId by remember(stored) { mutableStateOf(stored?.albumId ?: "") }
    var mediaSource by remember(stored) { mutableStateOf(stored?.mediaSource ?: "transcoded") }
    var interval by remember(stored) {
        mutableStateOf(
            if (stored?.intervalSeconds?.let { it in 2..600 } == true) stored.intervalSeconds.toString() else "8",
        )
    }
    var shuffle by remember(stored) { mutableStateOf(stored?.shuffle != false) }
    var videos by remember(stored) { mutableStateOf(stored?.videos != false) }

    // The picker lists the SAVED server's albums (the backend resolves
    // the address from the saved settings): a typed-but-unsaved address
    // cannot be listed until it is saved.
    val savedUrl = Modules.effectiveImmichSettings(board).url
    val addressDirty = url.trim().ifEmpty { Modules.DEFAULT_IMMICH_URL } != savedUrl

    // The album picker's list (the server's albums; a failure or an
    // unconfigured module leaves the freehand field usable). The load
    // error is tracked separately (a failed fetch is not an empty
    // library) - the web's albumsErr.
    var albums by remember { mutableStateOf(emptyList<ImmichAlbum>()) }
    var albumsLoaded by remember { mutableStateOf(false) }
    var albumsErr by remember { mutableStateOf<ApiException?>(null) }
    var albumMenu by remember { mutableStateOf(false) }
    fun loadAlbums() {
        scope.launch {
            try {
                albums = DashApi.getImmichAlbums()
                albumsErr = null
            } catch (e: ApiException) {
                albumsErr = e
            } finally {
                albumsLoaded = true
            }
        }
    }
    LaunchedEffect(immichConfigured, savedUrl) {
        if (immichConfigured) loadAlbums()
    }

    val typedSeconds = interval.trim().toIntOrNull()
    val dirty =
        url.trim() != (stored?.url ?: "") ||
            apiKey.dirty ||
            source != (if (stored?.source == "album" && !stored.albumId.isNullOrBlank()) "album" else "all") ||
            (if (source == "album") albumId.trim() else "") !=
                (if (stored?.source == "album") stored?.albumId?.trim().orEmpty() else "") ||
            mediaSource != (stored?.mediaSource ?: "transcoded") ||
            typedSeconds == null ||
            typedSeconds !in 2..600 ||
            typedSeconds != (if (stored?.intervalSeconds?.let { it in 2..600 } == true) stored.intervalSeconds else 8) ||
            shuffle != (stored?.shuffle != false) ||
            videos != (stored?.videos != false)

    FormHeading("Connection")
    FormNote(
        "Stored in the dashboard config file, where they override the .env values. Changes " +
            "are live on the next request. The API key shows only whether a value is stored; " +
            "it is presented by the backend to the Immich server and never reaches the app.",
    )
    SettingRow(label = "Server address", desc = "The Immich server's base URL (blank = the home-lab default).") {
        OutlinedTextField(
            value = url,
            onValueChange = { url = it },
            placeholder = { Text("http://immich:2283") },
            singleLine = true,
            enabled = !busy && !saving,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            modifier = Modifier.weight(1f).testTag("immichUrl"),
        )
    }
    SettingRow(
        label = "API key",
        desc = "The Immich API key (optional - many home servers allow open access). " +
            "Entering one replaces the stored key; Clear removes it.",
    ) {
        SecretField(
            set = stored?.apiKeySet == true,
            draft = apiKey,
            disabled = busy || saving,
            placeholder = "API key",
            onValue = { apiKey = SecretDraft(it, dirty = true) },
            onClear = { apiKey = SecretDraft("", dirty = true) },
            fieldTag = "immichApiKey",
        )
    }

    FormHeading("Slideshow")
    Text(text = "Source", style = MaterialTheme.typography.bodyLarge, modifier = Modifier.padding(vertical = 4.dp))
    Row(verticalAlignment = Alignment.CenterVertically) {
        TabChip(
            label = "All photos and videos",
            selected = source == "all",
            onClick = { source = "all" },
            modifier = Modifier.testTag("immichSource-all"),
        )
        TabChip(
            label = "Album",
            selected = source == "album",
            onClick = { source = "album" },
            modifier = Modifier.testTag("immichSource-album"),
        )
    }
    if (source == "album") {
        SettingRow(label = "Album", desc = "The album the slideshow plays (tap to pick).") {
            OutlinedTextField(
                value = albumId,
                onValueChange = { albumId = it },
                placeholder = { Text("Album id") },
                singleLine = true,
                enabled = !busy && !saving,
                modifier = Modifier
                    .weight(1f)
                    .testTag("immichAlbum")
                    .semantics { contentDescription = "Album" },
            )
            TextButton(
                onClick = { albumMenu = true },
                enabled = !busy && !saving,
                colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.onTertiaryContainer),
                modifier = Modifier.testTag("immichAlbumPick"),
            ) {
                Text("Pick")
            }
            DropdownMenu(expanded = albumMenu, onDismissRequest = { albumMenu = false }) {
                albums.take(100).forEach { a ->
                    DropdownMenuItem(
                        text = {
                            val label = a.name?.ifEmpty { null } ?: a.id
                            Text(if (a.assetCount != null) "$label (${a.assetCount})" else label)
                        },
                        onClick = {
                            albumId = a.id
                            albumMenu = false
                        },
                    )
                }
                if (albums.isEmpty()) {
                    DropdownMenuItem(
                        text = {
                            val err = albumsErr
                            Text(
                                if (err != null) {
                                    "The album list could not be loaded (${err.code})."
                                } else if (albumsLoaded) {
                                    "No albums"
                                } else {
                                    "Loading…"
                                },
                            )
                        },
                        onClick = { albumMenu = false },
                    )
                }
            }
        }
        TextButton(
            onClick = { loadAlbums() },
            enabled = !busy && !saving && !addressDirty,
            colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.onTertiaryContainer),
            modifier = Modifier.testTag("immichRefreshAlbums"),
        ) {
            Text("Refresh albums")
        }
        val albumErr = albumsErr
        if (addressDirty) {
            Note(
                text = "Save the address first — the picker lists the saved server's albums.",
                modifier = Modifier.padding(top = 4.dp),
            )
        } else if (albumErr != null) {
            Note(
                text = "The album list could not be loaded (${albumErr.code}).",
                color = MaterialTheme.colorScheme.onErrorContainer,
                modifier = Modifier.padding(top = 4.dp),
            )
        } else if (albumsLoaded) {
            Note(
                text = "${albums.size} ${if (albums.size == 1) "album" else "albums"} on the server.",
                modifier = Modifier.padding(top = 4.dp),
            )
        }
    }
    SettingRow(label = "Interval", desc = "Seconds between photo slides (2–600).") {
        OutlinedTextField(
            value = interval,
            onValueChange = { interval = it },
            singleLine = true,
            enabled = !busy && !saving,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
            modifier = Modifier.weight(1f).testTag("immichInterval"),
        )
    }
    SettingRow(label = "Shuffle", desc = "Shuffle the slides on every load.") {
        Switch(
            checked = shuffle,
            onCheckedChange = { shuffle = it },
            enabled = !busy && !saving,
            modifier = Modifier.testTag("immichShuffle"),
        )
    }
    SettingRow(label = "Videos", desc = "Mix the library's videos into the slideshow (played to their natural end).") {
        Switch(
            checked = videos,
            onCheckedChange = { videos = it },
            enabled = !busy && !saving,
            modifier = Modifier.testTag("immichVideos"),
        )
    }
    Text(text = "Media source", style = MaterialTheme.typography.bodyLarge, modifier = Modifier.padding(vertical = 4.dp))
    Row(verticalAlignment = Alignment.CenterVertically) {
        TabChip(
            label = "Transcoded",
            selected = mediaSource == "transcoded",
            onClick = { mediaSource = "transcoded" },
            modifier = Modifier.testTag("immichMedia-transcoded"),
        )
        TabChip(
            label = "Original",
            selected = mediaSource == "original",
            onClick = { mediaSource = "original" },
            modifier = Modifier.testTag("immichMedia-original"),
        )
    }
    FormNote(
        "Transcoded: the server's pre-generated playback versions (small, fast to start). " +
            "Original: the stored originals (the backend transcodes videos on demand the " +
            "first time; the slideshow preloads them while a previous slide shows).",
    )
    Button(
        onClick = {
            if (busy || saving || !dirty) return@Button
            val n = interval.trim().toIntOrNull()
            if (n == null || n !in 2..600) {
                err = ApiException(0, "bad_interval", "Enter a whole number of seconds between 2 and 600.")
                return@Button
            }
            if (source == "album" && albumId.isBlank()) {
                err = ApiException(0, "bad_album", "Pick (or type) an album.")
                return@Button
            }
            err = null
            saving = true
            scope.launch {
                try {
                    val res = DashApi.setImmich(
                        ImmichSettingsUpdate(
                            url = url.trim(),
                            apiKey = if (apiKey.dirty) apiKey.value else null,
                            source = source,
                            albumId = if (source == "album") albumId.trim() else "",
                            mediaSource = mediaSource,
                            intervalSeconds = n,
                            shuffle = shuffle,
                            videos = videos,
                        ),
                    )
                    apiKey = SecretDraft()
                    onIntegrations(res.board, res.integrations)
                } catch (e: ApiException) {
                    err = e
                } finally {
                    saving = false
                }
            }
        },
        enabled = !busy && !saving && dirty,
        modifier = Modifier.fillMaxWidth().padding(top = 8.dp).testTag("immichSave"),
    ) {
        Text(if (busy || saving) "Saving…" else "Save Immich settings")
    }

    err?.let { ErrorNote(it, modifier = Modifier.padding(top = 8.dp)) }
}
