// Package httpx — HTTP қабатының ортақ бөлшектері: қате конверті, JSON оқу/жазу.
package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

// Қате кодтары — клиент оларды өз тілінде көрсетеді (мәтінге тәуелді емес).
const (
	CodeInvalidRequest  = "INVALID_REQUEST"
	CodeInvalidOTP      = "INVALID_OTP"
	CodeOTPExpired      = "OTP_EXPIRED"
	CodeUnauthorized    = "UNAUTHORIZED"
	CodeTokenExpired    = "TOKEN_EXPIRED"
	CodeAccountDisabled = "ACCOUNT_DISABLED"
	CodeDailyLimit      = "DAILY_LIMIT_REACHED"
	CodeMonthlyLimit    = "MONTHLY_LIMIT_REACHED"
	CodeSubExpired      = "SUBSCRIPTION_EXPIRED"
	CodeRateLimited     = "RATE_LIMITED"
	CodeProviderDown    = "AI_PROVIDER_UNAVAILABLE"
	CodeProviderTimeout = "AI_TIMEOUT"
	CodeEmptyCompletion = "AI_EMPTY_RESPONSE"
	CodePaymentRequired = "PAYMENT_REQUIRED"
	CodeNotFound        = "NOT_FOUND"
	CodeConflict        = "CONFLICT"
	CodeDemoDisabled    = "DEMO_AUTH_DISABLED"
	CodeInternal        = "INTERNAL_ERROR"

	// Кіру: пошта OTP, Google, Apple.
	CodeInvalidEmail        = "INVALID_EMAIL"
	CodeOTPAlreadyUsed      = "OTP_ALREADY_USED"
	CodeOTPAttemptsExceeded = "OTP_ATTEMPTS_EXCEEDED"
	CodeOTPResendCooldown   = "OTP_RESEND_COOLDOWN"
	CodeEmailDelivery       = "EMAIL_DELIVERY_FAILED"
	CodeEmailInUse          = "EMAIL_ALREADY_IN_USE"
	CodePhoneInUse          = "IDENTITY_ALREADY_LINKED"
	CodeInvalidIDToken      = "INVALID_ID_TOKEN"
	CodeAuthProviderDown    = "AUTH_PROVIDER_UNAVAILABLE"

	// Push хабарламалары.
	CodePushDisabled = "PUSH_DISABLED"

	// Тарифтер мен сатып алу.
	CodePlanUnavailable   = "PLAN_UNAVAILABLE"
	CodePurchasesDisabled = "PURCHASES_DISABLED"

	// Ағымдағы шарттарға келісім жоқ: қолданба келісім экранына қайтады.
	CodeConsentRequired = "CONSENT_REQUIRED"

	// Дауысты мәтінге айналдырудың тәуліктік шегі толды (жауап квотасынан бөлек).
	CodeVoiceLimit = "VOICE_LIMIT_REACHED"

	// Screenshot replies: the price needs approval, the balance cannot pay it,
	// image analysis is off, not consented to or used up for today.
	CodeCreditConfirmation   = "CREDIT_CONFIRMATION_REQUIRED"
	CodeInsufficientCredits  = "INSUFFICIENT_CREDITS"
	CodeScreenshotImageOff   = "SCREENSHOT_IMAGE_UNAVAILABLE"
	CodeScreenshotConsent    = "SCREENSHOT_CONSENT_REQUIRED"
	CodeScreenshotImageLimit = "SCREENSHOT_IMAGE_LIMIT_REACHED"

	// Қосымша ішіндегі сатып алулар (App Store, Google Play).
	CodeIAPUnavailable         = "IAP_UNAVAILABLE"
	CodePurchaseInvalid        = "PURCHASE_INVALID"
	CodePurchaseOwnedElsewhere = "PURCHASE_BELONGS_TO_ANOTHER_ACCOUNT"
	CodeStoreUnavailable       = "STORE_UNAVAILABLE"
)

// ErrorBody — қате конверті.
type ErrorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

type errorEnvelope struct {
	Error ErrorBody `json:"error"`
}

// JSON — сәтті жауап.
func JSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(payload)
}

// Error — тұрақты кодпен қате жауабы. Ішкі мәтін ешқашан клиентке кетпейді.
func Error(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	JSON(w, status, errorEnvelope{Error: ErrorBody{Code: code, Message: message, Details: details}})
}

// detailer — клиентке қосымша мәлімет беретін қате (мысалы, retry_after_seconds).
type detailer interface {
	Details() map[string]any
}

// Fail — домендік қатені HTTP мәртебесі мен кодына айналдырады.
func Fail(w http.ResponseWriter, err error) {
	status, code, message := Translate(err)
	var details map[string]any
	var d detailer
	if errors.As(err, &d) {
		details = d.Details()
		if seconds, ok := details["retry_after_seconds"].(int); ok && seconds > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
		}
	}
	Error(w, status, code, message, details)
}

// Translate — қате → (мәртебе, код, хабар).
func Translate(err error) (int, string, string) {
	public := func(fallback string) string {
		var e interface{ PublicMessage() string }
		if errors.As(err, &e) {
			return e.PublicMessage()
		}
		return fallback
	}
	proStatus := func() int {
		var e interface{ HTTPStatus() int }
		if errors.As(err, &e) && e.HTTPStatus() == http.StatusConflict {
			return http.StatusConflict
		}
		return http.StatusForbidden
	}
	switch {
	case errors.Is(err, domain.ErrProDeviceLimit):
		return proStatus(), "PRO_DEVICE_LIMIT_REACHED", public("Your Pro subscription already has an authorized device in this category.")
	case errors.Is(err, domain.ErrProDeviceRevoked):
		return proStatus(), "PRO_DEVICE_REVOKED", public("Pro access for this device has been revoked.")
	case errors.Is(err, domain.ErrProDeviceIdentity):
		return proStatus(), "PRO_DEVICE_IDENTITY_REQUIRED", public("Pro requires a verified app installation. Contact support.")
	case errors.Is(err, domain.ErrProDeviceManagementForbidden):
		return http.StatusForbidden, "PRO_DEVICE_MANAGEMENT_FORBIDDEN", "Use an authorized device or contact support to release this slot."
	case errors.Is(err, domain.ErrInvalidEmail):
		return http.StatusBadRequest, CodeInvalidEmail, "The e-mail address is not valid."
	case errors.Is(err, domain.ErrOTPAlreadyUsed):
		return http.StatusBadRequest, CodeOTPAlreadyUsed, "The code has already been used."
	case errors.Is(err, domain.ErrOTPAttemptsExceeded):
		return http.StatusTooManyRequests, CodeOTPAttemptsExceeded, "Too many attempts. Request a new code."
	case errors.Is(err, domain.ErrOTPCooldown):
		return http.StatusTooManyRequests, CodeOTPResendCooldown, "Wait before requesting a new code."
	case errors.Is(err, domain.ErrEmailDelivery):
		return http.StatusServiceUnavailable, CodeEmailDelivery, "The e-mail could not be sent."
	case errors.Is(err, domain.ErrEmailInUse):
		return http.StatusConflict, CodeEmailInUse, "This e-mail belongs to another account."
	case errors.Is(err, domain.ErrPhoneInUse):
		return http.StatusConflict, CodePhoneInUse, "This phone number belongs to another account."
	case errors.Is(err, domain.ErrInvalidIDToken):
		return http.StatusUnauthorized, CodeInvalidIDToken, "The sign-in token is not valid."
	case errors.Is(err, domain.ErrAuthProviderUnavailable):
		return http.StatusServiceUnavailable, CodeAuthProviderDown, "The sign-in provider is unavailable."
	case errors.Is(err, domain.ErrInvalidOTP):
		return http.StatusBadRequest, CodeInvalidOTP, "The code is not correct."
	case errors.Is(err, domain.ErrOTPExpired):
		return http.StatusBadRequest, CodeOTPExpired, "The code has expired."
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized, CodeUnauthorized, "Authentication is required."
	case errors.Is(err, domain.ErrAccountDisabled):
		return http.StatusForbidden, CodeAccountDisabled, "This account is disabled."
	case errors.Is(err, domain.ErrConsentRequired):
		return http.StatusForbidden, CodeConsentRequired, "Accept the current terms and privacy policy to use AI replies."
	case errors.Is(err, domain.ErrDailyLimit), errors.Is(err, domain.ErrProPlatformMismatch):
		return http.StatusTooManyRequests, CodeDailyLimit, "Daily generation limit reached."
	case errors.Is(err, domain.ErrMonthlyLimit):
		return http.StatusTooManyRequests, CodeMonthlyLimit, "Monthly generation limit reached."
	case errors.Is(err, domain.ErrVoiceLimit):
		return http.StatusTooManyRequests, CodeVoiceLimit, "Daily voice transcription limit reached."
	case errors.Is(err, domain.ErrCreditConfirmation):
		return http.StatusConflict, CodeCreditConfirmation, "This reply may use more replies than you approved."
	case errors.Is(err, domain.ErrInsufficientCredits):
		return http.StatusPaymentRequired, CodeInsufficientCredits, "Not enough replies left for this request."
	case errors.Is(err, domain.ErrScreenshotImageOff):
		return http.StatusForbidden, CodeScreenshotImageOff, "Screenshot image analysis is not available right now."
	case errors.Is(err, domain.ErrScreenshotConsent):
		return http.StatusForbidden, CodeScreenshotConsent, "Agree to send the screenshot for analysis first."
	case errors.Is(err, domain.ErrScreenshotImageLimit):
		return http.StatusTooManyRequests, CodeScreenshotImageLimit, "Daily screenshot image analysis limit reached."
	case errors.Is(err, domain.ErrSubscriptionGone):
		return http.StatusPaymentRequired, CodeSubExpired, "The subscription has expired."
	case errors.Is(err, domain.ErrPaymentRequired):
		return http.StatusPaymentRequired, CodePaymentRequired, "Payment is required."
	case errors.Is(err, domain.ErrPlanUnavailable):
		return http.StatusConflict, CodePlanUnavailable, "This plan is not available."
	case errors.Is(err, domain.ErrPurchasesDisabled):
		return http.StatusForbidden, CodePurchasesDisabled, "Purchases are not available right now."
	case errors.Is(err, domain.ErrIAPUnavailable):
		return http.StatusForbidden, CodeIAPUnavailable, "In-app purchases are not available right now."
	case errors.Is(err, domain.ErrPurchaseInvalid):
		return http.StatusBadRequest, CodePurchaseInvalid, "The store did not confirm this purchase."
	case errors.Is(err, domain.ErrPurchaseOwnedElsewhere):
		return http.StatusConflict, CodePurchaseOwnedElsewhere, "This purchase belongs to another account."
	case errors.Is(err, domain.ErrStoreUnavailable):
		return http.StatusServiceUnavailable, CodeStoreUnavailable, "The store could not be reached. Try again later."
	case errors.Is(err, domain.ErrRateLimited):
		return http.StatusTooManyRequests, CodeRateLimited, "Too many requests. Try again shortly."
	case errors.Is(err, domain.ErrProviderTimeout):
		return http.StatusGatewayTimeout, CodeProviderTimeout, "The generation timed out."
	case errors.Is(err, domain.ErrProviderDown):
		return http.StatusBadGateway, CodeProviderDown, "The AI provider is unavailable."
	case errors.Is(err, domain.ErrEmptyCompletion):
		return http.StatusBadGateway, CodeEmptyCompletion, "The provider returned no usable reply."
	case errors.Is(err, domain.ErrOutputCharacterLimit):
		return http.StatusBadGateway, "AI_OUTPUT_LIMIT_EXCEEDED", "The generated message could not fit the requested length. Try again."
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, CodeNotFound, "Not found."
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict, CodeConflict, "Already exists."
	case errors.Is(err, domain.ErrPushDisabled):
		return http.StatusConflict, CodePushDisabled, "Push notifications are not configured on this server."
	case errors.Is(err, domain.ErrDemoDisabled):
		return http.StatusForbidden, CodeDemoDisabled, "Demo authentication is disabled."
	case errors.Is(err, domain.ErrInvalidRequest):
		return http.StatusBadRequest, CodeInvalidRequest, "The request is not valid."
	default:
		return http.StatusInternalServerError, CodeInternal, "Something went wrong."
	}
}

// Decode — денесі шектелген JSON оқу. Дене ешқашан журналға жазылмайды.
func Decode(w http.ResponseWriter, r *http.Request, maxBytes int64, target any) error {
	if maxBytes <= 0 {
		maxBytes = 32 * 1024
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return domain.ErrInvalidRequest
		}
		return domain.ErrInvalidRequest
	}
	return nil
}

// ClientIP — прокси артында да жұмыс істейтін IP анықтау.
//
// With TRUST_PROXY the address is the right-most X-Forwarded-For entry: the
// one our reverse proxy appended from the connection it accepted. Everything
// to its left came from the client and can be anything, so a forged first
// entry cannot pick a fresh rate-limit bucket per request. X-Real-IP is not
// read: a proxy that does not overwrite it passes the client's value along.
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if values := r.Header.Values("X-Forwarded-For"); len(values) > 0 {
			parts := strings.Split(values[len(values)-1], ",")
			if ip := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
