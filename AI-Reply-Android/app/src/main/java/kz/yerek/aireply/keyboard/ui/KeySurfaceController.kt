package kz.yerek.aireply.keyboard.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kz.yerek.aireply.core.lang.KeyboardLanguage
import kz.yerek.aireply.keyboard.KeyboardKey
import kz.yerek.aireply.keyboard.layout.LaidOutKey
import kz.yerek.aireply.keyboard.layout.PageLayout
import kotlin.math.abs
import kotlin.math.floor

/** What the keys do. The service implements it; the surface only reports. */
interface KeySurfaceListener {
    /** A finger landed on a key: click and vibrate, nothing else. */
    fun onKeyDown(key: KeyboardKey)

    /** A key was typed or tapped: characters, space, return, shift, planes, layout, globe. */
    fun onKeyCommit(key: KeyboardKey)

    /** A long-press alternate was chosen: typed exactly as shown. */
    fun onTextCommit(text: String)

    /** Delete, once or while held; [word] once it has been held a while. */
    fun onDelete(word: Boolean)

    /** Space-bar trackpad: move the caret by characters. */
    fun onMoveCursor(offset: Int)

    /** Held globe or held space: the system keyboard picker. */
    fun onShowInputMethodPicker()

    /** Held language key, then a layout picked from the column; it may be the one in use. */
    fun onLanguagePicked(language: KeyboardLanguage)
}

/**
 * Touch handling for the whole key area, independent of Compose.
 *
 * ONE SURFACE, NO DEAD ZONES. Every touch is resolved against the page's hit
 * boxes, which tile the keyboard completely: a finger in a gap between keys,
 * in a row gap or on the very edge still types the nearest key.
 *
 * The behaviour is Gboard's:
 *  * characters commit on RELEASE, so sliding to the neighbouring key before
 *    lifting corrects a miss;
 *  * a second finger landing commits the first one at once (rollover), so
 *    two-thumb typing never drops or reorders letters;
 *  * delete fires on press, repeats while held, and switches to whole words;
 *  * holding a key with alternates opens them - slide along, lift to type;
 *  * dragging along space moves the caret; holding space still opens the
 *    keyboard picker;
 *  * holding the language key lists the layouts that are on.
 *
 * A page's panels (the emoji grid and its categories bar) are not keys and
 * not near any: a finger that slides from ABC into one is over nothing, and
 * lifting it there types nothing - least of all the ⌫ beside the bar.
 *
 * Coordinates are dp, in the page's own frame. Times come from the caller,
 * so the logic is deterministic.
 */
class KeySurfaceController(private val listener: KeySurfaceListener) {

    var layout: PageLayout? = null
        set(value) {
            if (field == value) return
            val old = field
            field = value
            // A new page (shift does not make one) ends every touch on the old
            // one, except a finger with its key still to type.
            tracks.values.retainAll { carryOver(it, old, value) }
            refreshVisual()
        }

    /** Languages the picker lists, in cycle order. */
    var languages: List<KeyboardLanguage> = KeyboardLanguage.CYCLE_ORDER

    /** Uppercase alternates while shift is on. */
    var isShifted: Boolean = false

    /** True while a request runs or a report is open: the keys that edit text ignore touches. */
    var isDimmed: Boolean = false

    /** Everything the surface draws that a touch changes. Read in the draw phase only. */
    var visual by mutableStateOf(TouchVisual())
        private set

    private enum class Mode { NORMAL, ALTERNATES, LAYOUTS, TRACKPAD, DELETE, DONE }

    private class Track(
        val id: Long,
        var keyIndex: Int,
        val downX: Float,
        val downY: Float,
        val downTime: Long,
        var mode: Mode = Mode.NORMAL,
        var lastX: Float = downX,
        var lastY: Float = downY,
        var trackpadAnchor: Float = downX,
        var repeats: Int = 0,
        var nextRepeatAt: Long = Long.MAX_VALUE,
        var longPressAt: Long = Long.MAX_VALUE,
        var alternates: List<String> = emptyList(),
        var panel: AlternatesPanel? = null,
        var picker: LayoutPicker? = null,
        /** Slid off its key into a page panel or onto a dimmed key: lifting here types nothing. */
        var overPanel: Boolean = false
    )

    private val tracks = LinkedHashMap<Long, Track>()

    // ---------------------------------------------------------------- events

    fun down(id: Long, x: Float, y: Float, time: Long) {
        val page = layout ?: return
        val index = page.keyIndex(x, y) ?: return

        // Rollover: a finger still resting on a letter is typed now, before
        // the new one, so fast two-thumb typing keeps its order.
        tracks.values.filter {
            it.mode == Mode.NORMAL && !it.overPanel && page.keys.getOrNull(it.keyIndex)?.key?.isCharacter == true
        }
            .forEach { commit(it) }

        val key = page.keys[index]
        // Nowhere to type: no click, no alternates, no trackpad.
        if (isDimmed && key.key.editsText) {
            refreshVisual()
            return
        }
        val track = Track(id, index, x, y, time)
        tracks[id] = track
        listener.onKeyDown(key.key)

        when (key.key) {
            KeyboardKey.Backspace -> {
                track.mode = Mode.DELETE
                listener.onDelete(word = false)
                track.nextRepeatAt = time + DELETE_FIRST_REPEAT_MS
            }
            KeyboardKey.Shift -> {
                // Shift answers on press: a double tap is timed from the
                // presses, and holding it while typing a letter works.
                listener.onKeyCommit(KeyboardKey.Shift)
                track.mode = Mode.DONE
            }
            else -> {
                track.longPressAt = time + when (key.key) {
                    KeyboardKey.Space -> SPACE_HOLD_MS
                    else -> LONG_PRESS_MS
                }
            }
        }
        refreshVisual()
    }

    fun move(id: Long, x: Float, y: Float, time: Long) {
        val track = tracks[id] ?: return
        val page = layout ?: return
        track.lastX = x
        track.lastY = y

        when (track.mode) {
            Mode.ALTERNATES -> {
                track.panel = track.panel?.selecting(x)
                refreshVisual()
            }
            Mode.LAYOUTS -> {
                track.picker = track.picker?.selecting(y)
                refreshVisual()
            }
            Mode.TRACKPAD -> {
                val step = TRACKPAD_STEP_DP
                val moved = ((x - track.trackpadAnchor) / step).toInt()
                if (moved != 0) {
                    track.trackpadAnchor += moved * step
                    listener.onMoveCursor(moved)
                }
            }
            Mode.NORMAL -> {
                val current = page.keys.getOrNull(track.keyIndex)?.key
                if (current == KeyboardKey.Space && abs(x - track.downX) > TRACKPAD_START_DP) {
                    track.mode = Mode.TRACKPAD
                    track.trackpadAnchor = x
                    track.longPressAt = Long.MAX_VALUE
                    refreshVisual()
                    return
                }
                // Slide to correct: the key under the finger is the one that
                // will be typed. Sliding does not restart the long press.
                val under = page.keyIndex(x, y)
                if (page.panelAt(x, y) != null || (isDimmed && under != null && page.keys[under].key.editsText)) {
                    // Into the emoji grid or its bar, or onto a dimmed key: no
                    // key is under the finger, and none is held long either.
                    if (!track.overPanel) {
                        track.overPanel = true
                        track.longPressAt = Long.MAX_VALUE
                        refreshVisual()
                    }
                    return
                }
                val index = under ?: return
                if (index != track.keyIndex || track.overPanel) {
                    track.overPanel = false
                    track.keyIndex = index
                    track.longPressAt = time + LONG_PRESS_MS
                    refreshVisual()
                }
            }
            Mode.DELETE, Mode.DONE -> Unit
        }
    }

    fun up(id: Long, x: Float, y: Float, time: Long) {
        val track = tracks.remove(id) ?: return
        when (track.mode) {
            Mode.NORMAL -> {
                // Slid well off the top into the reply panel, or into a page
                // panel: a change of mind, not a keystroke.
                val overPanel = track.overPanel || layout?.panelAt(x, y) != null
                if (y > -CANCEL_ABOVE_DP && !overPanel) commit(track)
            }
            Mode.ALTERNATES -> track.panel?.selectedText?.let(listener::onTextCommit)
            Mode.LAYOUTS -> track.picker?.let { languages.getOrNull(it.selected) }?.let(listener::onLanguagePicked)
            Mode.TRACKPAD, Mode.DELETE, Mode.DONE -> Unit
        }
        refreshVisual()
    }

    /** The system took the touch away (a gesture, a dialog): nothing is typed. */
    fun cancel(id: Long) {
        tracks.remove(id)
        refreshVisual()
    }

    fun cancelAll() {
        tracks.clear()
        refreshVisual()
    }

    /**
     * TalkBack's double tap on [key]. A dimmed key does nothing and says so:
     * drawn as inert, it must not turn the page or spend a shift either.
     */
    fun activate(key: KeyboardKey, onKey: (KeyboardKey) -> Unit): Boolean {
        if (isDimmed && key.editsText) return false
        onKey(key)
        return true
    }

    /** The earliest time something happens without a touch event, or null. */
    fun nextDeadline(): Long? =
        tracks.values.flatMap { listOf(it.longPressAt, it.nextRepeatAt) }.filter { it != Long.MAX_VALUE }.minOrNull()

    /** Long presses and delete repeats that are due by [time]. */
    fun tick(time: Long) {
        val page = layout ?: return
        var changed = false
        for (track in tracks.values.toList()) {
            if (track.mode == Mode.DELETE && time >= track.nextRepeatAt) {
                val word = track.repeats >= DELETE_WORD_AFTER
                listener.onDelete(word)
                track.repeats++
                track.nextRepeatAt = time + if (word) DELETE_WORD_INTERVAL_MS else DELETE_INTERVAL_MS
            }
            if (track.mode == Mode.NORMAL && time >= track.longPressAt) {
                track.longPressAt = Long.MAX_VALUE
                val key = page.keys.getOrNull(track.keyIndex) ?: continue
                changed = true
                when (key.key) {
                    KeyboardKey.Space, KeyboardKey.Globe -> {
                        track.mode = Mode.DONE
                        listener.onShowInputMethodPicker()
                    }
                    KeyboardKey.Layout -> if (languages.size > 1) {
                        track.mode = Mode.LAYOUTS
                        track.picker = LayoutPicker.anchored(
                            key, languages.map { it.nativeName }, languages.indexOf(page.page.language).coerceAtLeast(0), page.width
                        )
                    }
                    else -> {
                        val options = displayedAlternates(key)
                        if (options.isNotEmpty()) openPanel(track, key, options)
                    }
                }
            }
        }
        if (changed) refreshVisual()
    }

    // --------------------------------------------------------------- helpers

    /**
     * Puts a finger that has yet to type on the new page's key under it, or
     * returns false to end its touch. The page an apostrophe or Space goes
     * back to is the one the next thumb, already down, is aiming at. A control
     * has to stay itself: ABC does not become the 123 that takes its place.
     */
    private fun carryOver(track: Track, from: PageLayout?, to: PageLayout?): Boolean {
        if (track.mode != Mode.NORMAL || track.overPanel || from == null || to == null) return false
        // After a resize the old coordinates can point at an entirely different letter.
        if (from.width != to.width || from.height != to.height) return false
        if (to.panelAt(track.lastX, track.lastY) != null) return false
        val index = to.keyIndex(track.lastX, track.lastY) ?: return false
        val key = to.keys[index].key
        val held = from.keys.getOrNull(track.keyIndex)?.key ?: return false
        if (key != held && !(key.isCharacter && held.isCharacter)) return false
        if (isDimmed && key.editsText) return false
        track.keyIndex = index
        return true
    }

    private fun commit(track: Track) {
        track.mode = Mode.DONE
        val key = layout?.keys?.getOrNull(track.keyIndex)?.key ?: return
        listener.onKeyCommit(key)
    }

    private fun openPanel(track: Track, key: LaidOutKey, options: List<String>) {
        val page = layout ?: return
        track.mode = Mode.ALTERNATES
        track.alternates = options
        track.panel = AlternatesPanel.anchored(track.keyIndex, key, options, page.width).selecting(track.lastX)
    }

    private fun displayedAlternates(key: LaidOutKey): List<String> {
        val character = (key.key as? KeyboardKey.Character)?.value ?: return emptyList()
        val letter = character.firstOrNull()?.isLetter() == true
        return if (isShifted && letter) key.alternates.map { it.uppercase() } else key.alternates
    }

    private fun refreshVisual() {
        val page = layout
        // A finger over a panel holds no key down: the key it left lets go.
        val pressed = tracks.values.filter {
            !it.overPanel && (it.mode != Mode.DONE || page?.keys?.getOrNull(it.keyIndex)?.key == KeyboardKey.Shift)
        }.map { it.keyIndex }.toSet()
        // The balloon: the character under the most recent finger still typing.
        val preview = tracks.values.lastOrNull { track ->
            track.mode == Mode.NORMAL && !track.overPanel &&
                page?.keys?.getOrNull(track.keyIndex)?.key is KeyboardKey.Character
        }?.keyIndex
        val panel = tracks.values.lastOrNull { it.mode == Mode.ALTERNATES }?.panel
        val trackpad = tracks.values.any { it.mode == Mode.TRACKPAD }
        val picker = tracks.values.lastOrNull { it.mode == Mode.LAYOUTS }?.picker
        visual = TouchVisual(pressed, if (isDimmed) null else preview, panel, trackpad, picker)
    }

    companion object {
        const val LONG_PRESS_MS = 380L
        const val SPACE_HOLD_MS = 650L
        const val DELETE_FIRST_REPEAT_MS = 420L
        const val DELETE_INTERVAL_MS = 65L
        const val DELETE_WORD_INTERVAL_MS = 180L
        /** Characters deleted one by one before a held delete takes whole words. */
        const val DELETE_WORD_AFTER = 14
        const val TRACKPAD_START_DP = 14f
        const val TRACKPAD_STEP_DP = 9f
        const val CANCEL_ABOVE_DP = 36f
    }
}

/** What a touch changes on screen. */
data class TouchVisual(
    val pressed: Set<Int> = emptySet(),
    /** Key whose character balloon is up. */
    val preview: Int? = null,
    val panel: AlternatesPanel? = null,
    val trackpad: Boolean = false,
    val picker: LayoutPicker? = null
)

/** The row of long-press alternates above a key, in dp. */
data class AlternatesPanel(
    val keyIndex: Int,
    val options: List<String>,
    val left: Float,
    val top: Float,
    val cellWidth: Float,
    val cellHeight: Float,
    val selected: Int
) {
    val right: Float get() = left + cellWidth * options.size
    val selectedText: String? get() = options.getOrNull(selected)

    fun selecting(x: Float): AlternatesPanel {
        val index = floor((x - left) / cellWidth).toInt().coerceIn(0, options.lastIndex)
        return if (index == selected) this else copy(selected = index)
    }

    companion object {
        fun anchored(keyIndex: Int, key: LaidOutKey, options: List<String>, pageWidth: Float): AlternatesPanel {
            val cellWidth = maxOf(key.frame.width, 34f)
            val cellHeight = key.frame.height + 8f
            val total = cellWidth * options.size
            // Starts over the key and grows away from the nearer edge.
            val preferred = if (key.frame.centerX > pageWidth / 2f) key.frame.right - total else key.frame.left
            val left = preferred.coerceIn(2f, maxOf(2f, pageWidth - total - 2f))
            val top = key.frame.top - cellHeight - 6f
            return AlternatesPanel(keyIndex, options, left, top, cellWidth, cellHeight, selected = 0)
        }
    }
}

/**
 * The column of layouts over a held language key, by their own names, in dp.
 * It opens on the layout in use, so a long press with no slide changes nothing.
 */
data class LayoutPicker(
    val options: List<String>,
    val left: Float,
    val top: Float,
    val selected: Int
) {
    val height: Float get() = heightOf(options.size)
    val bottom: Float get() = top + height

    /** The row level with the finger. Still on the key below the column, the finger has chosen nothing. */
    fun selecting(y: Float): LayoutPicker {
        if (y >= bottom) return this
        val index = floor((y - top - PADDING) / ROW_HEIGHT).toInt().coerceIn(0, options.lastIndex)
        return if (index == selected) this else copy(selected = index)
    }

    companion object {
        const val WIDTH = 150f
        const val ROW_HEIGHT = 40f
        const val PADDING = 5f

        private fun heightOf(rows: Int): Float = rows * ROW_HEIGHT + PADDING * 2

        fun anchored(key: LaidOutKey, options: List<String>, selected: Int, pageWidth: Float): LayoutPicker {
            val left = key.frame.left.coerceIn(1f, maxOf(1f, pageWidth - 1f - WIDTH))
            val top = maxOf(1f - PersonaRowHeadroom, key.frame.top - heightOf(options.size) - 6f)
            return LayoutPicker(options, left, top, selected)
        }
    }
}
