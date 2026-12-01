package kz.yerek.aireply.data.account

import java.security.SecureRandom
import java.util.Base64
import java.util.Locale

/**
 * E-mail input as the app sees it. The server normalizes and validates for
 * real; this only decides when Continue can be tapped.
 *
 * Пошта: бос орынсыз, кіші әріппен. Нақты тексеру — серверде.
 */
object EmailAddress {

    /** Trimmed and lowercased, the same rule the server applies. */
    fun normalized(raw: String): String = raw.trim().lowercase(Locale.ROOT)

    /** Looks like one address: something@domain.tld, no spaces. */
    fun isPlausible(raw: String): Boolean {
        val value = normalized(raw)
        if (value.isEmpty() || value.length > 254 || value.any(Char::isWhitespace)) return false
        val parts = value.split('@')
        if (parts.size != 2 || parts[0].isEmpty()) return false
        val domain = parts[1]
        return domain.contains('.') && !domain.startsWith('.') && !domain.endsWith('.') && !domain.contains("..")
    }
}

/** WhatsApp input defaults to +7 and accepts explicit international numbers. */
object PhoneNumber {
    const val DEFAULT_COUNTRY_CODE = "+7"
    private const val NATIONAL_DIGIT_COUNT = 10

    /** Keep national numbers separate from the visible +7 prefix, including pasted numbers. */
    fun editable(raw: String, previous: String? = null): String? {
        val compact = raw.filterNot { it.isWhitespace() || it in "().-‐‑–—" }
        val value = if (compact.startsWith("00")) "+" + compact.drop(2) else compact
        if (value.removePrefix("+").any { it !in '0'..'9' }) return null
        return when {
            value.startsWith(DEFAULT_COUNTRY_CODE) ->
                value.drop(DEFAULT_COUNTRY_CODE.length).takeIf { it.length <= NATIONAL_DIGIT_COUNT }
            value.startsWith('+') -> value.takeIf { it.length <= 16 }
            value.length <= NATIONAL_DIGIT_COUNT -> value
            value.length == NATIONAL_DIGIT_COUNT + 1 && (value.startsWith('7') || value.startsWith('8')) -> {
                // An extra digit in a filled field must not replace its leading digit.
                if (previous?.length == NATIONAL_DIGIT_COUNT) {
                    val firstChange = previous.indices.firstOrNull { previous[it] != value[it] } ?: previous.length
                    if (value.removeRange(firstChange, firstChange + 1) == previous) return null
                }
                value.drop(1)
            }
            else -> null
        }
    }

    /** Normalize to E.164. The server checks supported countries and number ranges. */
    fun normalized(raw: String): String? {
        val value = editable(raw) ?: return null
        if (!value.startsWith('+')) {
            return if (value.length == NATIONAL_DIGIT_COUNT && value.first() in '1'..'9') {
                DEFAULT_COUNTRY_CODE + value
            } else {
                null
            }
        }
        val digits = value.drop(1)
        return value.takeIf { digits.length in 7..15 && digits.first() in '1'..'9' }
    }
}

/** A sign-in code contains exactly four ASCII digits. */
object OtpCode {

    const val LENGTH = 4

    /**
     * The first four ASCII digits of whatever was typed, pasted or autofilled:
     * "Code: 4821" becomes "4821", and a leading zero stays. Other scripts'
     * digits ("٤٨٢١") are refused here because the server refuses them too.
     */
    fun sanitize(raw: String): String = raw.filter { it in '0'..'9' }.take(LENGTH)
}

/**
 * The countdown next to "Resend code". Display only: the server enforces the
 * wait and says how long it is.
 */
object ResendCountdown {

    /** Whole seconds until a new code may be requested, rounded up; 0 once it may. */
    fun secondsRemaining(untilMillis: Long, nowMillis: Long): Int {
        val left = untilMillis - nowMillis
        return if (left <= 0) 0 else ((left + 999) / 1000).toInt()
    }
}

/**
 * The single-use value a Google ID token is bound to.
 *
 * Every attempt gets a fresh one; the server rejects a token whose `nonce`
 * claim is not the one the app sends next to it, so a token lifted from
 * somewhere else cannot be replayed.
 */
object SignInNonce {

    private val random = SecureRandom()

    /** 32 random bytes, URL-safe base64 without padding (43 characters). */
    fun make(): String {
        val bytes = ByteArray(32).also(random::nextBytes)
        return Base64.getUrlEncoder().withoutPadding().encodeToString(bytes)
    }
}
