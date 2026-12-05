package com.jsnto.dashhome.ui.state

import com.jsnto.dashhome.api.HABoardTile
import com.jsnto.dashhome.api.HAEntity
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * The Home Assistant board-tile rules (board.views.ha_tiles): the id
 * shape, the list repair (invalid entries dropped, duplicates deduped),
 * the display-name fallback chain, and the next-free-id rule.
 */
class HABoardTilesTest {

    @Test
    fun `the tile id shape is ha- plus one to sixteen alphanumerics`() {
        assertTrue(isHATileId("ha-1"))
        assertTrue(isHATileId("ha-abc123"))
        assertTrue(isHATileId("ha-" + "a".repeat(16)))
        assertFalse(isHATileId("ha-"))
        assertFalse(isHATileId("ha-" + "a".repeat(17)))
        assertFalse(isHATileId("ha-UPPER"))
        assertFalse(isHATileId("light.kitchen"))
        assertFalse(isHATileId("ha-1!"))
    }

    @Test
    fun `the list repair drops invalid entries and dedupes duplicate ids`() {
        val raw = listOf(
            HABoardTile("ha-1", "light.kitchen", "Kitchen", "button"),
            HABoardTile("ha-1", "light.living", null, "visual"), // duplicate id: the first wins
            HABoardTile("nope", "light.bad", null, "button"), // bad id shape
            HABoardTile("ha-2", "  ", null, "button"), // blank entity
            HABoardTile("ha-3", "light.x", null, "garbled"), // bad kind
            HABoardTile("ha-4", "light.hall", "  ", "visual"), // blank label: the entity's own label stands in
        )
        val repaired = normalizeHATiles(raw)
        assertEquals(listOf("ha-1", "ha-4"), repaired.map { it.id })
        assertEquals("light.kitchen", repaired[0].entity)
        assertEquals("Kitchen", repaired[0].label)
        assertEquals(null, repaired[1].label)
        assertEquals("visual", repaired[1].kind)
    }

    @Test
    fun `the display label falls back to the entity label then the entity id`() {
        val tile = HABoardTile("ha-1", "light.kitchen", "  ", "button")
        assertEquals("Kitchen light", haTileLabel(tile, HAEntity(entityId = "light.kitchen", label = "Kitchen light")))
        assertEquals("light.kitchen", haTileLabel(tile, HAEntity(entityId = "light.kitchen")))
        assertEquals("Kitchen", haTileLabel(HABoardTile("ha-1", "light.kitchen", "Kitchen", "button"), null))
    }

    @Test
    fun `the human state is ON OFF only for that vocabulary`() {
        assertEquals("ON", haTileState("on"))
        assertEquals("OFF", haTileState("off"))
        assertEquals("unavailable", haTileState("unavailable"))
    }

    @Test
    fun `the next free tile id counts up past the used ones`() {
        assertEquals("ha-1", nextHATileId(emptyList()))
        assertEquals("ha-2", nextHATileId(listOf(HABoardTile("ha-1", "light.x", null, "button"))))
        assertEquals(
            "ha-4",
            nextHATileId(
                listOf(
                    HABoardTile("ha-1", "light.x", null, "button"),
                    HABoardTile("ha-3", "light.y", null, "button"),
                ),
            ),
        )
        // A non-sequential id does not fill the gap it does not hold.
        assertEquals("ha-2", nextHATileId(listOf(HABoardTile("ha-5", "light.x", null, "button"))))
    }

    @Test
    fun `the tile name is the stored label else the entity id`() {
        val tiles = listOf(HABoardTile("ha-1", "light.kitchen", "Kitchen", "button"))
        assertEquals("Kitchen", tileName("ha-1", tiles))
        assertEquals(
            "light.hall",
            tileName("ha-2", listOf(HABoardTile("ha-2", "light.hall", null, "visual"))),
        )
        // An unknown id is its own name (the caller's display fallback).
        assertEquals("ha-9", tileName("ha-9", tiles))
    }
}
