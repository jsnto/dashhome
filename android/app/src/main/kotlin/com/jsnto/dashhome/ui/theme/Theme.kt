package com.jsnto.dashhome.ui.theme

import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color

/**
 * The dashhome palettes, mirroring the web dashboard's CSS variables
 * (frontend/src/index.css) - the web's palette is the design of record.
 *
 * Two orthogonal dimensions, as the web:
 *  - the MODE (light/dark): `data-theme` on the web - the user's pick
 *    wins, the OS preference until then;
 *  - the SET (the board's look): `data-set` on the web - the default
 *    set IS the current look (no overrides exist for it), and each
 *    other set is the season's palette wearing the same structure.
 *
 * The web's structure for the DEFAULT set: the page ground is the warm
 * dark green (dark) or the warm parchment (light); the cards are cream
 * in BOTH themes with dark ink (they are the look's anchor); the accent
 * is bright gold on the green ground and bronze on the parchment, and
 * the web pairs the accent with the ink for text on it. The app's
 * roles map onto that: `surface` carries the web's page ground
 * (`--bg`); `surfaceVariant` carries the web's card (`--bg-card`);
 * `onBackground` carries the ground's dimmed text tone (the web's
 * `--text-dim`); `onErrorContainer` carries the app-side ground-context
 * error tone (the web's `--err` brightened for the ground);
 * `surfaceContainer` carries the web's `--tile-bg` (the off-state
 * status dot's fill); `onTertiaryContainer` carries the plain-text
 * caption kind-label tone (the web's `.slideshow-kind`).
 *
 * A non-default set keeps the SAME roles and structure and shifts: the
 * page ground to the season's deep tone (dark) / its pale tone (light),
 * the accent to the season's accent (holly red, new-year gold,
 * pumpkin, aurora green), the cards to the season's card tone, and the
 * ground text tone. The web defines each set as exactly these two
 * CSS-variable blocks (light + dark); this file mirrors them.
 *
 * Adding a new theme = a registry entry below (and in the web's
 * registry, frontend/src/theme.ts) plus its two palette blocks, here
 * and in the web's `THEME SETS` CSS section - nothing else.
 */

// --- the theme set registry (mirrors the web's THEME_SETS) -----------------

/** One theme set: a complete look the board can wear. */
data class ThemeSet(val id: String, val label: String, val blurb: String)

/**
 * The theme set registry: the default look (the current family theme,
 * unchanged) plus the seasonal sets (Christmas, Chinese New Year,
 * Halloween) and one ambient non-seasonal set (Aurora). The single
 * source of truth for the settings dropdown - the web's registry
 * (frontend/src/theme.ts) mirrors this list.
 */
val THEME_SETS: List<ThemeSet> = listOf(
    ThemeSet(
        id = "default",
        label = "Default",
        blurb = "The dashhome look: the warm wall, cream cards, gold accents.",
    ),
    ThemeSet(
        id = "christmas",
        label = "Christmas",
        blurb = "Pine ground, holly-red accents, cream cards.",
    ),
    ThemeSet(
        id = "cny",
        label = "Chinese New Year",
        blurb = "Lacquer ground, new-year gold accents, cream cards.",
    ),
    ThemeSet(
        id = "halloween",
        label = "Halloween",
        blurb = "Plum ground, pumpkin accents, bone cards.",
    ),
    ThemeSet(
        id = "aurora",
        label = "Aurora",
        blurb = "The night sky: midnight ground, aurora accents, a slow glow.",
    ),
)

/** The default set (the current look, unchanged). */
const val DEFAULT_THEME_SET = "default"

/** True when [id] names a set in the registry. */
fun isThemeSetId(id: String?): Boolean = THEME_SETS.any { it.id == id }

/** Look up one set by id (the default for anything unknown). */
fun themeSet(id: String?): ThemeSet = THEME_SETS.firstOrNull { it.id == id } ?: THEME_SETS[0]

// --- the default set's palettes (the current look; the web's :root) --------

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

// --- the seasonal / ambient sets' palettes (the web's data-set blocks) -----
//
// Each set mirrors the web's `:root[data-set='…']` (dark) and
// `:root[data-theme='light'][data-set='…']` (light) CSS blocks: the
// ground, the card, the accent, and the ground text tone shift to the
// season; the same roles as the default set.

// Christmas: pine ground, holly-red accent, cream cards.
private val ChristmasDark = darkColorScheme(
    primary = Color(0xFFD4554A), // --accent
    onPrimary = Color(0xFF3A3222), // --ink
    secondary = Color(0xFF3A6B3A), // --good
    onSecondary = Color(0xFFF6EEDA),
    tertiary = Color(0xFF8C3A2E), // --accent-ink
    onTertiary = Color(0xFFF6EEDA),
    background = Color(0xFF22382B), // --bg
    onBackground = Color(0xFFB8AB8C), // --text-dim
    surface = Color(0xFF22382B),
    onSurface = Color(0xFFF2EAD6), // --text
    surfaceVariant = Color(0xFFF6EEDA), // --bg-card
    onSurfaceVariant = Color(0xFF6D5F3A), // --ink-dim
    outline = Color(0xFFAD8A58), // --border
    error = Color(0xFF96382D), // --err
    onError = Color(0xFFF6EEDA),
    onErrorContainer = Color(0xFFFF8F80),
    surfaceContainer = Color(0xFF1F362A), // --tile-bg
    onTertiaryContainer = Color(0xFFD4554A),
)

private val ChristmasLight = lightColorScheme(
    primary = Color(0xFFA83A2C),
    onPrimary = Color(0xFF3A3222),
    secondary = Color(0xFF32603E),
    onSecondary = Color(0xFFFBF6E9),
    tertiary = Color(0xFF7C352A),
    onTertiary = Color(0xFFFBF6E9),
    background = Color(0xFFECE5D1),
    onBackground = Color(0xFF66604B),
    surface = Color(0xFFECE5D1),
    onSurface = Color(0xFF40392B),
    surfaceVariant = Color(0xFFFBF6E9), // --bg-card (the light data-set block)
    onSurfaceVariant = Color(0xFF6D5F3A),
    outline = Color(0xFFBFA06A),
    error = Color(0xFF96382D),
    onError = Color(0xFFFBF6E9),
    onErrorContainer = Color(0xFF96382D),
    surfaceContainer = Color(0xFF1F362A),
    onTertiaryContainer = Color(0xFF7C352A),
)

// Chinese New Year: lacquer ground, new-year gold accent, cream cards.
private val CnyDark = darkColorScheme(
    primary = Color(0xFFE8B34B),
    onPrimary = Color(0xFF3A3222),
    secondary = Color(0xFF4C6B3A),
    onSecondary = Color(0xFFF7EDD8),
    tertiary = Color(0xFF8A5C1D),
    onTertiary = Color(0xFFF7EDD8),
    background = Color(0xFF3A2622),
    onBackground = Color(0xFFBFA98A),
    surface = Color(0xFF3A2622),
    onSurface = Color(0xFFF4E9D4),
    surfaceVariant = Color(0xFFF7EDD8),
    onSurfaceVariant = Color(0xFF6D5F3A),
    outline = Color(0xFFB8894E),
    error = Color(0xFFA03830),
    onError = Color(0xFFF7EDD8),
    onErrorContainer = Color(0xFFFF8F7A),
    surfaceContainer = Color(0xFF452A24),
    onTertiaryContainer = Color(0xFFE8B34B),
)

private val CnyLight = lightColorScheme(
    primary = Color(0xFFA8791F),
    onPrimary = Color(0xFF3A3222),
    secondary = Color(0xFF4C6B3A),
    onSecondary = Color(0xFFFBF4E4),
    tertiary = Color(0xFF7C5417),
    onTertiary = Color(0xFFFBF4E4),
    background = Color(0xFFF0E3CD),
    onBackground = Color(0xFF6A5C46),
    surface = Color(0xFFF0E3CD),
    onSurface = Color(0xFF3F382A),
    surfaceVariant = Color(0xFFFBF4E4), // --bg-card (the light data-set block)
    onSurfaceVariant = Color(0xFF6D5F3A),
    outline = Color(0xFFC19A58),
    error = Color(0xFFA03830),
    onError = Color(0xFFFBF4E4),
    onErrorContainer = Color(0xFFA03830),
    surfaceContainer = Color(0xFF452A24),
    onTertiaryContainer = Color(0xFF7C5417),
)

// Halloween: plum ground, pumpkin accent, bone cards.
private val HalloweenDark = darkColorScheme(
    primary = Color(0xFFD9822B),
    onPrimary = Color(0xFF3A3222),
    secondary = Color(0xFF4A6B3F),
    onSecondary = Color(0xFFF2ECDC),
    tertiary = Color(0xFF8A4D14),
    onTertiary = Color(0xFFF2ECDC),
    background = Color(0xFF2B2233),
    onBackground = Color(0xFFB3A48E),
    surface = Color(0xFF2B2233),
    onSurface = Color(0xFFEFE6D8),
    surfaceVariant = Color(0xFFF2ECDC),
    onSurfaceVariant = Color(0xFF6D5F3A),
    outline = Color(0xFF9A7A58),
    error = Color(0xFFA03830),
    onError = Color(0xFFF2ECDC),
    onErrorContainer = Color(0xFFFF9484),
    surfaceContainer = Color(0xFF322639),
    onTertiaryContainer = Color(0xFFD9822B),
)

private val HalloweenLight = lightColorScheme(
    primary = Color(0xFFB05F1A),
    onPrimary = Color(0xFF3A3222),
    secondary = Color(0xFF4A6B3F),
    onSecondary = Color(0xFFFAF3E6),
    tertiary = Color(0xFF7C4410),
    onTertiary = Color(0xFFFAF3E6),
    background = Color(0xFFEBE2D2),
    onBackground = Color(0xFF645A4C),
    surface = Color(0xFFEBE2D2),
    onSurface = Color(0xFF3E3630),
    surfaceVariant = Color(0xFFFAF3E6), // --bg-card (the light data-set block)
    onSurfaceVariant = Color(0xFF6D5F3A),
    outline = Color(0xFFB89A6E),
    error = Color(0xFFA03830),
    onError = Color(0xFFFAF3E6),
    onErrorContainer = Color(0xFFA03830),
    surfaceContainer = Color(0xFF322639),
    onTertiaryContainer = Color(0xFF7C4410),
)

// Aurora: the night sky - midnight ground, aurora-green accent.
private val AuroraDark = darkColorScheme(
    primary = Color(0xFF5ECFAE),
    onPrimary = Color(0xFF2A2E38), // --ink (the aurora set cools the card ink)
    secondary = Color(0xFF3F7A5A),
    onSecondary = Color(0xFFF0F2F4),
    tertiary = Color(0xFF1E6B52),
    onTertiary = Color(0xFFF0F2F4),
    background = Color(0xFF1B2438),
    onBackground = Color(0xFF9FABC2),
    surface = Color(0xFF1B2438),
    onSurface = Color(0xFFE9EDF4),
    surfaceVariant = Color(0xFFF0F2F4),
    onSurfaceVariant = Color(0xFF555F70), // --ink-dim
    outline = Color(0xFF5C6F8F),
    error = Color(0xFFA04038),
    onError = Color(0xFFF0F2F4),
    onErrorContainer = Color(0xFFFF8F80),
    surfaceContainer = Color(0xFF22304A),
    onTertiaryContainer = Color(0xFF5ECFAE),
)

private val AuroraLight = lightColorScheme(
    primary = Color(0xFF2E7A5F),
    onPrimary = Color(0xFF2A2E38),
    secondary = Color(0xFF3F7A5A),
    onSecondary = Color(0xFFFBFAF7),
    tertiary = Color(0xFF1E5A46),
    onTertiary = Color(0xFFFBFAF7),
    background = Color(0xFFE5E9F0),
    onBackground = Color(0xFF5C6578),
    surface = Color(0xFFE5E9F0),
    onSurface = Color(0xFF2E3542),
    surfaceVariant = Color(0xFFFBFAF7),
    onSurfaceVariant = Color(0xFF555F70),
    outline = Color(0xFF8A97AD),
    error = Color(0xFFA04038),
    onError = Color(0xFFFBFAF7),
    onErrorContainer = Color(0xFFA04038),
    surfaceContainer = Color(0xFF22304A),
    onTertiaryContainer = Color(0xFF1E5A46),
)

/** The theme palettes by mode and set (the web's data-theme x data-set). */
fun dashhomeColorScheme(dark: Boolean, setId: String = DEFAULT_THEME_SET): ColorScheme =
    when (setId) {
        "christmas" -> if (dark) ChristmasDark else ChristmasLight
        "cny" -> if (dark) CnyDark else CnyLight
        "halloween" -> if (dark) HalloweenDark else HalloweenLight
        "aurora" -> if (dark) AuroraDark else AuroraLight
        else -> if (dark) DarkColors else LightColors
    }

/**
 * The ink the set's cards carry (`--ink`): the cards' default text
 * (SectionCard) and the set's pair for text on the accent. The default
 * set keeps the family's dark ink in both modes; the aurora set cools
 * it to its card ink.
 */
fun cardInk(setId: String = DEFAULT_THEME_SET): Color =
    if (setId == "aurora") Color(0xFF2A2E38) else Color(0xFF3A3222)

/**
 * The set's card titles' tone (`--card-head`): the default set's
 * family gold-brown, warmed toward the season's accent by the sets
 * that shift it (CNY's gold, Halloween's pumpkin-brown, aurora's
 * teal).
 */
fun cardHead(setId: String = DEFAULT_THEME_SET): Color =
    when (setId) {
        "cny" -> Color(0xFF8A5C1D)
        "halloween" -> Color(0xFF8A5216)
        "aurora" -> Color(0xFF2A5A50)
        else -> Color(0xFF7D5F22)
    }

/**
 * The web's calendar-chip text color (`index.css .chip`, fixed in both
 * themes and sets): the dark ink the per-calendar chip colors carry.
 */
val ChipInk = Color(0xFF241D10)

/** The current theme set id in the composition (the web's data-set). */
val LocalThemeSetId = staticCompositionLocalOf { DEFAULT_THEME_SET }

/** The card ink of the current set (the set-aware [cardInk]).
 *
 *  Lowercase (not `CardInk`): a composable that returns a value is an
 *  ordinary function by Compose's naming convention (the ComposableNaming
 *  lint check) - and these read the current set rather than building UI.
 *  (The plain `cardInk` keeps its own setId parameter, so the names do not
 *  collide.) */
@Composable
fun currentCardInk(): Color = cardInk(LocalThemeSetId.current)

/** The card-head tone of the current set (the set-aware [cardHead]). */
@Composable
fun currentCardHead(): Color = cardHead(LocalThemeSetId.current)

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
    setId: String = DEFAULT_THEME_SET,
    content: @Composable () -> Unit,
) {
    // Registry ids only (the picker offers only those; this guards any
    // future direct call and a stale persisted value).
    val set = themeSet(setId).id
    CompositionLocalProvider(LocalThemeSetId provides set) {
        MaterialTheme(colorScheme = dashhomeColorScheme(dark, set)) {
            content()
        }
    }
}
