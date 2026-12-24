package kz.yerek.aireply.diagnostics

import android.app.ActivityManager
import android.app.ApplicationExitInfo
import android.content.Context
import android.os.Build
import androidx.annotation.RequiresApi
import java.io.InputStream

/**
 * What Android itself recorded about the app's earlier processes (11 and up):
 * the deaths no exception handler sees. The app stopped responding, a native
 * crash, a start that never finished.
 *
 * Kotlin exceptions are [CrashReporter]'s own and are skipped here. So is
 * everything that is not a fault of the app: memory reclaimed by the system, a
 * force stop, an update.
 */
@RequiresApi(Build.VERSION_CODES.R)
internal object ProcessExits {

    /** One record. [trace] opens Android's thread dump, which exists for a hang only. */
    class Exit(val reason: Int, val status: Int, val at: Long, val trace: () -> InputStream? = { null })

    /** A thread dump runs to thousands of lines; the main thread is near its top. */
    private const val MAX_TRACE_LINES = 4_000

    /** "  at kz.yerek.aireply.MainActivity.onCreate(SourceFile:12)", "(Native method)", "(unavailable:12)". */
    private val TRACE_FRAME = Regex("""^\s+at ([^\s(]+)\.([^\s.(]+)\((?:[^():]*:(\d+)|[^()]*)\)""")

    /** The records of the installed build: an older one's say nothing about this version. */
    fun ofThisBuild(context: Context): List<Exit> {
        val installedAt = context.packageManager.getPackageInfo(context.packageName, 0).lastUpdateTime
        return context.getSystemService(ActivityManager::class.java)
            .getHistoricalProcessExitReasons(null, 0, 0)
            .filter { it.timestamp > installedAt }
            .map { Exit(it.reason, it.status, it.timestamp) { it.traceInputStream } }
    }

    /** Null when the process did not die of a fault, or [CrashReporter] recorded it itself. */
    fun code(exit: Exit): String? = when (exit.reason) {
        ApplicationExitInfo.REASON_ANR -> "ANR_NOT_RESPONDING"
        ApplicationExitInfo.REASON_CRASH_NATIVE -> "NATIVE_CRASH" + signal(exit.status)
        ApplicationExitInfo.REASON_INITIALIZATION_FAILURE -> "START_FAILED"
        else -> null
    }

    /** Where the main thread stood: our first frame, else the innermost one. */
    fun detail(exit: Exit): String =
        runCatching { exit.trace()?.bufferedReader()?.useLines(::mainThreadFrame) }.getOrNull().orEmpty()

    private fun mainThreadFrame(lines: Sequence<String>): String {
        val frames = lines.take(MAX_TRACE_LINES)
            .dropWhile { !it.startsWith("\"main\"") }
            .takeWhile { it.isNotBlank() }
            .mapNotNull { TRACE_FRAME.find(it)?.groupValues }
            .map { (_, className, method, line) -> StackTraceElement(className, method, null, line.toIntOrNull() ?: -1) }
        return CrashReporter.describe(frames.toList())
    }

    /** Named as iOS names them in its reports. */
    private fun signal(number: Int): String = when (number) {
        0 -> ""
        4 -> ":SIGILL"
        5 -> ":SIGTRAP"
        6 -> ":SIGABRT"
        7 -> ":SIGBUS"
        8 -> ":SIGFPE"
        11 -> ":SIGSEGV"
        else -> ":SIG$number"
    }
}
