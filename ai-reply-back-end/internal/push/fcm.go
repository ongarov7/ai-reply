package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/googleauth"
)

// FCM әдепкі мекенжайлары.
const (
	GoogleTokenURL = googleauth.TokenURL
	FCMEndpoint    = "https://fcm.googleapis.com"
	fcmScope       = "https://www.googleapis.com/auth/firebase.messaging"
)

// Android арналары: қосымша дәл осы идентификаторлармен жасайды.
const (
	AndroidChannelGeneral   = "general"
	AndroidChannelImportant = "important"
)

// maxCollapseIDBytes — APNs apns-collapse-id тақырыбының шегі.
const maxCollapseIDBytes = 64

// FCMConfig — Firebase қызметтік тіркелгісі.
type FCMConfig struct {
	ProjectID   string
	ClientEmail string
	PrivateKey  string // PEM
	// TokenURL and Endpoint are overridden only in tests.
	TokenURL   string
	Endpoint   string
	HTTPClient *http.Client
	Now        func() time.Time
}

// FCM — Firebase Cloud Messaging HTTP v1 провайдері (Android және iOS).
type FCM struct {
	cfg    FCMConfig
	tokens *googleauth.TokenSource
	client *http.Client
	now    func() time.Time
}

// NewFCM — кілтті тексеріп, провайдер жасайды. Қате мәтінінде кілт мазмұны болмайды.
func NewFCM(cfg FCMConfig) (*FCM, error) {
	if strings.TrimSpace(cfg.ProjectID) == "" || strings.TrimSpace(cfg.ClientEmail) == "" {
		return nil, errors.New("fcm: the Firebase project id and client e-mail are required")
	}
	if !strings.Contains(cfg.ClientEmail, "@") {
		return nil, errors.New("fcm: the client e-mail must be the service account e-mail")
	}
	key, err := googleauth.ParseRSAKey(cfg.PrivateKey)
	if err != nil {
		return nil, errors.New("fcm: the private key is not a valid service-account private key")
	}
	if cfg.TokenURL == "" {
		cfg.TokenURL = GoogleTokenURL
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = FCMEndpoint
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				Proxy:               http.ProxyFromEnvironment,
				ForceAttemptHTTP2:   true,
				MaxIdleConnsPerHost: 16,
				IdleConnTimeout:     90 * time.Second,
				TLSHandshakeTimeout: 10 * time.Second,
			},
		}
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	tokens, err := googleauth.New(googleauth.Config{
		ClientEmail: cfg.ClientEmail, Key: key, Scope: fcmScope, TokenURL: cfg.TokenURL, HTTPClient: client, Now: now,
	})
	if err != nil {
		return nil, fmt.Errorf("fcm: %w", err)
	}
	return &FCM{cfg: cfg, tokens: tokens, client: client, now: now}, nil
}

// Name — провайдер аты.
func (f *FCM) Name() string { return "fcm" }

type fcmRequest struct {
	Message fcmMessage `json:"message"`
}

type fcmMessage struct {
	Token        string            `json:"token"`
	Notification *fcmNotification  `json:"notification,omitempty"`
	Data         map[string]string `json:"data,omitempty"`
	Android      *fcmAndroid       `json:"android,omitempty"`
	APNs         *fcmAPNs          `json:"apns,omitempty"`
}

type fcmNotification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type fcmAndroid struct {
	Priority     string                  `json:"priority,omitempty"`
	TTL          string                  `json:"ttl,omitempty"`
	Notification *fcmAndroidNotification `json:"notification,omitempty"`
}

type fcmAndroidNotification struct {
	Image        string `json:"image,omitempty"`
	ChannelID    string `json:"channel_id,omitempty"`
	Tag          string `json:"tag,omitempty"`
	DefaultSound bool   `json:"default_sound,omitempty"`
}

type fcmAPNs struct {
	Headers map[string]string `json:"headers,omitempty"`
	Payload fcmAPNsPayload    `json:"payload"`
}

type fcmAPNsPayload struct {
	APS fcmAPS `json:"aps"`
}

type fcmAPS struct {
	Sound    string `json:"sound,omitempty"`
	ThreadID string `json:"thread-id,omitempty"`
	Category string `json:"category,omitempty"`
}

// APNs category identifiers select the pre-registered localized iOS action.
// The ordinary notification category stays in data.category and thread-id.
var buttonCategories = map[string]string{
	"open":      "REPLY_AI_OPEN",
	"pro":       "REPLY_AI_PRO",
	"subscribe": "REPLY_AI_SUBSCRIBE",
	"details":   "REPLY_AI_DETAILS",
	"rules":     "REPLY_AI_RULES",
}

// buildFCMMessage — HTTP v1 денесі. Жіберуде де, өлшем тексерісінде де қолданылады.
//
// A notification + data message. Android: while the app is in the background
// the FCM SDK shows it on the channel named here; in the foreground the app's
// FirebaseMessagingService shows it itself with the same channel and tag. The
// tag is the notification id, so a repeated delivery replaces the first one.
// iOS: Firebase turns the notification into aps.alert and copies the data
// keys to the top level of the APNs payload; the apns headers make it an alert
// push that collapses by notification id and expires with the TTL.
func buildFCMMessage(token string, msg Message, now time.Time) fcmRequest {
	priority, channel, apnsPriority := "NORMAL", AndroidChannelGeneral, "5"
	if msg.Important {
		priority, channel, apnsPriority = "HIGH", AndroidChannelImportant, "10"
	}
	android := &fcmAndroid{
		Priority: priority,
		Notification: &fcmAndroidNotification{
			ChannelID: channel, Tag: msg.CollapseID, DefaultSound: true,
		},
	}
	// A single first-party asset, never an arbitrary URL from campaign data.
	if banner := msg.Data["marketing_image"]; msg.Category == "marketing" && (banner == "https://ai-reply.kz/static/giveaway.jpg" || banner == "https://ai-reply.kz/sandbox/static/giveaway.jpg") {
		android.Notification.Image = banner
	}
	headers := map[string]string{"apns-push-type": "alert", "apns-priority": apnsPriority}
	if id := collapseID(msg.CollapseID); id != "" {
		headers["apns-collapse-id"] = id
	}
	if msg.TTL > 0 {
		android.TTL = fmt.Sprintf("%ds", int64(msg.TTL/time.Second))
		headers["apns-expiration"] = strconv.FormatInt(now.Add(msg.TTL).Unix(), 10)
	}
	aps := fcmAPS{Sound: "default", ThreadID: msg.Category}
	if button, exists := msg.Data["button"]; exists {
		if link := msg.Data["link"]; link != "" && domain.ValidNotificationButton(button, link) {
			aps.Category = buttonCategories[button]
		}
		if aps.Category == "" {
			msg.Data = maps.Clone(msg.Data)
			delete(msg.Data, "button")
		}
	}
	return fcmRequest{Message: fcmMessage{
		Token:        token,
		Notification: &fcmNotification{Title: msg.Title, Body: msg.Body},
		Data:         msg.Data,
		Android:      android,
		APNs: &fcmAPNs{
			Headers: headers,
			Payload: fcmAPNsPayload{APS: aps},
		},
	}}
}

// collapseID — APNs 64 байттан ұзын collapse id қабылдамайды (UTF-8 шекарасында қиылады).
func collapseID(id string) string {
	if len(id) <= maxCollapseIDBytes {
		return id
	}
	cut := maxCollapseIDBytes
	for cut > 0 && (id[cut]&0xC0) == 0x80 {
		cut--
	}
	return id[:cut]
}

// Send — бір құрылғыға бір хабарлама.
func (f *FCM) Send(ctx context.Context, target Target, msg Message) Result {
	started := f.now()
	access, err := f.tokens.Token(ctx)
	if err != nil {
		return Result{Outcome: Retry, Code: "OAUTH_TOKEN_UNAVAILABLE", Detail: safeDetail(err.Error())}
	}
	// A token refresh can take the remaining lifetime of a scheduled push.
	// Do not restart its delivery window when the OAuth request finishes.
	now := f.now()
	if msg.TTL > 0 {
		msg.TTL -= max(0, now.Sub(started))
		if msg.TTL < time.Second {
			return Result{Outcome: Expired, Code: "expired"}
		}
	}
	body, err := json.Marshal(buildFCMMessage(target.Token, msg, now))
	if err != nil {
		return Result{Outcome: Rejected, Code: "PAYLOAD_ENCODING", Detail: "payload could not be encoded"}
	}
	endpoint := strings.TrimRight(f.cfg.Endpoint, "/") + "/v1/projects/" + url.PathEscape(f.cfg.ProjectID) + "/messages:send"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return Result{Outcome: Rejected, Code: "REQUEST", Detail: "request could not be built"}
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	res, err := f.client.Do(req)
	if err != nil {
		return transportFailure(ctx, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64*1024))

	if res.StatusCode == http.StatusOK {
		var ok struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(raw, &ok)
		return Result{Outcome: Accepted, MessageID: ok.Name, StatusCode: res.StatusCode}
	}
	result := ClassifyFCM(res.StatusCode, raw, res.Header.Get("Retry-After"), f.now())
	if res.StatusCode == http.StatusUnauthorized {
		f.tokens.Forget() // the cached OAuth token was refused: fetch a new one next time
	}
	return result
}

type fcmError struct {
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
		Details []struct {
			Type            string `json:"@type"`
			ErrorCode       string `json:"errorCode"`
			FieldViolations []struct {
				Field string `json:"field"`
			} `json:"fieldViolations"`
		} `json:"details"`
	} `json:"error"`
}

// ClassifyFCM — HTTP v1 қатесін жіктейді.
//
// https://firebase.google.com/docs/reference/fcm/rest/v1/ErrorCode
//
//	UNREGISTERED (404), SENDER_ID_MISMATCH (403), INVALID_ARGUMENT on
//	message.token (400)            → InvalidToken (dead Android and iOS tokens alike)
//	QUOTA_EXCEEDED (429), UNAVAILABLE (503), INTERNAL (500),
//	UNAUTHENTICATED (401), network → Retry
//	THIRD_PARTY_AUTH_ERROR         → Rejected: the APNs key in the Firebase
//	                                 project is missing or wrong, retries cannot help
//	INVALID_ARGUMENT on the payload, other 4xx → Rejected
func ClassifyFCM(status int, body []byte, retryAfterHeader string, now time.Time) Result {
	var parsed fcmError
	_ = json.Unmarshal(body, &parsed)
	code := parsed.Error.Status
	tokenField := false
	for _, d := range parsed.Error.Details {
		if strings.HasSuffix(d.Type, "google.firebase.fcm.v1.FcmError") && d.ErrorCode != "" {
			code = d.ErrorCode
		}
		for _, v := range d.FieldViolations {
			if v.Field == "message.token" {
				tokenField = true
			}
		}
	}
	result := Result{
		Code:       code,
		StatusCode: status,
		Detail:     statusDetail(status, code),
		RetryAfter: retryAfter(retryAfterHeader, now),
	}
	switch {
	case code == "UNREGISTERED", code == "SENDER_ID_MISMATCH":
		result.Outcome = InvalidToken
	case code == "INVALID_ARGUMENT" && tokenField:
		result.Outcome = InvalidToken
	case code == "THIRD_PARTY_AUTH_ERROR":
		result.Outcome = Rejected
	case code == "QUOTA_EXCEEDED", code == "UNAVAILABLE", code == "INTERNAL", code == "UNAUTHENTICATED":
		result.Outcome = Retry
	case status == http.StatusTooManyRequests, status == http.StatusUnauthorized, status >= 500:
		result.Outcome = Retry
	default:
		result.Outcome = Rejected
	}
	if result.Code == "" {
		result.Code = fmt.Sprintf("HTTP_%d", status)
	}
	return result
}
