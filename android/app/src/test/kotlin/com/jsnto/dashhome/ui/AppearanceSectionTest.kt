package com.jsnto.dashhome.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.jsnto.dashhome.api.Board
import com.jsnto.dashhome.api.GoogleStatus
import com.jsnto.dashhome.api.Integrations
import com.jsnto.dashhome.data.Prefs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The Settings -> Appearance tab's light/dark theme surface (the web's
 * frontend/src/theme.ts): it offers exactly the web's option set
 * (`Theme = 'light' | 'dark'` - no third option), marks the effective
 * theme as the selected chip, and a tab tap emits that pick in the
 * web's values; the emitted pick is what the app persists (Prefs - the
 * web's localStorage theme key), so the pick survives a relaunch.
 * Before the user picks, nothing is stored: the OS preference applies
 * (the tab's own note), matching the web's "OS preference is the
 * default".
 */
@RunWith(RobolectricTestRunner::class)
class AppearanceSectionTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private fun renderSection(themeProvider: () -> String, onThemePick: (String) -> Unit) {
        composeRule.setContent {
            AppearanceSection(
                // The provider is read on every recomposition, so a
                // pick re-renders the surface under the new pick (the
                // app's DashhomeApp wiring passes its state the same
                // way).
                theme = themeProvider(),
                onThemePick = onThemePick,
                themeSetId = "default",
                onThemeSetPick = {},
                board = Board(),
                weather = null,
                integrations = Integrations(homeAssistant = false, google = GoogleStatus(configured = false), hermesChat = false, hermesPush = false, immich = false),
                onSaved = { _, _ -> },
                onWeatherRefresh = {},
                scope = androidx.compose.runtime.rememberCoroutineScope(),
            )
        }
    }

    @Config(sdk = [35])
    @Test
    fun theAppearanceTabOffersTheWebOptionSetAndPersistsThePick() {
        val context = composeRule.activity
        // The web's default state: no stored pick until the user picks.
        assertNull(Prefs.theme(context))

        // The app's pick wiring (DashhomeApp.pickTheme): persist the
        // pick and re-render the surface under it.
        var theme by mutableStateOf("light")
        var picked: String? = null
        renderSection(
            themeProvider = { theme },
            onThemePick = { t ->
                Prefs.setTheme(context, t)
                theme = t
                picked = t
            },
        )
        composeRule.waitForIdle()

        // The web's option set rendered: exactly the two tabs, the
        // effective theme selected, the OS-follow default noted. (The
        // tabs are addressed by tag: the "Light / Dark" header text
        // would also match a substring text query.)
        composeRule.onNodeWithTag("themeTab-light").assertIsSelected()
        composeRule.onNodeWithTag("themeTab-dark").assertIsNotSelected()
        composeRule
            .onNodeWithText("Follows your OS preference until you pick one here.")
            .assertExists()

        // A tab tap moves the selection and emits the pick in the
        // web's values ("light" | "dark").
        composeRule.onNodeWithTag("themeTab-dark").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("themeTab-dark").assertIsSelected()
        composeRule.onNodeWithTag("themeTab-light").assertIsNotSelected()
        assertEquals("dark", picked)

        // ...and it round-trips through client-side storage, so the
        // pick wins on the next launch (the web's initialTheme()).
        assertEquals("dark", Prefs.theme(context))
    }
}

/**
 * The Settings -> Appearance tab's THEME SET surface (the web's
 * frontend/src/theme.ts registry): the dropdown offers exactly the
 * registry's sets (Default - the current look, unchanged - Christmas,
 * Chinese New Year, Halloween, and the ambient Aurora), and a pick
 * emits the registry id, which the app persists in SharedPreferences
 * (the web's localStorage['dashhome-theme-set']) so it survives a
 * relaunch; out-of-registry values never persist (the web's
 * storeThemeSet validates the same way).
 */
@RunWith(RobolectricTestRunner::class)
class AppearanceThemeSetTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    @Config(sdk = [35])
    @Test
    fun theThemeSetDropdownOffersTheRegistryAndPersistsThePick() {
        val context = composeRule.activity
        assertNull(Prefs.themeSet(context))

        var setId by mutableStateOf("default")
        composeRule.setContent {
            AppearanceSection(
                theme = "dark",
                onThemePick = {},
                themeSetId = setId,
                onThemeSetPick = { id ->
                    Prefs.setThemeSet(context, id)
                    setId = id
                },
                // The menu's initial open state (the production call
                // sites use the default, closed; under Robolectric the
                // readOnly field's internal gesture handling swallows
                // the synthetic tap that would otherwise open it - the
                // seam keeps the dropdown's coverage deterministic).
                themeSetMenuExpanded = true,
                board = Board(),
                weather = null,
                integrations = Integrations(homeAssistant = false, google = GoogleStatus(configured = false), hermesChat = false, hermesPush = false, immich = false),
                onSaved = { _, _ -> },
                onWeatherRefresh = {},
                scope = androidx.compose.runtime.rememberCoroutineScope(),
            )
        }
        composeRule.waitForIdle()

        // The default set stands by default (the current look): the
        // field shows the default set's label, and the open menu offers
        // the registry's sets - one item per registry entry (a new
        // theme is a registry entry; nothing changes here or in the
        // component).
        composeRule.onNodeWithTag("themeSetField").assert(
            androidx.compose.ui.test.SemanticsMatcher.expectValue(
                androidx.compose.ui.semantics.SemanticsProperties.EditableText,
                androidx.compose.ui.text.AnnotatedString("Default"),
            ),
        )
        for (id in listOf("default", "christmas", "cny", "halloween", "aurora")) {
            composeRule.onNodeWithTag("themeSetOption-$id").assertExists()
        }

        // A pick emits the registry id, moves the field to the set's
        // label, and persists the pick (the web's storeThemeSet).
        composeRule.onNodeWithTag("themeSetOption-aurora").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("Aurora").assertExists()
        assertEquals("aurora", Prefs.themeSet(context))
        // ...and the menu closes on the pick.
        val menuClosed = try {
            composeRule.onNodeWithTag("themeSetOption-aurora").fetchSemanticsNode()
            false
        } catch (e: AssertionError) {
            true
        }
        assertTrue(menuClosed)

        // Out-of-registry values never persist (the registry guard -
        // the web's storeThemeSet the same way): the last valid pick
        // stands until a valid one replaces it.
        Prefs.setThemeSet(context, "nope")
        assertEquals("aurora", Prefs.themeSet(context))
        Prefs.setThemeSet(context, "cny")
        assertEquals("cny", Prefs.themeSet(context))
    }
}
