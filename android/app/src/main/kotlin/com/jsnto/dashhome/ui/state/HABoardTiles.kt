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
 * Repair a raw ha_tiles list: valid entries only (id shape, non-empty
 * entity, one of the two kinds), duplicate ids deduped (first wins). A
 * blank label is dropped (the entity's own label stands in).
 */
fun normalizeHATiles(raw: List<HABoardTile>): List<HABoardTile> {
    val seen = mutableSetOf<String>()
    val out = mutableListOf<HABoardTile>()
    for (t in raw) {
        if (!HA_TILE_ID.matches(t.id)) continue
        if (t.entity.trim().isEmpty()) continue
        if (t.kind != "button" && t.kind != "visual") continue
        if (t.id in seen) continue
        seen.add(t.id)
        out.add(t.copy(label = t.label?.takeIf { it.isNotBlank() }))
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

/** The next free Home Assistant tile id: the new tile appends past the
 *  tiles already there (ha-<count+1>), counting up while that id is
 *  already used. A non-sequential id does not fill the gap it does not
 *  hold (ha-5 alone leaves ha-2 free, not ha-6). */
fun nextHATileId(tiles: List<HABoardTile>): String {
    val used = tiles.map { it.id }.toSet()
    var n = tiles.size + 1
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
