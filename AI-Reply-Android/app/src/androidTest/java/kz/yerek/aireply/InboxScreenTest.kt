package kz.yerek.aireply

import android.content.res.Configuration
import android.graphics.Bitmap
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.key
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kz.yerek.aireply.inbox.InboxError
import kz.yerek.aireply.inbox.InboxState
import kz.yerek.aireply.inbox.NotificationItem
import kz.yerek.aireply.ui.design.AIReplyTheme
import kz.yerek.aireply.ui.design.LocalExtraColors
import kz.yerek.aireply.ui.feature.inbox.InboxScreen
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.util.Locale

/** Pure UI fixtures live only in the test APK; production never receives sample inbox entries. */
@RunWith(AndroidJUnit4::class)
class InboxScreenTest {
    @get:Rule val compose = createComposeRule()

    private val notification = NotificationItem(
        id = "ui-fixture-only",
        title = "Keyboard setup is ready",
        body = "Your notification remains in history after the system notification is dismissed.",
        category = "system",
        type = "account_info",
        link = "https://ai-reply.kz/app",
        button = "open",
        createdAt = "2026-12-26T09:00:00Z"
    )

    @Test
    fun openingMessageMarksReadAndLinkCanBeOpenedAgain() {
        val reads = mutableListOf<String>()
        val links = mutableListOf<String>()
        render(
            mutableStateOf(InboxState(items = listOf(notification), unreadCount = 1, needsSignIn = false)),
            onRead = { reads += it },
            onOpen = { links += it.id }
        )
        compose.onNodeWithText("Notifications").assertIsDisplayed()
        compose.onNodeWithText("Unread: 1").assertIsDisplayed()
        saveScreenshot("inbox-en-populated")
        compose.onNodeWithText(notification.title).performClick()
        compose.runOnIdle {
            assertEquals(listOf(notification.id), reads)
            assertEquals(listOf(notification.id), links)
        }
        // Both the card and its explicit action open the same link, as on iOS.
        compose.onNodeWithText("Open").performClick()
        compose.runOnIdle { assertEquals(listOf(notification.id, notification.id), links) }
    }

    @Test
    fun marketingRowAndActionWaitForConsentCheckBeforeReadingOrOpening() {
        val offer = notification.copy(category = "marketing")
        val state = mutableStateOf(InboxState(items = listOf(offer), unreadCount = 1, needsSignIn = false))
        val reads = mutableListOf<String>()
        val checks = mutableListOf<NotificationItem>()
        render(state, onRead = { reads += it }, onOpen = { checks += it })
        compose.onNodeWithText(offer.title).performClick()
        compose.onNodeWithText("Open").performClick()
        val plainOffer = offer.copy(link = null)
        compose.runOnIdle { state.value = state.value.copy(items = listOf(plainOffer)) }
        compose.onNodeWithText(plainOffer.title).performClick()
        compose.onNodeWithText("Close").assertDoesNotExist()
        compose.runOnIdle {
            assertEquals(emptyList<String>(), reads)
            assertEquals(listOf(offer, offer, plainOffer), checks)
        }
    }

    @Test
    fun cacheRemainsReadableOfflineAndRetryIsAvailable() {
        var retries = 0
        val state = mutableStateOf(InboxState(
            items = listOf(notification.copy(link = null)),
            unreadCount = 1,
            needsSignIn = false,
            offline = true,
            error = InboxError.OFFLINE,
            pendingReadCount = 1
        ))
        render(state, onRefresh = { retries++ })
        compose.onNodeWithText("No connection. Showing saved notifications; changes will sync when connected.")
            .assertIsDisplayed()
        compose.onNodeWithText("Try again").performClick()
        compose.runOnIdle { assertEquals(1, retries) }
        saveScreenshot("inbox-en-offline")
        compose.onNodeWithText(notification.title).performClick()
        compose.onNodeWithText("Close").performClick()
        compose.runOnIdle { state.value = InboxState(needsSignIn = false) }
        compose.onNodeWithText("No notifications yet").assertIsDisplayed()
        saveScreenshot("inbox-en-empty")
    }

    @Test
    fun expiredSessionAndOlderServerOfferRecovery() {
        var signIns = 0
        val state = mutableStateOf(InboxState(needsSignIn = true, error = InboxError.SESSION_EXPIRED))
        render(state, onSignIn = { signIns++ })
        compose.onNodeWithText("Sign in again to sync your notification history.").assertIsDisplayed()
        compose.onNodeWithText("Sign in").performClick()
        compose.runOnIdle {
            assertEquals(1, signIns)
            state.value = InboxState(needsSignIn = false, unavailable = true, error = InboxError.UNAVAILABLE)
        }
        compose.onNodeWithText("Notification history is temporarily unavailable on the server. Try again later.")
            .assertIsDisplayed()
        compose.onNodeWithText("Try again").assertIsDisplayed()
    }

    @Test
    fun readAllAndRefreshHaveExplicitAccessibleActions() {
        val boundaries = mutableListOf<String>()
        var refreshes = 0
        var settings = 0
        render(
            mutableStateOf(InboxState(items = listOf(notification), unreadCount = 1, needsSignIn = false)),
            onReadAll = { boundaries += it },
            onRefresh = { refreshes++ },
            onOpenSettings = { settings++ }
        )
        compose.onNodeWithText("Mark all as read").performClick()
        compose.onNodeWithContentDescription("Refresh notifications").performClick()
        compose.onNodeWithContentDescription("Settings").performClick()
        compose.runOnIdle {
            assertEquals(listOf(notification.id), boundaries)
            assertEquals(1, refreshes)
            assertEquals(1, settings)
        }
    }

    @Test
    fun allShippedLanguagesKeepActionsReachableWithLargeText() {
        val language = mutableStateOf("en")
        render(
            mutableStateOf(InboxState(items = listOf(notification), unreadCount = 1, needsSignIn = false)),
            language = language,
            fontScale = 2f
        )
        val languages = listOf(
            Triple("en", "Notifications", "Open"),
            Triple("ru", "Уведомления", "Открыть"),
            Triple("kk", "Хабарландырулар", "Ашу"),
            Triple("uz", "Bildirishnomalar", "Ochish")
        )
        for ((code, title, open) in languages) {
            compose.runOnIdle { language.value = code }
            compose.onNodeWithText(title).assertIsDisplayed()
            compose.onNodeWithText(open).performScrollTo().assertIsDisplayed()
            saveScreenshot("inbox-$code-large-text")
        }
    }

    @Test
    fun semanticColorsRemainReadableUnderDarkTheme() {
        render(
            mutableStateOf(InboxState(items = listOf(notification), unreadCount = 1, needsSignIn = false)),
            dark = true
        )
        compose.onNodeWithText(notification.title).assertIsDisplayed()
        compose.onNodeWithText("Open").assertIsDisplayed()
        saveScreenshot("inbox-en-dark-theme")
    }

    @Test
    fun pushWithoutLinkShowsItsMessageEvenOutsideTheCurrentPage() {
        val earlierMessage = notification.copy(id = "earlier-fixture", title = "An earlier message", link = null)
        render(
            mutableStateOf(InboxState(needsSignIn = false)),
            openedNotification = earlierMessage
        )
        compose.onNodeWithText(earlierMessage.title).assertIsDisplayed()
        compose.onNodeWithText(earlierMessage.body).assertIsDisplayed()
        compose.onNodeWithText("Close").performClick()
        compose.onNodeWithText("No notifications yet").assertIsDisplayed()
    }

    @Test
    fun dismissedPushMessageDoesNotReplayWhenInboxIsEnteredAgain() {
        val message = notification.copy(id = "outside-page-fixture", title = "An earlier message", link = null)
        val opened = mutableStateOf<NotificationItem?>(message)
        val screenGeneration = mutableStateOf(0)
        val dismissed = mutableListOf<String>()
        render(
            mutableStateOf(InboxState(needsSignIn = false)),
            openedNotificationState = opened,
            screenGeneration = screenGeneration,
            onOpenedNotificationDismissed = {
                dismissed += it
                opened.value = null
            }
        )
        compose.onNodeWithText(message.title).assertIsDisplayed()
        compose.onNodeWithText("Close").performClick()
        compose.runOnIdle {
            assertEquals(listOf(message.id), dismissed)
            screenGeneration.value++
        }
        compose.onNodeWithText(message.title).assertDoesNotExist()
        compose.onNodeWithText("No notifications yet").assertIsDisplayed()
    }

    @Test
    fun openedPushMessageIsConsumedBeforeItsLinkAction() {
        val opened = mutableStateOf<NotificationItem?>(notification)
        val screenGeneration = mutableStateOf(0)
        var opens = 0
        render(
            mutableStateOf(InboxState(needsSignIn = false)),
            openedNotificationState = opened,
            screenGeneration = screenGeneration,
            onOpenedNotificationDismissed = { opened.value = null },
            onOpen = {
                assertEquals(null, opened.value)
                opens++
            }
        )
        compose.onNodeWithText("Open").performClick()
        compose.runOnIdle {
            assertEquals(1, opens)
            screenGeneration.value++
        }
        compose.onNodeWithText(notification.title).assertDoesNotExist()
    }

    private fun render(
        state: MutableState<InboxState>,
        language: MutableState<String> = mutableStateOf("en"),
        fontScale: Float = 1f,
        dark: Boolean = false,
        onRefresh: () -> Unit = {},
        onRead: (String) -> Unit = {},
        onReadAll: (String) -> Unit = {},
        onOpen: (NotificationItem) -> Unit = {},
        onSignIn: () -> Unit = {},
        openedNotification: NotificationItem? = null,
        openedNotificationState: MutableState<NotificationItem?> = mutableStateOf(openedNotification),
        screenGeneration: MutableState<Int> = mutableStateOf(0),
        onOpenedNotificationDismissed: (String) -> Unit = {},
        onOpenSettings: () -> Unit = {}
    ) {
        compose.setContent {
            val base = LocalContext.current
            val configuration = Configuration(base.resources.configuration).apply {
                setLocale(Locale.forLanguageTag(language.value))
                this.fontScale = fontScale
            }
            val context = base.createConfigurationContext(configuration)
            CompositionLocalProvider(
                LocalContext provides context,
                LocalConfiguration provides configuration,
                LocalDensity provides Density(base.resources.displayMetrics.density, fontScale)
            ) {
                AIReplyTheme {
                    val content: @androidx.compose.runtime.Composable () -> Unit = {
                        key(screenGeneration.value) {
                            InboxScreen(
                                state = state.value,
                                onBack = {},
                                onRefresh = onRefresh,
                                onLoadMore = {},
                                onRead = onRead,
                                onReadAll = onReadAll,
                                onOpenLink = onOpen,
                                onSignIn = onSignIn,
                                openedNotification = openedNotificationState.value,
                                onOpenedNotificationDismissed = onOpenedNotificationDismissed,
                                onOpenSettings = onOpenSettings
                            )
                        }
                    }
                    if (dark) {
                        CompositionLocalProvider(LocalExtraColors provides LocalExtraColors.current.copy(
                            textSecondary = Color(0xFFB5B5BA),
                            textTertiary = Color(0xFF8E8E93)
                        )) {
                            MaterialTheme(colorScheme = darkColorScheme(), content = content)
                        }
                    } else content()
                }
            }
        }
    }

    private fun saveScreenshot(name: String) {
        compose.waitForIdle()
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val folder = File(context.getExternalFilesDir(null), "inbox-evidence").apply { mkdirs() }
        File(folder, "$name.png").outputStream().use { stream ->
            compose.onRoot().captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, stream)
        }
    }
}
