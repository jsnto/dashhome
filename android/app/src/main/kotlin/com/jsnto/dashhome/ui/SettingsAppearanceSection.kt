package com.jsnto.dashhome.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.ExposedDropdownMenuDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.jsnto.dashhome.api.ApiException
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.Integrations
import com.jsnto.dashhome.api.Board
import com.jsnto.dashhome.api.WeatherReport
import com.jsnto.dashhome.ui.theme.THEME_SETS
import com.jsnto.dashhome.ui.theme.themeSet
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

/**
 * The Appearance section (the web's, frontend/src/components/
 * SettingsAppearanceSection.tsx): the theme SET picker (the board's
 * look - the default family theme or one of the seasonal / ambient
 * sets; the registry [THEME_SETS] drives the dropdown, so a new theme
 * is a registry entry plus its palettes, not a component change), the
 * light/dark mode tabs (the OS preference applies until a mode is
 * picked; the pick persists in SharedPreferences), and the dynamic
 * weather theme's board location (persisted server-side via
 * PUT /api/config/weather - the backend resolves the current weather
 * from the keyless Open-Meteo endpoint and the answer drives the
 * snow/rain effect on every surface; a degraded source leaves the
 * selected theme standing, with no error surface here either).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AppearanceSection(
    theme: String,
    onThemePick: (String) -> Unit,
    themeSetId: String,
    onThemeSetPick: (String) -> Unit,
    // The dropdown's initial open state (default closed; see the note
    // above for why the tests drive it).
    themeSetMenuExpanded: Boolean = false,
    board: Board,
    weather: WeatherReport?,
    integrations: Integrations,
    onSaved: (board: Board, integrations: Integrations) -> Unit,
    onWeatherRefresh: () -> Unit,
    scope: CoroutineScope,
) {
    // --- the theme set (the board's look) ---------------------------------
    // [themeSetMenuExpanded] seeds the dropdown's open state. Production
    // call sites use the default (closed: the standard m3 field-tap opens
    // it). Robolectric's synthesized taps are swallowed by the readOnly
    // field's internal gesture handling (the anchor's pointer pipeline
    // never completes), so the tests render the menu open through this
    // seam to exercise the registry's options and the pick wiring.
    var setMenuOpen by remember { mutableStateOf(themeSetMenuExpanded) }
    // One root: the section's blocks are siblings of each other (the
    // theme set, the light/dark mode, the weather location) and this
    // column is what stacks them - the section is self-contained, not
    // a layout its parent happens to provide.
    Column(modifier = Modifier.fillMaxWidth()) {
        // --- the theme set (the board's look) -------------------------
        Column(modifier = Modifier.padding(top = 8.dp)) {
        Text(
            text = "Theme",
            style = MaterialTheme.typography.bodyLarge,
            fontWeight = FontWeight.SemiBold,
        )
        Text(
            text = "Every surface renders in the one selected theme. The default is the current look.",
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onBackground,
        )
        ExposedDropdownMenuBox(
            expanded = setMenuOpen,
            onExpandedChange = { setMenuOpen = it },
            modifier = Modifier
                .padding(top = 8.dp)
                .fillMaxWidth()
                .testTag("themeSetMenu"),
        ) {
            OutlinedTextField(
                value = themeSet(themeSetId).label,
                onValueChange = {},
                readOnly = true,
                label = { Text("Theme") },
                trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(expanded = setMenuOpen) },
                modifier = Modifier
                    .menuAnchor()
                    .fillMaxWidth()
                    .testTag("themeSetField"),
            )
            ExposedDropdownMenu(
                expanded = setMenuOpen,
                onDismissRequest = { setMenuOpen = false },
            ) {
                THEME_SETS.forEach { s ->
                    DropdownMenuItem(
                        text = { Text(s.label) },
                        onClick = {
                            setMenuOpen = false
                            if (s.id != themeSetId) onThemeSetPick(s.id)
                        },
                        modifier = Modifier.testTag("themeSetOption-${s.id}"),
                    )
                }
            }
        }
    }

    // --- the light/dark mode (the OS preference until a pick) -------------
    Column {
        Text(
            text = "Light / Dark",
            style = MaterialTheme.typography.bodyLarge,
            fontWeight = FontWeight.SemiBold,
            modifier = Modifier.padding(top = 16.dp),
        )
        Text(
            text = "Follows your OS preference until you pick one here.",
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onBackground,
        )
        Row(modifier = Modifier.padding(top = 8.dp)) {
            TabChip(
                label = "Light",
                selected = theme == "light",
                onClick = { onThemePick("light") },
                modifier = Modifier.testTag("themeTab-light"),
            )
            TabChip(
                label = "Dark",
                selected = theme == "dark",
                onClick = { onThemePick("dark") },
                modifier = Modifier.testTag("themeTab-dark"),
            )
        }
    }

    // --- the dynamic weather theme (the board's location) ------------------
    WeatherSection(
        board = board,
        weather = weather,
        integrations = integrations,
        onSaved = onSaved,
        onWeatherRefresh = onWeatherRefresh,
        scope = scope,
    )
    }
}

/**
 * The dynamic weather theme's settings entry: the board's latitude /
 * longitude (persisted server-side - the backend fetches the keyless
 * Open-Meteo current weather for it and the answer drives the snow /
 * rain effect on every surface), the last answer's state in plain
 * words (a degraded answer or a sky with no precipitation leaves the
 * selected static theme standing - there is never an error surface),
 * and the save (PUT /api/config/weather; the answer's board is adopted
 * and the weather answer refreshed) - or, when the board carries a
 * saved location, the clear (the same route, both coordinates null:
 * back to the environment fallback).
 */
@Composable
private fun WeatherSection(
    board: Board,
    weather: WeatherReport?,
    integrations: Integrations,
    onSaved: (board: Board, integrations: Integrations) -> Unit,
    onWeatherRefresh: () -> Unit,
    scope: CoroutineScope,
) {
    Column(modifier = Modifier.padding(top = 16.dp)) {
        Text(
            text = "Weather theme",
            style = MaterialTheme.typography.bodyLarge,
            fontWeight = FontWeight.SemiBold,
        )
        Text(
            text = weatherNote(weather),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onBackground,
        )

        var lat by remember(board.weather?.lat) {
            mutableStateOf(board.weather?.lat?.toString() ?: "")
        }
        var lon by remember(board.weather?.lon) {
            mutableStateOf(board.weather?.lon?.toString() ?: "")
        }
        var saving by remember { mutableStateOf(false) }
        var msg by remember { mutableStateOf<String?>(null) }

        Row {
            OutlinedTextField(
                value = lat,
                onValueChange = { lat = it; msg = null },
                label = { Text("Latitude") },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                singleLine = true,
                modifier = Modifier
                    .weight(1f)
                    .padding(horizontal = 4.dp)
                    .testTag("weatherLat"),
            )
            OutlinedTextField(
                value = lon,
                onValueChange = { lon = it; msg = null },
                label = { Text("Longitude") },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                singleLine = true,
                modifier = Modifier
                    .weight(1f)
                    .padding(horizontal = 4.dp)
                    .testTag("weatherLon"),
            )
            Button(
                onClick = {
                    if (saving) return@Button
                    val la = lat.trim().toDoubleOrNull()
                    val lo = lon.trim().toDoubleOrNull()
                    if (
                        la == null || lo == null ||
                        !la.isFinite() || !lo.isFinite() ||
                        la < -90.0 || la > 90.0 ||
                        lo < -180.0 || lo > 180.0
                    ) {
                        msg = "Enter the board’s latitude (−90 to 90) and longitude (−180 to 180)."
                        return@Button
                    }
                    saving = true
                    msg = null
                    scope.launch {
                        try {
                            val saved = DashApi.setWeatherLocation(la, lo)
                            onSaved(saved, integrations)
                            onWeatherRefresh()
                            lat = saved.weather?.lat?.toString() ?: lat
                            lon = saved.weather?.lon?.toString() ?: lon
                            msg = "Saved — the board’s location is now $la, $lo."
                        } catch (e: ApiException) {
                            msg = if (e.detail.isNullOrBlank()) e.code else "${e.code} — ${e.detail}"
                        } finally {
                            saving = false
                        }
                    }
                },
                enabled = !saving,
                modifier = Modifier
                    .padding(start = 4.dp)
                    .testTag("weatherSave"),
            ) {
                Text(if (saving) "Saving…" else "Save")
            }
        }
        if (board.weather != null) {
            TextButton(
                onClick = {
                    if (saving) return@TextButton
                    saving = true
                    msg = null
                    scope.launch {
                        try {
                            val saved = DashApi.setWeatherLocation(null, null)
                            onSaved(saved, integrations)
                            onWeatherRefresh()
                            lat = ""
                            lon = ""
                            msg = "Cleared — the board’s location now falls back to WEATHER_LAT / WEATHER_LON."
                        } catch (e: ApiException) {
                            msg = if (e.detail.isNullOrBlank()) e.code else "${e.code} — ${e.detail}"
                        } finally {
                            saving = false
                        }
                    }
                },
                enabled = !saving,
                modifier = Modifier
                    .padding(top = 2.dp)
                    .testTag("weatherClear"),
            ) {
                Text("Clear location")
            }
        }
        msg?.let {
            Text(
                text = it,
                style = MaterialTheme.typography.bodySmall,
                color = if (
                    it.startsWith("Saved") || it.startsWith("Cleared")
                ) MaterialTheme.colorScheme.secondary
                else MaterialTheme.colorScheme.onErrorContainer,
                modifier = Modifier
                    .padding(top = 6.dp)
                    .testTag("weatherMsg"),
            )
        }
    }
}

/**
 * The weather row's state note (the graceful-degradation story in
 * plain words): a degraded answer or a sky with no precipitation leaves
 * the selected static theme standing - there is never an error surface.
 * Mirrors the web's weatherNote.
 */
internal fun weatherNote(weather: WeatherReport?): String =
    when {
        weather == null ->
            "Snow or rain outside shows on the board, checked every 30 minutes."
        weather.status == "no_location" ->
            "No board location set — the weather effect is off until the latitude and longitude are saved."
        weather.status == "unavailable" ->
            "Weather is unavailable right now — the selected theme stands."
        weather.condition == "snow" ->
            "Snowing outside — snow is falling on the board."
        weather.condition == "rain" ->
            "Raining outside — rain is falling on the board."
        else ->
            "No weather effect right now — the selected theme stands."
    }
