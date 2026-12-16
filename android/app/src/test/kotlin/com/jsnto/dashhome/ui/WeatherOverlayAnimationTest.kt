package com.jsnto.dashhome.ui

import android.os.Looper
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.MutableDoubleState
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import java.lang.reflect.Proxy
import kotlin.jvm.functions.Function2
import java.util.concurrent.atomic.AtomicInteger
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * The effect overlay's animation clocks under the system's motion setting -
 * the behavior-preservation check for the weather effect layer: under
 * normal motion (animator duration scale > 0) the frame loops run and the
 * effects animate frame by frame - both effects' clocks (the snow and the
 * rain double states, hosted in one composition) are advanced per pumped
 * display frame by their exact uptime delta, from each loop's first-frame
 * baseline; under reduced motion (scale == 0) no frame loops start and
 * neither clock is ever advanced - millis stays 0 and each Canvas keeps
 * its one static frame (the web's prefers-reduced-motion, the
 * accessibility setting; the static frames' scattered particles are
 * pinned by WeatherEffectTest).
 *
 * The clocks are observed at the snapshot layer, not in pixels: under
 * Robolectric the overlays' pixels are not capturable (Compose renders
 * through the hardware renderer the JVM unit-test environment has no -
 * `captureToImage` waits on a real view redraw + window pixel copy that
 * never happens - the project's render tests assert on the view tree
 * instead). The animation clocks are the only states the frame loops
 * write, per frame (`millis = (t - baseNanos) / 1_000_000.0`), and every
 * applied state write reaches compose-runtime's snapshot apply observers -
 * so "the effects animate" is exactly "the clocks' double states are
 * written, frame by frame", and "the effects are static" is exactly
 * "the clock states are never written".
 *
 * Compose 1.7 (BOM 2024.12.01) removed the public
 * `GlobalSnapshotManager` observer API, so the apply observer is
 * registered through the runtime's own snapshot list (reflection into
 * `SnapshotKt.applyObservers` - a private `List<Function2<Set<StateObject>,
 * Snapshot, Unit>>` invoked on every applied write transaction). The test
 * fails loudly if that internal moves with a compose upgrade.
 *
 * The test clock is frozen (autoAdvance = false): frames are pumped only
 * when the test advances them, so the observation is deterministic.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class WeatherOverlayAnimationTest {

    @get:Rule
    val composeRule = createAndroidComposeRule<ComponentActivity>()

    // One count per applied write transaction (per state-write batch),
    // the distinct double states ever written (each effect owns one
    // clock state), and whether the written states include a double state
    // (the clocks are `mutableDoubleStateOf`).
    private val appliedWrites = AtomicInteger(0)
    private val writtenDoubleStates: MutableSet<Any> =
        java.util.concurrent.ConcurrentHashMap.newKeySet<Any>()

    // The snapshot apply observer: counts applied write transactions and
    // whether the written states include a double state (the clock).
    // (A dynamic proxy over kotlin.jvm.functions.Function2 - the type of
    // the runtime's apply observers - registered into the runtime's own
    // observer list below.)
    private val applyObserver: Function2<Set<*>?, Any?, Unit> =
        Proxy.newProxyInstance(
            Function2::class.java.classLoader,
            arrayOf(Function2::class.java),
        ) { proxy, method, args ->
            when (method.name) {
                "invoke" -> {
                    appliedWrites.incrementAndGet()
                    @Suppress("UNCHECKED_CAST")
                    val modified = args?.get(0) as? Set<*>
                    modified?.filterIsInstance<MutableDoubleState>()?.forEach {
                        writtenDoubleStates.add(it)
                    }
                    Unit
                }
                "toString" -> "weatherOverlayClockApplyObserver"
                "hashCode" -> System.identityHashCode(proxy)
                "equals" -> (args?.get(0) === proxy)
                else -> null
            }
        } as Function2<Set<*>?, Any?, Unit>

    // The runtime's snapshot apply-observer list (private; the public
    // observer API was removed in compose 1.7). The field is copy-on-
    // write (starts as an immutable empty list), so setUp/tearDown
    // replace the whole field value with a list carrying (or not
    // carrying) this test's observer.
    private val applyObserversField: java.lang.reflect.Field =
        Class.forName("androidx.compose.runtime.snapshots.SnapshotKt")
            .getDeclaredField("applyObservers").apply { isAccessible = true }

    private fun currentApplyObservers(): List<Any> {
        @Suppress("UNCHECKED_CAST")
        return (applyObserversField.get(null) as Collection<Any>).toList()
    }

    @Before
    fun setUp() {
        // The display clock is frozen (autoAdvance = false): frames are
        // pumped only when this test advances them, so the effect's clock
        // (the first frame's baseline, then exact ms deltas) stays
        // deterministic and the composition reaches idle.
        composeRule.mainClock.autoAdvance = false
        val withObserver = currentApplyObservers().toMutableList()
        withObserver.add(applyObserver)
        applyObserversField.set(null, withObserver)
    }

    @After
    fun tearDown() {
        val withoutObserver = currentApplyObservers().toMutableList()
        withoutObserver.remove(applyObserver)
        applyObserversField.set(null, withoutObserver)
    }

    /** The system's "reduce motion" setting (the animator duration scale). */
    private fun setAnimatorDurationScale(scale: Int) {
        Settings.Global.putInt(
            RuntimeEnvironment.getApplication().contentResolver,
            Settings.Global.ANIMATOR_DURATION_SCALE,
            scale,
        )
    }

    /** Pump one display frame and let the main looper settle (apply observers included). */
    private fun pumpFrame() {
        composeRule.mainClock.advanceTimeBy(1_000)
        shadowOf(Looper.getMainLooper()).idle()
    }

    /**
     * Hosts both effects in one composition (the test rule allows one
     * `setContent` per test): the snow and rain overlays wear on top of
     * the same surface, each with its own animation clock and test tag.
     */
    private fun renderBothEffects() {
        composeRule.setContent {
            Column {
                WeatherEffectOverlay(
                    effect = "snow",
                    modifier = Modifier.weight(1f),
                )
                WeatherEffectOverlay(
                    effect = "rain",
                    modifier = Modifier.weight(1f),
                )
            }
        }
        composeRule.waitForIdle()
        shadowOf(Looper.getMainLooper()).idle()
        appliedWrites.set(0)
        writtenDoubleStates.clear() // exclude the initial composition's writes
    }

    /** The written double-state clocks (each effect's animation clock) mapped to their current values. */
    private fun clockValues(): Map<MutableDoubleState, Double> =
        writtenDoubleStates.map {
            val clock = it as MutableDoubleState
            clock to clock.doubleValue
        }.toMap()

    @Test
    fun theEffectAnimatesFrameByFrameUnderNormalMotion() {
        setAnimatorDurationScale(1)
        renderBothEffects()

        // The first pumped frame may be the loops' baseline capture
        // (millis = 0 - a no-op write); every later frame advances each
        // clock by its uptime delta and writes it.
        pumpFrame()
        pumpFrame()
        val afterTwoFrames = appliedWrites.get()
        assertTrue(
            "the clocks must be written within the first two pumped frames (the effects animate under normal motion; applied writes so far: $afterTwoFrames)",
            afterTwoFrames >= 1,
        )
        assertEquals(
            "both effects' clocks (the snow and rain double states) must have advanced",
            2,
            writtenDoubleStates.size,
        )
        // The loops write the frame clock's own timestamps (millis is the
        // uptime delta), so the frame clock is the oracle: its current time
        // (read through the rule's mainClock) is the uptime the loops must
        // reflect. The pumped delta is measured, not assumed (advanceTimeBy
        // quantizes to the frame clock's frame delay).
        val frameTimeAfterTwoFrames = composeRule.mainClock.currentTime
        val clockValuesAfterTwoFrames = clockValues()

        // ...and the advances keep coming, frame by frame.
        pumpFrame()
        pumpFrame()
        assertTrue(
            "the clocks must keep advancing on later frames (applied writes $afterTwoFrames -> ${appliedWrites.get()})",
            appliedWrites.get() > afterTwoFrames,
        )
        // Each clock's value must have advanced by exactly the frame clock's
        // uptime advance between the snapshots (its current time is in ms):
        // a loop with a wrong time scale (a slower or faster delta divisor)
        // writes fresh values every frame, but not these.
        val frameAdvanceMillis = (composeRule.mainClock.currentTime - frameTimeAfterTwoFrames).toDouble()
        for ((clock, valueAfterFourFrames) in clockValues()) {
            val advance = valueAfterFourFrames - clockValuesAfterTwoFrames.getValue(clock)
            assertEquals(
                "each clock's value must advance by its exact uptime delta (frame clock advanced by $frameAdvanceMillis ms; this clock advanced by $advance)",
                frameAdvanceMillis,
                advance,
                0.001,
            )
        }
    }

    @Test
    fun reducedMotionKeepsTheClocksOnTheirStaticFrames() {
        setAnimatorDurationScale(0)
        renderBothEffects()

        // No frame loops under reduced motion: however far the display's
        // clock advances, neither effect's clock is ever written - millis
        // stays 0 and each Canvas keeps its one static frame.
        repeat(4) { pumpFrame() }

        assertEquals(
            "the clocks must not be written under reduced motion (one static frame per effect; applied writes: ${appliedWrites.get()})",
            0,
            appliedWrites.get(),
        )
    }
}
