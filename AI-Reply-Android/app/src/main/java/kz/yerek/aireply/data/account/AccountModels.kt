package kz.yerek.aireply.data.account

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonPrimitive

/**
 * Wire models for the AI Reply backend.
 *
 * Серверден келетін тіркелгі мен тариф деректері.
 *
 * DTOs, not domain types: they mirror the JSON the server sends and nothing
 * else. What the app reasons about — a profile, a template — already exists in
 * `domain/model` and is not duplicated here. Every field name that differs from
 * Kotlin convention carries an explicit [SerialName], so a rename on either
 * side is a compile-time or test failure rather than a silent null.
 */
@Serializable
data class AccountSessionDto(
    @SerialName("access_token") val accessToken: String,
    @SerialName("refresh_token") val refreshToken: String,
    @SerialName("expires_in") val expiresIn: Int,
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("is_new_user") val isNewUser: Boolean = false,
    val user: AccountUser,
    val profile: AccountProfile,
    val subscription: SubscriptionDto,
    val usage: UsageDto,
    @SerialName("legal_consent") val legalConsent: LegalConsentDto? = null
)

/** Tokens only — what /auth/refresh answers with. */
@Serializable
data class TokenPairDto(
    @SerialName("access_token") val accessToken: String,
    @SerialName("refresh_token") val refreshToken: String,
    @SerialName("expires_in") val expiresIn: Int
)

/** The account itself. No name, no contacts, no device fingerprint. */
@Serializable
data class AccountUser(
    val id: String,
    val phone: String? = null,
    val email: String? = null,
    val status: String = "active",
    val locale: String = "en",
    /**
     * The language the server writes this account's notifications and e-mails
     * in: kk, ru, en or uz, or empty when it was never set. Absent on servers
     * without `features.preferred_language`.
     */
    @SerialName("preferred_language") val preferredLanguage: String? = null,
    @SerialName("onboarding_completed") val onboardingCompleted: Boolean = false,
    /** How this account can sign in: `email`, `google`, `apple`, `phone`. Absent on older servers. */
    @SerialName("auth_providers") val authProviders: List<String>? = null,
    @SerialName("verified_phone") val verifiedPhone: String? = null
) {
    /** What the user recognises themselves by: the e-mail, else the phone number. */
    val identifier: String get() = email?.takeIf(String::isNotEmpty) ?: phone.orEmpty()

    /** Whether Settings can offer adding an e-mail as another way into this account. */
    val needsEmail: Boolean get() = email.isNullOrEmpty()

    val needsWhatsApp: Boolean
        get() = verifiedPhone.isNullOrEmpty() && authProviders?.contains("phone") != true

    val isActive: Boolean get() = status == "active"
}

/** Server-side copy of the personalisation answers. */
@Serializable
data class AccountProfile(
    @SerialName("display_name") val displayName: String = "",
    val role: String = "",
    val description: String = "",
    @SerialName("preferred_tone") val preferredTone: String = "natural",
    @SerialName("business_offering") val businessOffering: String = "",
    @SerialName("business_summary") val businessSummary: String = "",
    @SerialName("business_rules") val businessRules: List<String> = emptyList(),
    @SerialName("onboarding_completed") val onboardingCompleted: Boolean = false,
    /**
     * `male`, `female` or `unspecified`; absent on older servers. A string,
     * not the enum, so a value this build does not know cannot fail the
     * whole account response.
     */
    @SerialName("grammatical_gender") val grammaticalGender: String? = null,
    /** The newest onboarding finished on any device. Informational only. */
    @SerialName("onboarding_version") val onboardingVersion: Int? = null
)

/** A plan as the server defines it. Limits live there, never in the app. */
@Serializable
data class PlanDto(
    val id: String,
    val code: String,
    val name: Map<String, String> = emptyMap(),
    val description: Map<String, String> = emptyMap(),
    val price: Long = 0,
    @SerialName("price_text") val priceText: String = "",
    val currency: String = "",
    @SerialName("daily_message_limit") val dailyLimit: Int = 0,
    @SerialName("monthly_message_limit") val monthlyLimit: Int = 0,
    @SerialName("period_days") val periodDays: Int = 0,
    @SerialName("is_free") val isFree: Boolean = false,
    @SerialName("sort_order") val sortOrder: Int = 0,
    /**
     * The server would sell this plan right now: enabled, visible, a verified
     * billing integration and the administrator's switch. Absent (older
     * servers) means no.
     */
    val purchasable: Boolean = false,
    /** `welcome`, `daily`, `monthly` or `unlimited`. Empty on an older server. */
    @SerialName("entitlement_kind") val entitlementKind: String = ""
) {
    /** Localized name with an English fallback, mirroring the server. */
    fun localizedName(language: String): String =
        name[language] ?: name["en"] ?: code

    fun localizedDescription(language: String): String =
        description[language] ?: description["en"] ?: ""
}

@Serializable
data class PlanListDto(val plans: List<PlanDto> = emptyList())

/** Which plan the account is on right now. */
@Serializable
data class SubscriptionDto(
    val id: String? = null,
    val status: String = "active",
    val plan: PlanDto,
    @SerialName("expires_at") val expiresAt: String? = null,
    val source: String? = null,
    /** Whether the store renews it. Null when the server does not say. */
    @SerialName("auto_renews") val autoRenews: Boolean? = null
)

/**
 * The only counter the app trusts: the server's.
 *
 * The first seven fields keep their old meaning: [remainingToday] is the
 * plan's daily allowance alone. The balance beyond the plan (contract §3.2)
 * comes from servers with `features.credits`; an older server sends none of
 * it, and each missing part is simply null.
 */
@Serializable
data class UsageDto(
    @SerialName("daily_limit") val dailyLimit: Int = 0,
    /** Pro: no daily count at all (daily_limit and remaining_today are 0 then). */
    val unlimited: Boolean = false,
    @SerialName("used_today") val usedToday: Int = 0,
    @SerialName("remaining_today") val remainingToday: Int = 0,
    @SerialName("monthly_limit") val monthlyLimit: Int = 0,
    @SerialName("used_month") val usedMonth: Int = 0,
    @SerialName("resets_at") val resetsAt: String = "",
    val timezone: String = "",
    /** The free replies of a new account; null when it never had any. */
    val welcome: WelcomeDto? = null,
    /** Administrator grants and purchased packs left. */
    val credits: Int? = null,
    /** The pass running now; null when there is none. */
    val pass: PassDto? = null,
    /** Plan + pass + welcome + credits: everything usable right now. */
    @SerialName("remaining_total") val remainingTotal: Int? = null,
    /** What paid for this generation (`daily | pass | welcome | admin | pack`); reply and compose answers only. */
    val bucket: String? = null,
    /** Purchased packs left; with [adminCredits] it makes [credits]. Null on an older server. */
    @SerialName("purchased_credits") val purchasedCredits: Int? = null,
    @SerialName("admin_credits") val adminCredits: Int? = null,
    /** Replies earned under an older daily plan stay usable after it ends. */
    @SerialName("credits_never_expire") val creditsNeverExpire: Boolean = false,
    /** Permanent replies added each paid day of an older daily plan; zero after it ends. */
    @SerialName("daily_credit_grant") val dailyCreditGrant: Int = 0
) {
    /** The server has answered: every real usage carries its reset time. */
    val isKnown: Boolean get() = unlimited || dailyLimit > 0 || resetsAt.isNotEmpty() || remainingTotal != null

    companion object {
        val UNKNOWN = UsageDto()
    }
}

/** `usage.welcome`: the free replies granted once to a new account. */
@Serializable
data class WelcomeDto(
    val total: Int = 0,
    val remaining: Int = 0
)

/** `usage.pass`: a pass running now. [expiresAt] is RFC 3339 in the server's time zone. */
@Serializable
data class PassDto(
    @SerialName("expires_at") val expiresAt: String = "",
    val remaining: Int = 0
)

/** Everything /api/v1/me returns in one call. */
@Serializable
data class AccountDto(
    val user: AccountUser,
    val profile: AccountProfile,
    val subscription: SubscriptionDto,
    val usage: UsageDto,
    @SerialName("legal_consent") val legalConsent: LegalConsentDto? = null
)

/**
 * An e-mail code is on its way. The code itself never travels back to the
 * client; the defaults are the server's own, for an answer missing a field.
 */
@Serializable
data class EmailChallengeDto(
    @SerialName("masked_email") val maskedEmail: String = "",
    @SerialName("expires_in") val expiresIn: Int = 300,
    /** Seconds until the server accepts a request for a new code. */
    @SerialName("resend_after") val resendAfter: Int = 32,
    @SerialName("code_length") val codeLength: Int = 4
)

/** A WhatsApp code is on its way; the server waits a minute per number before the next. */
@Serializable
internal data class WhatsAppChallengeDto(
    @SerialName("resend_after") val resendAfter: Int = 60
)

@Serializable
data class LegalConsentDto(
    @SerialName("terms_version") val termsVersion: String,
    @SerialName("privacy_version") val privacyVersion: String,
    @SerialName("accepted_at") val acceptedAt: String,
    val locale: String,
    val platform: String,
    @SerialName("app_version") val appVersion: String? = null
)

@Serializable
data class LegalConfigDto(
    @SerialName("terms_version") val termsVersion: String,
    @SerialName("privacy_version") val privacyVersion: String,
    @SerialName("terms_url") val termsUrl: String,
    @SerialName("privacy_url") val privacyUrl: String,
    /** May be empty: the support page is the way to reach a person. */
    @SerialName("contact_email") val contactEmail: String = "",
    @SerialName("support_url") val supportUrl: String = "",
    /** The web page for deleting an account without the app. */
    @SerialName("account_deletion_url") val accountDeletionUrl: String = "",
    /** Who writes the replies, named on the consent screen. */
    @SerialName("ai_provider") val aiProvider: String = ""
) {
    companion object {
        val PRODUCTION = LegalConfigDto(
            termsVersion = "2026-10-08",
            privacyVersion = "2026-10-14",
            termsUrl = "https://ai-reply.kz/offer",
            privacyUrl = "https://ai-reply.kz/privacy",
            supportUrl = "https://ai-reply.kz/support",
            accountDeletionUrl = "https://ai-reply.kz/account/delete",
            aiProvider = "OpenAI"
        )
    }
}

/**
 * What this server can do.
 *
 * Two kinds of flag with opposite defaults. A missing SIGN-IN flag means an
 * older server: assume yes, the button is harmless. A missing REQUEST-SHAPING
 * or ENDPOINT flag means no: the server decodes bodies strictly, so a field it
 * does not know turns a reply into a 400 that the keyboard would show as
 * "message too long", and an endpoint it does not have is never called.
 */
@Serializable
data class ServerFeaturesDto(
    @SerialName("email_otp") val emailOtp: Boolean = true,
    /** The server can send and verify phone sign-in codes through WhatsApp. */
    @SerialName("whatsapp_otp") val whatsAppOtp: Boolean = false,
    @SerialName("google_sign_in") val googleSignIn: Boolean = true,
    @SerialName("apple_sign_in") val appleSignIn: Boolean = true,
    /** `profile` on `/ai/reply` (description, role, tone, business). */
    @SerialName("reply_preferences") val replyPreferences: Boolean = false,
    /** `grammatical_gender` and `input_language` on the AI requests, gender and onboarding version on `/me`. */
    @SerialName("sender_profile") val senderProfile: Boolean = false,
    /** `POST /api/v1/ai/polish` exists and is switched on. */
    @SerialName("instruction_polish") val instructionPolish: Boolean = false,
    /** `POST /api/v1/analytics/events` exists and is switched on. */
    @SerialName("product_events") val productEvents: Boolean = false,
    /** `POST /api/v1/installations` and the notification preferences exist. */
    val installations: Boolean = false,
    /** The server can actually deliver pushes (FCM is configured). */
    @SerialName("push_notifications") val pushNotifications: Boolean = false,
    /** Account history is available even when Android notification permission is denied. */
    @SerialName("notification_inbox") val notificationInbox: Boolean = false,
    /** `preferred_language` on `/me` (read and update). */
    @SerialName("preferred_language") val preferredLanguage: Boolean = false,
    /** `POST /api/v1/ai/reports`: a user can report a reply or a message the AI wrote. */
    @SerialName("ai_reports") val aiReports: Boolean = false,
    /** `DELETE /api/v1/me` and its POST alias `/api/v1/me/delete`. */
    @SerialName("account_deletion") val accountDeletion: Boolean = false,
    /** `POST /api/v1/ai/transcribe` exists and is switched on: voice input goes through the server. */
    @SerialName("voice_transcription") val voiceTranscription: Boolean = false,
    /** New accounts get free replies (`usage.welcome`). */
    @SerialName("welcome_bonus") val welcomeBonus: Boolean = false,
    /** `usage` carries `welcome`, `credits`, `pass`, `remaining_total`; limit errors carry `can_buy`. */
    val credits: Boolean = false,
    /** `/ai/reply` and `/ai/compose` take an `Idempotency-Key` header. */
    @SerialName("idempotent_generation") val idempotentGeneration: Boolean = false,
    /** `PUT /api/v1/installations/{id}/diagnostics` exists. */
    @SerialName("permission_diagnostics") val permissionDiagnostics: Boolean = false,
    /** The administrator switched reminders on. Informational for the app. */
    @SerialName("push_reminders") val pushReminders: Boolean = false,
    /** The support chat (`/api/v1/support/...`). */
    @SerialName("support_chat") val supportChat: Boolean = false,
    /**
     * Replies can be bought through Google Play here (`/api/v1/iap/...`) when
     * true. False while sales are closed: nothing is offered, but a purchase
     * already paid is still handed over. Null on a server without purchases.
     */
    @SerialName("iap_android") val iapAndroid: Boolean? = null,
    /** WhatsApp verification can add a phone number to a signed-in account. */
    @SerialName("whatsapp_link") val whatsAppLink: Boolean = false
)

/** Non-secret server configuration the client is allowed to know. */
@Serializable
data class ServerConfigDto(
    val locales: List<String> = emptyList(),
    val timezone: String = "",
    /** Set by the administrator; the server enforces it on every request. Null on old servers. */
    @SerialName("max_source_characters") val maxSourceCharacters: Int? = null,
    @SerialName("max_instruction_length") val maxInstructionLength: Int? = null,
    @SerialName("payment_mode") val paymentMode: String = "",
    val features: ServerFeaturesDto? = null,
    val legal: LegalConfigDto? = null
)

/** The reply endpoint's response. */
@Serializable
data class ReplyResponseDto(
    val reply: String,
    @SerialName("detected_language") val detectedLanguage: String? = null,
    val usage: UsageDto = UsageDto.UNKNOWN
)

/** `POST /api/v1/ai/compose`: a message written from the user's instruction. */
@Serializable
data class ComposeResponseDto(
    val text: String,
    @SerialName("detected_language") val detectedLanguage: String? = null,
    val usage: UsageDto = UsageDto.UNKNOWN
)

/**
 * `POST /api/v1/analytics/events`: a batch of product events.
 *
 * Only names, short codes, small numbers and flags travel here; the server
 * keeps an allow-list of both and refuses anything else per event.
 */
@Serializable
data class ProductEventsRequest(
    val platform: String,
    @SerialName("app_version") val appVersion: String,
    val events: List<ProductEventDto>
)

@Serializable
data class ProductEventDto(
    val name: String,
    /** When it happened, RFC 3339 in UTC, to the second. */
    val ts: String,
    /** Each value is a JSON string, number or boolean. */
    val props: Map<String, JsonPrimitive>
)

@Serializable
data class ProductEventsResultDto(
    val accepted: Int = 0,
    val rejected: Int = 0
)

/** `POST /api/v1/me/delete`: the account and everything the server kept for it are gone. */
@Serializable
data class AccountDeletionDto(
    val deleted: Boolean = false,
    /** Apple sign-in only; always false for an Android client, which sends no Apple code. */
    @SerialName("apple_token_revoked") val appleTokenRevoked: Boolean = false
)

/**
 * `POST /api/v1/ai/reports`: a user's report about text the AI wrote.
 *
 * [text] is the generated text and travels only when the user chose to
 * include it; nothing else about the conversation is sent.
 */
@Serializable
data class AIReportRequest(
    /** `reply` or `compose`. */
    val mode: String,
    /** `offensive`, `harmful`, `false_info`, `wrong_language` or `other`. */
    val reason: String,
    val comment: String? = null,
    val text: String? = null,
    val platform: String,
    @SerialName("app_version") val appVersion: String
)

@Serializable
data class AIReportResultDto(val id: String = "")

/** Demo checkout. A real acquirer changes this shape, not the callers. */
@Serializable
data class CheckoutDto(
    @SerialName("payment_id") val paymentId: String,
    val provider: String = "",
    val status: String = "",
    val demo: Boolean = false
)

@Serializable
data class CheckoutResultDto(
    val subscription: SubscriptionDto,
    val usage: UsageDto
)

/** The error envelope every endpoint uses. */
@Serializable
data class ErrorEnvelopeDto(val error: ErrorPayloadDto)

@Serializable
data class ErrorPayloadDto(
    val code: String = "",
    val message: String = "",
    val details: ErrorDetailsDto? = null
)

@Serializable
data class ErrorDetailsDto(
    @SerialName("daily_limit") val dailyLimit: Int? = null,
    @SerialName("used_today") val usedToday: Int? = null,
    @SerialName("resets_at") val resetsAt: String? = null,
    @SerialName("retry_after_seconds") val retryAfterSeconds: Int? = null,
    /** Wrong-code answers: how many more tries this code allows. */
    @SerialName("attempts_remaining") val attemptsRemaining: Int? = null,
    /** Which request field was refused, e.g. `source_text`. */
    val field: String? = null,
    /** Why: `in_progress` / `used` for an idempotency key, the store's reason for a purchase. */
    val reason: String? = null,
    /** The limit that field has, when it was refused for length. */
    @SerialName("max_characters") val maxCharacters: Int? = null,
    /** A limit refusal: more replies can be bought on this platform (`features.iap_android`). */
    @SerialName("can_buy") val canBuy: Boolean? = null,
    /** With reason `pro_other_platform`: where the account's unlimited Pro works instead. */
    @SerialName("pro_platforms") val proPlatforms: List<String>? = null
)
