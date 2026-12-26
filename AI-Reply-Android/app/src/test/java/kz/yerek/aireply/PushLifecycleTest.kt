package kz.yerek.aireply

import kz.yerek.aireply.data.BackendEnvironment
import kz.yerek.aireply.push.AppLink
import kz.yerek.aireply.push.AppLinks
import kz.yerek.aireply.push.AppScreen
import kz.yerek.aireply.push.NotificationButton
import kz.yerek.aireply.push.PushNotificationIdentity
import kz.yerek.aireply.push.PushPayload
import kz.yerek.aireply.push.PushStateStore
import kz.yerek.aireply.ui.navigation.PendingNavigation
import org.junit.Assert.*
import org.junit.Test

class PushLifecycleTest {
    @Test
    fun `production and sandbox never open each other's pages`() {
        assertEquals(AppLink.None, AppLinks.parse("https://ai-reply.kz/sandbox/giveaway", BackendEnvironment.PRODUCTION))
        assertEquals(AppLink.None, AppLinks.parse("https://ai-reply.kz/giveaway", BackendEnvironment.SANDBOX))
        assertEquals(AppLink.Web("https://ai-reply.kz/giveaway?lang=kk"),
            AppLinks.parse("https://ai-reply.kz/giveaway?lang=kk", BackendEnvironment.PRODUCTION))
        listOf("%2f", "%252f", "?lang=ru&next=/payment", "?redirect=https://evil.test", "/../payment", "#payment").forEach {
            assertEquals(it, AppLink.None, AppLinks.parse("https://ai-reply.kz/giveaway$it"))
        }
    }

    @Test
    fun `button is only a label for the verified destination`() {
        val purchase = AppLink.Screen(AppScreen.PURCHASE)
        assertEquals(NotificationButton.PRO, NotificationButton.from("pro", purchase))
        assertEquals(NotificationButton.SUBSCRIBE, NotificationButton.from("subscribe", purchase))
        assertNull(NotificationButton.from("pro", AppLink.Web("https://ai-reply.kz/app")))
        assertNull(NotificationButton.from("rules", purchase))
        assertEquals(NotificationButton.RULES, NotificationButton.from("rules", AppLink.Web("https://ai-reply.kz/giveaway?lang=ru")))
        assertNull(NotificationButton.from("rules", AppLink.Web("https://ai-reply.kz/sandbox/giveaway")))
        assertNull(NotificationButton.from("future", purchase))
        assertNull(NotificationButton.from("open", AppLink.None))
    }

    @Test
    fun `payload preserves image and button only for the agreed contract`() {
        val data = mapOf("nid" to "notification-1", "did" to "delivery-1", "category" to "marketing",
            "link" to "https://ai-reply.kz/giveaway", "button" to "rules",
            "marketing_image" to "https://ai-reply.kz/static/giveaway.jpg")
        val payload = PushPayload.from(data)!!
        assertEquals(NotificationButton.RULES, payload.button)
        assertEquals(data["marketing_image"], payload.marketingImage)
        assertNull(PushPayload.from(data + ("category" to "security"))!!.marketingImage)
        assertNull(PushPayload.from(data + ("marketing_image" to "https://evil.test/image.jpg"))!!.marketingImage)
        assertNull(PushPayload.from(data + ("marketing_image" to "https://ai-reply.kz/sandbox/static/giveaway.jpg"))!!.marketingImage)
        assertNull(PushPayload.from(data + ("nid" to "bad/id")))
        assertNull(PushPayload.from(data + ("nid" to "x".repeat(65))))
        assertTrue(PushPayload.KEYS.containsAll(listOf("marketing_image", "button", "conversation_id")))
    }

    @Test
    fun `distinct notifications remain distinct despite colliding hash codes`() {
        assertEquals("Aa".hashCode(), "BB".hashCode())
        assertNotEquals(PushNotificationIdentity.tapUri("Aa", "delivery-a"), PushNotificationIdentity.tapUri("BB", "delivery-b"))
        assertNotEquals(PushNotificationIdentity.tapUri("same-nid", "delivery-a"), PushNotificationIdentity.tapUri("same-nid", "delivery-b"))
    }

    @Test
    fun `tap consumption survives restart and reverse notification order`() {
        val prefs = InMemoryPreferences()
        val first = PushStateStore(prefs)
        assertTrue(first.consumeNotificationTap("n2", "d2"))
        assertTrue(first.consumeNotificationTap("n1", "d1"))
        assertFalse(first.consumeNotificationTap("n1", "d1"))
        assertFalse(PushStateStore(prefs).consumeNotificationTap("n2", "d2"))
    }

    @Test
    fun `browser destination waits for gates and is consumed before leaving`() {
        val navigation = PendingNavigation()
        navigation.accountChanged("account-a")
        navigation.openWeb("https://ai-reply.kz/app")
        val request = navigation.pendingWeb.value!!
        assertEquals("account-a", request.owner)
        assertFalse(PendingNavigation.canApply("sign_in"))
        assertTrue(navigation.consumeWeb(request))
        assertNull(navigation.pendingWeb.value)
        assertFalse(navigation.consumeWeb(request))
        navigation.openWeb("https://evil.test/")
        assertNull(navigation.pendingWeb.value)
    }

    @Test
    fun `signout and another account drop both pending targets`() {
        val navigation = PendingNavigation()
        navigation.accountChanged("account-a")
        navigation.open(AppScreen.INBOX)
        navigation.accountChanged(null)
        assertNull(navigation.route.value)
        navigation.accountChanged("account-a")
        navigation.openWeb("https://ai-reply.kz/app")
        val request = navigation.pendingWeb.value!!
        navigation.accountChanged("account-b")
        assertNull(navigation.pendingWeb.value)
        assertFalse(navigation.consumeWeb(request))
        navigation.openWeb("https://ai-reply.kz/app", "account-a")
        assertNull(navigation.pendingWeb.value)
    }

    @Test
    fun `web request can bind only to first account and expires`() {
        var now = 1_800_000_000_000L
        val navigation = PendingNavigation { now }
        navigation.openWeb("https://ai-reply.kz/privacy")
        navigation.accountChanged("first-account")
        assertEquals("first-account", navigation.pendingWeb.value!!.owner)
        now += PendingNavigation.LIFETIME_MS + 1
        assertFalse(navigation.consumeWeb(navigation.pendingWeb.value!!))
        navigation.open(AppScreen.SUBSCRIPTION)
        navigation.openWeb("https://ai-reply.kz/app")
        assertNull("a web target replaces the older screen request", navigation.route.value)
        navigation.open(AppScreen.INBOX)
        assertNull("a screen target replaces the browser request", navigation.pendingWeb.value)
    }
}
