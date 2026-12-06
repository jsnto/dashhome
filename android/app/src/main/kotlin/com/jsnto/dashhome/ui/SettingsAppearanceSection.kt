package com.jsnto.dashhome.ui

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp

/**
 * The Appearance section (the web's): the light/dark theme tabs. The
 * pick persists in SharedPreferences; until the user picks, the OS
 * preference applies and is followed live.
 */
@Composable
internal fun AppearanceSection(theme: String, onThemePick: (String) -> Unit) {
    Text(
        text = "Theme",
        style = MaterialTheme.typography.bodyLarge,
        fontWeight = FontWeight.SemiBold,
        modifier = Modifier.padding(top = 8.dp),
    )
    Text(
        text = "Follows your OS preference until you pick one here.",
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onBackground.copy(alpha = 0.7f),
    )
    Row(modifier = Modifier.padding(top = 8.dp)) {
        TabChip(
            label = "Light",
            selected = theme == "light",
            onClick = { onThemePick("light") },
            modifier = Modifier.testTag("themeTab-light"),
            unselectedColor = MaterialTheme.colorScheme.onBackground.copy(alpha = 0.7f),
        )
        TabChip(
            label = "Dark",
            selected = theme == "dark",
            onClick = { onThemePick("dark") },
            modifier = Modifier.testTag("themeTab-dark"),
            unselectedColor = MaterialTheme.colorScheme.onBackground.copy(alpha = 0.7f),
        )
    }
}
