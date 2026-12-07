package com.jsnto.dashhome.ui.theme

import androidx.activity.ComponentActivity
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import com.jsnto.dashhome.data.Prefs
import com.jsnto.dashhome.ui.SectionCard
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The light/dark theme logic and palettes (parity with the web's
 * useTheme and the index.css palettes - the web's palette is the design
 * of record): the explicit stored choice wins, the OS preference
 * applies and is followed live until the user picks one, the choice
 * persists in client-side storage, and both themes carry the web's
 * values (the warm dark green ground with the cream cards in the dark
 * theme, the parchment ground with the ivory cards in the light one).
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class ThemeTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private val context get() = composeRule.activity

    // --- the effective theme (the web's initialTheme) -----------------------

    @Test
    fun theExplicitChoiceWinsOverTheSystemPreference() {
        assertTrue(effectiveTheme("dark", false))
        assertFalse(effectiveTheme("light", true))
    }

    @Test
    fun noStoredChoiceFollowsTheSystemPreference() {
        assertTrue(effectiveTheme(null, true))
        assertFalse(effectiveTheme(null, false))
    }

    @Test
    fun aGarbageStoredValueFallsBackToTheSystemPreference() {
        // The storage is client-side only, but anything other than the
        // two valid values is treated as "never picked".
        assertTrue(effectiveTheme("purple", true))
        assertFalse(effectiveTheme("", false))
    }

    // --- the persistence (the web's localStorage round trip) ----------------

    @Test
    fun setThemePersistsTheChoiceAndThemeReadsItBack() {
        assertNull("no theme is stored before the user picks", Prefs.theme(context))
        Prefs.setTheme(context, "dark")
        assertEquals("dark", Prefs.theme(context))
        Prefs.setTheme(context, "light")
        assertEquals("light", Prefs.theme(context))
    }

    // --- the palettes (the web's index.css values, the design of record) ---

    @Test
    fun theDarkPaletteCarriesTheWebVariables() {
        val s = dashhomeColorScheme(true)
        // The wall: the warm dark green ground with the cream text.
        assertEquals(Color(0xFF24423A), s.background)
        // The ground's dimmed text tone (the web's --text-dim): the web's
        // --text at the approved 0.7 alpha on the dark ground.
        assertEquals(Color(0xFFF0E8D2).copy(alpha = 0.7f), s.onBackground)
        // The cards: cream, with the dark ink (the web's --ink).
        assertEquals(Color(0xFFF4ECD8), s.surfaceVariant)
        assertEquals(Color(0xFF3A3222), CardInk)
        assertEquals(Color(0xFF6D5F3A), s.onSurfaceVariant)
        // The accents and state tones.
        assertEquals(Color(0xFFDFB54F), s.primary)
        assertEquals(Color(0xFF3A3222), s.onPrimary)
        assertEquals(Color(0xFF34603F), s.secondary)
        assertEquals(Color(0xFF96382D), s.error)
        // The app-side ground-context error tone (the web defines no
        // ground error tone): --err brightened to read on the dark ground.
        assertEquals(Color(0xFFFF8598), s.onErrorContainer)
        // --tile-bg (theme-invariant on the web): the off-state dot's fill.
        assertEquals(Color(0xFF2C4C41), s.surfaceContainer)
        // The plain-text caption kind label (the web's .slideshow-kind):
        // the ground accent in the dark scheme.
        assertEquals(Color(0xFFDFB54F), s.onTertiaryContainer)
        assertEquals(Color(0xFFB39A63), s.outline)
    }

    @Test
    fun theLightPaletteCarriesTheWebVariables() {
        val s = dashhomeColorScheme(false)
        // The day side: the parchment ground with the dark text.
        assertEquals(Color(0xFFE7E3CF), s.background)
        // The ground's dimmed text tone: the web's light --text-dim.
        assertEquals(Color(0xFF5F644D), s.onBackground)
        // The cards: ivory, with the same dark ink as the dark theme
        // (the web's --ink is theme-invariant).
        assertEquals(Color(0xFFFBF6E7), s.surfaceVariant)
        assertEquals(Color(0xFF3A3222), CardInk)
        assertEquals(Color(0xFF6D5F3A), s.onSurfaceVariant)
        // The accents and state tones.
        assertEquals(Color(0xFF9A7A28), s.primary)
        assertEquals(Color(0xFF3A3222), s.onPrimary)
        assertEquals(Color(0xFF32603E), s.secondary)
        assertEquals(Color(0xFF96382D), s.error)
        // The app-side ground-context error tone: the web's --err reads
        // on the parchment ground.
        assertEquals(Color(0xFF96382D), s.onErrorContainer)
        // --tile-bg (theme-invariant on the web): the off-state dot's fill.
        assertEquals(Color(0xFF2C4C41), s.surfaceContainer)
        // The plain-text caption kind label: the web's --accent-ink.
        assertEquals(Color(0xFF705421), s.onTertiaryContainer)
        assertEquals(Color(0xFFC1A96F), s.outline)
    }

    // --- the surfaces render under their theme's palette ---------------

    @Config(sdk = [35])
    @Test
    fun theSurfaceRendersUnderTheDarkPalette() {
        var rendered: ColorScheme? = null
        composeRule.setContent {
            DashhomeTheme(dark = true) {
                rendered = MaterialTheme.colorScheme
                // The app's card surface (the SectionCard the module
                // pages are built from).
                SectionCard(title = "Theme probe") { Text("card body") }
            }
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("Theme probe").assertExists()
        composeRule.onNodeWithText("card body").assertExists()
        // The scheme the surface rendered under carries the web's dark
        // ground and card values - no surface can render in a different
        // mode than the theme the user picked.
        val s = rendered!!
        assertEquals(Color(0xFF24423A), s.background)
        assertEquals(Color(0xFFF4ECD8), s.surfaceVariant)
    }

    @Config(sdk = [35])
    @Test
    fun theSurfaceRendersUnderTheLightPalette() {
        var rendered: ColorScheme? = null
        composeRule.setContent {
            DashhomeTheme(dark = false) {
                rendered = MaterialTheme.colorScheme
                SectionCard(title = "Theme probe") { Text("card body") }
            }
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithText("Theme probe").assertExists()
        composeRule.onNodeWithText("card body").assertExists()
        val s = rendered!!
        assertEquals(Color(0xFFE7E3CF), s.background)
        assertEquals(Color(0xFFFBF6E7), s.surfaceVariant)
    }

    @Test
    fun setThemeIgnoresAnythingOtherThanLightAndDark() {
        Prefs.setTheme(context, "purple")
        assertNull(Prefs.theme(context))
        Prefs.setTheme(context, "")
        assertNull(Prefs.theme(context))
    }
}
