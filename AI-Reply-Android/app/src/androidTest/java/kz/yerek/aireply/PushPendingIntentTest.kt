package kz.yerek.aireply

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kz.yerek.aireply.push.PushNotifier
import kz.yerek.aireply.push.PushPayload
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Test
import org.junit.runner.RunWith

/** Exercises Android's actual PendingIntent equality without sending a push or launching the app. */
@RunWith(AndroidJUnit4::class)
class PushPendingIntentTest {
    @Test
    fun collidingRequestCodesKeepIndependentNotificationLinks() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val first = mapOf("nid" to "Aa", "did" to "test-delivery-a", "link" to "aireply://subscription")
        val second = mapOf("nid" to "BB", "did" to "test-delivery-b", "link" to "aireply://inbox")
        assertEquals("Aa".hashCode(), "BB".hashCode())
        val firstPending = PushNotifier.tapIntent(context, PushPayload.from(first)!!, first)
        val secondPending = PushNotifier.tapIntent(context, PushPayload.from(second)!!, second)
        try {
            assertNotEquals(firstPending, secondPending)
            assertEquals(firstPending, PushNotifier.tapIntent(context, PushPayload.from(first)!!, first))
        } finally {
            firstPending.cancel()
            secondPending.cancel()
        }
    }
}
