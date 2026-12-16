package com.jsnto.dashhome.ui

import android.content.Context
import android.provider.Settings
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import kotlin.math.sin

/**
 * The dynamic weather theme's effect layer (the app's WeatherOverlay,
 * mirroring the web's CSS-only effect): when the board's weather is
 * snowing, snow falls on the UI (on top of whatever theme is selected);
 * when it is raining, rain does. Every surface renders in the one
 * selected theme and wears the one effect.
 *
 * Pure Canvas (bounded by design - the guardrails for the always-on
 * board):
 *   - bounded: a FIXED particle count (SNOW_PARTICLES / RAIN_PARTICLES)
 *     drawn as primitives from a deterministic seed - no allocations
 *     per frame, no per-particle views;
 *   - no layout shift / no obscuring: the overlay is the top layer of
 *     the app's root Box, full-screen and non-interactive (a Canvas
 *     takes no touches), so the effect never moves or covers content;
 *   - reduced motion honored: when the system's animator scale is 0
 *     (the accessibility "reduce motion" setting - the web's
 *     prefers-reduced-motion on Android) the effect renders a static
 *     frame; the weather is still shown, nothing moves.
 * No effect is rendered at all when there is nothing to show (the
 * selected static theme stands).
 */
internal const val SNOW_PARTICLES = 24
internal const val RAIN_PARTICLES = 18

/**
 * The effect the selected theme wears on top: "snow" when it is snowing
 * outside, "rain" when it is raining, null otherwise (clear / partly /
 * cloudy / fog / degraded / no answer - the static theme stands,
 * unobscured). Mirrors the web's weatherEffect.
 */
fun weatherEffect(condition: String?): String? =
    when (condition) {
        "snow" -> "snow"
        "rain" -> "rain"
        else -> null
    }

/**
 * The system's "reduce motion" accessibility setting (the animator
 * duration scale == 0): the effect then renders a static frame instead
 * of animating.
 */
fun reducedMotion(context: Context): Boolean =
    try {
        Settings.Global.getInt(context.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE) == 0
    } catch (_: Exception) {
        false
    }

/**
 * The effect's top layer: a full-screen Canvas above the app content
 * (non-interactive). [effect] null renders nothing (the selected
 * static theme stands).
 */
@Composable
fun WeatherEffectOverlay(effect: String?, modifier: Modifier = Modifier) {
    if (effect != "snow" && effect != "rain") return
    val context = LocalContext.current
    val static = reducedMotion(context)
    // The animation clock: milliseconds since the effect's first frame.
    // The frame timestamp is the device's uptime, so only the delta from
    // the first frame is kept - carried as a Double, the value stays
    // exact for the composition's life on the always-on board (a raw
    // uptime in a Float would quantize the particle positions).
    // Advanced per frame only when the effect animates; under reduced
    // motion it stays 0 and the Canvas renders one static frame. Remembered
    // across recompositions: the loop keeps writing the one state the Canvas
    // reads, so the clock never resets mid-effect.
    var millis by remember { mutableDoubleStateOf(0.0) }
    if (!static) {
        LaunchedEffect(effect) {
            var baseNanos = 0L
            var baselineCaptured = false
            while (true) {
                withFrameNanos { t ->
                    if (!baselineCaptured) {
                        baseNanos = t
                        baselineCaptured = true
                    }
                    millis = (t - baseNanos) / 1_000_000.0
                }
            }
        }
    }
    Canvas(
        modifier = modifier
            .fillMaxSize()
            .testTag(if (effect == "snow") "weatherOverlay-snow" else "weatherOverlay-rain"),
    ) {
        drawWeather(effect, millis, size)
    }
}

/**
 * The effect's particle [i]'s vertical position at [tMillis]: the fall
 * distance (the speed of the particle's depth band) plus a
 * deterministic per-particle phase (seeded by [i], stable across
 * frames), wrapped by the fall span. The phase keeps the reduced-motion
 * static frame (t = 0) scattered across the viewport instead of empty,
 * and no two particles of the same depth band share a y.
 */
internal fun effectParticleY(effect: String, i: Int, tMillis: Double, height: Float): Double {
    if (effect == "snow") {
        val depth = i % 3
        val speed = (12f + depth * 10f) / 100f // px per ms (bounded, slow)
        val phase = ((i * 293) % 89f) / 89f * (height + 24f)
        return (phase + tMillis * speed) % (height + 24f) - 12f
    }
    val depth = i % 2
    val speed = (220f + depth * 120f) / 100f // px per ms
    val phase = ((i * 431) % 101f) / 101f * (height + 80f)
    return (phase + tMillis * speed) % (height + 80f) - 40f
}

/** One frame of the effect (deterministic in [tMillis], ms since the first frame). */
private fun DrawScope.drawWeather(effect: String, tMillis: Double, size: Size) {
    val w = size.width
    val h = size.height
    if (effect == "snow") {
        // Snow falls slower the smaller the flake (three depth bands).
        for (i in 0 until SNOW_PARTICLES) {
            val seed = ((i * 73) % 97f) / 97f
            val depth = i % 3 // 0 far, 1 mid, 2 near
            val x = seed * w + sin(tMillis / 900f + i) * 8f
            val y = effectParticleY(effect, i, tMillis, h)
            val r = 1.6f + depth * 1.2f
            drawCircle(
                color = Color.White.copy(alpha = 0.35f + depth * 0.15f),
                radius = r,
                center = Offset(x.toFloat(), y.toFloat()),
            )
        }
    } else {
        // Rain streaks fall in two depth bands (fast, bounded).
        for (i in 0 until RAIN_PARTICLES) {
            val seed = ((i * 40503) % 997f) / 997f
            val depth = i % 2
            val x = seed * w
            val y = effectParticleY(effect, i, tMillis, h)
            drawLine(
                color = Color.White.copy(alpha = 0.25f + depth * 0.1f),
                start = Offset(x, y.toFloat()),
                end = Offset(x + 3f, (y + 14f).toFloat()),
                strokeWidth = 1.4f,
            )
        }
    }
}
