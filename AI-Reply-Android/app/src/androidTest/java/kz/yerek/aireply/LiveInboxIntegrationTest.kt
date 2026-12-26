package kz.yerek.aireply

import android.app.NotificationManager
import android.content.Context
import android.system.Os
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kz.yerek.aireply.data.account.AccountSessionDto
import kz.yerek.aireply.data.account.ApiClient
import kz.yerek.aireply.inbox.HttpInboxDataSource
import kz.yerek.aireply.inbox.NotificationItem
import kz.yerek.aireply.push.InstallationRegistrar
import kz.yerek.aireply.push.NotificationPermission
import kz.yerek.aireply.push.PushSupport
import kz.yerek.aireply.ui.feature.onboarding.OnboardingFlow
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import java.security.MessageDigest
import java.time.Instant

/**
 * Explicitly invoked, real-backend checks on the developer's emulator. No
 * credentials, fixtures or alternate network paths are compiled into the app.
 *
 * Run with `-e phase setup`, followed by an explicitly addressed self-test
 * from the admin panel. Supply only its new IDs in the app-private
 * expected-notification-ids.private.json before `verify-single` / `verify`.
 * `capture-boundary` then another self-test before `verify-read-all` also
 * checks that a newly received message remains unread past the saved boundary.
 * No phase sends messages or enables notification / marketing consent.
 */
@RunWith(AndroidJUnit4::class)
class LiveInboxIntegrationTest {
    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }

    @Test fun exerciseExplicitReviewAccount() = runBlocking {
        val phase = InstrumentationRegistry.getArguments().getString("phase")
        assumeTrue("Live verification requires an explicit phase and a private review session", phase in PHASES)
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val services = AIReplyApplication.services(context)
        val report = linkedMapOf<String, JsonPrimitive>("phase" to JsonPrimitive(phase))
        if (phase in LOCAL_PHASES) {
            withTimeout(60_000) {
                withContext(Dispatchers.Main) {
                    assertTrue("The isolated emulator needs its existing secure review session", services.accountCredentials.isSignedIn)
                    when (phase) {
                        "prepare-ui" -> {
                            // Local onboarding only. No adoption, account reset,
                            // legal acceptance or notification consent changes.
                            services.deviceState.completeOnboarding(OnboardingFlow.CURRENT_VERSION, skipped = true)
                            report["local_onboarding_prepared"] = JsonPrimitive(true)
                        }
                        "export-access" -> {
                            // The app's single AccountSession owns any necessary
                            // token refresh. The host receives access only.
                            val access = services.accountSession.accessToken()
                            val expiry = services.settings.accessTokenExpiry
                            val baseline = readPrivate(context, BASELINE)
                            writePrivate(context, ACCESS, buildJsonObject {
                                put("access_token", access)
                                put("expires_at_unix", expiry / 1000)
                                put("user_id", requireNotNull(baseline["user_id"]))
                                put("base_url", BuildConfig.BACKEND_BASE_URL)
                            })
                            report["access_exported_privately"] = JsonPrimitive(true)
                            report["access_remaining_seconds"] = JsonPrimitive(((expiry - System.currentTimeMillis()) / 1000).coerceAtLeast(0))
                        }
                        "inspect-shade", "tap-newest", "tap-oldest" -> inspectOrTapRealNotification(context, requireNotNull(phase), report)
                    }
                }
            }
            finishReport(context, report)
            return@runBlocking
        }
        withTimeout(120_000) {
            withContext(Dispatchers.Main) {
                if (phase == "setup") adoptProvidedSession(context, services)
                assertTrue("The isolated emulator needs the prepared review session", services.accountCredentials.isSignedIn)
                services.account.bootstrap()
                services.account.refresh()
                val account = services.account.state.value
                assertTrue("Review session could not be restored", account.isSignedIn)
                val userId = account.user?.id
                assertNotNull("The backend must verify the review account before testing history", userId)
                val verifiedUserId = requireNotNull(userId)
                if (phase != "setup") {
                    val baseline = readPrivate(context, BASELINE)
                    assertTrue("The emulator session changed since setup", baseline["user_id"]?.jsonPrimitive?.content == verifiedUserId)
                }
                services.inbox.selectAccount(verifiedUserId)
                services.inbox.refresh()
                assertFalse("History returned an expired session", services.inbox.state.value.needsSignIn)
                assertFalse("Production history API is unavailable", services.inbox.state.value.unavailable)
                assertTrue("Production history refresh failed", services.inbox.state.value.error == null)
                val source = HttpInboxDataSource(
                    client = { ApiClient(BuildConfig.BACKEND_BASE_URL) },
                    session = services.accountSession,
                    currentUserId = { services.inboxAccountId }
                )
                val items = allItems(source, verifiedUserId)
                report["item_count"] = JsonPrimitive(items.size)
                report["unread_count"] = JsonPrimitive(services.inbox.state.value.unreadCount)

                when (phase) {
                    "setup" -> {
                        writePrivate(context, BASELINE, buildJsonObject {
                            put("user_id", verifiedUserId)
                            put("started_at", Instant.now().toString())
                            put("ids", JsonArray(items.map { JsonPrimitive(it.id) }))
                            put("unread_count", services.inbox.state.value.unreadCount)
                        })
                        capturePermittedFcmToken(context, services, account.hasAcceptedLegal, report)
                    }
                    "capture-boundary" -> {
                        val expected = expectedIds(context, items)
                        val newest = items.firstOrNull()
                        assertTrue("Capture a newly sent test message as the visible boundary", newest?.id in expected)
                        writePrivate(context, BOUNDARY, buildJsonObject { put("through_id", requireNotNull(newest).id) })
                        report["boundary_hash"] = JsonPrimitive(hash(requireNotNull(newest).id))
                    }
                    "verify-single", "verify", "verify-read-all" -> {
                        val expected = expectedIds(context, items)
                        if (phase != "verify-read-all") verifySingle(source, verifiedUserId, items, expected, report)
                        if (phase != "verify-single") verifyAll(context, source, verifiedUserId, items, expected, report)
                        services.inbox.refresh()
                        report["final_unread_count"] = JsonPrimitive(services.inbox.state.value.unreadCount)
                    }
                }
            }
        }
        finishReport(context, report)
    }

    private fun inspectOrTapRealNotification(
        context: Context,
        phase: String,
        report: MutableMap<String, JsonPrimitive>
    ) {
        val baseline = readPrivate(context, BASELINE)["ids"]!!.jsonArray.mapTo(HashSet()) { it.jsonPrimitive.content }
        val expected = readPrivate(context, EXPECTED)["ids"]!!.jsonArray.mapTo(LinkedHashSet()) { it.jsonPrimitive.content }
        assertTrue("Pin the new self-test IDs before inspecting the notification shade", expected.isNotEmpty())
        assertTrue("Do not inspect or tap preexisting review notifications", expected.none { it in baseline })
        val active = requireNotNull(context.getSystemService(NotificationManager::class.java)).activeNotifications
        val matched = active.mapNotNull { notification ->
            val id = expected.firstOrNull { candidate ->
                notification.tag == candidate || notification.tag == "FCM-Notification:$candidate"
            }
            id?.let { notification to it }
        }
        report["active_notification_count"] = JsonPrimitive(active.size)
        report["expected_matched_count"] = JsonPrimitive(matched.size)
        report["matched_id_hashes"] = JsonPrimitive(matched.sortedBy { it.first.postTime }.joinToString(",") { hash(it.second) })
        if (phase == "inspect-shade") return
        assertTrue("No pinned self-test notification is currently visible in the system shade", matched.isNotEmpty())
        val selected = if (phase == "tap-newest") matched.maxByOrNull { it.first.postTime }
            else matched.minByOrNull { it.first.postTime }
        val (notification, id) = requireNotNull(selected)
        val actualContentIntent = notification.notification.contentIntent
        assertNotNull("The real system notification needs its own content PendingIntent", actualContentIntent)
        // Invoke exactly the PendingIntent installed by FCM / PushNotifier.
        // No payload reconstruction or explicit test launch Intent is used.
        requireNotNull(actualContentIntent).send()
        report["content_intent_sent"] = JsonPrimitive(true)
        report["tapped_id_hash"] = JsonPrimitive(hash(id))
        report["used_fcm_sdk_tag_prefix"] = JsonPrimitive(notification.tag != id)
    }

    private fun finishReport(context: Context, report: Map<String, JsonPrimitive>) {
        val safeReport = JsonObject(report)
        writePrivate(context, REPORT, safeReport)
        // Metadata only; no tokens, contacts, text, actual IDs or destinations.
        println("LIVE_INBOX_REPORT $safeReport")
    }

    private fun adoptProvidedSession(context: Context, services: ServiceLocator) {
        val file = File(context.filesDir, SESSION)
        assertTrue("Copy the private AccountSessionDto with run-as before setup", file.isFile)
        val session = runCatching { json.decodeFromString(AccountSessionDto.serializer(), file.readText()) }
            .getOrElse { throw AssertionError("The prepared private session has an invalid shape") }
        assertTrue("Review session must already include remote legal consent", session.legalConsent != null)
        services.accountSession.adopt(session)
        // Refresh rotation is exclusively owned by AccountSession from now on.
        // The secure store remains usable for later phases and app restarts.
        assertTrue("Remove the temporary plaintext session after adoption", file.delete())
    }

    private suspend fun capturePermittedFcmToken(
        context: Context,
        services: ServiceLocator,
        legalAccepted: Boolean,
        report: MutableMap<String, JsonPrimitive>
    ) {
        val allowed = legalAccepted && NotificationPermission.canPost(context)
        report["existing_legal_accepted"] = JsonPrimitive(legalAccepted)
        report["notifications_allowed"] = JsonPrimitive(NotificationPermission.canPost(context))
        if (!allowed) {
            report["fcm_status"] = JsonPrimitive("not_requested_without_existing_consent_and_permission")
            return
        }
        services.push.onAppLaunched()
        services.push.onResume()
        when (val result = withTimeout(45_000) { PushSupport.fetchToken(context) }) {
            is PushSupport.TokenResult.Token -> {
                services.push.onNewToken(result.value)
                val registration = services.push.registrar.syncOnce()
                val response = (registration as? InstallationRegistrar.Outcome.Synced)?.response
                report["installation_synced"] = JsonPrimitive(
                    registration is InstallationRegistrar.Outcome.Synced || registration is InstallationRegistrar.Outcome.UpToDate)
                report["fcm_status"] = JsonPrimitive("token_acquired")
                response?.let {
                    report["installation_attached"] = JsonPrimitive(it.attached)
                    report["push_available"] = JsonPrimitive(it.pushAvailable)
                    report["push_status"] = JsonPrimitive(it.pushStatus)
                }
                writePrivate(context, FCM, buildJsonObject {
                    put("token", result.value)
                    put("installation_id", services.clientContext.installationId)
                    put("user_id", requireNotNull(services.account.state.value.user).id)
                })
                services.push.preferences.load()
                report["marketing_already_enabled"] = JsonPrimitive(services.push.preferences.state.value.isOn("marketing"))
            }
            PushSupport.TokenResult.Failed -> report["fcm_status"] = JsonPrimitive("firebase_token_unavailable")
            PushSupport.TokenResult.Unsupported -> report["fcm_status"] = JsonPrimitive("firebase_not_configured")
        }
    }

    private fun expectedIds(context: Context, items: List<NotificationItem>): Set<String> {
        val baseline = readPrivate(context, BASELINE)["ids"]!!.jsonArray.mapTo(HashSet()) { it.jsonPrimitive.content }
        val ids = readPrivate(context, EXPECTED)["ids"]!!.jsonArray.mapTo(LinkedHashSet()) { it.jsonPrimitive.content }
        assertTrue("Explicitly identify the newly sent self-test records", ids.isNotEmpty())
        assertTrue("Existing review history must never be marked as part of this test", ids.none { it in baseline })
        assertTrue("Every test ID must belong to this account's server history", ids.all { id -> items.any { it.id == id } })
        return ids
    }

    private suspend fun verifySingle(
        source: HttpInboxDataSource,
        accountId: String,
        items: List<NotificationItem>,
        expected: Set<String>,
        report: MutableMap<String, JsonPrimitive>
    ) {
        val id = items.last { it.id in expected }.id
        val before = source.detail(accountId, id)
        source.read(accountId, id)
        val first = source.detail(accountId, id)
        source.read(accountId, id)
        val second = source.detail(accountId, id)
        assertTrue("A new test record must become read", first.isRead)
        assertTrue("Repeated read must preserve its first read timestamp", first.readAt == second.readAt)
        report["single_read_idempotent"] = JsonPrimitive(true)
        report["single_was_unread"] = JsonPrimitive(!before.isRead)
        report["single_id_hash"] = JsonPrimitive(hash(id))
    }

    private suspend fun verifyAll(
        context: Context,
        source: HttpInboxDataSource,
        accountId: String,
        items: List<NotificationItem>,
        expected: Set<String>,
        report: MutableMap<String, JsonPrimitive>
    ) {
        // Read-all may touch old rows only when they were read already.
        assertTrue("Do not alter unrelated unread review history", items.none { !it.isRead && it.id !in expected })
        val saved = File(context.filesDir, BOUNDARY)
        val through = if (saved.isFile) readPrivate(context, BOUNDARY)["through_id"]!!.jsonPrimitive.content
            else items.first().id
        assertTrue("Read-all boundary must itself be a new self-test message", through in expected)
        val index = items.indexOfFirst { it.id == through }
        assertTrue("Read-all boundary must be visible in authenticated history", index >= 0)
        val newBeforeBoundary = items.take(index).filter { !it.isRead }.map { it.id }.toSet()
        val first = source.readAll(accountId, through)
        val afterFirst = allItems(source, accountId)
        val firstTimestamps = afterFirst.filter { it.id in expected }.associate { it.id to it.readAt }
        val second = source.readAll(accountId, through)
        val afterSecond = allItems(source, accountId)
        assertTrue("Read-all must mark its boundary and older messages", afterSecond.dropWhile { it.id != through }.all { it.isRead })
        assertTrue("A newer test message must remain unread past the captured boundary",
            afterSecond.filter { it.id in newBeforeBoundary }.all { !it.isRead })
        assertTrue("Idempotent read-all must preserve the original read times",
            afterSecond.filter { it.id in expected }.all { firstTimestamps[it.id] == it.readAt })
        assertTrue("Stable test history must return the same remaining count", first.unreadCount == second.unreadCount)
        report["read_all_idempotent"] = JsonPrimitive(true)
        report["newer_messages_kept_unread"] = JsonPrimitive(newBeforeBoundary.size)
        report["read_all_unread_count"] = JsonPrimitive(second.unreadCount)
    }

    private suspend fun allItems(source: HttpInboxDataSource, accountId: String): List<NotificationItem> {
        val result = mutableListOf<NotificationItem>()
        var cursor: String? = null
        val seen = HashSet<String>()
        do {
            val page = source.page(accountId, 20, cursor)
            result += page.items
            cursor = page.nextCursor
            assertTrue("Server pagination must advance", cursor == null || seen.add(cursor))
            assertTrue("Integration fixture unexpectedly exceeds the safety cap", result.size <= 2000)
        } while (cursor != null)
        assertTrue("An account message must appear once across devices and pages", result.map { it.id }.distinct().size == result.size)
        return result
    }

    private fun readPrivate(context: Context, name: String): JsonObject =
        json.parseToJsonElement(File(context.filesDir, name).readText()).jsonObject

    private fun writePrivate(context: Context, name: String, body: JsonObject) {
        File(context.filesDir, name).also { it.writeText(body.toString()); Os.chmod(it.absolutePath, 0x180) }
    }

    private fun hash(value: String): String = MessageDigest.getInstance("SHA-256")
        .digest(value.toByteArray()).take(6).joinToString("") { "%02x".format(it) }

    companion object {
        private val LOCAL_PHASES = setOf("prepare-ui", "export-access", "inspect-shade", "tap-newest", "tap-oldest")
        private val PHASES = setOf("setup", "capture-boundary", "verify-single", "verify-read-all", "verify") + LOCAL_PHASES
        private const val SESSION = "review-session.private.json"
        private const val BASELINE = "live-inbox-baseline.private.json"
        private const val EXPECTED = "expected-notification-ids.private.json"
        private const val BOUNDARY = "live-inbox-boundary.private.json"
        private const val FCM = "fcm-token.private.json"
        private const val ACCESS = "live-access.private.json"
        private const val REPORT = "live-inbox-report.private.json"
    }
}
