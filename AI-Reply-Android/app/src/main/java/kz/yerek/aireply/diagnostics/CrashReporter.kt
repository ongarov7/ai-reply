package kz.yerek.aireply.diagnostics

import android.content.Context
import android.content.SharedPreferences
import android.os.Build
import android.os.Process
import android.os.SystemClock
import androidx.annotation.RequiresApi
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kz.yerek.aireply.BuildConfig
import kz.yerek.aireply.data.BackendEnvironment
import kz.yerek.aireply.data.account.ApiClient
import kz.yerek.aireply.data.account.ApiException
import kotlin.concurrent.thread

/**
 * Crash summaries for the operator's alert channel.
 *
 * There is no crash SDK in this app: the keyboard has to stay light. An
 * uncaught exception is reduced to the class of its root cause and the first
 * frame inside our own package, written synchronously before the process dies,
 * and sent to `POST /api/v1/client-errors` on the next start, where the server
 * turns it into a Telegram alert. Hangs and native crashes, which never reach
 * the handler, come from Android's own records ([ProcessExits]). Never the
 * exception message (it can quote what the person typed), never a token.
 *
 * The names stay readable in a release build because of proguard-rules.pro.
 */
object CrashReporter {

    /** Where a summary waits for the next start. */
    interface Store {
        fun load(): Pending?
        fun save(pending: Pending)
        fun clear()

        /** When the newest of Android's records already reported was made. */
        var exitsReportedUntil: Long
    }

    /**
     * [version] is the build that crashed; the one that reports it may be
     * newer. [atLaunch]: it had only just started.
     */
    data class Pending(
        val code: String,
        val detail: String,
        val count: Int,
        val version: String,
        val atLaunch: Boolean
    )

    /** A crash this soon after the process started may repeat before any request gets out. */
    private const val LAUNCH_WINDOW_MS = 5_000L

    /** How long the start after such a crash waits for its report. */
    private const val LAUNCH_WAIT_MS = 2_000L

    private const val OWN_PACKAGE = "kz.yerek.aireply"

    /** "1.2.9 (13)": the number picks the R8 mapping, the word keeps a developer's crash apart from a customer's. */
    internal val version: String =
        "${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})" + if (BuildConfig.DEBUG) " debug" else ""

    /**
     * Once per process, from the application's attachBaseContext: summarises a
     * crash from here on, and sends what earlier runs left on its own thread.
     *
     * After a crash at launch the app may crash again before a request gets
     * out, start after start, and nobody would ever hear of it. So the start
     * after one waits for the report, [LAUNCH_WAIT_MS] at most, before the app
     * builds anything else.
     */
    fun start(context: Context) {
        val store = PreferencesStore(context)
        Thread.setDefaultUncaughtExceptionHandler(Handler(store, Thread.getDefaultUncaughtExceptionHandler()))
        val launchCrash = store.load()?.takeIf { it.atLaunch }
        // One waiting start per crash, also when the server cannot be reached.
        launchCrash?.let { store.save(it.copy(atLaunch = false)) }
        val sender = thread(name = "crash-report") {
            runCatching {
                runBlocking {
                    sendPending(store, ::post)
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                        sendExits(store, ProcessExits.ofThisBuild(context), ::post)
                    }
                }
            }
        }
        if (launchCrash != null) sender.join(LAUNCH_WAIT_MS)
    }

    internal class Handler(
        private val store: Store,
        private val previous: Thread.UncaughtExceptionHandler?
    ) : Thread.UncaughtExceptionHandler {
        override fun uncaughtException(thread: Thread, error: Throwable) {
            runCatching {
                val age = SystemClock.elapsedRealtime() - Process.getStartElapsedRealtime()
                record(store, error, atLaunch = age < LAUNCH_WINDOW_MS)
            }
            previous?.uncaughtException(thread, error)
        }
    }

    private suspend fun post(body: String) {
        ApiClient(BackendEnvironment.current.baseUrl).request("POST", "/api/v1/client-errors", body)
    }

    /** The root cause's class and our first frame: "IllegalStateException", "keyboard/ReplyKeyboardService onStartInput:120". */
    fun summary(error: Throwable): Pair<String, String> {
        val chain = generateSequence(error) { it.cause }.take(16).toList().asReversed()
        val code = chain.first().javaClass.name.substringAfterLast('.')
            .replace(Regex("[^A-Za-z0-9_.:/-]"), "_").ifEmpty { "Throwable" }
        return unbroken(code).take(80) to describe(chain.flatMap { it.stackTrace.asList() })
    }

    /**
     * Our first frame, else the innermost one. Slashes, not dots: the server
     * blanks what looks like a web address, and "android.app" does.
     */
    internal fun describe(frames: List<StackTraceElement>): String {
        val frame = frames.firstOrNull { it.className.startsWith("$OWN_PACKAGE.") } ?: frames.firstOrNull() ?: return ""
        val line = if (frame.lineNumber > 0) ":${frame.lineNumber}" else ""
        return unbroken(frame.className.removePrefix("$OWN_PACKAGE.").replace('.', '/') + " " + frame.methodName + line)
    }

    /**
     * The server also blanks 32 such characters in a row, as a possible token.
     * A longer name gets a slash before a capital letter:
     * "UninitializedPropertyAccess/Exception".
     */
    private fun unbroken(text: String): String = Regex("[A-Za-z0-9_:.-]{32,}").replace(text) { run ->
        buildString {
            var rest = run.value
            while (rest.length > 31) {
                val cut = (31 downTo 1).firstOrNull { rest[it].isUpperCase() } ?: 31
                append(rest, 0, cut).append('/')
                rest = rest.substring(cut)
            }
            append(rest)
        }
    }

    fun record(store: Store, error: Throwable, atLaunch: Boolean) {
        val (code, detail) = summary(error)
        val same = store.load()?.takeIf { it.code == code && it.detail == detail && it.version == version }
        store.save(Pending(code, detail, count = (same?.count ?: 0) + 1, version = version, atLaunch = atLaunch))
    }

    /** The request body; the phone's model is part of the detail. */
    fun body(
        code: String,
        detail: String,
        count: Int,
        version: String,
        osVersion: String = Build.VERSION.RELEASE.orEmpty(),
        device: String = "${Build.MANUFACTURER.orEmpty()} ${Build.MODEL.orEmpty()}"
    ): String = buildJsonObject {
        put("platform", "android")
        put("kind", "crash")
        put("code", code)
        put("detail", listOf(detail, device.trim()).filter { it.isNotEmpty() }.joinToString(" · "))
        put("count", count.coerceIn(1, 10000))
        put("app_version", version.filter { it.isLetterOrDigit() || it in " ._()+-" }.take(40))
        put("os_version", osVersion.filter { it.isLetterOrDigit() || it in " ._()+-" }.take(40))
    }.toString()

    /** The exception the last run died of. It stays for the next start until the server has answered. */
    suspend fun sendPending(store: Store, send: suspend (String) -> Unit) {
        val pending = store.load() ?: return
        if (!settled { send(body(pending.code, pending.detail, pending.count, pending.version)) }) return
        // A crash recorded while this one was on its way is the next start's.
        if (store.load() == pending) store.clear()
    }

    /** What Android recorded since the last report, oldest first. */
    @RequiresApi(Build.VERSION_CODES.R)
    internal suspend fun sendExits(store: Store, exits: List<ProcessExits.Exit>, send: suspend (String) -> Unit) {
        for (exit in exits.filter { it.at > store.exitsReportedUntil }.sortedBy { it.at }) {
            val code = ProcessExits.code(exit)
            if (code != null && !settled { send(body(code, ProcessExits.detail(exit), 1, version)) }) return
            store.exitsReportedUntil = exit.at
        }
    }

    /**
     * Delivered, or refused for good, so there is nothing to repeat. No
     * network, a full rate limit and a failing server are a reason to try
     * again on the next start.
     */
    private suspend fun settled(send: suspend () -> Unit): Boolean {
        val error = runCatching { send() }.exceptionOrNull() ?: return true
        val status = (error as? ApiException)?.httpStatus
        return status != null && status in 400..499 && status != 429
    }

    /** [context] is used as it is: in attachBaseContext the application has no applicationContext yet. */
    class PreferencesStore(context: Context, environment: BackendEnvironment = BackendEnvironment.current) : Store {
        private val prefs: SharedPreferences =
            context.getSharedPreferences(environment.storageName("aireply_crash_report"), Context.MODE_PRIVATE)

        override fun load(): Pending? {
            val code = prefs.getString("code", null) ?: return null
            return Pending(
                code = code,
                detail = prefs.getString("detail", "").orEmpty(),
                count = prefs.getInt("count", 1),
                version = prefs.getString("version", "").orEmpty(),
                atLaunch = prefs.getBoolean("at_launch", false)
            )
        }

        // commit() throughout: a crashing process dies before apply() has
        // written, and one killed right after a report would send it twice.
        override fun save(pending: Pending) {
            prefs.edit().putString("code", pending.code).putString("detail", pending.detail)
                .putInt("count", pending.count).putString("version", pending.version)
                .putBoolean("at_launch", pending.atLaunch).commit()
        }

        override fun clear() {
            prefs.edit().clear().putLong("exits_reported_until", exitsReportedUntil).commit()
        }

        override var exitsReportedUntil: Long
            get() = prefs.getLong("exits_reported_until", 0)
            set(value) {
                prefs.edit().putLong("exits_reported_until", value).commit()
            }
    }
}
