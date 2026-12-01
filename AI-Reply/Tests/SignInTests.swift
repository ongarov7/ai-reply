import AuthenticationServices
import XCTest
@testable import AIReply

/// E-mail, Google and Apple sign-in: the rules the screens rely on, and the
/// keyboard haptics switch the app shares with the extension.
///
/// Кіру ережелері және пернетақта дірілінің баптауы — желісіз тексеріледі.
final class SignInTests: XCTestCase {

    // MARK: E-mail entry

    func testEmailIsTrimmedAndLowercasedLikeTheServerDoes() {
        XCTAssertEqual(EmailAddress.normalized("  Aigerim.S+tag@Mail.KZ \n"), "aigerim.s+tag@mail.kz")
    }

    func testContinueNeedsSomethingThatLooksLikeOneAddress() {
        for valid in ["user@example.com", " User@Example.com ", "a@b.co", "x7k2@privaterelay.appleid.com"] {
            XCTAssertTrue(EmailAddress.isPlausible(valid), valid)
        }
        for invalid in ["", "   ", "user", "user@", "@example.com", "user@localhost", "us er@example.com",
                        "user@example..com", "user@.example.com", "user@example.com.", "a@b@c.com"] {
            XCTAssertFalse(EmailAddress.isPlausible(invalid), invalid)
        }
    }

    func testWhatsAppPhoneFormatsLocalTypingAndLimitsEntry() {
        var phone = WhatsAppPhoneNumber()
        XCTAssertEqual(phone.format.prefix, "+7")
        XCTAssertEqual(phone.text, "")
        for digit in "7471234567" {
            phone.replaceText(phone.text + String(digit))
        }
        XCTAssertEqual(phone.text, "747 123 45 67")
        XCTAssertEqual(phone.normalized, "+77471234567")
        phone.replaceText(phone.text + "8")
        XCTAssertEqual(phone.normalized, "+77471234567", "an extra digit must not shift a complete phone number")
        phone.replaceText(String(phone.text.dropLast()))
        XCTAssertEqual(phone.text, "747 123 45 6")
        XCTAssertNil(phone.normalized)
    }

    func testWhatsAppPhoneAcceptsDomesticPasteAndInternationalFormats() {
        for pasted in ["7471234567", "+7 (747) 123-45-67", "007 747 123 45 67", "8 747 123 45 67", "77471234567"] {
            let phone = WhatsAppPhoneNumber(pasted)
            XCTAssertEqual(phone.format.prefix, "+7", pasted)
            XCTAssertEqual(phone.text, "747 123 45 67", pasted)
            XCTAssertEqual(phone.normalized, "+77471234567", pasted)
        }
        for pasted in ["+992 90 123 45 67", " 00992 (90) 123.45.67 "] {
            let phone = WhatsAppPhoneNumber(pasted)
            XCTAssertEqual(phone.format.prefix, "+", pasted)
            XCTAssertEqual(phone.normalized, "+992901234567", pasted)
        }
        var international = WhatsAppPhoneNumber()
        international.selectFormat(.international)
        XCTAssertEqual(international.format.placeholder, "992 90 123 45 67")
        international.replaceText("998901234567")
        XCTAssertEqual(international.normalized, "+998901234567")
        international.replaceText("+7 747 123 45 67")
        XCTAssertEqual(international.format.prefix, "+7")
        XCTAssertEqual(international.normalized, "+77471234567")

        for invalid in ["+", "+0123456789", "+7000", "+7701123456712345", "+7+7011234567",
                        "+7a7011234567", "+٧٧٠١١٢٣٤٥٦٧"] {
            XCTAssertNil(WhatsAppPhoneNumber(invalid).normalized, invalid)
        }
    }

    func testWhatsAppPhoneFormatsSelectedUzbekAndKyrgyzNumbers() {
        let cases: [(WhatsAppPhoneNumber.Format, String, String, String)] = [
            (.uzbekistan, "+998", "901234567", "90 123 45 67"),
            (.kyrgyzstan, "+996", "555123456", "555 123 456")
        ]
        for (format, prefix, digits, formatted) in cases {
            var phone = WhatsAppPhoneNumber()
            phone.selectFormat(format)
            XCTAssertEqual(phone.format.prefix, prefix)
            XCTAssertEqual(phone.format.placeholder, formatted)
            for digit in digits { phone.replaceText(phone.text + String(digit)) }
            XCTAssertEqual(phone.text, formatted)
            XCTAssertEqual(phone.normalized, prefix + digits)
            phone.replaceText(phone.text + "8")
            XCTAssertEqual(phone.normalized, prefix + digits)
            phone.replaceText(String(phone.text.dropLast()))
            XCTAssertNil(phone.normalized)
        }
    }

    func testWhatsAppPhonePastesIntoTheMatchingCountry() {
        let cases: [(String, String, String)] = [
            ("+998 (90) 123-45-67", "+998", "90 123 45 67"),
            (" 00998 90 123.45.67 ", "+998", "90 123 45 67"),
            ("+996 (555) 123-456", "+996", "555 123 456"),
            ("00996 555 123 456", "+996", "555 123 456")
        ]
        for (pasted, prefix, formatted) in cases {
            let phone = WhatsAppPhoneNumber(pasted)
            XCTAssertEqual(phone.format.prefix, prefix, pasted)
            XCTAssertEqual(phone.text, formatted, pasted)
            XCTAssertEqual(phone.normalized, prefix + formatted.replacingOccurrences(of: " ", with: ""), pasted)
        }
        for invalid in ["+998 90 123 45", "+998 90 123 45 678", "+996 555 123 45", "+996 555 123 4567"] {
            XCTAssertNil(WhatsAppPhoneNumber(invalid).normalized, invalid)
        }
    }

    func testWhatsAppPhonePastesTheSelectedCountryWithoutAPlus() {
        let cases: [(WhatsAppPhoneNumber.Format, String, String, String)] = [
            (.uzbekistan, "998 99 812 34 56", "99 812 34 56", "+998998123456"),
            (.kyrgyzstan, "996 555 123 456", "555 123 456", "+996555123456")
        ]
        for (format, pasted, formatted, normalized) in cases {
            var phone = WhatsAppPhoneNumber()
            phone.selectFormat(format)
            phone.replaceText(pasted)
            XCTAssertEqual(phone.format, format)
            XCTAssertEqual(phone.text, formatted)
            XCTAssertEqual(phone.normalized, normalized)
            phone.replaceText(phone.text + "7")
            XCTAssertEqual(phone.normalized, normalized)
        }
    }

    func testWhatsAppConfigAndChallengeDecodeAdditively() throws {
        let decoder = JSONDecoder()
        let enabled = try decoder.decode(AccountAPI.Features.self,
                                         from: Data(#"{"whatsapp_otp":true,"whatsapp_link":true}"#.utf8))
        XCTAssertEqual(enabled.whatsappOTP, true)
        XCTAssertEqual(enabled.whatsappLink, true)
        let legacy = try decoder.decode(AccountAPI.Features.self, from: Data("{}".utf8))
        XCTAssertNil(legacy.whatsappOTP)
        XCTAssertNil(legacy.whatsappLink)

        let challenge = try decoder.decode(AccountAPI.WhatsAppChallenge.self,
                                           from: Data(#"{"expires_in":300,"resend_after":60}"#.utf8))
        XCTAssertEqual(challenge.resendAfter, 60)
    }

    // MARK: Code entry

    func testCodeFieldKeepsFourAsciiDigits() {
        XCTAssertEqual(OTPCode.sanitize("0384"), "0384", "leading zeros are part of the code")
        XCTAssertEqual(OTPCode.sanitize("48 21"), "4821")
        XCTAssertEqual(OTPCode.sanitize("Your code: 4821"), "4821", "a pasted sentence still yields the code")
        XCTAssertEqual(OTPCode.sanitize("123456"), "1234")
        XCTAssertEqual(OTPCode.sanitize("12a"), "12")
        XCTAssertEqual(OTPCode.sanitize("٤٨٢١"), "", "other scripts' digits are rejected like the server does")
        XCTAssertEqual(OTPCode.length, 4)
    }

    func testResendCountdownRoundsUpAndStopsAtZero() {
        let now = Date(timeIntervalSince1970: 1_000_000)
        XCTAssertEqual(ResendCountdown.secondsRemaining(until: now.addingTimeInterval(32), now: now), 32)
        XCTAssertEqual(ResendCountdown.secondsRemaining(until: now.addingTimeInterval(0.2), now: now), 1)
        XCTAssertEqual(ResendCountdown.secondsRemaining(until: now, now: now), 0)
        XCTAssertEqual(ResendCountdown.secondsRemaining(until: now.addingTimeInterval(-5), now: now), 0)
    }

    // MARK: Nonces

    func testAppleGetsTheSHA256OfTheNonce() {
        XCTAssertEqual(SignInNonce.sha256("abc"),
                       "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
    }

    func testEveryAttemptGetsAFreshURLSafeNonce() {
        let nonces = (0..<50).map { _ in SignInNonce.make() }
        XCTAssertEqual(Set(nonces).count, nonces.count)
        for nonce in nonces {
            XCTAssertGreaterThanOrEqual(nonce.count, 43)
            XCTAssertNil(nonce.rangeOfCharacter(from: CharacterSet(charactersIn: "+/= ")))
        }
    }

    func testAppleIsOfferedOnlyInBuildsWithTheEntitlement() {
        XCTAssertTrue(AppleSignIn.isEnabled(info: ["AIReplySignInWithApple": "YES"]))
        XCTAssertFalse(AppleSignIn.isEnabled(info: ["AIReplySignInWithApple": "NO"]),
                       "a Personal Team build has no entitlement, so no button")
        XCTAssertFalse(AppleSignIn.isEnabled(info: [:]))
        XCTAssertFalse(AppleSignIn.isEnabledInThisBuild, "Debug builds leave Sign in with Apple out by default")
    }

    func testAppleFullNameIsFormattedOnlyWhenGiven() {
        var components = PersonNameComponents()
        components.givenName = "Aigerim"
        components.familyName = "Seitkyzy"
        XCTAssertFalse(AppleSignIn.fullName(components).isEmpty)
        XCTAssertEqual(AppleSignIn.fullName(nil), "")
    }

    // MARK: Google configuration

    @MainActor
    func testGoogleIsOfferedOnlyWithItsClientIDAndReversedURLScheme() {
        let id = "1234-abc.apps.googleusercontent.com"
        XCTAssertEqual(GoogleSignInProvider.reversedClientID(id), "com.googleusercontent.apps.1234-abc")

        let registered: [String: Any] = ["CFBundleURLSchemes": ["com.googleusercontent.apps.1234-abc"]]
        XCTAssertEqual(GoogleSignInProvider.clientID(info: ["GIDClientID": " \(id) ", "CFBundleURLTypes": [registered]]), id)

        XCTAssertNil(GoogleSignInProvider.clientID(info: ["GIDClientID": id]),
                     "without the URL scheme the SDK would crash the app")
        let placeholder: [String: Any] = ["CFBundleURLSchemes": ["kz.ai-reply.reply.keyboard.keyboard.google-signin"]]
        XCTAssertNil(GoogleSignInProvider.clientID(info: ["GIDClientID": id, "CFBundleURLTypes": [placeholder]]))
        XCTAssertNil(GoogleSignInProvider.clientID(info: ["GIDClientID": "", "CFBundleURLTypes": [registered]]),
                     "an empty build setting keeps the button hidden")
        XCTAssertNil(GoogleSignInProvider.clientID(info: ["GIDClientID": ".apps.googleusercontent.com",
                                                          "CFBundleURLTypes": [registered]]))
    }

    /// App Review guideline 4.8: a Release build offers Google only beside
    /// Sign in with Apple. DEBUG builds keep it for review without Apple.
    @MainActor
    func testReleaseOffersGoogleOnlyBesideApple() {
        XCTAssertTrue(AccountModel.offersGoogle(configured: true, serverAllows: true, offersApple: true, isRelease: true))
        XCTAssertFalse(AccountModel.offersGoogle(configured: true, serverAllows: true, offersApple: false, isRelease: true),
                       "no Apple, no Google in a Release build")
        XCTAssertTrue(AccountModel.offersGoogle(configured: true, serverAllows: true, offersApple: false, isRelease: false))
        XCTAssertFalse(AccountModel.offersGoogle(configured: false, serverAllows: true, offersApple: true, isRelease: true))
        XCTAssertFalse(AccountModel.offersGoogle(configured: true, serverAllows: false, offersApple: true, isRelease: false))
    }

    // MARK: Server answers

    private func response(_ status: Int) -> HTTPURLResponse {
        HTTPURLResponse(url: URL(string: "https://example.test")!, statusCode: status, httpVersion: nil,
                        headerFields: ["Retry-After": "32"])!
    }

    private func envelope(_ code: String, details: String = "") -> Data {
        let detailsPart = details.isEmpty ? "" : ", \"details\": {\(details)}"
        return Data("{\"error\": {\"code\": \"\(code)\", \"message\": \"x\"\(detailsPart)}}".utf8)
    }

    func testSignInErrorCodesMapToTheirOwnCases() {
        let cases: [(String, Int, String, APIError)] = [
            ("INVALID_OTP", 400, "\"attempts_remaining\": 3", .invalidOTP(attemptsRemaining: 3)),
            ("OTP_ALREADY_USED", 400, "", .otpAlreadyUsed),
            ("OTP_ATTEMPTS_EXCEEDED", 429, "", .otpAttemptsExceeded),
            ("OTP_RESEND_COOLDOWN", 429, "\"retry_after_seconds\": 17", .resendCooldown(retryAfter: 17)),
            ("INVALID_EMAIL", 400, "", .invalidEmail),
            ("EMAIL_DELIVERY_FAILED", 503, "", .emailDeliveryFailed),
            ("EMAIL_ALREADY_IN_USE", 409, "", .emailInUse),
            ("IDENTITY_ALREADY_LINKED", 409, "", .identityAlreadyLinked),
            // A rejected Google/Apple token is a 401, but it is not an expired session.
            ("INVALID_ID_TOKEN", 401, "", .invalidIDToken),
            ("AUTH_PROVIDER_UNAVAILABLE", 503, "", .authProviderUnavailable)
        ]
        for (code, status, details, expected) in cases {
            let actual = APIClient.mapServerError(status: status, data: envelope(code, details: details),
                                                  headers: response(status))
            XCTAssertEqual(actual, expected, code)
        }
    }

    @MainActor
    func testResendCountdownUsesTheServerSecondsAndAMinuteForWhatsApp() {
        // The wait the server enforces: its details first, else Retry-After.
        let header = HTTPURLResponse(url: URL(string: "https://example.test")!, statusCode: 429, httpVersion: nil,
                                     headerFields: ["Retry-After": "41"])!
        XCTAssertEqual(APIClient.mapServerError(status: 429, data: envelope("OTP_RESEND_COOLDOWN"), headers: header),
                       .resendCooldown(retryAfter: 41))
        XCTAssertEqual(APIClient.mapServerError(status: 429, data: envelope("OTP_RESEND_COOLDOWN",
                                                                            details: "\"retry_after_seconds\": 37"),
                                                headers: header),
                       .resendCooldown(retryAfter: 37))
        // Only an answer without seconds falls back to the client's own value.
        XCTAssertEqual(AccountModel.SignInCodeDestination.whatsApp("+77011234567").fallbackResendSeconds, 60)
        XCTAssertEqual(AccountModel.SignInCodeDestination.email("user@example.com").fallbackResendSeconds, 32)
    }

    @MainActor
    func testEverySignInFailureHasItsOwnTranslatedMessage() throws {
        let path = try XCTUnwrap(Bundle.main.path(forResource: "Localizable", ofType: "strings",
                                                  inDirectory: "en.lproj"))
        let table = try XCTUnwrap(NSDictionary(contentsOfFile: path) as? [String: String])
        let errors: [APIError] = [
            .invalidOTP(attemptsRemaining: 2), .otpExpired, .otpAlreadyUsed, .otpAttemptsExceeded,
            .resendCooldown(retryAfter: 10), .invalidEmail, .emailDeliveryFailed, .emailInUse, .identityAlreadyLinked,
            .invalidIDToken, .authProviderUnavailable
        ]
        // Apple's or Google's sheet failing on the phone reads apart from them all.
        let keys = errors.map(AccountModel.message(for:)) + [AccountModel.providerFailureKey]
        XCTAssertEqual(Set(keys).count, keys.count, "each failure needs its own wording: \(keys)")
        for key in keys {
            XCTAssertNotNil(table[key], "\(key) is not in the string catalog")
        }
    }

    /// A sign-in report has to say which side failed: Apple's sheet on the
    /// phone, or our server refusing the token Apple handed over.
    @MainActor
    func testAFailureOnThePhoneReadsApartFromATokenTheServerRefused() {
        let model = AccountModel()
        model.reportProviderFailure()
        XCTAssertEqual(model.errorKey, "account.error.providerFailed")
        XCTAssertEqual(AccountModel.message(for: APIError.invalidIDToken), "account.error.providerRejected")
        XCTAssertEqual(AccountModel.message(for: APIError.authProviderUnavailable), "account.error.providerUnavailable")
    }

    /// Only the user closing Apple's sheet is silent; any other Apple error
    /// is shown as a failure on the phone.
    func testOnlyClosingTheAppleSheetIsSilent() {
        XCTAssertTrue(AppleSignIn.isCancellation(ASAuthorizationError(.canceled)))
        for code: ASAuthorizationError.Code in [.unknown, .failed, .invalidResponse, .notHandled, .notInteractive] {
            XCTAssertFalse(AppleSignIn.isCancellation(ASAuthorizationError(code)), "\(code.rawValue)")
        }
        XCTAssertFalse(AppleSignIn.isCancellation(APIError.invalidIDToken))
    }

    @MainActor
    func testOnlyASpentCodeEmptiesTheField() {
        for spent: APIError in [.invalidOTP(attemptsRemaining: 1), .otpExpired, .otpAlreadyUsed, .otpAttemptsExceeded] {
            XCTAssertTrue(AccountModel.codeIsSpent(spent), "\(spent)")
        }
        for transient: APIError in [.offline, .timedOut, .server, .rateLimited(retryAfter: nil)] {
            XCTAssertFalse(AccountModel.codeIsSpent(transient), "a network failure must keep the typed code")
        }
    }

    func testEmailChallengeDecodesAndFallsBackToTheServerDefaults() throws {
        let full = try JSONDecoder().decode(AccountAPI.EmailChallenge.self, from: Data("""
        {"masked_email": "a***m@mail.kz", "expires_in": 300, "resend_after": 32, "code_length": 4}
        """.utf8))
        XCTAssertEqual(full, AccountAPI.EmailChallenge(maskedEmail: "a***m@mail.kz", expiresIn: 300,
                                                       resendAfter: 32, codeLength: 4))
        let sparse = try JSONDecoder().decode(AccountAPI.EmailChallenge.self, from: Data("{}".utf8))
        XCTAssertEqual(sparse.resendAfter, 32)
        XCTAssertEqual(sparse.codeLength, 4)
    }

    func testUserKnowsItsSignInMethods() throws {
        let appleOnly = try JSONDecoder().decode(AccountAPI.User.self, from: Data("""
        {"id": "u", "email": "x@privaterelay.appleid.com", "status": "active", "locale": "kk",
         "onboarding_completed": true, "auth_providers": ["apple"]}
        """.utf8))
        XCTAssertEqual(appleOnly.authProviders, ["apple"])
        XCTAssertFalse(appleOnly.needsEmail)

        let phoneOnly = try JSONDecoder().decode(AccountAPI.User.self, from: Data("""
        {"id": "u", "phone": "+77011234567", "status": "active", "locale": "ru", "onboarding_completed": true}
        """.utf8))
        XCTAssertTrue(phoneOnly.needsEmail, "a phone-only account is offered to add an e-mail")
        XCTAssertTrue(phoneOnly.needsWhatsApp, "a legacy number can be verified")
        XCTAssertNil(phoneOnly.authProviders, "an older server does not send the list")

        let linked = try JSONDecoder().decode(AccountAPI.User.self, from: Data("""
        {"id": "u", "phone": "+77011234567", "verified_phone": "+77011234567", "status": "active",
         "locale": "ru", "onboarding_completed": true}
        """.utf8))
        XCTAssertFalse(linked.needsWhatsApp)
        XCTAssertEqual(linked.withPreferredLanguage("kk").verifiedPhone, "+77011234567")
    }

    // MARK: Keyboard haptics

    private func isolatedSettings() -> (SharedSettings, UserDefaults) {
        let suite = "SignInTests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        addTeardownBlock { defaults.removePersistentDomain(forName: suite) }
        return (SharedSettings(defaults: defaults), defaults)
    }

    func testKeyboardHapticsAreOnByDefault() {
        let (settings, _) = isolatedSettings()
        XCTAssertTrue(settings.keyboardHapticsEnabled, "existing users keep today's behaviour")
        XCTAssertTrue(settings.keyboardHapticsActive(hasFullAccess: true))
    }

    func testKeyboardHapticsSwitchIsPersistedAndRespected() {
        let (settings, defaults) = isolatedSettings()
        settings.setKeyboardHapticsEnabled(false)
        XCTAssertFalse(SharedSettings(defaults: defaults).keyboardHapticsEnabled, "the choice survives a relaunch")
        XCTAssertFalse(settings.keyboardHapticsActive(hasFullAccess: true), "off means no vibration")

        settings.setKeyboardHapticsEnabled(true)
        XCTAssertTrue(settings.keyboardHapticsActive(hasFullAccess: true))
        XCTAssertFalse(settings.keyboardHapticsActive(hasFullAccess: false),
                       "without Full Access iOS gives a keyboard no haptics at all")
    }

    /// The app writes, the keyboard extension reads: both go through the same
    /// App Group defaults, so the switch reaches the keyboard without a relaunch.
    func testAppSettingReachesTheKeyboardThroughSharedDefaults() {
        let (store, defaults) = isolatedSettings()
        let app = AppSettings(store: store)
        XCTAssertTrue(app.keyboardHaptics)

        app.setKeyboardHaptics(false)
        let keyboardSide = SharedSettings(defaults: defaults)
        XCTAssertFalse(keyboardSide.keyboardHapticsActive(hasFullAccess: true))
        XCTAssertFalse(AppSettings(store: keyboardSide).keyboardHaptics)
    }
}
