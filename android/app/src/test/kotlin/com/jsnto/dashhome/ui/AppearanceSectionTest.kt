package com.jsnto.dashhome.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.jsnto.dashhome.data.Prefs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * The Settings -> Appearance tab (the web's theme surface, frontend/src/
 * theme.ts): it offers exactly the web's option set (`Theme =
 * 'light' | 'dark'` - no third option), marks the effective theme as
 * the selected chip, and a tab tap emits that pick in the web's values;
 * the emitted pick is what the app persists (Prefs - the web's
 * localStorage theme key), so the pick survives a relaunch. Before the
 * user picks, nothing is stored: the OS preference applies (the tab's
 * own note), matching the web's "OS preference is the default".
 */
@RunWith(RobolectricTestRunner::class)
class AppearanceSectionTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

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
        composeRule.setContent {
            AppearanceSection(
                theme = theme,
                onThemePick = { t ->
                    Prefs.setTheme(context, t)
                    theme = t
                    picked = t
                },
            )
        }
        composeRule.waitForIdle()

        // The web's option set rendered: exactly the two tabs, the
        // effective theme selected, the OS-follow default noted.
        composeRule.onNodeWithText("Light").assertIsSelected()
        composeRule.onNodeWithText("Dark").assertIsNotSelected()
        composeRule
            .onNodeWithText("Follows your OS preference until you pick one here.")
            .assertExists()

        // A tab tap moves the selection and emits the pick in the
        // web's values ("light" | "dark").
        composeRule.onNodeWithText("Dark").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("Dark").assertIsSelected()
        composeRule.onNodeWithText("Light").assertIsNotSelected()
        assertEquals("dark", picked)

        // ...and it round-trips through client-side storage, so the
        // pick wins on the next launch (the web's initialTheme()).
        assertEquals("dark", Prefs.theme(context))
    }
}
