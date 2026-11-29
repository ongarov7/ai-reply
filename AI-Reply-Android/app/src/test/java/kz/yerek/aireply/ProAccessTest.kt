package kz.yerek.aireply

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import kotlinx.coroutines.runBlocking
import kz.yerek.aireply.ai.AIConfiguration
import kz.yerek.aireply.ai.AIReplyError
import kz.yerek.aireply.ai.AIReplyException
import kz.yerek.aireply.ai.AIReplyService
import kz.yerek.aireply.ai.AccountComposeTransport
import kz.yerek.aireply.ai.AccountReplyTransport
import kz.yerek.aireply.ai.isProAccess
import kz.yerek.aireply.ai.proPlace
import kz.yerek.aireply.core.lang.AppLanguage
import kz.yerek.aireply.data.account.AccountUsageCache
import kz.yerek.aireply.data.account.ApiClient
import kz.yerek.aireply.data.account.ApiError
import kz.yerek.aireply.data.settings.SettingsStore
import kz.yerek.aireply.domain.model.ReplyConfiguration
import kz.yerek.aireply.keyboard.ui.offersRetry
import kz.yerek.aireply.support.FakeCredentials
import kz.yerek.aireply.support.FakeResponse
import kz.yerek.aireply.support.FakeServer
import kz.yerek.aireply.support.sessionOn
import kz.yerek.aireply.ui.feature.account.ExhaustedRules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Unlimited Pro serves one device per purchase platform: an App Store
 * purchase one iPhone, a Google Play purchase one Android phone, a website
 * purchase one computer. Its refusals must say so plainly - never "the
 * service is unavailable", and never a sign-out.
 *
 * Pro бір платформада бір құрылғыда: бас тарту себебі анық айтылады.
 */
class ProAccessTest {

    private fun envelope(code: String, details: String) =
        """{"error": {"code": "$code", "message": "ignored", "details": {$details}}}"""

    private val otherPlatform = envelope(
        "DAILY_LIMIT_REACHED",
        """"daily_limit": 0, "used_today": 0, "can_buy": true, "reason": "pro_other_platform", "pro_platforms": ["ios", "desktop"]"""
    )

    @Test
    fun `Pro device codes are about Pro, not the session`() {
        listOf(
            Triple("PRO_DEVICE_LIMIT_REACHED", ApiError.ProDeviceLimit, AIReplyError.ProDeviceLimit),
            Triple("PRO_DEVICE_REVOKED", ApiError.ProDeviceRevoked, AIReplyError.ProDeviceRevoked),
            Triple("PRO_DEVICE_IDENTITY_REQUIRED", ApiError.ProDeviceIdentity, AIReplyError.ProDeviceIdentity)
        ).forEach { (code, api, shown) ->
            for (status in listOf(409, 403)) {
                val mapped = ApiClient.mapServerError(status, envelope(code, """"device_category": "mobile", "allowed_devices": 1"""))
                assertEquals("$code $status", api, mapped)
                assertEquals("$code $status", shown, AccountReplyTransport.map(mapped))
                assertEquals("$code $status", shown, AccountComposeTransport.map(mapped))
            }
        }
    }

    @Test
    fun `a Pro bought for another platform keeps the limit's code and says where it works`() {
        val refused = ApiClient.mapServerError(429, otherPlatform) as ApiError.DailyLimitReached
        assertEquals(listOf("ios", "desktop"), refused.proPlatforms)
        assertTrue(refused.canBuy)
        assertEquals(AIReplyError.ProOtherPlatform(listOf("ios", "desktop")), AccountReplyTransport.map(refused))

        val monthly = ApiClient.mapServerError(
            429, envelope("MONTHLY_LIMIT_REACHED", """"reason": "pro_other_platform", "pro_platforms": ["android"]""")
        )
        assertEquals(AIReplyError.ProOtherPlatform(listOf("android")), AccountComposeTransport.map(monthly))

        val spent = ApiClient.mapServerError(429, envelope("DAILY_LIMIT_REACHED", """"daily_limit": 7, "used_today": 7""")) as ApiError.DailyLimitReached
        assertNull(spent.proPlatforms)
        assertEquals(AIReplyError.QuotaExhausted, AccountReplyTransport.map(spent))
    }

    @Test
    fun `Pro refusals never offer Try again and another platform opens the purchase sheet`() {
        val pro = listOf(
            AIReplyError.ProDeviceLimit, AIReplyError.ProDeviceRevoked, AIReplyError.ProDeviceIdentity,
            AIReplyError.ProOtherPlatform(listOf("ios"))
        )
        pro.forEach {
            assertTrue(it.toString(), it.isProAccess)
            assertFalse(it.toString(), it.offersRetry)
        }
        assertTrue(ExhaustedRules.isLimit(AIReplyError.ProOtherPlatform(listOf("desktop"))))
        listOf(AIReplyError.ProDeviceLimit, AIReplyError.ProDeviceRevoked, AIReplyError.ProDeviceIdentity)
            .forEach { assertFalse("buying again frees no place: $it", ExhaustedRules.isLimit(it)) }
        assertFalse(AIReplyError.QuotaExhausted.isProAccess)
        assertTrue(AIReplyError.ServiceUnavailable.offersRetry)
    }

    @Test
    fun `the refusal reaches the screen as Pro on another platform, with can_buy`() = runBlocking {
        val server = FakeServer { FakeResponse(429, otherPlatform) }
        val service = AIReplyService(
            configuration = AIConfiguration { true },
            nameTemplate = { template, _ -> template.id },
            accountTransport = { _, context ->
                AccountReplyTransport(
                    baseUrl = "https://example.test",
                    session = sessionOn(server, FakeCredentials("a", "r")),
                    usageCache = AccountUsageCache(SettingsStore(InMemoryPreferences())),
                    context = context,
                    clientFactory = { url, _ -> ApiClient(url, openConnection = server::open) }
                )
            }
        )
        val template = ReplyConfiguration.INITIAL.visibleTemplates.first()
        val request = AIReplyService.Request("Привет", template, ReplyConfiguration.INITIAL, AppLanguage.RUSSIAN)
        val failure = runCatching { service.generate(request) }.exceptionOrNull() as AIReplyException
        assertEquals(AIReplyError.ProOtherPlatform(listOf("ios", "desktop")), failure.error)
        assertTrue(failure.canBuy)
    }

    @Test
    fun `a 403 device limit keeps the session`() = runBlocking {
        val server = FakeServer { FakeResponse(403, envelope("PRO_DEVICE_LIMIT_REACHED", """"device_category": "mobile"""")) }
        val credentials = FakeCredentials("a", "r")
        val service = AIReplyService(
            configuration = AIConfiguration { true },
            nameTemplate = { template, _ -> template.id },
            accountTransport = { _, context ->
                AccountReplyTransport(
                    baseUrl = "https://example.test",
                    session = sessionOn(server, credentials),
                    usageCache = AccountUsageCache(SettingsStore(InMemoryPreferences())),
                    context = context,
                    clientFactory = { url, _ -> ApiClient(url, openConnection = server::open) }
                )
            }
        )
        val template = ReplyConfiguration.INITIAL.visibleTemplates.first()
        val request = AIReplyService.Request("Привет", template, ReplyConfiguration.INITIAL, AppLanguage.RUSSIAN)
        val failure = runCatching { service.generate(request) }.exceptionOrNull() as AIReplyException
        assertEquals(AIReplyError.ProDeviceLimit, failure.error)
        assertEquals("r", credentials.refreshToken)
        assertFalse("no refresh was attempted", server.requests.any { it.path.endsWith("/auth/refresh") })
    }

    @Test
    fun `the place where Pro works reads as one phrase`() {
        val names = mapOf(
            R.string.kb_pro_platform_ios to "iPhone", R.string.kb_pro_platform_android to "Android",
            R.string.kb_pro_platform_desktop to "компьютера", R.string.kb_pro_platform_mac to "Mac",
            R.string.kb_pro_platform_other to "другого устройства", R.string.kb_pro_platform_and to "и"
        )
        val text = { id: Int -> names.getValue(id) }
        assertEquals("компьютера", proPlace(listOf("desktop"), text))
        assertEquals("iPhone и компьютера", proPlace(listOf("ios", "desktop"), text))
        assertEquals("iPhone, Android и Mac", proPlace(listOf("ios", "android", "macos"), text))
        assertEquals("другого устройства", proPlace(listOf("watchos"), text))
        assertEquals("другого устройства", proPlace(emptyList(), text))
    }

    @Test
    fun `every language says it, with the place in the sentence`() {
        val keys = listOf(
            "kb_err_pro_device_limit", "kb_err_pro_device_revoked", "kb_err_pro_device_identity", "kb_err_pro_other_platform",
            "kb_pro_platform_ios", "kb_pro_platform_android", "kb_pro_platform_desktop", "kb_pro_platform_mac",
            "kb_pro_platform_other", "kb_pro_platform_and"
        )
        for (folder in listOf("values", "values-ru", "values-kk", "values-uz")) {
            val document = DocumentBuilderFactory.newInstance().newDocumentBuilder()
                .parse(File("src/main/res/$folder/strings_android.xml"))
            val nodes = document.getElementsByTagName("string")
            val strings = (0 until nodes.length).associate {
                val node = nodes.item(it) as org.w3c.dom.Element
                node.getAttribute("name") to node.textContent
            }
            keys.forEach { assertTrue("$folder/$it", strings[it].orEmpty().isNotBlank()) }
            assertTrue(folder, strings.getValue("kb_err_pro_other_platform").contains("%1\$s"))
            assertFalse(folder, strings.getValue("kb_err_pro_device_limit") == strings["kb_err_service_unavailable"])
        }
    }
}
