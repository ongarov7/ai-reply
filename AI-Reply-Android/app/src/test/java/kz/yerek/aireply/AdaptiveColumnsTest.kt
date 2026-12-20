package kz.yerek.aireply

import kz.yerek.aireply.ui.design.fitsTwoColumns
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AdaptiveColumnsTest {
    @Test
    fun `cover and split windows stack while unfolded screens can show both sections`() {
        assertFalse(fitsTwoColumns(337f, 1f))
        assertFalse(fitsTwoColumns(600f, 1f))
        assertTrue(fitsTwoColumns(674f, 1f))
        assertFalse(fitsTwoColumns(674f, 1.3f))
        assertTrue(fitsTwoColumns(840f, 1.3f))
        assertFalse(fitsTwoColumns(1280f, 2f))
    }
}
