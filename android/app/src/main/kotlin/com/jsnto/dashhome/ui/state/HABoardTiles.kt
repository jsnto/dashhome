package com.jsnto.dashhome.ui.state

import com.jsnto.dashhome.api.HABoardTile
import com.jsnto.dashhome.api.HAEntity

/**
 * The Home Assistant board-tile rules the module dashboard still owns
 * (board.views.ha_tiles, managed by the Home Assistant module's page
 * and settings): the tile-ID shape, the list repair, the display-name
 * rule, and the next-free-id rule. The shared golden vectors
 * (frontend/test-fixtures/board-layout/ha-tiles.json, asserted by the
 * Go and Android suites) pin the ID/repair/display rules here.
 */

/** The valid Home Assistant board-tile id shape: "ha-" + 1-16 alphanumerics. */
val HA_TILE_ID = Regex("^ha-[a-z0-9]{1,16}$")

fun isHATileId(id: String): Boolean = HA_TILE_ID.matches(id)

/**
 * Repair a raw ha_tiles list (the server's normalizeHATiles rule): valid
 * entries only (id shape, non-empty entity, one of the two kinds - a
 * whitespace-only entity is kept, like the server), duplicate ids
 * deduped (first wins). An empty label is dropped (the entity's own
 * label stands in); a whitespace-only label is kept as stored (no trim
 * - the server's label rule only rejects the empty label).
 */
fun normalizeHATiles(raw: List<HABoardTile>): List<HABoardTile> {
    val seen = mutableSetOf<String>()
    val out = mutableListOf<HABoardTile>()
    for (t in raw) {
        if (!HA_TILE_ID.matches(t.id)) continue
        if (t.entity.isEmpty()) continue
        if (t.kind != "button" && t.kind != "visual") continue
        if (t.id in seen) continue
        seen.add(t.id)
        out.add(t.copy(label = t.label?.takeIf { it.isNotEmpty() }))
    }
    return out
}

/** The display label for an HA tile: the tile's label, else the entity's
 *  own label, else the entity id. */
fun haTileLabel(tile: HABoardTile, entity: HAEntity?): String {
    tile.label?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
    entity?.label?.takeIf { it.isNotEmpty() }?.let { return it }
    return tile.entity
}

/** The human state for an HA tile: ON/OFF when that is the vocabulary,
 *  else the raw state. */
fun haTileState(state: String): String =
    if (state == "on" || state == "off") state.uppercase() else state

/** The next free Home Assistant tile id (ha-1, ha-2, …): the smallest
 *  "ha-" + n not already in the list (a gap is filled). The server side
 *  is config.nextHATileID; the first-free rule is pinned by the shared
 *  vectors (frontend/test-fixtures/board-layout/ha-tiles.json, asserted
 *  by the Go and Android suites). */
fun nextHATileId(tiles: List<HABoardTile>): String {
    val used = tiles.map { it.id }.toSet()
    var n = 1
    while ("ha-$n" in used) n++
    return "ha-$n"
}

/** The display name of an HA board tile (the shared tileName contract:
 *  the label as stored, no trim - the server's label rule
 *  (config.HAEntityLabel) only rejects the empty label. The convergence
 *  is pinned by frontend/test-fixtures/board-layout/ha-tiles.json). */
fun tileName(id: String, tiles: List<HABoardTile>): String {
    val t = tiles.firstOrNull { it.id == id }
    return if (t != null) t.label?.takeIf { it.isNotEmpty() } ?: t.entity else id
}
