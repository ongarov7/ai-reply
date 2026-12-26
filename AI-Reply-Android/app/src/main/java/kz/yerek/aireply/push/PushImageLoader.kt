package kz.yerek.aireply.push

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream
import java.net.HttpURLConnection
import java.net.URL

/** A bounded optional download. Text is already visible, and a failed image stays silent. */
object PushImageLoader {
    private const val MAX_BYTES = 1024 * 1024

    suspend fun load(payload: PushPayload): Bitmap? = withContext(Dispatchers.IO) {
        val address = AppLinks.marketingImage(payload.marketingImage, payload.category) ?: return@withContext null
        val connection = try {
            URL(address).openConnection() as HttpURLConnection
        } catch (_: Exception) {
            return@withContext null
        }
        try {
            connection.instanceFollowRedirects = false
            connection.connectTimeout = 2500
            connection.readTimeout = 2500
            if (connection.responseCode != 200 || connection.contentLengthLong > MAX_BYTES) return@withContext null
            val bytes = connection.inputStream.use { input ->
                val output = ByteArrayOutputStream()
                val buffer = ByteArray(8192)
                val deadline = System.nanoTime() + 3_000_000_000L
                while (output.size() <= MAX_BYTES && System.nanoTime() < deadline) {
                    val count = input.read(buffer, 0, minOf(buffer.size, MAX_BYTES + 1 - output.size()))
                    if (count < 0) return@use output.toByteArray()
                    output.write(buffer, 0, count)
                }
                null
            } ?: return@withContext null
            if (bytes.size > MAX_BYTES) return@withContext null
            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
            if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return@withContext null
            val options = BitmapFactory.Options().apply {
                var sample = 1
                while (bounds.outWidth / sample > 2048 || bounds.outHeight / sample > 2048) sample *= 2
                inSampleSize = sample
            }
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, options)
        } catch (_: Exception) {
            // URLs and response bodies are never logged.
            null
        } finally {
            connection.disconnect()
        }
    }
}
