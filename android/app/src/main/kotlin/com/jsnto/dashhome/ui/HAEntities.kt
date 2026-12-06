package com.jsnto.dashhome.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import com.jsnto.dashhome.api.ApiException
import com.jsnto.dashhome.api.DashApi
import com.jsnto.dashhome.api.HAEntity
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** How often the HA module polls entity states (the web's POLL_MS: 10 s
 *  while the module's page or its dashboard-home widget is on screen). */
internal const val HA_POLL_MS = 10_000L

/** The HA entity data the module's surfaces read: the entity states
 *  (polled, never stored), the honest "not configured" flag, and the
 *  on-demand refresh (the web's useHAEntities hook). */
data class BoardHaState(
    val entities: Map<String, HAEntity>,
    val off: Boolean,
    val load: () -> Unit,
)

/**
 * The Home Assistant module's entity states, polled while [active] (the
 * web's useHAEntities: on mount, on a 10 s timer; the 503 "not
 * configured" is reported via [BoardHaState.off] rather than an error,
 * and a transient 502 keeps the last good states). A refresh the moment
 * the app regains visibility too (the web's visibilitychange reload):
 * the 10 s poll alone would leave a visual tile's state up to a full
 * tick stale after a background. The listener lives only while [active],
 * so a board without the module's surfaces on screen fetches nothing.
 *
 * [active] is the effective-view gate (the web's `haActive`): the
 * dashboard home with the module's widget on, or the module's page.
 */
@Composable
internal fun haEntitiesPoll(active: Boolean, scope: CoroutineScope): BoardHaState {
    var entities by remember { mutableStateOf<Map<String, HAEntity>>(emptyMap()) }
    var off by remember { mutableStateOf(false) }

    val load: () -> Unit = remember {
        {
            scope.launch {
                try {
                    entities = DashApi.getHAEntities().associateBy { it.entityId }
                    off = false
                } catch (e: ApiException) {
                    if (e.code == "homeassistant_not_configured") off = true
                }
            }
        }
    }
    LaunchedEffect(DashApi.baseUrl, active) {
        if (!active) return@LaunchedEffect
        load()
        while (true) {
            delay(HA_POLL_MS)
            load()
        }
    }

    // A refresh the moment the app regains visibility (the web's
    // visibilitychange reload). The listener lives only while [active].
    val lifecycleOwner = LocalLifecycleOwner.current
    if (active) {
        DisposableEffect(lifecycleOwner) {
            val observer = LifecycleEventObserver { _, event ->
                if (event == Lifecycle.Event.ON_START) load()
            }
            lifecycleOwner.lifecycle.addObserver(observer)
            onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
        }
    }
    return BoardHaState(entities, off, load)
}
