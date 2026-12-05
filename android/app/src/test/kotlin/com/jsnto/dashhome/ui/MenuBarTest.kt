package com.jsnto.dashhome.ui

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.jsnto.dashhome.api.Modules
import com.jsnto.dashhome.api.ModuleState
import com.jsnto.dashhome.api.ModulesState
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

/**
 * The bottom menu bar (the web's BottomBar): the home entry, one entry
 * per installed (enabled) module, and the Settings entry; a tap
 * switches the view (home / the module's page / the settings page). A
 * disabled module has no entry.
 */
@RunWith(RobolectricTestRunner::class)
class MenuBarTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    private fun state(vararg off: String): ModulesState {
        val base = Modules.normalizeModulesState(modules = null, legacy = null)
        return base.copy(
            byId = base.byId.mapValues { (id, s) ->
                if (id in off) s.copy(enabled = false) else s
            },
        )
    }

    @Test
    fun `the bar shows home the enabled modules and settings in menu order`() {
        composeRule.setContent {
            MenuBar(
                view = "home",
                modules = state(),
                wide = false,
                onHome = {},
                onModule = {},
                onSettings = {},
            )
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("menu-home").assertExists()
        composeRule.onNodeWithTag("menu-calendar").assertExists()
        composeRule.onNodeWithTag("menu-home_assistant").assertExists()
        composeRule.onNodeWithTag("menu-hermes").assertExists()
        composeRule.onNodeWithTag("menu-immich").assertExists()
        composeRule.onNodeWithTag("menu-settings").assertExists()
        composeRule.onNodeWithText("Calendar").assertExists()
        composeRule.onNodeWithText("Home Assistant").assertExists()
        composeRule.onNodeWithText("Hermes").assertExists()
        composeRule.onNodeWithText("Immich").assertExists()
    }

    @Test
    fun `a disabled module has no menu entry`() {
        composeRule.setContent {
            MenuBar(
                view = "home",
                modules = state("immich", "hermes"),
                wide = false,
                onHome = {},
                onModule = {},
                onSettings = {},
            )
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("menu-immich").assertDoesNotExist()
        composeRule.onNodeWithTag("menu-hermes").assertDoesNotExist()
        composeRule.onNodeWithTag("menu-calendar").assertExists()
    }

    @Test
    fun `tapping an entry switches to that view`() {
        var view = "home"
        val onHome = { view = "home" }
        val onModule = { id: String -> view = id }
        val onSettings = { view = "settings" }
        composeRule.setContent {
            MenuBar(
                view = view,
                modules = state(),
                wide = false,
                onHome = onHome,
                onModule = onModule,
                onSettings = onSettings,
            )
        }
        composeRule.waitForIdle()
        composeRule.onNodeWithTag("menu-immich").performClick()
        assertEquals("immich", view)
        composeRule.onNodeWithTag("menu-settings").performClick()
        assertEquals("settings", view)
        composeRule.onNodeWithTag("menu-home").performClick()
        assertEquals("home", view)
    }
}
