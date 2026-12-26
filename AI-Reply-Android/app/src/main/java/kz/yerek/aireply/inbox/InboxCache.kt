package kz.yerek.aireply.inbox

import kotlinx.serialization.json.Json
import java.io.File
import java.nio.file.Files
import java.nio.file.StandardCopyOption
import java.security.MessageDigest

data class InboxCacheKey(val environment: String, val accountId: String)

interface InboxCache {
    fun load(key: InboxCacheKey): InboxSnapshot?
    fun save(key: InboxCacheKey, snapshot: InboxSnapshot)
    fun clear(key: InboxCacheKey)
}

/**
 * Private local cache, outside Android backup. A reinstall restores history
 * from the server, never another installation's pending reads or credentials.
 */
class FileInboxCache(private val directory: File) : InboxCache {
    constructor(context: android.content.Context) : this(File(context.noBackupFilesDir, "notification_inbox"))

    @Synchronized
    override fun load(key: InboxCacheKey): InboxSnapshot? = runCatching {
        val file = file(key)
        if (!file.isFile || file.length() > MAX_CACHE_BYTES) return@runCatching null
        json.decodeFromString(InboxSnapshot.serializer(), file.readText())
            .takeIf { it.unreadCount >= 0 }
    }.getOrNull()

    @Synchronized
    override fun save(key: InboxCacheKey, snapshot: InboxSnapshot) {
        // Losing disk access must not lose the usable online inbox.
        runCatching {
            check(directory.isDirectory || directory.mkdirs())
            val destination = file(key)
            val temporary = File(directory, destination.name + ".tmp")
            val body = json.encodeToString(InboxSnapshot.serializer(), snapshot)
            if (body.toByteArray(Charsets.UTF_8).size > MAX_CACHE_BYTES) return
            temporary.outputStream().use { stream ->
                stream.write(body.toByteArray(Charsets.UTF_8))
                stream.fd.sync()
            }
            try {
                Files.move(temporary.toPath(), destination.toPath(), StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE)
            } catch (_: java.nio.file.AtomicMoveNotSupportedException) {
                Files.move(temporary.toPath(), destination.toPath(), StandardCopyOption.REPLACE_EXISTING)
            }
        }
    }

    @Synchronized
    override fun clear(key: InboxCacheKey) {
        runCatching { file(key).delete(); File(directory, file(key).name + ".tmp").delete() }
    }

    private fun file(key: InboxCacheKey): File {
        val bytes = (key.environment + "\u0000" + key.accountId).toByteArray(Charsets.UTF_8)
        val name = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
        return File(directory, "$name.json")
    }

    companion object {
        private const val MAX_CACHE_BYTES = 8L * 1024 * 1024
        private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }
    }
}
