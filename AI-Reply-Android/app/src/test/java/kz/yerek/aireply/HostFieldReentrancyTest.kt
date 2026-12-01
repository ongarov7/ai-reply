package kz.yerek.aireply

import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import kz.yerek.aireply.keyboard.input.HostField
import org.junit.Assert.assertEquals
import org.junit.Test

class HostFieldReentrancyTest {
    @Test
    fun `external selection ends composing before the editor reports synchronously`() =
        synchronousFinishReport { host, _ -> host.selectionChanged(0, 0, 0, 4) }

    @Test
    fun `explicit finish ends composing before the editor reports synchronously`() =
        synchronousFinishReport { host, _ -> host.finishComposing() }

    @Test
    fun `input restart ends composing before the editor reports synchronously`() =
        synchronousFinishReport { host, info -> host.startInput(info, restarting = true) }

    private fun synchronousFinishReport(finish: (HostField, EditorInfo) -> Unit) {
        val editor = ImeFakeInputConnection()
        lateinit var host: HostField
        var finishing = false
        var finishCalls = 0
        val connection = object : InputConnection by editor {
            override fun finishComposingText(): Boolean {
                finishCalls++
                // Bound the regression instead of exhausting the test runner's stack.
                check(!finishing) { "finishComposingText re-entered from its synchronous selection report" }
                finishing = true
                try {
                    // An editor may notify before removing its old composing region.
                    host.selectionChanged(0, 0, 0, 4)
                    return editor.finishComposingText()
                } finally {
                    finishing = false
                }
            }
        }
        host = HostField { connection }
        val info = EditorInfo().apply {
            initialSelStart = 0
            initialSelEnd = 0
        }
        host.startInput(info, restarting = false)
        host.compose("word", before = "")
        host.selectionChanged(4, 4, 0, 4) // Consume the keyboard's own composing report.
        editor.moveCaretExternally(0)

        finish(host, info)

        assertEquals("One finish call, without recursive callbacks", 1, finishCalls)
        assertEquals("", host.composingText)
        assertEquals("", editor.composing)
        assertEquals("word", editor.toString())
        assertEquals("The external caret stays in place", 0, editor.selectionStart)
    }
}
