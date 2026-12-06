package com.jsnto.dashhome.ui.state

import com.jsnto.dashhome.api.HABoardTile
import com.jsnto.dashhome.api.HAEntity
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * The Home Assistant board-tile rules (board.views.ha_tiles): the id
 * shape, the list repair (invalid entries dropped, duplicates deduped),
 * the display-name fallback chain, and the next-free-id rule. The
 * repair and next-free-id groups read the shared golden vectors
 * (frontend/test-fixtures/board-layout/ha-tiles.json, on the unit-test
 * classpath - the same file the Go suite asserts against).
 */
class HABoardTilesTest {

    private fun fixture(name: String): String =
        javaClass.classLoader.getResourceAsStream("board-layout/$name")
            ?.bufferedReader()?.readText()
            ?: error("missing fixture board-layout/$name")

    /** A fixture tile (label and kind optional: a missing kind is the
     *  parse-level drop, the same empty kind the server sees). */
    private fun tile(o: JSONObject): HABoardTile =
        HABoardTile(
            id = o.optString("id", ""),
            entity = o.optString("entity", ""),
            label = o.opt("label") as? String,
            kind = o.optString("kind", ""),
        )

    private fun tiles(a: JSONArray): List<HABoardTile> =
        (0 until a.length()).map { tile(a.getJSONObject(it)) }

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
    fun `the list repair follows the shared vectors`() {
        val vectors = JSONObject(fixture("ha-tiles.json")).getJSONArray("normalize")
        for (i in 0 until vectors.length()) {
            val v = vectors.getJSONObject(i)
            assertEquals(
                v.getString("name"),
                tiles(v.getJSONArray("expected")),
                normalizeHATiles(tiles(v.getJSONArray("input"))),
            )
        }
    }

    @Test
    fun `a whitespace-only entity is kept like the server's repair (only the empty entity is rejected)`() {
        assertEquals(
            listOf(HABoardTile("ha-1", "  ", null, "button")),
            normalizeHATiles(listOf(HABoardTile("ha-1", "  ", null, "button"))),
        )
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
    fun `the next free tile id follows the shared vectors`() {
        val vectors = JSONObject(fixture("ha-tiles.json")).getJSONArray("next_id")
        for (i in 0 until vectors.length()) {
            val v = vectors.getJSONObject(i)
            assertEquals(
                v.getString("name"),
                v.getString("expected"),
                nextHATileId(tiles(v.getJSONArray("tiles"))),
            )
        }
    }

    @Test
    fun `the tile name follows the shared vectors`() {
        val vectors = JSONObject(fixture("ha-tiles.json")).getJSONArray("display_names")
        for (i in 0 until vectors.length()) {
            val v = vectors.getJSONObject(i)
            val t = v.optJSONObject("tile")
            val tiles = if (t == null) emptyList() else listOf(tile(t))
            assertEquals(v.getString("name"), v.getString("expected"), tileName(v.getString("id"), tiles))
        }
    }
}
