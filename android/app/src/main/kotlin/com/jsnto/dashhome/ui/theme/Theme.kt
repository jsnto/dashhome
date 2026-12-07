package com.jsnto.dashhome.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

/**
 * The dashhome palettes, mirroring the web dashboard's CSS variables
 * (frontend/src/index.css) - the web's palette is the design of record.
 * The dark scheme matches the default (dark) `:root` variables and the
 * light scheme the `data-theme='light'` override.
 *
 * The web's structure: the page ground is the warm dark green (dark) or
 * the warm parchment (light); the cards are cream in BOTH themes with
 * dark ink (they are the look's anchor); the accent is bright gold on
 * the green ground and bronze on the parchment, and the web pairs the
 * accent with the ink for text on it. The app's roles map onto that:
 * `surface` carries the web's page ground (`--bg`) - the page, the app
 * bar, and the menu bar all paint from it; `surfaceVariant` carries the
 * web's card (`--bg-card`) - the app's SectionCard paints its card from
 * `surfaceVariant` and its default text from [CardInk] below.
 * `onBackground` carries the ground's dimmed text tone (the web's
 * `--text-dim`, per scheme), and `onErrorContainer` carries the app-side
 * ground-context error tone - the web defines no ground error tone; its
 * `--err` (the `error` role) is the card-context value.
 * `surfaceContainer` carries the web's theme-invariant `--tile-bg`
 * (the off-state status dot's fill, the web's `.home-status .dot`), and
 * `onTertiaryContainer` carries the plain-text caption kind-label tone
 * (the web's `.slideshow-kind`, which the app renders as plain text).
 */
private val DarkColors = darkColorScheme(
    primary = Color(0xFFDFB54F), // --accent (the bright gold on the green ground)
    onPrimary = Color(0xFF3A3222), // --ink (the web pairs accent with ink text)
    secondary = Color(0xFF34603F), // --good
    onSecondary = Color(0xFFF4ECD8), // the cream card ground on --good
    tertiary = Color(0xFF7B5C20), // --accent-ink (the bronze inside the cream cards)
    onTertiary = Color(0xFFF4ECD8),
    background = Color(0xFF24423A), // --bg (the warm dark green wall ground)
    // The ground's dimmed text tone (the web's --text-dim): the web's
    // --text at the approved 0.7 alpha on the ground.
    onBackground = Color(0xFFF0E8D2).copy(alpha = 0.7f), // --text-dim
    surface = Color(0xFF24423A), // --bg (the page/app-bar/menu-bar ground)
    onSurface = Color(0xFFF0E8D2), // --text
    surfaceVariant = Color(0xFFF4ECD8), // --bg-card (the cream cards - dark theme)
    onSurfaceVariant = Color(0xFF6D5F3A), // --ink-dim (the muted card ink)
    outline = Color(0xFFB39A63), // --border
    // --err is the web's only error tone: a card-context value.
    error = Color(0xFF96382D),
    onError = Color(0xFFF4ECD8),
    // The app-side ground-context error tone (the web defines no ground
    // error tone): --err brightened to read on the ground.
    onErrorContainer = Color(0xFFFF8598),
    // --tile-bg (theme-invariant on the web): the off-state status dot's
    // fill (the web's .home-status .dot) - its subtlety against the
    // ground is the web's deliberate design (the label carries the state).
    surfaceContainer = Color(0xFF2C4C41),
    // The plain-text caption kind label (the web's .slideshow-kind badge,
    // rendered as plain text): the ground accent - the web defines no
    // plain-text dark value for this slot.
    onTertiaryContainer = Color(0xFFDFB54F),
)

/**
 * The light palette: the web's `:root[data-theme='light']` override -
 * the day-side variant of the family (a warm parchment ground, ivory
 * cards, bronze accents; the same roles as the dark scheme).
 */
private val LightColors = lightColorScheme(
    primary = Color(0xFF9A7A28), // --accent (the bronze on the parchment)
    onPrimary = Color(0xFF3A3222), // --ink
    secondary = Color(0xFF32603E), // --good
    onSecondary = Color(0xFFFBF6E7), // the ivory card ground on --good
    tertiary = Color(0xFF705421), // --accent-ink
    onTertiary = Color(0xFFFBF6E7),
    background = Color(0xFFE7E3CF), // --bg (the warm parchment ground)
    // The ground's dimmed text tone: the web's light --text-dim.
    onBackground = Color(0xFF5F644D), // --text-dim
    surface = Color(0xFFE7E3CF), // --bg (the page/app-bar/menu-bar ground)
    onSurface = Color(0xFF37452F), // --text
    surfaceVariant = Color(0xFFFBF6E7), // --bg-card (the ivory cards - light theme)
    onSurfaceVariant = Color(0xFF6D5F3A), // --ink-dim
    outline = Color(0xFFC1A96F), // --border
    // --err is the web's only error tone: a card-context value.
    error = Color(0xFF96382D),
    onError = Color(0xFFFBF6E7),
    // The app-side ground-context error tone: the web's --err reads on
    // the parchment ground.
    onErrorContainer = Color(0xFF96382D),
    // --tile-bg (theme-invariant on the web): the off-state status dot's
    // fill (the web's .home-status .dot).
    surfaceContainer = Color(0xFF2C4C41),
    // The plain-text caption kind label (the web's .slideshow-kind badge,
    // rendered as plain text): the web's --accent-ink, the badge's own
    // text value.
    onTertiaryContainer = Color(0xFF705421),
)

/** The theme palettes by scheme (the web's two `data-theme` palettes). */
fun dashhomeColorScheme(dark: Boolean) = if (dark) DarkColors else LightColors

/**
 * The ink the web's cream cards carry (`--ink`, the same value in both
 * themes): the cards' default text (SectionCard) and the web's pair for
 * text on the accent.
 */
val CardInk = Color(0xFF3A3222)

/**
 * The web's calendar-chip text color (`index.css .chip`, fixed in both
 * themes): the dark ink the per-calendar chip colors carry.
 */
val ChipInk = Color(0xFF241D10)

/**
 * The web's card titles' tone (`index.css .card-head h2`, --card-head,
 * the same value in both themes).
 */
val CardHead = Color(0xFF7D5F22)

/**
 * The effective dark flag (the web's initialTheme): the user's explicit
 * persisted choice wins; while the user has never picked one, the OS
 * preference applies (and is followed live: a system light/dark change
 * recreates the activity, which re-resolves the theme).
 */
fun effectiveTheme(stored: String?, systemDark: Boolean): Boolean =
    when (stored) {
        "dark" -> true
        "light" -> false
        else -> systemDark
    }

@Composable
fun DashhomeTheme(
    dark: Boolean,
    content: @Composable () -> Unit,
) {
    MaterialTheme(colorScheme = dashhomeColorScheme(dark), content = content)
}
