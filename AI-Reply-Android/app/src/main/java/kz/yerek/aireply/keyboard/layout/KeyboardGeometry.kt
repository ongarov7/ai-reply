package kz.yerek.aireply.keyboard.layout

import kz.yerek.aireply.core.lang.KeyboardLanguage
import kz.yerek.aireply.core.lang.KeyboardPlane
import kz.yerek.aireply.keyboard.KeyVisualStyle
import kz.yerek.aireply.keyboard.KeyboardKey
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

/** Key height and the vertical gap between rows, in dp. */
data class RowMetrics(val key: Float, val gap: Float) {
    fun height(rows: Int): Float = if (rows <= 0) 0f else rows * key + (rows - 1) * gap
}

/**
 * Everything about key size that depends on the device, derived from the
 * live width of the keyboard rather than from a list of phones.
 *
 * The numbers lean slightly larger than Gboard's defaults: the complaint this
 * keyboard answers is keys too small to hit. All values are dp; [density]
 * only snaps edges to whole pixels.
 */
data class KeyboardSizing(
    val width: Float,
    val isLandscape: Boolean,
    val density: Float = 3f
) {
    val sideInset: Float get() = if (isLandscape) 4f else 3f
    val topInset: Float get() = if (isLandscape) 4f else 7f
    val bottomInset: Float get() = if (isLandscape) 3f else 4f

    /**
     * Horizontal gap between keys. The eleven-column Cyrillic grid gives up a
     * dp per gap, which buys each key almost a dp of width.
     */
    fun columnGap(columns: Int): Float {
        val dense = columns >= 11
        if (width < 320f) return if (dense) 2f else 3f
        if (isLandscape) return if (dense) 5f else 6f
        if (width < 360f) return if (dense) 4f else 5f
        return if (dense) 5f else 6f
    }

    /** Key height and row gap a page with [rows] rows has on its own. */
    fun natural(rows: Int): RowMetrics {
        val fiveRows = rows >= 5
        if (isLandscape) return if (fiveRows) RowMetrics(30f, 5f) else RowMetrics(34f, 6f)
        return when {
            width < 360f -> if (fiveRows) RowMetrics(38f, 7f) else RowMetrics(41f, 9f)
            width < 390f -> if (fiveRows) RowMetrics(41f, 7.5f) else RowMetrics(44f, 10f)
            width < 420f -> if (fiveRows) RowMetrics(43f, 8f) else RowMetrics(46f, 11f)
            else -> if (fiveRows) RowMetrics(45f, 8.5f) else RowMetrics(48f, 11f)
        }
    }

    /**
     * Height of the key area for layouts whose largest page has
     * [maximumRows] rows. Every page is laid out into exactly this height.
     *
     * [screenHeight] caps it: a phone on its side must still show the
     * conversation, so the keys never take more than half the screen.
     */
    fun keyAreaHeight(maximumRows: Int, screenHeight: Float? = null): Float {
        val rows = max(maximumRows, 1)
        val natural = topInset + natural(rows).height(rows) + bottomInset
        val cap = screenHeight?.takeIf { it > 0f }?.let { it * if (isLandscape) 0.5f else 0.45f }
        return pixel(if (cap != null) min(natural, cap) else natural)
    }

    fun pixel(value: Float): Float = (value * density).roundToInt() / density

    companion object {
        /** Short rows are for low windows. A wide inner display can still fit full-height keys. */
        fun isLandscape(width: Float, screenHeight: Float): Boolean =
            screenHeight > 0f && screenHeight < 560f && width > screenHeight
    }
}

/** An axis-aligned rectangle in dp. */
data class Box(val left: Float, val top: Float, val right: Float, val bottom: Float) {
    val width: Float get() = right - left
    val height: Float get() = bottom - top
    val centerX: Float get() = (left + right) / 2f
    val centerY: Float get() = (top + bottom) / 2f

    /** Half-open, so neighbouring hit boxes never both claim a point. */
    fun contains(x: Float, y: Float): Boolean = x >= left && x < right && y >= top && y < bottom
}

/** One key, positioned. */
data class LaidOutKey(
    val key: KeyboardKey,
    /** Where the key is drawn. */
    val frame: Box,
    /**
     * Where a touch counts as this key. The hit boxes of a page tile it
     * completely: every gap, every spacer and every edge belongs to the
     * nearest key, so there is no point a finger can land on and get nothing.
     */
    val hitFrame: Box,
    val row: Int,
    val alternates: List<String>,
    /** [KeySlot.hint]: a pad's corner caption. */
    val hint: String? = null,
    /** [KeySlot.style]: how the key is drawn when its place does not say. */
    val style: KeyVisualStyle? = null
)

/**
 * A panel of the page, positioned: drawn by Compose over the key canvas, and
 * owning every touch in [hitFrame] the way a key owns its own.
 */
data class LaidOutPanel(val kind: PanelKind, val frame: Box, val hitFrame: Box)

data class PageLayout(
    val page: KeyboardPage,
    val keys: List<LaidOutKey>,
    val width: Float,
    val height: Float,
    val rowMetrics: RowMetrics,
    /** The emoji grid and its categories bar; empty on every other page. */
    val panels: List<LaidOutPanel> = emptyList()
) {
    /**
     * The key under a point. A point inside the page resolves to a key, or
     * to nothing where a [panel][panelAt] owns it; a point outside the page
     * (a touch that slid off an edge) to the nearest key.
     *
     * A panel is never "near" a key: the emoji grid and its bar are the
     * panels' ground, so a finger that slides there from ABC is over no key
     * at all - not over ⌫, whose frame happens to be the closest.
     */
    fun keyIndex(x: Float, y: Float): Int? {
        if (keys.isEmpty()) return null
        val hit = keys.indexOfFirst { it.hitFrame.contains(x, y) }
        if (hit >= 0) return hit
        if (panelAt(x, y) != null) return null
        var best = -1
        var bestDistance = Float.MAX_VALUE
        keys.forEachIndexed { index, key ->
            val dx = max(max(key.frame.left - x, 0f), x - key.frame.right)
            val dy = max(max(key.frame.top - y, 0f), y - key.frame.bottom)
            val distance = dx * dx + dy * dy
            if (distance < bestDistance) {
                bestDistance = distance
                best = index
            }
        }
        return best.takeIf { it >= 0 }
    }

    /** The panel that owns a point, or null where the keys do. */
    fun panelAt(x: Float, y: Float): LaidOutPanel? = panels.firstOrNull { it.hitFrame.contains(x, y) }
}

/** A key slot with its horizontal extent, while a row is being placed. */
private class PlacedSlot(val slot: KeySlot, val left: Float, val right: Float)

object KeyboardGeometry {

    /** The narrowest the space bar may get for the emoji key to stay, in units of the bottom row. */
    const val MINIMUM_SPACE_UNITS_WITH_EMOJI_KEY = 2.5f

    /**
     * Whether the letters have room for the emoji key with these [options]:
     * always, except that where the row has to carry the globe too it stays
     * only while the space bar keeps at least
     * [MINIMUM_SPACE_UNITS_WITH_EMOJI_KEY] units.
     */
    fun fitsEmojiKey(options: PageOptions, sizing: KeyboardSizing): Boolean {
        if (!options.showsGlobeKey) return true
        return spaceBarUnits(options.copy(showsEmojiKey = true), sizing) >= MINIMUM_SPACE_UNITS_WITH_EMOJI_KEY
    }

    /** The letters' space bar in units of its row's grid; the bottom row is the same on every layout. */
    private fun spaceBarUnits(options: PageOptions, sizing: KeyboardSizing): Float {
        val page = KeyboardLayout.page(KeyboardLanguage.ENGLISH, KeyboardPlane.LETTERS, options)
        val laidOut = layout(page, sizing, sizing.keyAreaHeight(maximumRows = 4))
        val space = laidOut.keys.firstOrNull { it.key == KeyboardKey.Space } ?: return 0f
        val columns = page.rows.last().unitColumns ?: page.columns
        val innerWidth = sizing.width - sizing.sideInset * 2
        val unit = (innerWidth - (columns - 1) * sizing.columnGap(columns)) / columns
        return space.frame.width / unit
    }

    /**
     * Row metrics for [rows] rows in [available] dp.
     *
     * A page with fewer rows than the tallest page gets the difference: the
     * gaps grow a little (never past 1.4 times their natural size) and the
     * keys take the rest. That is what keeps the keyboard's height constant
     * across ҚАЗ's five rows and everyone else's four.
     */
    fun rowMetrics(rows: Int, available: Float, sizing: KeyboardSizing): RowMetrics {
        val count = max(rows, 1)
        val natural = sizing.natural(count)
        val naturalHeight = natural.height(count)
        if (count == 1) return RowMetrics(max(available, 1f), 0f)

        if (available <= naturalHeight + 0.5f) {
            val scale = max(available, 1f) / naturalHeight
            return RowMetrics(natural.key * scale, natural.gap * scale)
        }
        val scale = available / naturalHeight
        val gap = natural.gap * min(scale, 1.4f)
        val key = (available - (count - 1) * gap) / count
        return RowMetrics(key, gap)
    }

    fun layout(page: KeyboardPage, sizing: KeyboardSizing, areaHeight: Float): PageLayout {
        val width = sizing.width
        val innerWidth = width - sizing.sideInset * 2
        val available = areaHeight - sizing.topInset - sizing.bottomInset
        // A panel over the rows (the emoji grid) takes rows' worth of height,
        // so the page's own rows land where the letters page has them.
        val above = if (page.panelAbove != null) page.panelRows.coerceAtLeast(0) else 0
        val rowCount = above + page.rows.size
        val metrics = rowMetrics(rowCount, available, sizing)

        val keys = mutableListOf<LaidOutKey>()
        val panels = mutableListOf<LaidOutPanel>()
        var rowTop = sizing.topInset

        // Where one row's touch band ends and the next one's begins: half the
        // row gap each side, computed ONCE per boundary so the bands meet
        // exactly, and the outer rows reach the very top and bottom.
        val tops = (0 until rowCount).map { sizing.topInset + it * (metrics.key + metrics.gap) }
        val boundaries = (0 until rowCount).map { index ->
            when (index) {
                rowCount - 1 -> areaHeight
                else -> sizing.pixel(tops[index] + metrics.key + metrics.gap / 2f)
            }
        }

        if (above > 0) {
            panels += LaidOutPanel(
                kind = page.panelAbove!!,
                frame = Box(sizing.sideInset, sizing.pixel(tops[0]), width - sizing.sideInset, sizing.pixel(tops[above - 1] + metrics.key)),
                hitFrame = Box(0f, 0f, width, boundaries[above - 1])
            )
        }

        page.rows.forEachIndexed { rowIndex, row ->
            val band = above + rowIndex
            // A row on its own grid (the bottom row) also takes that grid's
            // gap, so it is identical on every layout.
            val columns = max(row.unitColumns ?: page.columns, 1)
            val gap = sizing.columnGap(columns)
            val unit = (innerWidth - (columns - 1) * gap) / columns
            // At 320dp the minimum controls fit with a usable space bar. On
            // narrower covers and email/URL rows, share the squeeze across them.
            fun KeyWidth.AtLeast.fittedWidth() = max(minimum * min(1f, width / 320f), units * unit)

            // Gaps sit only between two KEYS. A spacer is itself the space
            // between its neighbours, so it never gets a gap of its own. A
            // flexible key standing in for several takes their gaps too.
            var fixedWidth = 0f
            var flexibleWeight = 0f
            var gapCount = 0
            row.slots.forEachIndexed { index, slot ->
                when (val w = slot.width) {
                    is KeyWidth.Units -> fixedWidth += w.units * unit
                    is KeyWidth.AtLeast -> fixedWidth += w.fittedWidth()
                    is KeyWidth.Flexible -> {
                        flexibleWeight += max(w.weight, 0f)
                        gapCount += max(w.gaps, 0)
                    }
                }
                if (index > 0 && slot.isSolid && row.slots[index - 1].isSolid) gapCount++
            }
            val flexibleWidth = max(0f, innerWidth - fixedWidth - gapCount * gap)

            rowTop = tops[band]
            val top = sizing.pixel(rowTop)
            val bottom = sizing.pixel(rowTop + metrics.key)
            var x = sizing.sideInset

            val placed = mutableListOf<PlacedSlot>()

            row.slots.forEachIndexed { index, slot ->
                if (index > 0 && slot.isSolid && row.slots[index - 1].isSolid) x += gap
                val slotWidth = when (val w = slot.width) {
                    is KeyWidth.Units -> w.units * unit
                    is KeyWidth.AtLeast -> w.fittedWidth()
                    is KeyWidth.Flexible ->
                        (if (flexibleWeight > 0f) flexibleWidth * max(w.weight, 0f) / flexibleWeight else 0f) +
                            max(w.gaps, 0) * gap
                }
                if (slot.isSolid) placed += PlacedSlot(slot, sizing.pixel(x), sizing.pixel(x + slotWidth))
                x += slotWidth
            }

            val bandTop = if (band == 0) 0f else boundaries[band - 1]
            val bandBottom = boundaries[band]

            placed.forEachIndexed { index, key ->
                // Horizontal: the midpoint to each neighbour, and the screen
                // edge for the first and last key of the row.
                val left = if (index == 0) 0f else sizing.pixel((placed[index - 1].right + key.left) / 2f)
                val right = if (index == placed.lastIndex) {
                    width
                } else {
                    sizing.pixel((key.right + placed[index + 1].left) / 2f)
                }
                val frame = Box(key.left, top, key.right, bottom)
                val hitFrame = Box(left, bandTop, right, bandBottom)
                val panel = key.slot.panel
                if (panel != null) {
                    panels += LaidOutPanel(panel, frame, hitFrame)
                } else {
                    keys += LaidOutKey(
                        key = key.slot.key!!,
                        frame = frame,
                        hitFrame = hitFrame,
                        row = rowIndex,
                        alternates = key.slot.alternates,
                        hint = key.slot.hint,
                        style = key.slot.style
                    )
                }
            }

        }

        return PageLayout(page, keys, width, areaHeight, metrics, panels)
    }
}
