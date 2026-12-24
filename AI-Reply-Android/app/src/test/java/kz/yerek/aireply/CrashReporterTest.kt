package kz.yerek.aireply

import android.app.ApplicationExitInfo
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kz.yerek.aireply.data.account.ApiError
import kz.yerek.aireply.data.account.ApiException
import kz.yerek.aireply.diagnostics.CrashReporter
import kz.yerek.aireply.diagnostics.ProcessExits
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class CrashReporterTest {

    private class MemoryStore : CrashReporter.Store {
        var pending: CrashReporter.Pending? = null
        override var exitsReportedUntil = 0L
        override fun load() = pending
        override fun save(pending: CrashReporter.Pending) { this.pending = pending }
        override fun clear() { pending = null }
    }

    private val store = MemoryStore()
    private val sent = mutableListOf<JsonObject>()
    private val server: suspend (String) -> Unit = { sent += Json.parseToJsonElement(it).jsonObject }

    private fun JsonObject.text(key: String) = getValue(key).jsonPrimitive.content
    private fun frame(name: String, method: String, line: Int) = StackTraceElement(name, method, "SourceFile", line)
    private fun refused(status: Int?): suspend (String) -> Unit = { throw ApiException(ApiError.Server, status) }

    private fun crash(): Throwable {
        val root = IllegalStateException("secret text the person typed")
        root.stackTrace = arrayOf(
            frame("java.util.ArrayList", "get", 437),
            frame("kz.yerek.aireply.keyboard.ReplyKeyboardService", "onStartInput", 120)
        )
        return RuntimeException("wrapper", root)
    }

    private fun record(error: Throwable = crash(), atLaunch: Boolean = false) =
        CrashReporter.record(store, error, atLaunch)

    // ---------------------------------------------------------- an exception

    @Test
    fun summaryKeepsTheRootClassAndOurFrameButNeverTheMessage() = runTest {
        assertEquals("IllegalStateException" to "keyboard/ReplyKeyboardService onStartInput:120", CrashReporter.summary(crash()))
        record()
        record()
        CrashReporter.sendPending(store, server)

        val body = sent.single()
        assertFalse(body.toString().contains("secret"))
        assertEquals("android", body.text("platform"))
        assertEquals("crash", body.text("kind"))
        assertEquals(CrashReporter.version, body.text("app_version"))
        assertEquals(2, body.getValue("count").jsonPrimitive.int)
        assertNull(store.pending)
    }

    @Test
    fun aDifferentCrashStartsItsOwnCount() {
        record()
        record(NullPointerException())
        assertEquals("NullPointerException" to 1, store.pending!!.run { code to count })
    }

    @Test
    fun aCrashIsReportedUnderTheBuildThatCrashedAfterAnUpdate() = runTest {
        store.pending = CrashReporter.Pending("NullPointerException", "MainActivity onCreate:9", 1, "1.2.8 (12)", atLaunch = false)
        CrashReporter.sendPending(store, server)
        assertEquals("1.2.8 (12)", sent.single().text("app_version"))
    }

    @Test
    fun theModelOfThePhoneFollowsTheFrame() {
        fun detail(frame: String, device: String) =
            Json.parseToJsonElement(CrashReporter.body("X", frame, 1, "1", "16", device)).jsonObject.text("detail")
        assertEquals("MainActivity onCreate:9 · samsung SM-F956B", detail("MainActivity onCreate:9", "samsung SM-F956B"))
        assertEquals("samsung SM-F956B", detail("", "samsung SM-F956B"))
    }

    /**
     * What the server does to a report before it reaches Telegram: `code` has
     * a format, and anything like a token or a link is blanked
     * (client_errors_handlers.go, alerts.go). Real names have to get through.
     */
    @Test
    fun longNamesAndFrameworkFramesReachTelegramUnblanked() {
        val codeFormat = Regex("^[A-Za-z0-9_.:/-]{1,80}$")
        val token = Regex("""[A-Za-z0-9_\-:.]{32,}""")
        val link = Regex(
            """(?i)\b(?:https?://|www\.)\S+|\b[a-z0-9-]+(?:\.[a-z0-9-]+)*\.(?:com|net|org|kz|ru|io|me|app|xyz|top|link|info)\b\S*"""
        )
        fun assertReadable(text: String) {
            assertFalse(text, token.containsMatchIn(text))
            assertFalse(text, link.containsMatchIn(text))
        }

        val (code, _) = CrashReporter.summary(UninitializedPropertyAccessException("x"))
        assertEquals("UninitializedPropertyAccess/Exception", code)
        assertTrue(codeFormat.matches(code))
        assertReadable(code)

        for (name in listOf(
            "android.app.RemoteServiceException\$ForegroundServiceDidNotStartInTimeException",
            "android.app.ActivityThread",
            "java.io.FileInputStream",
            "com.google.android.gms.common.api.internal.BasePendingResult",
            "kz.yerek.aireply.voice.VoiceTranscriptionServiceConnectionLifecycle\$onServiceConnected$1",
            "kz.yerek.aireply.lowercasenamewithoutanycapitallettersatall"
        )) {
            assertReadable(CrashReporter.describe(listOf(frame(name, "refreshSuggestionsForTheCurrentWordAgain", 1234))))
        }
        assertEquals("android/app/ActivityThread main:7", CrashReporter.describe(listOf(frame("android.app.ActivityThread", "main", 7))))
        assertEquals("", CrashReporter.describe(emptyList()))
    }

    // -------------------------------------------------------------- delivery

    @Test
    fun aReportOutlivesNoNetworkAndABusyServerButNotARefusal() = runTest {
        record()
        for (status in listOf(null, 503, 429)) repeat(4) { CrashReporter.sendPending(store, refused(status)) }
        assertEquals("IllegalStateException", store.pending!!.code)
        CrashReporter.sendPending(store, refused(400))
        assertNull("refused for good: repeating it would not help", store.pending)
    }

    @Test
    fun aCrashWhileTheLastOneIsBeingSentWaitsForTheNextStart() = runTest {
        record()
        CrashReporter.sendPending(store) { record(NullPointerException(), atLaunch = true) }
        assertEquals("NullPointerException", store.pending!!.code)
    }

    @Test
    fun theStoreKeepsEveryFieldAndClearingKeepsTheExitMark() {
        val preferences = InMemoryPreferences()
        val context = object : android.content.ContextWrapper(null) {
            override fun getSharedPreferences(name: String, mode: Int) = preferences
        }
        val stored = CrashReporter.PreferencesStore(context)
        val pending = CrashReporter.Pending("X", "MainActivity onCreate:9", 3, "1.2.9 (13)", atLaunch = true)
        stored.save(pending)
        stored.exitsReportedUntil = 77L
        assertEquals(pending, CrashReporter.PreferencesStore(context).load())
        stored.clear()
        assertNull(stored.load())
        assertEquals(77L, stored.exitsReportedUntil)
    }

    // --------------------------------------------------- Android's own record

    private fun exit(reason: Int, at: Long, status: Int = 0, trace: String? = null) =
        ProcessExits.Exit(reason, status, at) { trace?.byteInputStream() }

    private val hang = """
        ----- pid 4321 at 2026-12-25 02:00:00.123456789+0500 -----
        Cmd line: kz.yerek.aireply

        "Signal Catcher" daemon prio=10 tid=6 Runnable
          at kz.yerek.aireply.voice.NotTheMainThread.run(SourceFile:1)

        "main" prio=5 tid=1 Sleeping
          | group="main" sCount=1 ucsCount=0 flags=1 obj=0x72ab self=0xb4
          at java.lang.Thread.sleep(Native method)
          - sleeping on <0x0a1b2c3d> (a java.lang.Object)
          at kz.yerek.aireply.data.settings.SettingsStore.warmUp(SourceFile:33)
          at kz.yerek.aireply.AIReplyApplication.onCreate(SourceFile:40)

        "crash-report" prio=5 tid=20 Native
          at kz.yerek.aireply.diagnostics.CrashReporter.start(SourceFile:5)
    """.trimIndent()

    @Test
    fun hangsAndNativeCrashesAreReportedOnceAndOrdinaryExitsNever() = runTest {
        val exits = listOf(
            exit(ApplicationExitInfo.REASON_CRASH_NATIVE, at = 30, status = 11),
            exit(ApplicationExitInfo.REASON_LOW_MEMORY, at = 25),
            exit(ApplicationExitInfo.REASON_ANR, at = 20, trace = hang),
            exit(ApplicationExitInfo.REASON_CRASH, at = 15),
            exit(ApplicationExitInfo.REASON_USER_REQUESTED, at = 10)
        )
        repeat(2) { CrashReporter.sendExits(store, exits, server) }

        assertEquals(listOf("ANR_NOT_RESPONDING", "NATIVE_CRASH:SIGSEGV"), sent.map { it.text("code") })
        assertEquals("data/settings/SettingsStore warmUp:33", sent.first().text("detail"))
        assertEquals(30L, store.exitsReportedUntil)
    }

    @Test
    fun anUnreachableServerKeepsTheRemainingExitsForTheNextStart() = runTest {
        val exits = listOf(
            exit(ApplicationExitInfo.REASON_INITIALIZATION_FAILURE, at = 10),
            exit(ApplicationExitInfo.REASON_ANR, at = 20)
        )
        CrashReporter.sendExits(store, exits) { body -> if (body.contains("ANR")) refused(null)(body) else server(body) }
        assertEquals(10L, store.exitsReportedUntil)
        CrashReporter.sendExits(store, exits, server)
        assertEquals(listOf("START_FAILED", "ANR_NOT_RESPONDING"), sent.map { it.text("code") })
    }

    @Test
    fun aHangOutsideOurCodeNamesTheInnermostFrameAndABrokenTraceNothing() {
        fun detail(trace: String?) = ProcessExits.detail(exit(ApplicationExitInfo.REASON_ANR, at = 1, trace = trace))
        assertEquals(
            "android/os/MessageQueue nativePollOnce",
            detail("\"main\" prio=5 tid=1 Native\n  at android.os.MessageQueue.nativePollOnce(Native method)\n  at android.os.Looper.loop(Looper.java:299)\n")
        )
        assertEquals("", detail("not a trace"))
        assertEquals("", detail(null))
    }
}
