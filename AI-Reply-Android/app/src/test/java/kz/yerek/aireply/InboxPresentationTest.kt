package kz.yerek.aireply

import kz.yerek.aireply.ui.feature.inbox.formatInboxTime
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.ZoneId
import java.util.Locale

class InboxPresentationTest {
    @Test
    fun `notification time uses local day and accepts fractional seconds`() {
        val utc = formatInboxTime("2026-12-26T23:30:00.123456Z", Locale.US, ZoneId.of("UTC"))!!
        val almaty = formatInboxTime("2026-12-26T23:30:00.123456Z", Locale.US, ZoneId.of("Asia/Almaty"))!!
        assertTrue(utc, utc.contains("26"))
        assertTrue(almaty, almaty.contains("27"))
        assertNotEquals(utc, almaty)
    }

    @Test
    fun `notification time respects daylight saving`() {
        val zone = ZoneId.of("America/New_York")
        val before = formatInboxTime("2026-03-08T06:30:00Z", Locale.US, zone)!!
        val after = formatInboxTime("2026-03-08T07:30:00Z", Locale.US, zone)!!
        assertTrue(before, before.contains("1:30"))
        assertTrue(after, after.contains("3:30"))
    }

    @Test
    fun `bad timestamps use a localized unavailable label instead of raw server text`() {
        assertNull(formatInboxTime("invalid private text", Locale.US))
        assertNull(formatInboxTime("", Locale.US))
    }

}
