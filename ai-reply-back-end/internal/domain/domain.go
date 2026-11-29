// Package domain — домендік нысандар мен қателер. Мұнда SQL де, HTTP та жоқ.
package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Қолданушының күйі.
const (
	UserActive   = "active"
	UserDisabled = "disabled"
)

// Жазылым күйлері.
const (
	SubTrial          = "trial"
	SubActive         = "active"
	SubExpired        = "expired"
	SubCancelled      = "cancelled"
	SubPaymentPending = "payment_pending"
)

// Кіру тәсілдері (auth_identities.kind).
const (
	IdentityPhone  = "phone"
	IdentityEmail  = "email"
	IdentityGoogle = "google"
	IdentityApple  = "apple"
)

// OTP мақсаттары (otp_codes.purpose).
const (
	OTPPurposeLogin     = "login"
	OTPPurposeLinkEmail = "link_email"
	OTPPurposeLinkPhone = "link_phone"
	// OTPPurposeDelete — тіркелгіні веб-беттен жою (/account/delete).
	OTPPurposeDelete = "delete"
)

// OTP жабылу себептері (otp_codes.consumed_reason).
const (
	OTPReasonVerified       = "verified"
	OTPReasonSuperseded     = "superseded"
	OTPReasonExpired        = "expired"
	OTPReasonAttempts       = "attempts"
	OTPReasonDeliveryFailed = "delivery_failed"
)

// Платформалар.
const (
	PlatformIOS     = "ios"
	PlatformAndroid = "android"
	PlatformWeb     = "web"
	PlatformMacOS   = "macos"
	PlatformWindows = "windows"
	PlatformLegacy  = "legacy"
)

// Жіберушінің грамматикалық жынысы (user_profiles.grammatical_gender).
// Тек орыс тіліндегі септеу үшін: есімнен, поштадан не хат-хабардан ешқашан
// болжанбайды, пайдаланушы өзі таңдайды.
const (
	GenderMale        = "male"
	GenderFemale      = "female"
	GenderUnspecified = "unspecified"
)

// IsGrammaticalGender — рұқсат етілген мән бе.
func IsGrammaticalGender(v string) bool {
	return v == GenderMale || v == GenderFemale || v == GenderUnspecified
}

// MaxOnboardingVersion — клиент жібере алатын онбординг нұсқасының шегі.
const MaxOnboardingVersion = 1000

// Қолдау көрсетілетін тілдер.
var Locales = []string{"kk", "ru", "en", "uz"}

// NormalizeLocale белгісіз тілді ағылшынға түсіреді.
func NormalizeLocale(v string) string {
	if len(v) > 2 {
		v = v[:2]
	}
	for _, l := range Locales {
		if l == v {
			return l
		}
	}
	return "en"
}

// NormalizePreferredLanguage — клиент жіберген тіл коды → kk | ru | en | uz, белгісізі "".
//
// Unlike NormalizeLocale nothing falls back to English silently: "RU" and
// "ru-KZ" become "ru", an unsupported code becomes "" and the caller decides
// (PATCH /me rejects it).
func NormalizePreferredLanguage(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if i := strings.IndexAny(v, "-_"); i >= 0 {
		v = v[:i]
	}
	for _, l := range Locales {
		if l == v {
			return l
		}
	}
	return ""
}

// ResolveLanguage — бірінші қолдау көрсетілетін тіл (preferred → орнату → тіркелгі), әйтпесе en.
func ResolveLanguage(candidates ...string) string {
	for _, c := range candidates {
		if l := NormalizePreferredLanguage(c); l != "" {
			return l
		}
	}
	return "en"
}

// User — есептік жазба. Мұнда хабарлама мазмұны ешқашан болмайды.
type User struct {
	ID           string
	Phone        string
	Email        string
	Status       string
	Locale       string
	Timezone     string
	Platform     string
	AppVersion   string
	OSVersion    string
	Kind         string
	LegacyClient string
	// PreferredLanguage — қолданушы өзі таңдаған тіл (kk | ru | en | uz), "" — таңдалмаған.
	// Хабарламалар мен хаттардың тілі осыдан шығады; Locale әр кірген сайын жаңарады.
	PreferredLanguage string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	LastActiveAt      *time.Time
}

// Identifier — көрсетуге жарамды негізгі идентификатор.
func (u User) Identifier() string {
	if u.Phone != "" {
		return u.Phone
	}
	if u.Email != "" {
		return u.Email
	}
	return u.ID
}

// Identity — қолданушының бір кіру тәсілі.
//
// Value is the verified e-mail or phone for those kinds, and the provider's
// immutable subject (`sub`) for Google and Apple — never their e-mail, which
// can change or be a private relay.
type Identity struct {
	ID                    string
	UserID                string
	Kind                  string
	Value                 string
	Country               string
	ProviderEmail         string
	ProviderEmailVerified bool
	VerifiedAt            *time.Time
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// Profile — жауап дербестендіру үшін қажет ең аз мәлімет.
type Profile struct {
	UserID              string
	DisplayName         string
	Role                string
	Description         string
	PreferredTone       string
	BusinessOffering    string
	BusinessSummary     string
	BusinessRules       []string
	OnboardingCompleted bool
	// GrammaticalGender — male | female | unspecified. Жеке дерек: журналға,
	// usage оқиғасына және әкімші JSON-ына түспейді.
	GrammaticalGender string
	// OnboardingVersion — аяқталған онбордингтің ең жоғары нұсқасы (тек өседі).
	OnboardingVersion int
	UpdatedAt         time.Time
}

// LegalConsent records the exact public document versions accepted by an account.
// A withdrawn consent stays as a record (withdrawn_at) and no longer counts.
type LegalConsent struct {
	ID             string
	UserID         string
	TermsVersion   string
	PrivacyVersion string
	AcceptedAt     time.Time
	Locale         string
	Platform       string
	AppVersion     string
	CreatedAt      time.Time
}

// Device — тіркелген құрылғы (push негізі осында).
type Device struct {
	ID         string
	UserID     string
	Platform   string
	AppVersion string
	OSVersion  string
	Model      string
	Locale     string
	PushToken  string
	PushOn     bool
	CreatedAt  time.Time
	LastSeenAt time.Time
	RevokedAt  *time.Time
}

// Plan — тариф. Лимиттер кодта емес, дерекқорда.
type Plan struct {
	ID              string
	Code            string
	Name            map[string]string
	Description     map[string]string
	Price           int64
	Currency        string
	DailyLimit      int
	MonthlyLimit    int
	EntitlementKind string
	PeriodDays      int
	IsFree          bool
	IsActive        bool
	// IsVisible — customers see the plan (apps, landing, /api/v1/plans).
	IsVisible  bool
	SortOrder  int
	CreatedAt  time.Time
	UpdatedAt  time.Time
	ArchivedAt *time.Time
}

const (
	EntitlementDaily = "daily"
	// Monthly is a permanent reply grant per paid billing period, not a calendar quota.
	EntitlementMonthly   = "monthly"
	EntitlementWelcome   = "welcome"
	EntitlementUnlimited = "unlimited"
)

func (p Plan) Unlimited() bool { return p.EntitlementKind == EntitlementUnlimited && !p.IsFree }

// Listed — тариф клиентке көрсетіледі: қосулы, көрінеді, мұрағатта емес.
func (p Plan) Listed() bool { return p.IsActive && p.IsVisible && p.ArchivedAt == nil }

// Localized таңдалған тілдегі атауды қайтарады (болмаса — ағылшынша).
func (p Plan) LocalizedName(locale string) string { return pick(p.Name, locale) }

// LocalizedDescription — сипаттаманың аудармасы.
func (p Plan) LocalizedDescription(locale string) string { return pick(p.Description, locale) }

func pick(m map[string]string, locale string) string {
	if m == nil {
		return ""
	}
	if v := m[NormalizeLocale(locale)]; v != "" {
		return v
	}
	if v := m["en"]; v != "" {
		return v
	}
	for _, v := range m {
		if v != "" {
			return v
		}
	}
	return ""
}

// Subscription — қолданушының тарифке қатысы.
type Subscription struct {
	ID          string
	UserID      string
	PlanID      string
	Status      string
	Source      string
	StartedAt   time.Time
	ExpiresAt   *time.Time
	AutoRenews  *bool
	CancelledAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// IsUsable — квота беруге жарамды күй ме.
func (s Subscription) IsUsable(now time.Time) bool {
	if s.Status != SubActive && s.Status != SubTrial {
		return false
	}
	if s.ExpiresAt != nil && now.After(*s.ExpiresAt) {
		return false
	}
	return true
}

// Entitlement — қолданушының нақты дәл қазіргі құқығы.
type Entitlement struct {
	DailyCreditGrant   int
	CreditsNeverExpire bool
	Plan               Plan
	Subscription       *Subscription
	DailyLimit         int
	MonthlyLimit       int
	Unlimited          bool
	UsedToday          int
	UsedMonth          int
	ResetsAt           time.Time
	// Balance — тарифтен тыс бөліктер (pass, бонус, кредиттер).
	Balance CreditBalance
	// StoreUnlimited — every usable unlimited purchase with the channel it was
	// sold through. UnscopedUnlimited — an unlimited grant with no such channel
	// (an administrator's assignment), which keeps the account-wide policy.
	StoreUnlimited    []StoreUnlimitedAccess
	UnscopedUnlimited bool
}

// StoreUnlimitedAccess — one unlimited purchase. Platform is where it was
// bought: ios or macos (App Store bundle), android (Google Play), web (the
// website, sold for a computer), or "" for an unidentified historical record.
type StoreUnlimitedAccess struct {
	Platform       string
	SubscriptionID string
}

// RemainingTotal — барлық бөлік бойынша қалғаны: тариф + pass + бонус + кредиттер.
func (e Entitlement) RemainingTotal() int { return e.Remaining() + e.Balance.Extra() }

// Remaining — бүгін қалған генерация саны (тек тариф: remaining_today).
//
// A monthly cap (MonthlyLimit > 0) can end the day early: what is left today
// is never more than what is left this month.
func (e Entitlement) Remaining() int {
	if e.DailyLimit <= 0 {
		return 0
	}
	left := e.DailyLimit - e.UsedToday
	if e.MonthlyLimit > 0 {
		left = min(left, e.MonthlyLimit-e.UsedMonth)
	}
	return max(left, 0)
}

// AIReport — AI жасаған мәтінге шағым (POST /api/v1/ai/reports).
//
// Text is the generated reply or message, stored only when the person chose
// to include it. The copied message and the instruction are never part of a
// report.
type AIReport struct {
	ID         string
	UserID     string
	Mode       string // reply | compose
	Reason     string
	Comment    string
	Text       string
	Platform   string
	AppVersion string
	Status     string // open | resolved
	CreatedAt  time.Time
	ResolvedAt *time.Time
	ResolvedBy string
}

// Шағым күйлері.
const (
	ReportOpen     = "open"
	ReportResolved = "resolved"
)

// ReportStatuses — әкімші сүзгісінің мәндері.
var ReportStatuses = []string{ReportOpen, ReportResolved}

// ReportReasons — шағым себептері (қолданбалар осы кодтарды жібереді).
var ReportReasons = []string{"offensive", "harmful", "false_info", "wrong_language", "other"}

// ReportModes — шағым қай режимнің мәтініне.
var ReportModes = []string{"reply", "compose"}

// Шағым өрістерінің шегі (таңбамен).
const (
	ReportCommentMax = 500
	ReportTextMax    = 2000
)

// UsageEvent — тек метадерек. source_text те, жауап та жоқ.
type UsageEvent struct {
	ID           string
	UserID       string
	DeviceID     string
	PlanID       string
	Model        string
	Status       string
	ErrorCode    string
	InputTokens  int
	OutputTokens int
	TotalTokens  int
	CostMicros   int64
	LatencyMS    int
	ProviderMS   int
	Platform     string
	AppVersion   string
	Language     string
	// SourceChars — пайдаланушы мәтінінің ұзындығы; transcribe режимінде —
	// дауыс жазбасының секунды (жоғары қарай дөңгелектелген).
	SourceChars int
	// Mode — reply | compose | polish | transcribe. Reply мен compose бір
	// квотаны жұмсайды, polish пен transcribe квотаға кірмейді.
	Mode string
	// PromptVersion — reply_v3, reply_v3+repair_v1, compose_v2, polish_v1, transcribe_v1 …
	PromptVersion string
	// Units — replies this generation charged (1 + the AI-context surcharge;
	// 0 when nothing was charged: an error, a free replay, polish, voice).
	Units int
	// ContextChars — characters of the account AI context it carried (a number only).
	ContextChars int
	// CachedTokens and ReasoningTokens — the parts of InputTokens and
	// OutputTokens the provider reported as cached input and reasoning.
	CachedTokens    int
	ReasoningTokens int
	// MaxUnits — the most a screenshot reply could cost, as approved by the
	// person (0 for every other mode); CreditPolicy — what priced it.
	MaxUnits     int
	CreditPolicy string
	CreatedAt    time.Time
}

// AdminUser — әкімші тіркелгісі (мобильді қолданушыдан бөлек).
type AdminUser struct {
	ID           string
	Email        string
	Name         string
	PasswordHash string
	Role         string
	Locale       string
	IsActive     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
	LastLoginAt  *time.Time
}

// AuditEntry — әкімшінің әрбір маңызды әрекеті.
type AuditEntry struct {
	ID         string
	AdminID    string
	AdminEmail string
	Action     string
	EntityType string
	EntityID   string
	Metadata   map[string]any
	IP         string
	CreatedAt  time.Time
}

// Payment — төлем жазбасы (demo адаптерінде де нақты жазба қалады).
type Payment struct {
	ID          string
	UserID      string
	PlanID      string
	Provider    string
	ProviderRef string
	Amount      int64
	Currency    string
	Status      string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Домендік қателер — HTTP қабаты бұларды тұрақты кодтарға айналдырады.
var (
	ErrNotFound         = errors.New("not found")
	ErrConflict         = errors.New("conflict")
	ErrInvalidOTP       = errors.New("invalid otp")
	ErrOTPExpired       = errors.New("otp expired")
	ErrUnauthorized     = errors.New("unauthorized")
	ErrAccountDisabled  = errors.New("account disabled")
	ErrDailyLimit       = errors.New("daily limit reached")
	ErrMonthlyLimit     = errors.New("monthly limit reached")
	ErrSubscriptionGone = errors.New("subscription expired")
	ErrInvalidRequest   = errors.New("invalid request")
	ErrRateLimited      = errors.New("rate limited")
	ErrProviderDown     = errors.New("ai provider unavailable")
	ErrProviderTimeout  = errors.New("ai provider timeout")
	ErrEmptyCompletion  = errors.New("empty completion")
	ErrPaymentRequired  = errors.New("payment required")
	ErrDemoDisabled     = errors.New("demo authentication disabled")
	// ErrConsentRequired — ағымдағы шарттар мен құпиялық саясатына келісім жоқ
	// (не кері қайтарылған): AI сұраныстары тоқтайды.
	ErrConsentRequired = errors.New("legal consent required")

	// Кіру: пошта, OTP, Google және Apple.
	ErrInvalidEmail            = errors.New("invalid email")
	ErrOTPAlreadyUsed          = errors.New("otp already used")
	ErrOTPAttemptsExceeded     = errors.New("otp attempts exceeded")
	ErrOTPCooldown             = errors.New("otp resend cooldown")
	ErrEmailDelivery           = errors.New("email delivery failed")
	ErrEmailInUse              = errors.New("email belongs to another account")
	ErrPhoneInUse              = errors.New("phone belongs to another account")
	ErrInvalidIDToken          = errors.New("invalid identity token")
	ErrAuthProviderUnavailable = errors.New("auth provider unavailable")

	// Тарифтер мен сатып алу.
	// ErrPlanUnavailable — the plan is hidden, disabled, archived or free.
	// ErrPurchasesDisabled — buying is switched off or no verified billing exists.
	ErrPlanUnavailable   = errors.New("plan is not available for purchase")
	ErrPurchasesDisabled = errors.New("purchases are disabled")

	// ErrSourceTooLong — көшірілген хабарлама әкімші бекіткен шектен ұзын.
	// ErrInvalidRequest-ті орайды: ескі клиенттер бұрынғыдай INVALID_REQUEST
	// алады, жаңалары details ішінен нақты шекті оқиды.
	ErrSourceTooLong = fmt.Errorf("%w: source text too long", ErrInvalidRequest)

	// ErrInstructionMissing / ErrInstructionTooLong — compose режимінің нұсқауы
	// бос немесе әкімші бекіткен шектен ұзын. Екеуі де INVALID_REQUEST.
	ErrInstructionMissing = fmt.Errorf("%w: instruction is empty", ErrInvalidRequest)
	ErrInstructionTooLong = fmt.Errorf("%w: instruction too long", ErrInvalidRequest)

	// ErrVoiceLimit — дауысты мәтінге айналдырудың бір қолданушыға тәуліктік
	// шегі толды (LIMIT_TRANSCRIBE_PER_DAY). Жауап квотасына қатысы жоқ.
	ErrVoiceLimit = errors.New("voice transcription daily limit reached")

	// Screenshot replies (internal/screenshot). ErrCreditConfirmation — the
	// request may cost more replies than the person approved: nothing was
	// charged or sent, the app shows the price and asks again.
	// ErrInsufficientCredits — the balance cannot pay the most it may cost.
	ErrCreditConfirmation  = errors.New("credit confirmation required")
	ErrInsufficientCredits = errors.New("insufficient credits")
	// ErrScreenshotImageOff — image analysis is switched off (admin).
	// ErrScreenshotConsent — image analysis without the current consent.
	// ErrScreenshotImageLimit — an unlimited plan used today's image analyses.
	ErrScreenshotImageOff   = errors.New("screenshot image analysis is off")
	ErrScreenshotConsent    = errors.New("screenshot image consent required")
	ErrScreenshotImageLimit = errors.New("daily screenshot image limit reached")
)

// ScreenshotLimitError — today's image analyses of an unlimited plan are used.
type ScreenshotLimitError struct {
	Limit    int
	ResetsAt time.Time
}

func (e *ScreenshotLimitError) Error() string { return ErrScreenshotImageLimit.Error() }
func (e *ScreenshotLimitError) Unwrap() error { return ErrScreenshotImageLimit }

// Details — the cap and when it resets.
func (e *ScreenshotLimitError) Details() map[string]any {
	return map[string]any{"daily_limit": e.Limit, "resets_at": e.ResetsAt.Format(time.RFC3339)}
}

// VoiceLimitError — дауыс шегі: қанша және қашан жаңарады (429 VOICE_LIMIT_REACHED).
type VoiceLimitError struct {
	Limit    int
	ResetsAt time.Time
}

func (e *VoiceLimitError) Error() string { return ErrVoiceLimit.Error() }
func (e *VoiceLimitError) Unwrap() error { return ErrVoiceLimit }

// Details — клиентке кететін қосымша мәлімет.
func (e *VoiceLimitError) Details() map[string]any {
	return map[string]any{"daily_limit": e.Limit, "resets_at": e.ResetsAt.Format(time.RFC3339)}
}

// AudioError — дауыс жазбасы жарамсыз (400 INVALID_REQUEST, details.field = "audio").
//
// Reason is required, too_large, format, unreadable, too_short or too_long;
// the limits travel with every reason, so a client shows the server's numbers
// rather than the ones it was built with.
type AudioError struct {
	Reason     string
	MaxSeconds int
	MaxBytes   int
}

func (e *AudioError) Error() string { return "invalid audio: " + e.Reason }

// Unwrap — ErrInvalidRequest: код INVALID_REQUEST, басқа өрістердегідей.
func (e *AudioError) Unwrap() error { return ErrInvalidRequest }

// Details — қай өріс, неге, шектер (жазбаның өзі емес).
func (e *AudioError) Details() map[string]any {
	return map[string]any{"field": "audio", "reason": e.Reason, "max_seconds": e.MaxSeconds, "max_bytes": e.MaxBytes}
}

// RetryAfterError — қатемен бірге қайта сұрауға болатын уақыт.
//
// The HTTP layer turns it into a Retry-After header and a
// `retry_after_seconds` detail, so a client can count down without guessing.
type RetryAfterError struct {
	Err   error
	After time.Duration
}

// RetryAfter — err-ді күту уақытымен орайды.
func RetryAfter(err error, after time.Duration) error {
	return &RetryAfterError{Err: err, After: after}
}

func (e *RetryAfterError) Error() string { return e.Err.Error() }
func (e *RetryAfterError) Unwrap() error { return e.Err }

// Seconds — жоғары қарай дөңгелектелген, кемінде 1 секунд.
func (e *RetryAfterError) Seconds() int {
	seconds := int((e.After + time.Second - 1) / time.Second)
	if seconds < 1 {
		return 1
	}
	return seconds
}

// Details — клиентке кететін қосымша мәлімет.
func (e *RetryAfterError) Details() map[string]any {
	return map[string]any{"retry_after_seconds": e.Seconds()}
}

// OTPAttemptError — код қате; қанша әрекет қалғаны айтылады.
type OTPAttemptError struct{ Remaining int }

func (e *OTPAttemptError) Error() string { return ErrInvalidOTP.Error() }
func (e *OTPAttemptError) Unwrap() error { return ErrInvalidOTP }

// Details — клиентке кететін қосымша мәлімет.
func (e *OTPAttemptError) Details() map[string]any {
	return map[string]any{"attempts_remaining": e.Remaining}
}

// Push хабарламалары.
var (
	// ErrPushDisabled — PUSH_NOTIFICATIONS_ENABLED=false не FCM бапталмаған.
	ErrPushDisabled = errors.New("push notifications are not configured")
)

// FieldError — сұраныстың қай өрісі жарамсыз (400 INVALID_REQUEST + details.field).
type FieldError struct {
	Field  string
	Reason string
}

func (e *FieldError) Error() string {
	if e.Reason != "" {
		return "invalid " + e.Field + ": " + e.Reason
	}
	return "invalid " + e.Field
}

// Unwrap — ErrInvalidRequest: ескі клиенттер бұрынғыдай INVALID_REQUEST алады.
func (e *FieldError) Unwrap() error { return ErrInvalidRequest }

// Details — клиентке қай өріс екені (мәннің өзі емес).
func (e *FieldError) Details() map[string]any {
	d := map[string]any{"field": e.Field}
	if e.Reason != "" {
		d["reason"] = e.Reason
	}
	return d
}

// InvalidField — FieldError жасайды.
func InvalidField(field, reason string) error { return &FieldError{Field: field, Reason: reason} }

// ConflictError — сұраныс бұрынғы күйге қайшы (409 CONFLICT + details.field).
type ConflictError struct {
	Field  string
	Reason string
}

func (e *ConflictError) Error() string { return "conflict on " + e.Field + ": " + e.Reason }

// Unwrap — ErrConflict.
func (e *ConflictError) Unwrap() error { return ErrConflict }

// Details — қай өріс екені.
func (e *ConflictError) Details() map[string]any {
	return map[string]any{"field": e.Field, "reason": e.Reason}
}

// ConflictField — ConflictError жасайды.
func ConflictField(field, reason string) error { return &ConflictError{Field: field, Reason: reason} }
