package com.jsnto.dashhome.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.background
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CalendarMonth
import androidx.compose.material.icons.filled.Home
import androidx.compose.material.icons.filled.Lightbulb
import androidx.compose.material.icons.filled.Photo
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.SmartToy
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.api.ModulesState

/** The menu-bar icons (the web's BottomBar ICONS, Material vectors). */
private fun menuIcon(id: String): ImageVector = when (id) {
    "home" -> Icons.Filled.Home
    "calendar" -> Icons.Filled.CalendarMonth
    "home_assistant" -> Icons.Filled.Lightbulb
    "hermes" -> Icons.Filled.SmartToy
    "immich" -> Icons.Filled.Photo
    "settings" -> Icons.Filled.Settings
    else -> Icons.Filled.Home
}

/**
 * The bottom menu bar, as the web dashboard's: one entry for the
 * dashboard home, one per installed (enabled) module - tapping an entry
 * switches the view to that module's page - and the Settings entry (the
 * settings page, its own view like the module pages). Each entry carries
 * the module's icon, its display name, and its short hint (the hint is
 * the wide display's sub-label; phones carry icon + name only). It is
 * the app's only view navigation (the views are full pages, not board
 * tiles).
 *
 * [view] is the view on screen: "home", a module id, or "settings".
 */
@Composable
fun MenuBar(
    view: String,
    modules: ModulesState,
    wide: Boolean,
    onHome: () -> Unit,
    onModule: (String) -> Unit,
    onSettings: () -> Unit,
) {
    Surface(
        tonalElevation = 2.dp,
        color = MaterialTheme.colorScheme.surface,
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            HorizontalDivider(thickness = 1.dp, color = MaterialTheme.colorScheme.surfaceVariant)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 8.dp, vertical = 4.dp),
                horizontalArrangement = Arrangement.SpaceEvenly,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                MenuBarEntry(
                    id = "home",
                    label = "Home",
                    sub = Modules.SUB_LABELS["home"],
                    icon = menuIcon("home"),
                    active = view == "home",
                    wide = wide,
                    onClick = onHome,
                )
                Modules.enabledModules(modules).forEach { m ->
                    MenuBarEntry(
                        id = m.id,
                        label = m.label,
                        sub = Modules.SUB_LABELS[m.id],
                        icon = menuIcon(m.id),
                        active = view == m.id,
                        wide = wide,
                        onClick = { onModule(m.id) },
                    )
                }
                MenuBarEntry(
                    id = "settings",
                    label = "Settings",
                    sub = Modules.SUB_LABELS["settings"],
                    icon = menuIcon("settings"),
                    active = view == "settings",
                    wide = wide,
                    onClick = onSettings,
                )
            }
            Spacer(Modifier.height(2.dp))
        }
    }
}

@Composable
private fun MenuBarEntry(
    id: String,
    label: String,
    sub: String?,
    icon: ImageVector,
    active: Boolean,
    wide: Boolean,
    onClick: () -> Unit,
) {
    Column(
        modifier = Modifier
            .semantics(mergeDescendants = true) {
                this[SemanticsProperties.Selected] = active
                contentDescription = label
            }
            .testTag("menu-$id")
            .background(Color.Transparent, shape = RoundedCornerShape(8.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Icon(
            imageVector = icon,
            contentDescription = null,
            // The entries sit on the menu bar's ground paint (the web's
            // bottombar rides the page ground): the ground's own text
            // tone dimmed.
            tint = if (active) MaterialTheme.colorScheme.primary
            else MaterialTheme.colorScheme.onBackground.copy(alpha = 0.7f),
            modifier = Modifier.size(22.dp),
        )
        Spacer(Modifier.height(2.dp))
        Text(
            text = label,
            style = MaterialTheme.typography.labelMedium,
            fontWeight = if (active) FontWeight.Bold else FontWeight.Normal,
            color = if (active) MaterialTheme.colorScheme.primary
            else MaterialTheme.colorScheme.onBackground.copy(alpha = 0.7f),
            maxLines = 1,
        )
        if (wide && sub != null) {
            Text(
                text = sub,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onBackground.copy(alpha = 0.7f),
                maxLines = 1,
            )
        }
    }
}
