package kz.yerek.aireply

import androidx.compose.ui.text.AnnotatedString
import kz.yerek.aireply.data.account.ApiError
import kz.yerek.aireply.data.account.ApiException
import kz.yerek.aireply.data.account.EmailAddress
import kz.yerek.aireply.data.account.GoogleSignInClient
import kz.yerek.aireply.data.account.OtpCode
import kz.yerek.aireply.data.account.PhoneNumber
import kz.yerek.aireply.data.account.ResendCountdown
import kz.yerek.aireply.data.account.SignInNonce
import kz.yerek.aireply.ui.feature.account.AccountController
import kz.yerek.aireply.ui.feature.account.WhatsAppNumberTransformation
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/**
 * Code and Google sign-in: the rules the screens rely on.
 *
 * Кіру ережелері — желісіз тексеріледі. Сервер бәрібір өзі тексереді;
 * бұл тек экранның шешімдері.
 */
class SignInTest {

    // ------------------------------------------------------------ e-mail

    @Test
    fun `email is trimmed and lowercased like the server does`() {
        assertEquals("aigerim.s+tag@mail.kz", EmailAddress.normalized("  Aigerim.S+tag@Mail.KZ \n"))
    }

    @Test
    fun `continue needs something that looks like one address`() {
        listOf("user@example.com", " User@Example.com ", "a@b.co", "x7k2@privaterelay.appleid.com").forEach {
            assertTrue(it, EmailAddress.isPlausible(it))
        }
        listOf(
            "", "   ", "user", "user@", "@example.com", "user@localhost", "us er@example.com",
            "user@example..com", "user@.example.com", "user@example.com.", "a@b@c.com"
        ).forEach {
            assertFalse(it, EmailAddress.isPlausible(it))
        }
    }

    @Test
    fun `international phone keeps the country code and removes punctuation`() {
        assertEquals("+77011234567", PhoneNumber.normalized("  +7 (701) 123-45-67 "))
        assertEquals("+998901234567", PhoneNumber.normalized("00 998 90 123 45 67"))
        listOf("+077011234567", "+7 701 123 ext 45", "++77011234567", "+٧٧٠١١٢٣٤٥٦٧",
            "+7701", "+774712345678", "+1234567890123456").forEach {
            assertNull(it, PhoneNumber.normalized(it))
            PhoneNumber.editable(it)?.let { editable -> assertNull(it, PhoneNumber.normalized(editable)) }
        }
    }

    @Test
    fun `WhatsApp defaults to plus seven and pastes national digits without a second prefix`() {
        listOf("747 123 45 67", "+7 (747) 123-45-67", "8 747 123 4567", "77471234567", "0077471234567")
            .forEach { input ->
                assertEquals(input, "7471234567", PhoneNumber.editable(input))
                assertEquals(input, "+77471234567", PhoneNumber.normalized(input))
            }
        assertEquals("", PhoneNumber.editable("+7"))
        assertEquals("8", PhoneNumber.editable("8"))
        assertEquals("+998901234567", PhoneNumber.editable("00998 90 123 45 67"))
        assertEquals("7471234567", PhoneNumber.editable("87471234567", previous = ""))
        assertNull(PhoneNumber.editable("74712345678", previous = "7471234567"))
        assertNull(PhoneNumber.editable("74791234567", previous = "7471234567"))
        assertNull(PhoneNumber.editable("91234567890"))
        assertNull(PhoneNumber.normalized(""))
        assertNull(PhoneNumber.normalized("747123456"))
    }

    @Test
    fun `WhatsApp local display groups digits and preserves cursor offsets`() {
        val input = "7471234567"
        val transformed = WhatsAppNumberTransformation.filter(AnnotatedString(input))
        assertEquals("747 123 45 67", transformed.text.text)
        (0..input.length).forEach { original ->
            val displayed = transformed.offsetMapping.originalToTransformed(original)
            assertEquals(original, transformed.offsetMapping.transformedToOriginal(displayed))
        }
        assertEquals(3, transformed.offsetMapping.transformedToOriginal(4))
        assertEquals(
            "+998901234567",
            WhatsAppNumberTransformation.filter(AnnotatedString("+998901234567")).text.text
        )
    }

    // -------------------------------------------------------------- code

    @Test
    fun `code field keeps four ascii digits`() {
        assertEquals("leading zeros are part of the code", "0384", OtpCode.sanitize("0384"))
        assertEquals("4821", OtpCode.sanitize("48 21"))
        assertEquals("a pasted sentence still yields the code", "4821", OtpCode.sanitize("Your code: 4821"))
        assertEquals("1234", OtpCode.sanitize("123456"))
        assertEquals("12", OtpCode.sanitize("12a"))
        assertEquals("other scripts' digits are refused like the server does", "", OtpCode.sanitize("٤٨٢١"))
        assertEquals(4, OtpCode.LENGTH)
    }

    @Test
    fun `resend countdown rounds up and stops at zero`() {
        val now = 1_000_000L
        assertEquals(32, ResendCountdown.secondsRemaining(now + 32_000, now))
        assertEquals(1, ResendCountdown.secondsRemaining(now + 200, now))
        assertEquals(0, ResendCountdown.secondsRemaining(now, now))
        assertEquals(0, ResendCountdown.secondsRemaining(now - 5_000, now))
    }

    // ------------------------------------------------------------ google

    @Test
    fun `every google attempt gets a fresh url safe nonce`() {
        val nonces = List(50) { SignInNonce.make() }
        assertEquals(nonces.size, nonces.toSet().size)
        nonces.forEach { nonce ->
            assertEquals(43, nonce.length)
            assertTrue(nonce, nonce.none { it in "+/= " })
        }
    }

    @Test
    fun `google is offered only with a real client id`() {
        assertTrue(GoogleSignInClient.isValidClientId("1234-abc.apps.googleusercontent.com"))
        assertFalse("an empty build setting hides the button", GoogleSignInClient.isValidClientId(""))
        assertFalse(GoogleSignInClient.isValidClientId(".apps.googleusercontent.com"))
        assertFalse(GoogleSignInClient.isValidClientId("1234-abc"))
        assertFalse(GoogleSignInClient.isValidClientId("1234 abc.apps.googleusercontent.com"))
        assertFalse(GoogleSignInClient.isValidClientId("1234@abc.apps.googleusercontent.com"))
        assertFalse(GoogleSignInClient.isValidClientId("1234-abc.apps.googleusercontent.com\n"))
    }

    // ---------------------------------------------------------- messages

    @Test
    fun `every sign-in failure has its own message`() {
        val errors = listOf(
            ApiError.InvalidOtp(2), ApiError.OtpExpired, ApiError.OtpAlreadyUsed, ApiError.OtpAttemptsExceeded,
            ApiError.ResendCooldown(10), ApiError.InvalidEmail, ApiError.EmailDeliveryFailed,
            ApiError.EmailInUse, ApiError.InvalidIdToken, ApiError.AuthProviderUnavailable,
            ApiError.RateLimited(30)
        )
        val messages = errors.map { AccountController.messageFor(ApiException(it)) }
        assertEquals("each failure needs its own wording: $messages", messages.size, messages.toSet().size)
        assertFalse(messages.contains(R.string.account_error_generic))
    }

    @Test
    fun `a token the server refused reads apart from a failure on the phone`() {
        assertEquals(R.string.account_error_provider_rejected,
            AccountController.messageFor(ApiException(ApiError.InvalidIdToken)))
    }

    @Test
    fun `only a spent code empties the field`() {
        listOf(ApiError.InvalidOtp(1), ApiError.OtpExpired, ApiError.OtpAlreadyUsed, ApiError.OtpAttemptsExceeded)
            .forEach { assertTrue("$it", AccountController.codeIsSpent(ApiException(it))) }
        listOf(ApiError.Offline, ApiError.TimedOut, ApiError.Server, ApiError.RateLimited(null))
            .forEach { assertFalse("a network failure must keep the typed code", AccountController.codeIsSpent(ApiException(it))) }
    }

    // ------------------------------------------------------ registration

    /** Sign out or Delete account on the consent screen comes between sign-in and the step. */
    @Test
    fun `the registration step is only for someone signed in`() {
        val host = File("src/main/java/kz/yerek/aireply/ui/navigation/AppNavHost.kt").readText()
        val step = host.indexOf("completingRegistration && accountState.isSignedIn ->")
        assertTrue(step >= 0)
        assertTrue("signed out goes on to sign-in", step < host.indexOf("accountState.phase is AccountController.Phase.SignedOut ->"))

        val reset = host.substringAfter("LaunchedEffect(accountState.phase) {").substringBefore("\n    }")
        assertTrue(reset, "AccountController.Phase.SignedOut) completingRegistration = false" in reset)
    }
}
