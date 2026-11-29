package kz.yerek.aireply.ai

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kz.yerek.aireply.data.account.ApiClient
import kz.yerek.aireply.data.account.ApiError
import kz.yerek.aireply.data.account.ApiException
import kz.yerek.aireply.data.account.AccountSession
import kz.yerek.aireply.data.account.AccountUsageCache
import kz.yerek.aireply.data.account.ReplyResponseDto
import kz.yerek.aireply.domain.model.BusinessContext
import kz.yerek.aireply.domain.model.EmojiPolicy
import kz.yerek.aireply.domain.model.GrammaticalGender
import kz.yerek.aireply.domain.model.ReplyLanguagePreference
import kz.yerek.aireply.domain.model.ReplyLength
import kz.yerek.aireply.domain.model.ReplyTone
import kz.yerek.aireply.domain.model.WorkingHours
import kz.yerek.aireply.domain.model.WorkingHoursBehaviour

/**
 * Generates a reply through the authenticated `/api/v1/ai/reply` endpoint.
 *
 * Жауап серверде жасалады: құрылғыда провайдер кілті жоқ.
 *
 * This is the transport a signed-in user gets. Compared with the legacy
 * install-token path it adds two things: the request is attributed to a real
 * account, and the response carries the quota back, so the keyboard can show
 * "3 left today" without a second round trip. The template and working-hours
 * context are per-reply choices the user just made on screen. The profile
 * travels too, so an edit made after registration reaches the very next
 * reply — but only to a server that announced it accepts it ([AIFeatures]).
 */
class AccountReplyTransport(
    private val baseUrl: String,
    private val session: AccountSession,
    private val usageCache: AccountUsageCache,
    private val context: RequestContext,
    private val timeoutMs: Int = AIConfiguration.REQUEST_TIMEOUT_MS,
    /** How a request is sent; a test seam. */
    private val clientFactory: (baseUrl: String, timeoutMs: Int) -> ApiClient = { url, timeout -> ApiClient(url, timeout) }
) : ReplyTransport {

    /**
     * What this one reply needs. No device identifier, no contacts, no chat
     * history, no location: only the message being answered and how to answer it.
     */
    data class RequestContext(
        val message: String,
        /** What the user typed or dictated for this reply. May be blank. */
        val userInstruction: String,
        val templateId: String,
        val templateName: String,
        val templateRelationship: String,
        val templateTone: ReplyTone,
        val templateInstructions: String,
        val templateReplyLength: ReplyLength,
        val templateEmojiPolicy: EmojiPolicy,
        val templateWorkingHoursBehaviour: WorkingHoursBehaviour,
        val templateBusiness: BusinessContext?,
        /**
         * The APP's language, used for logging and template naming only. The
         * reply's language follows the incoming message unless the user set
         * [replyLanguage].
         */
        val appLanguage: String,
        val business: WorkingHours.Context?,
        val appVersion: String,
        /** "About me", trimmed. Empty when the user wrote nothing. */
        val profileDescription: String = "",
        val profileRole: String = "",
        val profileTone: ReplyTone = ReplyTone.NATURAL,
        val profileBusiness: BusinessContext = BusinessContext.EMPTY,
        /** Null answers in the language of the copied message. */
        val replyLanguage: ReplyLanguagePreference? = null,
        /** Null until the user was asked. Only the enum value is ever sent. */
        val grammaticalGender: GrammaticalGender? = null,
        /** The keyboard layout's code (`kk`, `ru`, `en`) when Reply was tapped. */
        val inputLanguage: String? = null,
        /** This action's [IdempotencyKey]; a header, never part of the body. */
        val idempotencyKey: String? = null
    )

    override suspend fun generate(prompt: ReplyPromptBuilder.Prompt): GeneratedReply {
        if (!session.isSignedIn) AIReplyError.AuthenticationFailed.raise()

        val client = clientFactory(baseUrl, timeoutMs)
        val features = AILimits.features
        val body = encode(context, features)
        // Built once: the retry after a token refresh is the same action and sends the same key.
        val headers = IdempotencyKey.headers(context.idempotencyKey, features)

        val payload = try {
            session.authenticated { token ->
                client.request("POST", "api/v1/ai/reply", body, token, headers)
            }
        } catch (exception: ApiException) {
            throw failure(exception.error)
        }

        val decoded = runCatching {
            json.decodeFromString(ReplyResponseDto.serializer(), payload)
        }.getOrNull() ?: AIReplyError.ServiceUnavailable.raise()

        // The server's count, cached so the keyboard can render it instantly.
        usageCache.store(decoded.usage)

        val text = ReplyNetworking.unwrapQuotes(decoded.reply.trim())
        if (text.isEmpty()) AIReplyError.EmptyResponse.raise()
        return GeneratedReply(text = text, detectedLanguage = decoded.detectedLanguage)
    }

    // ----------------------------------------------------------- wire format

    @Serializable
    private data class ReplyRequest(
        @SerialName("source_text") val sourceText: String,
        val instruction: String? = null,
        val language: String,
        @SerialName("template_id") val templateId: String,
        val template: Template,
        val profile: ProfileBlock? = null,
        @SerialName("business_context") val businessContext: WorkingHoursBlock? = null,
        @SerialName("input_language") val inputLanguage: String? = null,
        val platform: String,
        @SerialName("app_version") val appVersion: String
    )

    /**
     * Who is replying. Every field is optional: an empty one is left out, and
     * the server falls back to the copy it saved at registration.
     */
    @Serializable
    private data class ProfileBlock(
        val description: String? = null,
        val role: String? = null,
        @SerialName("preferred_tone") val preferredTone: String? = null,
        val business: Business? = null,
        @SerialName("reply_language") val replyLanguage: String? = null,
        @SerialName("grammatical_gender") val grammaticalGender: String? = null
    )

    @Serializable
    private data class Business(
        val offering: String? = null,
        val summary: String? = null,
        val rules: List<String>? = null
    ) {
        companion object {
            fun of(source: BusinessContext?): Business? {
                if (source == null || source.isEmpty) return null
                return Business(
                    offering = source.offering.trim().ifEmpty { null },
                    summary = source.summary.trim().ifEmpty { null },
                    rules = source.cleanRules.ifEmpty { null }
                )
            }
        }
    }

    @Serializable
    private data class Template(
        val name: String,
        val relationship: String,
        val tone: String,
        val instructions: String,
        @SerialName("reply_length") val replyLength: String,
        @SerialName("emoji_policy") val emojiPolicy: String,
        @SerialName("working_hours_behaviour") val workingHoursBehaviour: String,
        val business: Business? = null
    )

    @Serializable
    private data class WorkingHoursBlock(
        val enabled: Boolean,
        @SerialName("is_within_working_hours") val isWithinWorkingHours: Boolean,
        @SerialName("current_local_time") val currentLocalTime: String,
        @SerialName("next_working_period") val nextWorkingPeriod: String? = null,
        @SerialName("weekly_schedule") val weeklySchedule: String? = null
    )

    companion object {
        /**
         * [map] as the exception the caller catches; a spent limit also says
         * whether more replies can be bought here (`details.can_buy`).
         */
        fun failure(error: ApiError, map: (ApiError) -> AIReplyError = ::map): AIReplyException =
            AIReplyException(map(error), canBuy = canBuy(error))

        fun canBuy(error: ApiError): Boolean = when (error) {
            is ApiError.DailyLimitReached -> error.canBuy
            is ApiError.MonthlyLimitReached -> error.canBuy
            else -> false
        }

        private val json = Json {
            ignoreUnknownKeys = true
            encodeDefaults = true
            explicitNulls = false
        }

        /**
         * The wire format, exposed so tests can pin it without a server.
         *
         * Each optional field goes only to a server that announced it: the
         * profile basics and the reply language with
         * [AIFeatures.replyPreferences], the gender and the layout language
         * with [AIFeatures.senderProfile].
         */
        internal fun encode(context: RequestContext, features: AIFeatures): String =
            json.encodeToString(
                ReplyRequest.serializer(),
                ReplyRequest(
                    sourceText = context.message,
                    instruction = context.userInstruction.trim().ifEmpty { null },
                    language = context.appLanguage,
                    templateId = context.templateId,
                    template = Template(
                        name = context.templateName,
                        relationship = context.templateRelationship,
                        tone = context.templateTone.raw,
                        instructions = context.templateInstructions,
                        replyLength = context.templateReplyLength.raw,
                        emojiPolicy = context.templateEmojiPolicy.raw,
                        workingHoursBehaviour = context.templateWorkingHoursBehaviour.raw,
                        business = Business.of(context.templateBusiness)
                    ),
                    profile = profileBlock(context, features),
                    businessContext = context.business?.let {
                        WorkingHoursBlock(
                            enabled = it.isEnabled,
                            isWithinWorkingHours = it.isWithinWorkingHours,
                            currentLocalTime = it.currentLocalTime,
                            nextWorkingPeriod = it.nextWorkingPeriod,
                            weeklySchedule = it.weeklySchedule
                        )
                    },
                    inputLanguage = context.inputLanguage.takeIf { features.senderProfile },
                    platform = "android",
                    appVersion = context.appVersion
                )
            )

        /**
         * Null when there is nothing to say: no text, the default tone, no
         * reply language and no gender. A language or a gender on its own still
         * sends the block.
         */
        private fun profileBlock(context: RequestContext, features: AIFeatures): ProfileBlock? {
            val basics = features.replyPreferences
            val description = context.profileDescription.takeIf { basics && it.isNotEmpty() }
            val role = context.profileRole.takeIf { basics && it.isNotEmpty() }
            val business = if (basics) Business.of(context.profileBusiness) else null
            val language = context.replyLanguage?.raw.takeIf { basics }
            val gender = context.grammaticalGender?.raw.takeIf { features.senderProfile }
            val customTone = basics && context.profileTone != ReplyTone.NATURAL
            if (description == null && role == null && business == null && language == null &&
                gender == null && !customTone
            ) {
                return null
            }
            return ProfileBlock(
                description = description,
                role = role,
                preferredTone = context.profileTone.raw.takeIf { basics },
                business = business,
                replyLanguage = language,
                grammaticalGender = gender
            )
        }

        /**
         * Backend failures become the closed set the UI already knows how to
         * show.
         *
         * A spent quota and a burst of requests are different problems with
         * different fixes - wait until tomorrow (or next month), versus wait a
         * few seconds - so they stay different errors. They used to share one,
         * and a user who tapped Regenerate twice was told their day's replies
         * were gone.
         */
        fun map(error: ApiError): AIReplyError = when (error) {
            is ApiError.Offline -> AIReplyError.Offline
            is ApiError.TimedOut, is ApiError.ProviderTimeout -> AIReplyError.TimedOut
            is ApiError.Cancelled -> AIReplyError.Cancelled
            is ApiError.Unauthorized, is ApiError.AccountDisabled -> AIReplyError.AuthenticationFailed
            is ApiError.ConsentRequired -> AIReplyError.ConsentRequired
            is ApiError.MonthlyLimitReached ->
                error.proPlatforms?.let { AIReplyError.ProOtherPlatform(it) } ?: AIReplyError.MonthlyQuotaExhausted
            is ApiError.DailyLimitReached ->
                error.proPlatforms?.let { AIReplyError.ProOtherPlatform(it) } ?: AIReplyError.QuotaExhausted
            is ApiError.SubscriptionExpired,
            is ApiError.PaymentRequired -> AIReplyError.QuotaExhausted
            is ApiError.ProDeviceLimit -> AIReplyError.ProDeviceLimit
            is ApiError.ProDeviceRevoked -> AIReplyError.ProDeviceRevoked
            is ApiError.ProDeviceIdentity -> AIReplyError.ProDeviceIdentity
            is ApiError.RateLimited -> AIReplyError.RateLimited
            // The same action is still being written: waiting a moment is the fix.
            // A key that already paid for its replay: a new tap is a new action.
            is ApiError.GenerationConflict ->
                if (error.inProgress) AIReplyError.RateLimited else AIReplyError.ServiceUnavailable
            is ApiError.EmptyResponse -> AIReplyError.EmptyResponse
            is ApiError.SourceTooLong -> {
                // The server is the source of truth: remember its limit, so
                // the counter and the next check use it.
                AILimits.storeSourceLimit(error.limit)
                AIReplyError.MessageTooLong(error.limit)
            }
            is ApiError.InvalidRequest ->
                AIReplyError.MessageTooLong(AILimits.current.sourceCharacters)
            // The instruction, not the message: say so, with the server's limit.
            is ApiError.InstructionTooLong -> AIReplyError.InstructionTooLong(error.limit)
            else -> AIReplyError.ServiceUnavailable
        }
    }
}
