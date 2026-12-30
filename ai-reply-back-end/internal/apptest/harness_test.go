// Package apptest — толық стекті ұштан-ұшқа тексеретін тесттер.
package apptest

import (
	"bytes"
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/admin"
	"github.com/aireply/ai-reply-back-end/internal/ai"
	"github.com/aireply/ai-reply-back-end/internal/aicontext"
	"github.com/aireply/ai-reply-back-end/internal/auth"
	"github.com/aireply/ai-reply-back-end/internal/credits"
	"github.com/aireply/ai-reply-back-end/internal/database"
	"github.com/aireply/ai-reply-back-end/internal/domain"
	"github.com/aireply/ai-reply-back-end/internal/downloads"
	"github.com/aireply/ai-reply-back-end/internal/email"
	"github.com/aireply/ai-reply-back-end/internal/iap"
	"github.com/aireply/ai-reply-back-end/internal/iap/appstore"
	"github.com/aireply/ai-reply-back-end/internal/iap/appstore/appstoretest"
	"github.com/aireply/ai-reply-back-end/internal/iap/googleplay"
	"github.com/aireply/ai-reply-back-end/internal/iap/googleplay/playtest"
	"github.com/aireply/ai-reply-back-end/internal/installations"
	"github.com/aireply/ai-reply-back-end/internal/legal"
	"github.com/aireply/ai-reply-back-end/internal/limits"
	"github.com/aireply/ai-reply-back-end/internal/localization"
	"github.com/aireply/ai-reply-back-end/internal/marketing"
	"github.com/aireply/ai-reply-back-end/internal/middleware"
	"github.com/aireply/ai-reply-back-end/internal/notifications"
	"github.com/aireply/ai-reply-back-end/internal/payments"
	"github.com/aireply/ai-reply-back-end/internal/plans"
	"github.com/aireply/ai-reply-back-end/internal/prodevices"
	"github.com/aireply/ai-reply-back-end/internal/productevents"
	"github.com/aireply/ai-reply-back-end/internal/push"
	"github.com/aireply/ai-reply-back-end/internal/reports"
	"github.com/aireply/ai-reply-back-end/internal/repository"
	"github.com/aireply/ai-reply-back-end/internal/screenshot"
	"github.com/aireply/ai-reply-back-end/internal/simulator"
	"github.com/aireply/ai-reply-back-end/internal/subscriptions"
	"github.com/aireply/ai-reply-back-end/internal/support"
	"github.com/aireply/ai-reply-back-end/internal/traits"
	"github.com/aireply/ai-reply-back-end/internal/transport/adminapi"
	"github.com/aireply/ai-reply-back-end/internal/transport/api"
	"github.com/aireply/ai-reply-back-end/internal/transport/simulatorapi"
	"github.com/aireply/ai-reply-back-end/internal/transport/web"
	"github.com/aireply/ai-reply-back-end/internal/users"
	"github.com/aireply/ai-reply-back-end/migrations"
	"github.com/mattn/go-sqlite3"
)

// fakeProvider — тестте нақты OpenAI орнына.
type fakeProvider struct {
	mu    sync.Mutex
	reply string
	// replies — кезекпен қайтарылатын жауаптар; біткенде reply қолданылады.
	replies []string
	// Scripted generations can carry token metadata alongside an error.
	generations   []fakeGeneration
	err           error
	calls         int
	prompts       []ai.Prompt
	lastUser      string
	lastDeveloper string
	lastMaxTokens int
	// hold — келесі шақыру клиент кеткенше күтеді; арна шақыру басталғанда жабылады.
	hold chan struct{}
	// inputTokens and outputTokens — the usage the next generations report
	// (0 — 120 and 40). countTokens — what CountInputTokens answers (0 — the
	// count is unavailable, as on a provider without the endpoint).
	inputTokens, outputTokens, countTokens int
	counts                                 int
}

type fakeGeneration struct {
	completion ai.Completion
	err        error
}

// CountInputTokens — the provider's input-token count (image requests only).
func (f *fakeProvider) CountInputTokens(_ context.Context, prompt ai.Prompt) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counts++
	if f.countTokens <= 0 {
		return 0, domain.ErrProviderDown
	}
	return f.countTokens, nil
}

// usage — sets the token usage the next generations report.
func (f *fakeProvider) usage(input, output int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputTokens, f.outputTokens = input, output
}

func (f *fakeProvider) Name() string  { return "fake" }
func (f *fakeProvider) Model() string { return "test-model" }

// holdNext — келесі шақыру сұраныс тоқтағанша (клиент байланысты үзгенше) жауап бермейді.
func (f *fakeProvider) holdNext() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hold = make(chan struct{})
	return f.hold
}

func (f *fakeProvider) Generate(ctx context.Context, prompt ai.Prompt) (ai.Completion, error) {
	f.mu.Lock()
	if hold := f.hold; hold != nil {
		f.hold = nil
		f.calls++
		f.mu.Unlock()
		close(hold)
		<-ctx.Done()
		// What the OpenAI client reports when the request is cancelled under it.
		return ai.Completion{}, domain.ErrProviderDown
	}
	defer f.mu.Unlock()
	f.calls++
	f.prompts = append(f.prompts, prompt)
	f.lastUser = prompt.User
	f.lastDeveloper = prompt.Developer
	f.lastMaxTokens = prompt.MaxOutputTokens
	if f.err != nil {
		return ai.Completion{}, f.err
	}
	if len(f.generations) > 0 {
		next := f.generations[0]
		f.generations = f.generations[1:]
		return next.completion, next.err
	}
	text := f.reply
	if len(f.replies) > 0 {
		text, f.replies = f.replies[0], f.replies[1:]
	}
	input, output := 120, 40
	if f.inputTokens > 0 {
		input = f.inputTokens
	}
	if f.outputTokens > 0 {
		output = f.outputTokens
	}
	return ai.Completion{
		Text: text, Model: "test-model", InputTokens: input, OutputTokens: output, ProviderMS: 12,
	}, nil
}

// fakeSpeech — OpenAI /audio/transcriptions орнына httptest сервері.
//
// The harness wires the real ai.OpenAI client to it, so the multipart body,
// languages[], the prompt and the one retry after a 400 are what a test sees.
type fakeSpeech struct {
	mu      sync.Mutex
	server  *httptest.Server
	calls   []speechRequest
	replies []speechReply
	// hold — келесі сұраныс осы арна жабылғанша жауап бермейді; entered сұраныс келгенде жабылады.
	hold, entered chan struct{}
}

// speechRequest — провайдерге келген бір сұраныс (өрістер және файл).
type speechRequest struct {
	fields      map[string][]string
	fileName    string
	contentType string
	file        []byte
}

type speechReply struct {
	status int
	body   string
}

const speechTranscript = "Сәлем! Ертең кездесейік."

func newFakeSpeech(t *testing.T) *fakeSpeech {
	f := &fakeSpeech{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/realtime" {
			serveFakeRealtime(t, w, r)
			return
		}
		req := speechRequest{}
		if r.URL.Path != "/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer sk-test-key" {
			t.Errorf("speech request: %s %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if err := r.ParseMultipartForm(8 << 20); err == nil {
			req.fields = r.MultipartForm.Value
			if files := r.MultipartForm.File["file"]; len(files) == 1 {
				req.fileName, req.contentType = files[0].Filename, files[0].Header.Get("Content-Type")
				if file, err := files[0].Open(); err == nil {
					req.file, _ = io.ReadAll(file)
					_ = file.Close()
				}
			}
		}
		f.mu.Lock()
		f.calls = append(f.calls, req)
		reply := speechReply{http.StatusOK, `{"text":"  ` + speechTranscript + ` ","languages":[{"code":"kk"}],"usage":{"input_tokens":30,"output_tokens":8}}`}
		if len(f.replies) > 0 {
			reply, f.replies = f.replies[0], f.replies[1:]
		}
		hold, entered := f.hold, f.entered
		f.hold, f.entered = nil, nil
		f.mu.Unlock()
		if hold != nil {
			close(entered)
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	}))
	t.Cleanup(f.server.Close)
	return f
}

// respond — келесі жауаптар (реті бойынша), кейін — әдепкі сәтті жауап.
func (f *fakeSpeech) respond(replies ...speechReply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies = append(f.replies, replies...)
}

// holdNext — келесі сұраныс release жабылғанша жауап бермейді; entered — ол келді.
func (f *fakeSpeech) holdNext() (entered <-chan struct{}, release chan<- struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hold, f.entered = make(chan struct{}), make(chan struct{})
	return f.entered, f.hold
}

func (f *fakeSpeech) requests() []speechRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]speechRequest(nil), f.calls...)
}

// fakePush — FCM орнына (Android және iOS): не жіберілгенін жазады, жауапты тест таңдайды.
type fakePush struct {
	mu      sync.Mutex
	sent    []fakeSent
	results []push.Result
	onSend  func()
}

type fakeSent struct {
	token string
	msg   push.Message
}

func (f *fakePush) Name() string { return "fcm" }

func (f *fakePush) Send(_ context.Context, target push.Target, msg push.Message) push.Result {
	f.mu.Lock()
	hook := f.onSend
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, fakeSent{token: target.Token, msg: msg})
	if len(f.results) > 0 {
		res := f.results[0]
		f.results = f.results[1:]
		return res
	}
	return push.Result{Outcome: push.Accepted, MessageID: "projects/test/messages/" + strconv.Itoa(len(f.sent))}
}

// respond — келесі жіберулердің нәтижелері (реті бойынша), кейін — Accepted.
func (f *fakePush) respond(results ...push.Result) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.results = append(f.results, results...)
}

// whenSending — әр жіберу сәтінде орындалады (провайдер жауап бергенге дейін), nil — алып тастайды.
func (f *fakePush) whenSending(hook func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onSend = hook
}

func (f *fakePush) messages() []fakeSent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeSent(nil), f.sent...)
}

// fakeNotificationMailer — хабарлама хаттарын жадта ұстайды (Resend орнына).
type fakeNotificationMailer struct {
	mu   sync.Mutex
	sent []email.Outgoing
	fail []error
}

func (f *fakeNotificationMailer) Send(_ context.Context, msg email.Outgoing) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.fail) > 0 {
		err := f.fail[0]
		f.fail = f.fail[1:]
		return err
	}
	f.sent = append(f.sent, msg)
	return nil
}

// failNext — келесі жіберулердің қателері (реті бойынша).
func (f *fakeNotificationMailer) failNext(errs ...error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = append(f.fail, errs...)
}

func (f *fakeNotificationMailer) messages() []email.Outgoing {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]email.Outgoing(nil), f.sent...)
}

// fakeEmailRenderer — хат мазмұны: түр, тіл және params (нақты үлгілер аудармаларда).
type fakeEmailRenderer struct{}

func (fakeEmailRenderer) Render(kind, locale string, params map[string]string) (email.Content, error) {
	if kind == "no_template" {
		return email.Content{}, email.ErrTemplateMissing
	}
	return email.Content{Subject: kind + " " + locale, Text: params["plan"], HTML: "<p>" + params["plan"] + "</p>"}, nil
}

// harness — жинақталған қолданба.
type harness struct {
	t             *testing.T
	cfg           config.Config
	server        *httptest.Server
	store         *repository.Store
	db            *database.DB
	provider      *fakeProvider
	speech        *fakeSpeech // дауыс → мәтін провайдерінің жалған сервері
	clock         *traits.FixedClock
	logs          *synchronizedLogBuffer
	dbPath        string
	admin         *admin.Service
	limits        *limits.Service
	credits       *credits.Service
	authSvc       *auth.Service
	users         *users.Service
	installations *installations.Service
	notify        *notifications.Service
	events        *notifications.Events
	// push — the FCM fake both platforms send through; mail — notification e-mails.
	push *fakePush
	mail *fakeNotificationMailer
	// pushClock — installations and notifications only: backoff tests move it
	// without expiring the access tokens that run on clock.
	pushClock *traits.FixedClock
	// iap — store purchases; apple signs transactions with a fake Apple-shaped chain the
	// verifier trusts, play is the fake Google OAuth + androidpublisher (withIAP only).
	iap   *iap.Service
	apple *appstoretest.Chain
	play  *playtest.Server
}

// harnessOption — жекелеген тесттің баптауы (мысалы, лимитті азайту).
type harnessOption func(env map[string]string)

// withEnv — ортадағы бір мәнді ауыстырады.
func withEnv(key, value string) harnessOption {
	return func(env map[string]string) { env[key] = value }
}

// welcomeBonusEnv — тестке ғана: жаңа тіркелгінің бонусы (welcome_bonus_units баптауы).
const welcomeBonusEnv = "TEST_WELCOME_BONUS_UNITS"

// withWelcomeBonus — жаңа тіркелгілер units бонус алады.
//
// Off (0) by default: the quota, notice and limit tests are about the plan,
// and a bonus would quietly pay for the generations they expect refused.
func withWelcomeBonus(units int) harnessOption {
	return withEnv(welcomeBonusEnv, strconv.Itoa(units))
}

const (
	adminEmail    = "admin@aireply.test"
	adminPassword = "super-secret-admin-pass"
)

// seedTestAdmin writes the row admin.Bootstrap would, with a low PBKDF2 round
// count. A stored hash names its own rounds, and the production count costs over
// a second under the race detector, in every harness and every admin sign-in.
func seedTestAdmin(store *repository.Store, cfg config.Config) error {
	const rounds = 1000
	salt := []byte("test-admin-salt")
	key, err := pbkdf2.Key(sha256.New, cfg.Admin.BootstrapPassword, salt, rounds, 32)
	if err != nil {
		return err
	}
	hash := "pbkdf2-sha256$" + strconv.Itoa(rounds) + "$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(key)
	_, err = store.CreateAdmin(context.Background(), domain.AdminUser{Email: cfg.Admin.BootstrapEmail, Name: "Administrator",
		PasswordHash: hash, Role: "admin", Locale: "ru"})
	return err
}

func newHarness(t *testing.T, opts ...harnessOption) *harness {
	t.Helper()
	return newHarnessWithPhoneSender(t, nil, opts...)
}

func newHarnessWithPhoneSender(t *testing.T, sender auth.Sender, opts ...harnessOption) *harness {
	t.Helper()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	env := map[string]string{
		"APP_ENV": "development", "APP_PORT": "8084", "PUBLIC_BASE_URL": "http://localhost:8084",
		"SQLITE_PATH": dbPath, "DEFAULT_TIMEZONE": "Asia/Almaty",
		"JWT_ACCESS_SECRET":   "test-access-secret-that-is-long-enough-000",
		"JWT_REFRESH_SECRET":  "test-refresh-secret-that-is-long-enough-0",
		"AUTH_SIGNING_SECRET": "test-legacy-secret-that-is-long-enough-00",
		"ACCESS_TOKEN_TTL":    "15m", "REFRESH_TOKEN_TTL": "720h",
		"OPENAI_API_KEY": "sk-test-key", "OPENAI_MODEL": "test-model",
		// Every switch whose default is "off" for a real server is set here on
		// purpose: demo sign-in, demo checkout and the old install-token API.
		"AUTH_DEMO_MODE": "true", "AUTH_DEMO_OTP": "1111", "LEGACY_API_ENABLED": "true",
		"PAYMENT_MODE": "demo", "PAYMENT_DEMO_CHECKOUT": "true",
		"APPLE_IAP_ACCEPT_SANDBOX": "false",
		"ADMIN_EMAIL":              adminEmail, "ADMIN_PASSWORD": adminPassword,
		"LOG_LEVEL": "info", "LOG_FORMAT": "json", "RATE_AI_PER_MINUTE": "1000",
		"RATE_OTP_REQUEST_PER_HOUR": "100", "RATE_OTP_VERIFY_PER_HOUR": "200",
		"RATE_GENERIC_PER_MINUTE": "1000", "OTP_MAX_ATTEMPTS": "5", "PUSH_NOTIFICATIONS_ENABLED": "true",
		// The fake provider answers the same text to every prompt, so the
		// language check would "repair" most of them. Repair tests switch it on.
		"AI_REPAIR_ENABLED":          "false",
		"RATE_TRANSCRIBE_PER_MINUTE": "1000",
		welcomeBonusEnv:              "0",
		"TEST_APPROVED_ENTITLEMENTS": "false",
	}
	for _, opt := range opts {
		opt(env)
	}
	for key, value := range env {
		t.Setenv(key, value)
	}

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	// Only this fixture sets the derived /sandbox policy directly. It is not
	// an application environment variable and cannot enable primary test mode.
	if env["TEST_GOOGLE_TEST_ONLY"] == "true" {
		cfg.IAP.GoogleAcceptTest, cfg.IAP.GoogleTestOnly = true, true
	}

	db, err := database.Open(database.Options{Path: cfg.Database.Path, MaxReadConns: 4})
	if err != nil {
		t.Fatalf("database: %v", err)
	}
	if _, err := database.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Legacy feature tests deliberately retain their original tariff fixture. New billing
	// tests opt into the current migrated defaults with TEST_APPROVED_ENTITLEMENTS=true.
	if env["TEST_APPROVED_ENTITLEMENTS"] != "true" {
		if _, err := db.Writer().Exec(`UPDATE plans SET daily_message_limit=7, entitlement_kind='daily' WHERE code='free'; DELETE FROM iap_products WHERE code IN ('pack30','pack500','base_monthly','base_yearly','pro_monthly','pro_yearly'); DELETE FROM plans WHERE code IN ('base_monthly','base_yearly','pro_monthly','pro_yearly')`); err != nil {
			t.Fatal(err)
		}
	}
	if env["TEST_LEGACY_DAILY_BASE"] == "true" {
		if _, err := db.Writer().Exec(`UPDATE plans SET daily_message_limit=40,monthly_message_limit=0,entitlement_kind='daily',price=79000 WHERE code='base_monthly'; UPDATE plans SET is_visible=1,is_active=1 WHERE code='base_yearly'; UPDATE plans SET price=345000 WHERE code='pro_monthly'; UPDATE plans SET price=3490000 WHERE code='pro_yearly'; UPDATE iap_products SET price_minor=79000 WHERE code='base_monthly'; UPDATE iap_products SET price_minor=345000 WHERE code='pro_monthly'; UPDATE iap_products SET price_minor=3490000 WHERE code='pro_yearly'`); err != nil {
			t.Fatal(err)
		}
	}
	// The migration writes the production default (50); a test opts in with withWelcomeBonus.
	if _, err := db.Writer().Exec(`UPDATE system_settings SET value = ? WHERE key = ?`,
		env[welcomeBonusEnv], credits.SettingWelcomeUnits); err != nil {
		t.Fatalf("welcome bonus: %v", err)
	}

	// Тест моделінің бағасы (нақты бағалар дерекқорда тұрады, кодта емес).
	if err := repository.New(db).SavePricing(context.Background(), repository.Pricing{
		Model: "test-model", InputPer1M: 0.15, OutputPer1M: 0.60, Currency: "USD",
		EffectiveFrom: time.Unix(0, 0).UTC(),
	}); err != nil {
		t.Fatalf("pricing: %v", err)
	}

	logs := &synchronizedLogBuffer{}
	log := slog.New(slog.NewJSONHandler(io.MultiWriter(logs, io.Discard), &slog.HandlerOptions{Level: slog.LevelDebug}))
	clock := &traits.FixedClock{T: time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)}

	store := repository.New(db)
	planSvc := plans.New(store)
	subSvc := subscriptions.New(store, planSvc, cfg.App.Location()).WithClock(clock)
	userSvc := users.New(store).WithLogger(log).WithClock(clock)
	creditSvc := credits.New(store, log).WithClock(clock).WithTTL(0).
		WithStaleAfter(credits.StaleAfter(cfg.OpenAI.Timeout))
	if sender == nil {
		sender = auth.NewSender(cfg.Auth, log)
	}
	authSvc := auth.New(store, cfg.Auth, sender, subSvc, log).WithClock(clock).
		WithWelcome(creditSvc)
	provider := &fakeProvider{reply: "Сәлеметсіз бе! Бағаны нақтылап, бірер минуттан соң жазамын."}
	limitSvc := limits.New(store, limits.Limits{
		SourceChars:      cfg.Limits.SourceTextChars,
		InstructionChars: cfg.Limits.InstructionChars,
		MaxOutputTokens:  cfg.OpenAI.MaxOutputTokens,
	}).WithTTL(0)
	pushClock := &traits.FixedClock{T: clock.T}
	installSvc := installations.New(store, cfg.Auth.AccessSecret, log).WithClock(pushClock)
	fcm, mail := &fakePush{}, &fakeNotificationMailer{}
	bundle, err := localization.Load()
	if err != nil {
		t.Fatalf("localization: %v", err)
	}
	notifySvc := notifications.New(notifications.Deps{
		PublicBaseURL: cfg.App.PublicBaseURL,
		Repo:          store, Installations: installSvc, Provider: fcm, Plans: planSvc, Config: cfg.Push,
		Location: cfg.App.Location(), Translate: bundle.T, Log: log, Clock: pushClock,
	}).WithEmail(mail, fakeEmailRenderer{})
	notifySvc.WithProDeviceNotificationDelivery(cfg.ProDevices.NotificationsEnabled)
	events := notifications.NewEvents(notifySvc).
		WithDemoPayments(cfg.Payments.DemoCheckout && !cfg.App.IsProduction())
	proDeviceSvc := prodevices.New(store, subSvc, cfg.ProDevices, log).WithClock(clock).WithIdentityKey(cfg.Auth.AccessSecret).
		WithNotifications(notifySvc)
	speech := newFakeSpeech(t)
	speechConfig := cfg.OpenAI
	speechConfig.BaseURL = speech.server.URL
	aiSvc := ai.New(store, subSvc, provider, limitSvc, log).WithClock(clock).WithRepair(cfg.AI.RepairEnabled).
		WithQuotaEvents(events).WithPolishDailyLimit(cfg.Limits.PolishPerDay).
		WithTranscriber(ai.NewOpenAI(speechConfig)).WithTranscribeDailyLimit(cfg.Limits.TranscribePerDay).
		WithProDevices(proDeviceSvc).WithMacContext(cfg.MacContext)
	var screenshotSvc *screenshot.Service
	if env["TEST_LEGACY_SCREENSHOTS"] == "true" {
		screenshotSvc = screenshot.New(store).WithTTL(0)
		aiSvc.WithScreenshotPolicy(screenshotSvc)
	}
	paymentSvc := payments.New(store, subSvc, payments.DemoProvider{}, cfg.Payments.Mode).WithEvents(events).
		WithDemoCheckout(cfg.Payments.DemoCheckout).WithProduction(cfg.App.IsProduction())
	eventSvc := productevents.New(store, log).WithClock(clock)
	reportSvc := reports.New(store, log).WithClock(clock)
	adminSvc := admin.New(store, subSvc, planSvc, cfg, log).WithEvents(events)
	supportSvc := support.New(store, subSvc, log).WithClock(clock).WithNotifier(events).
		WithDiagnostics(adminSvc.SupportDiagnostics)
	iapSvc, err := iap.New(iap.Deps{Repo: store, Config: cfg.IAP, Secret: cfg.Auth.AccessSecret, Log: log})
	if err != nil {
		t.Fatalf("iap: %v", err)
	}
	iapSvc.WithClock(clock).WithTTL(0)
	var (
		appleChain *appstoretest.Chain
		play       *playtest.Server
	)
	if cfg.IAP.Apple() {
		appleChain = appstoretest.NewChain(t, appstoretest.Options{})
		verifier, err := appstore.New(appstore.WithRoot(appleChain.Root))
		if err != nil {
			t.Fatalf("apple verifier: %v", err)
		}
		iapSvc.WithAppleVerifier(verifier)
	}
	if cfg.IAP.Google() {
		play = playtest.New(t, cfg.IAP.GooglePackageName)
		client, err := googleplay.New(play.Config(t))
		if err != nil {
			t.Fatalf("google play: %v", err)
		}
		iapSvc.WithGooglePlay(client)
	}
	simulatorSvc := simulator.New(simulator.Deps{
		Repo: store, Users: userSvc, Subs: subSvc, Plans: planSvc, AI: aiSvc, Limits: limitSvc,
		Config: cfg, Log: log,
	})
	if err := seedTestAdmin(store, cfg); err != nil {
		t.Fatalf("admin bootstrap: %v", err)
	}

	limiter := middleware.NewLimiter()

	aiContextSvc := aicontext.New(store).WithTTL(0)

	marketingSvc := marketing.New(db)
	mux := http.NewServeMux()
	api.New(api.Deps{
		Marketing: marketingSvc, Config: cfg, Auth: authSvc, Users: userSvc, Plans: planSvc, Subs: subSvc,
		AI: aiSvc, Limits: limitSvc, Payments: paymentSvc, Events: eventSvc, Installations: installSvc,
		Notifications: notifySvc, Reports: reportSvc, Support: supportSvc, Limiter: limiter, Log: log,
		Ping:    func(ctx context.Context) error { return db.Reader().PingContext(ctx) },
		Credits: creditSvc, IAP: iapSvc, ProDevices: proDeviceSvc, AIContext: aiContextSvc,
		Screenshots: screenshotSvc}).Register(mux)
	adminapi.New(adminapi.Deps{
		Downloads: downloads.New(db, config.StoreReports{}, log).WithReviewEmail(cfg.Auth.ReviewEmail),
		Marketing: marketingSvc, Config: cfg, Admin: adminSvc, Limits: limitSvc, Notifications: notifySvc,
		Payments: paymentSvc, Reports: reportSvc, Credits: creditSvc, Support: supportSvc, IAP: iapSvc,
		AIContext: aiContextSvc, Screenshots: screenshotSvc, Limiter: limiter, Log: log}).Register(mux)
	simulatorapi.New(simulatorapi.Deps{Config: cfg, Admin: adminSvc, Simulator: simulatorSvc,
		Limiter: limiter, Log: log}).Register(mux)
	webServer, err := web.New(web.Deps{
		Marketing: marketingSvc, Config: cfg, Admin: adminSvc, Plans: planSvc, Payments: paymentSvc,
		Notifications: notifySvc, Bundle: bundle, Limiter: limiter, Log: log})
	if err != nil {
		t.Fatalf("web: %v", err)
	}
	webServer.Register(mux)

	handler := middleware.Chain(mux, middleware.RequestID, middleware.Recover(log), middleware.Logging(log),
		middleware.SecurityHeaders(cfg.App.HSTS()))
	server := httptest.NewServer(handler)

	h := &harness{t: t, cfg: cfg, server: server, store: store, db: db,
		provider: provider, speech: speech, clock: clock, logs: logs, dbPath: dbPath, admin: adminSvc, limits: limitSvc,
		credits: creditSvc,
		authSvc: authSvc, users: userSvc, installations: installSvc, notify: notifySvc, events: events, push: fcm, mail: mail,
		pushClock: pushClock, iap: iapSvc, apple: appleChain, play: play}
	t.Cleanup(func() {
		server.Close()
		_ = db.Close()
	})
	return h
}

// ---------------------------------------------------------------- helpers

type response struct {
	status int
	body   map[string]any
	raw    []byte
	header http.Header
}

func (r response) errorCode() string {
	if errObj, ok := r.body["error"].(map[string]any); ok {
		if code, ok := errObj["code"].(string); ok {
			return code
		}
	}
	return ""
}

func (r response) str(path ...string) string {
	current := any(r.body)
	for _, key := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = m[key]
	}
	if s, ok := current.(string); ok {
		return s
	}
	return ""
}

func (r response) num(path ...string) float64 {
	current := any(r.body)
	for _, key := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return 0
		}
		current = m[key]
	}
	if f, ok := current.(float64); ok {
		return f
	}
	return 0
}

func (h *harness) do(method, path string, body any, headers map[string]string) response {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, h.server.URL+path, reader)
	if err != nil {
		h.t.Fatalf("request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	res, err := h.server.Client().Do(req)
	if err != nil {
		h.t.Fatalf("do: %v", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	parsed := map[string]any{}
	_ = json.Unmarshal(raw, &parsed)
	return response{status: res.StatusCode, body: parsed, raw: raw, header: res.Header}
}

func (h *harness) auth(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// session — демо OTP арқылы кіріп, токендерді қайтарады.
type session struct {
	access  string
	refresh string
	userID  string
	isNew   bool
}

func (h *harness) signIn(identifier string) session {
	h.t.Helper()
	res := h.do(http.MethodPost, "/api/v1/auth/request-otp",
		map[string]any{"identifier": identifier, "locale": "kk"}, nil)
	if res.status != http.StatusOK {
		h.t.Fatalf("request-otp: status %d body %s", res.status, res.raw)
	}
	verify := h.do(http.MethodPost, "/api/v1/auth/verify-otp", map[string]any{
		"identifier": identifier, "code": "1111",
		"device": map[string]any{"platform": "ios", "app_version": "1.0.0", "locale": "kk"},
	}, nil)
	if verify.status != http.StatusOK {
		h.t.Fatalf("verify-otp: status %d body %s", verify.status, verify.raw)
	}
	isNew, _ := verify.body["is_new_user"].(bool)
	s := session{
		access:  verify.str("access_token"),
		refresh: verify.str("refresh_token"),
		userID:  verify.str("user", "id"),
		isNew:   isNew,
	}
	// The apps accept the current terms right after sign-in; without it every
	// AI request answers CONSENT_REQUIRED.
	h.consent(s.access)
	return s
}

// consent — ағымдағы шарттар мен құпиялық саясатына келісім (қолданбадағыдай).
func (h *harness) consent(access string) {
	h.t.Helper()
	res := h.do(http.MethodPost, "/api/v1/me/consents", map[string]any{
		"terms_version": legal.TermsVersion, "privacy_version": legal.PrivacyVersion,
		"locale": "kk", "platform": "ios", "app_version": "1.0.0",
	}, h.auth(access))
	if res.status != http.StatusOK {
		h.t.Fatalf("consent: status %d body %s", res.status, res.raw)
	}
}

// refresh — токендерді жаңартады (уақыт озған тесттерде қажет).
func (h *harness) refresh(current session) session {
	h.t.Helper()
	res := h.do(http.MethodPost, "/api/v1/auth/refresh",
		map[string]any{"refresh_token": current.refresh}, nil)
	if res.status != http.StatusOK {
		h.t.Fatalf("refresh: status %d body %s", res.status, res.raw)
	}
	return session{access: res.str("access_token"), refresh: res.str("refresh_token"), userID: current.userID}
}

// generate — AI жауабын сұрайды.
func (h *harness) generate(token, text string) response {
	return h.do(http.MethodPost, "/api/v1/ai/reply", map[string]any{
		"source_text": text, "instruction": "Сыпайы жауап бер", "language": "kk",
		"template_id": "client", "platform": "ios", "app_version": "1.0.0",
	}, h.auth(token))
}

// adminSession — әкімші cookie сессиясы.
type adminSession struct {
	cookie string
	csrf   string
}

func (h *harness) signInAdmin() adminSession {
	h.t.Helper()
	client := h.server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	form, err := client.Get(h.server.URL + "/admin/login")
	if err != nil {
		h.t.Fatalf("login form: %v", err)
	}
	defer form.Body.Close()
	var csrfCookie string
	for _, c := range form.Cookies() {
		if c.Name == "aireply_csrf" {
			csrfCookie = c.Value
		}
	}
	if csrfCookie == "" {
		h.t.Fatal("csrf cookie missing on login form")
	}

	req, _ := http.NewRequest(http.MethodPost, h.server.URL+"/admin/login",
		bytes.NewReader([]byte("email="+adminEmail+"&password="+adminPassword+"&csrf="+csrfCookie)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "aireply_csrf", Value: csrfCookie})
	res, err := client.Do(req)
	if err != nil {
		h.t.Fatalf("admin login: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		h.t.Fatalf("admin login status %d", res.StatusCode)
	}
	var sessionCookie string
	for _, c := range res.Cookies() {
		if c.Name == h.cfg.Admin.CookieName {
			sessionCookie = c.Value
		}
	}
	if sessionCookie == "" {
		h.t.Fatal("admin session cookie missing")
	}

	session := h.do(http.MethodGet, "/api/v1/admin/session", nil,
		map[string]string{"Cookie": h.cfg.Admin.CookieName + "=" + sessionCookie})
	if session.status != http.StatusOK {
		h.t.Fatalf("admin session: %d", session.status)
	}
	return adminSession{cookie: sessionCookie, csrf: session.str("csrf")}
}

func (a adminSession) headers(cookieName string) map[string]string {
	return map[string]string{
		"Cookie":       cookieName + "=" + a.cookie,
		"X-CSRF-Token": a.csrf,
	}
}

// onTableRead runs during SQLite statement preparation, so a test can interrupt
// a specific lookup after authentication without racing the HTTP handler.
func (h *harness) onTableRead(tableName string, authorize func() int) {
	h.t.Helper()
	reader := h.db.Reader()
	reader.SetMaxOpenConns(1)
	conn, err := reader.Conn(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	defer conn.Close()
	err = conn.Raw(func(driverConn any) error {
		driverConn.(*sqlite3.SQLiteConn).RegisterAuthorizer(func(operation int, table, _, _ string) int {
			if operation == sqlite3.SQLITE_READ && table == tableName {
				return authorize()
			}
			return sqlite3.SQLITE_OK
		})
		return nil
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

// dbContains — дерекқор файлында мәтіннің бар-жоғын тексереді (құпиялық тесті).
func (h *harness) dbContains(needle string) bool {
	h.t.Helper()
	if err := h.db.Writer().Close(); err == nil {
		_ = err
	}
	raw, err := os.ReadFile(h.dbPath)
	if err != nil {
		h.t.Fatalf("read db: %v", err)
	}
	wal, _ := os.ReadFile(h.dbPath + "-wal")
	return bytes.Contains(raw, []byte(needle)) || bytes.Contains(wal, []byte(needle))
}

func (h *harness) entitlement(userID string) domain.Entitlement {
	h.t.Helper()
	subSvc := subscriptions.New(h.store, plans.New(h.store), h.cfg.App.Location()).WithClock(h.clock)
	ent, err := subSvc.Entitlement(context.Background(), userID)
	if err != nil {
		h.t.Fatalf("entitlement: %v", err)
	}
	return ent
}
