package kz.yerek.aireply

import kz.yerek.aireply.keyboard.KeyboardAppLink
import kz.yerek.aireply.data.BackendEnvironment
import kz.yerek.aireply.push.AppLink
import kz.yerek.aireply.push.AppLinks
import kz.yerek.aireply.push.AppScreen
import kz.yerek.aireply.push.NotificationOpenedRequest
import kz.yerek.aireply.push.PushPayload
import kz.yerek.aireply.ui.navigation.PendingNavigation
import kz.yerek.aireply.ui.navigation.Routes
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/**
 * Notification links and payloads: what a tap may open, and nothing else.
 *
 * Хабарлама сілтемесі: тек aireply:// экрандары және ai-reply.kz беттері.
 */
class AppLinksTest {

    // ------------------------------------------------------------ aireply://

    @Test
    fun `every app screen the server may name opens that screen`() {
        AppScreen.entries.forEach { screen ->
            assertEquals(screen.key, AppLink.Screen(screen), AppLinks.parse("aireply://${screen.key}"))
        }
        assertEquals(AppLink.Screen(AppScreen.SETTINGS), AppLinks.parse("AIREPLY://Settings"))
        assertEquals(AppLink.Screen(AppScreen.SUBSCRIPTION), AppLinks.parse("  aireply://subscription/  "))
    }

    @Test
    fun `the screens the server names are the contract's`() {
        // ai-reply-back-end internal/domain/notifications.go and the admin keep the same list.
        assertEquals(
            setOf(
                "home", "subscription", "settings", "notifications", "inbox", "templates", "profile", "keyboard", "compose",
                "onboarding", "permissions", "paste_help", "support", "purchase"
            ),
            AppScreen.entries.map { it.key }.toSet()
        )
        assertEquals(AppLink.Screen(AppScreen.PASTE_HELP), AppLinks.parse("aireply://paste_help"))
        assertEquals(
            "the keyboard's limit link reaches the purchase screen",
            Routes.Purchase,
            (AppLinks.parse(KeyboardAppLink.PURCHASE) as AppLink.Screen).screen.let(PendingNavigation::routeFor)
        )
        assertEquals(
            "the old keyboard link opens the permissions section too",
            PendingNavigation.routeFor(AppScreen.PERMISSIONS),
            PendingNavigation.routeFor(AppScreen.KEYBOARD)
        )
    }

    @Test
    fun `an unknown or decorated app link opens home`() {
        listOf(
            "aireply://payments",
            "aireply://settings/notifications",
            "aireply://settings?tab=1",
            "aireply://settings#top",
            "aireply://user@settings",
            "aireply://settings:80",
            "aireply:home"
        ).forEach { link ->
            assertEquals(link, AppLink.Screen(AppScreen.HOME), AppLinks.parse(link))
        }
    }

    // ------------------------------------------------------------- https://

    @Test
    fun `the information pages on ai-reply kz open in the browser`() {
        listOf(
            "/app", "/offer", "/terms", "/privacy", "/support", "/account/delete", "/giveaway",
            "/sandbox/app", "/sandbox/offer", "/sandbox/terms", "/sandbox/privacy", "/sandbox/support",
            "/sandbox/account/delete", "/sandbox/giveaway"
        ).forEach { path ->
            val environment = if (path.startsWith("/sandbox/")) BackendEnvironment.SANDBOX else BackendEnvironment.PRODUCTION
            assertEquals(path, AppLink.Web("https://ai-reply.kz$path"), AppLinks.parse("https://ai-reply.kz$path", environment))
        }
        listOf("ru", "kk", "en", "uz").forEach { language ->
            assertEquals(
                AppLink.Web("https://ai-reply.kz/sandbox/app?lang=$language"),
                AppLinks.parse("https://ai-reply.kz/sandbox/app?lang=$language", BackendEnvironment.SANDBOX)
            )
        }
        assertEquals(
            "scheme and host are normalized: Android matches schemes case-sensitively",
            AppLink.Web("https://ai-reply.kz/offer"),
            AppLinks.parse("HTTPS://AI-REPLY.KZ/offer")
        )
    }

    @Test
    fun `a page that is not listed, a subdomain or another argument is never opened`() {
        listOf(
            "https://ai-reply.kz",
            "https://ai-reply.kz/",
            "https://ai-reply.kz/account",
            "https://ai-reply.kz/pricing",
            "https://ai-reply.kz/payment",
            "https://ai-reply.kz/sandbox/payment",
            "https://ai-reply.kz/checkout",
            "https://ai-reply.kz/Offer",
            "https://ai-reply.kz/offer/",
            "https://ai-reply.kz/%61pp",
            "https://help.ai-reply.kz/app",
            "https://www.ai-reply.kz/app",
            "https://ai-reply.kz/app?",
            "https://ai-reply.kz/app?lang=de",
            "https://ai-reply.kz/app?lang=kk&redirect=/payment",
            "https://ai-reply.kz/app?redirect=/payment",
            "https://ai-reply.kz/app#faq",
            "https://ai-reply.kz/app?lang=kk#handoff=abc"
        ).forEach { link ->
            assertEquals(link, AppLink.None, AppLinks.parse(link))
        }
    }

    @Test
    fun `anything else is never opened`() {
        listOf(
            null, "", "   ",
            "http://ai-reply.kz/offer",
            "https://ai-reply.kz.evil.com/offer",
            "https://evilai-reply.kz/offer",
            "https://ai-reply.kz@evil.com/offer",
            "https://user@ai-reply.kz/offer",
            "https://ai-reply.kz:8443/offer",
            "https://ai-reply.kz\\@evil.com/offer",
            "https://ai-reply.kz/a b",
            "javascript:alert(1)",
            "intent://settings#Intent;scheme=aireply;end",
            "file:///data/data/kz.yerek.aireply/",
            "content://kz.yerek.aireply/",
            "market://details?id=kz.yerek.aireply",
            "https://ai-reply.kz/" + "a".repeat(600)
        ).forEach { link ->
            assertEquals(link.toString(), AppLink.None, AppLinks.parse(link))
        }
    }

    // --------------------------------------------------------------- payload

    @Test
    fun `a push payload becomes a destination and an opened record`() {
        val payload = PushPayload.from(
            mapOf(
                "nid" to "0b7c9a52-4f5e-4d0a-9c1e-1d2f3a4b5c6d",
                "did" to "5e55a0b1-0000-4000-8000-000000000001",
                "type" to "subscription_expiring",
                "category" to "subscription",
                "link" to "aireply://subscription",
                // What Firebase adds to the launch intent is ignored.
                "google.message_id" to "0:1234",
                "from" to "1234567890"
            )
        )!!

        assertEquals(AppLink.Screen(AppScreen.SUBSCRIPTION), payload.link)
        assertEquals(PushPayload.CHANNEL_IMPORTANT, payload.channelId)
        assertEquals(
            NotificationOpenedRequest(
                installationId = INSTALLATION,
                deliveryId = "5e55a0b1-0000-4000-8000-000000000001"
            ),
            payload.openedRequest(INSTALLATION)
        )
    }

    @Test
    fun `an intent without a notification id is not one of ours`() {
        assertNull(PushPayload.from(emptyMap()))
        assertNull(PushPayload.from(mapOf("link" to "aireply://settings")))
        assertNull(PushPayload.from(mapOf("nid" to "  ")))
    }

    @Test
    fun `no link just opens the app, and no usable delivery id records nothing`() {
        val plain = PushPayload.from(mapOf("nid" to "n-1", "type" to "campaign"))!!
        assertEquals(AppLink.None, plain.link)
        assertNull("no delivery id", plain.openedRequest(INSTALLATION))

        listOf("has space", "x".repeat(65), "a/b", "").forEach { did ->
            val refused = PushPayload.from(mapOf("nid" to "n-1", "did" to did))!!
            assertNull(did, refused.openedRequest(INSTALLATION))
        }
    }

    @Test
    fun `channels follow the server's rule`() {
        listOf("account", "subscription", "security").forEach {
            assertEquals(it, PushPayload.CHANNEL_IMPORTANT, PushPayload.channelFor(it))
        }
        listOf("system", "marketing", "future", null).forEach {
            assertEquals(it.toString(), PushPayload.CHANNEL_GENERAL, PushPayload.channelFor(it))
        }
    }

    // ------------------------------------------------------------ navigation

    @Test
    fun `each screen maps to its route`() {
        val expected = mapOf(
            AppScreen.HOME to Routes.Home,
            AppScreen.SUBSCRIPTION to Routes.Subscription,
            AppScreen.SETTINGS to Routes.Settings,
            AppScreen.NOTIFICATIONS to "settings?section=notifications",
            AppScreen.INBOX to Routes.Inbox,
            AppScreen.TEMPLATES to Routes.Templates,
            AppScreen.PROFILE to Routes.Profile,
            AppScreen.KEYBOARD to "permissions",
            AppScreen.COMPOSE to Routes.Compose,
            AppScreen.ONBOARDING to Routes.Tutorial,
            AppScreen.PERMISSIONS to "permissions",
            AppScreen.PASTE_HELP to "paste_help",
            AppScreen.SUPPORT to "support",
            AppScreen.PURCHASE to "purchase"
        )
        assertEquals(AppScreen.entries.toSet(), expected.keys)
        expected.forEach { (screen, route) -> assertEquals(screen.key, route, PendingNavigation.routeFor(screen)) }
        assertEquals("settings?section={section}", Routes.SettingsPattern)
    }

    @Test
    fun `a pending destination waits for the gates and is used once`() {
        val navigation = PendingNavigation()
        navigation.open(AppScreen.SUBSCRIPTION)
        assertEquals(Routes.Subscription, navigation.route.value)

        assertFalse("onboarding is showing: keep waiting", PendingNavigation.canApply(Routes.Onboarding))
        assertTrue(PendingNavigation.canApply(Routes.Home))

        // A newer tap replaces an older one that was never applied.
        navigation.open(Routes.Templates)
        assertFalse(navigation.consume(Routes.Subscription))
        assertTrue(navigation.consume(Routes.Templates))
        assertNull(navigation.route.value)
        assertFalse("applied once only", navigation.consume(Routes.Templates))
    }

    @Test
    fun `finishing the first run answers a waiting link to the guide and no other`() {
        val navigation = PendingNavigation()
        navigation.open(AppScreen.ONBOARDING)
        navigation.firstRunFinished()
        assertNull("the guide was just gone through", navigation.route.value)

        navigation.open(AppScreen.SUBSCRIPTION)
        navigation.firstRunFinished()
        assertEquals("other links still open", Routes.Subscription, navigation.route.value)
    }

    /** The gates return early: what is remembered after them goes when one comes back. */
    @Test
    fun `a gate in front of the graph takes the back stack with it`() {
        val host = File("src/main/java/kz/yerek/aireply/ui/navigation/AppNavHost.kt").readText()
        val controller = host.indexOf("rememberNavController()")
        assertTrue(controller >= 0)
        assertTrue("past every gate", controller > host.lastIndexOf("Phase.AwaitingCode"))
    }

    /**
     * A process that died leaves its stack in the saved state, and the graph
     * reads it the first time it is composed, which can be after a sign-in.
     */
    @Test
    fun `a back stack saved before a sign-in does not come back after it`() {
        val host = File("src/main/java/kz/yerek/aireply/ui/navigation/AppNavHost.kt").readText()
        assertTrue("val navController = key(signIns) { rememberNavController() }" in host)
        assertTrue("survives the process with the stack", "var signIns by rememberSaveable" in host)

        val signedIn = host.substringAfter("fun signedIn(").substringBefore("\n    }")
        assertTrue(signedIn, "signIns++" in signedIn)
        assertTrue("every way in counts", "SignInScreen(onSignedIn = ::signedIn)" in host && "onVerified = ::signedIn" in host)
    }

    @Test
    fun `a pending destination is dropped after fifteen minutes`() {
        var now = 1_800_000_000_000L
        val navigation = PendingNavigation(clock = { now })

        navigation.open(AppScreen.COMPOSE)
        now += PendingNavigation.LIFETIME_MS
        assertTrue("fifteen minutes is still in time", navigation.consume(Routes.Compose))

        navigation.open(AppScreen.COMPOSE)
        now += PendingNavigation.LIFETIME_MS + 1
        assertFalse("signing in much later must not jump to an old screen", navigation.consume(Routes.Compose))
        assertNull("and it does not stay behind", navigation.route.value)

        navigation.open(AppScreen.TEMPLATES)
        now += PendingNavigation.LIFETIME_MS - 1
        navigation.open(AppScreen.SETTINGS)
        now += PendingNavigation.LIFETIME_MS - 1
        assertTrue("a newer tap starts its own wait", navigation.consume(Routes.Settings))
        assertEquals(15L * 60 * 1000, PendingNavigation.LIFETIME_MS)
    }

    private companion object {
        const val INSTALLATION = "0b7c9a52-4f5e-4d0a-9c1e-1d2f3a4b5c6d"
    }
}
