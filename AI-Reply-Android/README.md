# Reply AI — Android

A native Kotlin port of the Reply AI iOS app: a messaging keyboard that writes
the reply for you. You copy a message in WhatsApp, Telegram, Instagram or
anywhere else, switch to the Reply AI keyboard, say who you are replying to and
what you want to say, and it drafts the message. You edit it, insert it, and
send it yourself.

The iOS project at `../AI-Reply` is the source of truth for everything the
product does. This one adds a microphone.

---

## What it is

Two things in one APK:

* **The app** — onboarding, your profile, reply templates, working hours,
  settings, and a "Try a reply" screen for checking that your setup produces the
  replies you expect.
* **The keyboard** — a full three-layout keyboard (English, Русский, Қазақша)
  with an AI reply panel above the keys.

### The reply flow

```

you copy a message          →  long press, Copy, in any chat app
switch to the AI keyboard   →  the persona row sits above the keys
tap who it is from          →  Friend · Client · Business · Work · your own
say what to write           →  type it, tap a quick intent, or use the microphone
Reply                       →  the model drafts the reply
edit it                     →  tap anywhere in it; it is your message now
Regenerate                  →  a new version; your edited one stays (‹ 1/2 ›)
Insert                      →  exactly the text on screen goes into the field
```

Nothing is ever sent for you. The messenger's own Send button stays under your
finger, and this project contains no accessibility service that could press it.

### What is different from iOS

| | iOS | Android |
|---|---|---|
| Dictating an instruction **inside the keyboard** | impossible — a keyboard extension cannot capture audio | **yes**, this is the headline addition |
| Knowing whether the keyboard is enabled | no API; the keyboard writes a timestamp and the app infers | Android answers directly, so the setup checklist is a fact |
| Opening the keyboard settings | can only open the app's own settings page | a public intent lands exactly where the user needs to be |
| Two string tables for two languages | two hand-written Swift tables | one `strings.xml`, read through a locale-configured `Context` |
| Key layouts | Apple's keyboards | Gboard's: digits as hints on the QWERTY / ЙЦУКЕН row, `?123` and `=\<` pages |

Everything else in the reply flow is the same on both, down to the state
machine. `docs/IOS_ANDROID_PARITY.md` records every difference, with reasons.

### Appearance

The Android app and keyboard always use the light palette, including when
Android or the host app uses dark mode. A saved Dark preference from an older
version has no effect, and Settings no longer offers an appearance selector.
The launch window and system bars use light styles; automatic Force Dark is
disabled on supported API levels.

---

## Build

### Requirements

| | |
|---|---|
| Android Studio | Narwhal (2025.1.1) or newer, compatible with AGP 8.11.1 |
| JDK | 17+ with current time-zone data; 1.2.8 validated with JDK 23.0.2, 1.2.9 with 21.0.10 |
| Android SDK | API 36 platform, build-tools 35.0.0 (AGP default) |
| Gradle | 8.14.5, via the checked-in wrapper |
| AGP / Kotlin | 8.11.1 / 2.0.21 |
| Minimum device | Android 8.0 (API 26) |

Plugin versions are pinned in `gradle/libs.versions.toml`, Gradle in
`gradle/wrapper/gradle-wrapper.properties`, and SDK levels in
`app/build.gradle.kts`. Use these checked-in versions for release builds.
See the [Android Studio compatibility table](https://developer.android.com/studio/releases#android_gradle_plugin_and_android_studio_compatibility)
and [AGP 8.11 requirements](https://developer.android.com/build/releases/agp-8-11-0-release-notes#compatibility)
for IDE, JDK and default build-tools compatibility.

### Android Studio

1. **File ▸ Open**, choose this folder, and let it sync. Studio writes
   `local.properties` with your SDK path on first sync; that file is
   git-ignored and must not be committed.
2. Run the `app` configuration on a device or emulator (API 26+).

### Command line

```bash
./gradlew assembleDebug           # debug APK → app/build/outputs/apk/debug/
./gradlew testDebugUnitTest       # unit tests
./gradlew lintDebug               # Android Lint
./gradlew assembleRelease         # needs a signing config; none is checked in
```

Each Play upload needs a higher `versionCode`. The current release defaults are
14 / "1.2.10". A subsequent upload can override them:

```bash
./gradlew bundleRelease -Paireply.versionCode=15 -Paireply.versionName=1.2.11
```

A release build without `app/google-services.json` warns that push is absent.
Release APK/AAB packaging requires a Google Web client ID; a missing ID or
the repository's known iOS ID stops packaging. Debug, lint and unit tests can
run without one. The public production Web client ID is the checked-in
default, so a clean checkout does not need local OAuth configuration.

For the public 1.2.10 release, the guarded helper forces production/code 14,
preserves older bundles and checks the existing upload certificate:

```bash
./scripts/build-play-production.sh --unsigned-only
# On the Mac holding the EXISTING Play upload key (passwords are prompted):
./scripts/build-play-production.sh /absolute/path/existing-upload.jks EXISTING_ALIAS
```

Outputs are under `app/build/play-production/`. The helper never uploads or
publishes a release. See [the 1.2.10 release notes](docs/release/1.2.10/RELEASE.md).
The helper explicitly uses `JAVA_HOME` for both Gradle and signing, overriding
any local `org.gradle.java.home` setting. For manual Gradle checks, pass
`-Dorg.gradle.java.home="$JAVA_HOME"` as well if such a local setting exists.

### Google Play sandbox build

The default backend is production. To build the isolated billing sandbox:

```bash
./gradlew assembleDebug testDebugUnitTest -Paireply.backend=sandbox \
  -Paireply.versionCode=5 -Paireply.versionName=1.2.1
```

`aireply.backend` accepts only `production` or `sandbox`. Sandbox uses
`https://ai-reply.kz/sandbox`, displays **Reply AI Sandbox**, and keeps its
credentials, account/profile cache, consent, installation and push binding in
separate local storage. Production storage names remain compatible with released
apps. The package stays `kz.yerek.aireply` so existing Play product IDs work.
Both builds occupy the same Android package; they cannot be installed together.
There is no runtime URL switch. Mock replies and sample account data must stay
off when checking real Play Billing.

For a first check, a registered **license tester** can sideload the debug APK;
Google explicitly permits debug signatures for this path. The Play account on
the device must be a license tester, and the purchase dialog must show a test
purchase/payment method. Test-track membership alone does not prevent real
charges. See [Google's testing guide](https://developer.android.com/google/play/billing/test).

Sign in to a dedicated sandbox Reply AI account. The sandbox server must already
have Google verification credentials, enabled test purchases and an active test
catalog; a client build does not enable any of these. Verify purchase, grant,
acknowledgement, restore and account switching against sandbox records before
enabling production. The production backend must continue to reject test tokens.
Do not upload the sandbox bundle as the public production release.

The Google Play monthly offer is `pro_monthly` / `kz.aireply.pro.monthly`:
unlimited replies at **990 ₸ per month**, with automatic renewal. Configure
the Play Console monthly auto-renewing base plan and the backend's
`IAP_GOOGLE_PRO_MONTHLY_KZT_PRICE_MINOR=99000` together. The app displays
Google Play's actual price and blocks purchase while the KZT prices disagree;
changing the backend alone does not change the price charged by Google Play.
The yearly unlimited offer is `pro_yearly` / `kz.aireply.pro.yearly` at
**11 880 ₸ per year** (990 × 12), configured with
`IAP_GOOGLE_PRO_YEARLY_KZT_PRICE_MINOR=1188000` and its yearly auto-renewing
Google Play base plan.
Only auto-renewing calendar-month/year base plans are offered; prepaid and
four-week plans cannot be sold with the screen's automatic-renewal/monthly text.

The retired 500-reply pack (`pack500` / `kz.aireply.pack500`, previously
990 ₸) stays hidden even if an older server lists it. Already paid purchases
are still verified and restored. The 10 free welcome replies are granted
once by the backend; the app uses the account's returned balance, including
any earlier grant, instead of replacing it with a hardcoded total.

If `local.properties` is missing:

```bash
echo "sdk.dir=$HOME/Library/Android/sdk" > local.properties
```

`build-and-log.command` does all of the above and writes `build.log`.

The launcher and in-app mark share the owner's approved artwork in
`app/src/main/res/drawable-nodpi/app_mark.png`. Adaptive icons retain the full
image; density PNGs cover legacy launchers. Themed icons and notification icons
use a monochrome speech-bubble motif so system tinting stays legible.

### Sign-in (WhatsApp, Google, e-mail)

The account screen offers **Continue with WhatsApp** when the server advertises
`features.whatsapp_otp`. Enter a phone number with its country code to receive
a four-digit code in WhatsApp. The screen also offers **Continue with Google**
through Credential Manager and **Continue with Email** for a code sent through
Resend. The server verifies all codes and Google ID tokens. WhatsApp sign-in
uses the existing phone account when the number has already been registered.
See `../ai-reply-back-end/docs/AUTH.md` for setup.

Google uses this public **Web application** OAuth client in project
`ai-reply-4bf8f` (`307300959376`) by default:

```text
307300959376-50l6atnfem2hsi62uguhm9hisrncnlh8.apps.googleusercontent.com
```

The ID is included in the source and every APK. A signing Mac needs no local
override for production. For another environment, the first configured value
wins: Gradle property (`-P` or `~/.gradle/gradle.properties`), `local.properties`,
`GOOGLE_WEB_CLIENT_ID`, then the checked-in default:

```bash
# local.properties (git-ignored) or ~/.gradle/gradle.properties
aireply.googleWebClientId=1234-abc.apps.googleusercontent.com
# or: ./gradlew assembleRelease -Paireply.googleWebClientId=…
# or: GOOGLE_WEB_CLIENT_ID=… ./gradlew assembleRelease
```

The production server now uses the same Web ID. Three Android OAuth clients
for `kz.yerek.aireply` were created using the certificate SHA-1 values in Play
Console. A local debug signature needs its own matching Android OAuth client
if used to test real sign-in. An explicit empty override hides the Google
button in debug and stops release packaging. Debug
uses the same availability rule as release; it cannot mask missing setup by
showing a nonfunctional Google button.

Before packaging, check configuration with:

```bash
./gradlew :app:checkReleaseGoogleSignIn
```

The resulting ID must match `GOOGLE_CLIENT_ID_WEB` on the backend. Passing
the build check does not verify the Android client's Play app-signing
certificate or complete an actual sign-in. Confirm the full flow with the
application downloaded from Play; this physical-device check is pending.

Google Cloud's audience remains External/Testing. For the current Sign in
with Google flow, which requests only a basic identity ID token, Google
explicitly exempts users from the Testing allowlist; publishing is not required
specifically to remove that restriction. This does not extend to additional
OAuth scopes. See [Manage App Audience](https://support.google.com/cloud/answer/15549945?hl=en).

Keyboard vibration: Settings ▸ Keyboard ▸ *Vibration on key press* (on by
default). The system's own keypress-vibration setting still applies on top.

### Push notifications (Firebase)

Pushes arrive through Firebase Cloud Messaging (iOS uses FCM too, through the
Firebase Messaging SDK, so the server has one provider).

1. The **Android app** `kz.yerek.aireply` is registered in Firebase project
   `ai-reply-4bf8f`, shared with iOS and the backend service account.
2. The genuine public client config `app/google-services.json` is version
   controlled at the owner's request. Server credentials must stay outside Git.
   Validate both clients with `python3 ../tools/validate_firebase_config.py`;
   see `../docs/FIREBASE_SETUP.md` for the handoff and remaining setup.
3. Build as usual. The Google Services plugin is applied only when the file is
   there; without it the app still builds and runs, and push is unavailable
   (Settings ▸ Notifications says so).

The server side (service account, `PUSH_NOTIFICATIONS_ENABLED`) lives in the
backend's configuration; the app only uses what `GET /api/v1/config`
announces (`features.installations`, `push_notifications`,
`preferred_language`) and calls nothing a server did not announce.

What the app does:

* **Nothing before the terms are accepted.** Firebase auto-init is off in the
  manifest; the token is fetched, and the installation registered, only after
  the legal consent.
* **Installation.** A random UUID in `noBackupFilesDir` (no hardware id, never
  backed up, so a reinstall or a restore is a new installation) is registered
  with `POST /api/v1/installations`: with the access token when signed in (the
  server attaches it to that account), without one when signed out. It is
  sent on start and return to the app, after sign-in, on a new FCM token, on a
  language change, and when the permission or the in-app switch changes — but
  only when the body or the account differs from the last accepted one, else
  once a day. Failures back off (30 s doubling, at most an hour); a 4xx other
  than 401/408/429 is not retried until the body changes.
* **Sign-out.** The logout request — and no other request — carries
  `X-Installation-ID`, so the server detaches the installation at once; the
  app then registers it again anonymously.
* **Permission.** Never asked at first launch. After sign-in, on Android 13+,
  Home shows a card (*Turn on* → the system dialog, *Not now* → gone for
  good). Settings ▸ Notifications shows the phone's state, the way to system
  settings when blocked, the in-app switch and, signed in, the categories
  (security always on).
* **Display and taps.** Channels `general` (normal importance) and `important`
  (account, subscription, security) preserve the device settings. Background
  `notification + data` is displayed by FCM; foreground messages use the same
  notification ID as the tag and a unique PendingIntent URI. The optional button
  and bounded first-party image are supported in foreground; image failure keeps
  the text. A tap queues its ID until consent, sign-in and onboarding are ready,
  resolves it through the current account's server history, then opens its verified
  destination. Analytics and read POSTs do not block the transition. A duplicate
  Intent, Activity restoration or returning from the browser cannot repeat it.
* **History.** Home's bell shows the account-wide unread count and opens the
  notification inbox. The screen supports cursor pagination, pull refresh, local
  dates, full messages, link actions, read-all with a captured server boundary,
  and offline/error/expired-session states in en/ru/kk/uz. History does not require
  Android push permission. Refresh runs on sign-in, launch/resume, screen entry,
  push receipt and manual refresh. Messages and idempotent pending reads are cached
  in app-private `noBackupFilesDir`, scoped to account and backend environment,
  and cleared at sign-out. A late response cannot repopulate another account.
  Marketing messages are verified against the detail endpoint on each tap.
  Withdrawing marketing consent removes cached offers and invalidates requests
  that began before the change.
* **Links.** `aireply://notifications` opens settings; `aireply://inbox` opens
  history. Other existing app routes remain supported. HTTPS information pages
  (`/app`, `/offer`, `/terms`, `/privacy`, `/support`, `/account/delete`, `/giveaway`)
  must use the exact `ai-reply.kz` host and the build's environment, with only an
  optional supported `lang` parameter. Encoded addresses, redirect parameters,
  payment pages and other schemes/hosts are rejected. The server enforces action
  publication and audience consents. A history link can be opened again without
  incrementing push-open analytics.
* **Language.** The account's `preferred_language` (the language of its
  notifications and e-mails) is sent when the user picks a language in
  Settings (System sends the language the app shows), or once when the
  account has none yet. A language set on another device is left alone.

Debug builds, Settings ▸ Developer: *Simulate a push notification* runs the
foreground path with a sample ID. Its tap falls back to history because the
server has no matching message. *Always show the
notification card* shows the Home card and the Settings controls without
Firebase or a server that delivers.

### Crash alerts

A crash becomes a message in the operator's Telegram channel, as on iOS, and
without a crash SDK. The app keeps a short summary and sends it to
`POST /api/v1/client-errors` the next time its process starts, for the app or
for the keyboard; the server posts the alert:

```text
app crash reported
platform: android
code: IllegalStateException
app_version: 1.2.10 (14)
os_version: 16
count: 1
detail: keyboard/ReplyKeyboardService onStartInput:120 · samsung SM-S921B
```

| `code` | What happened | `detail` | Android |
|---|---|---|---|
| the exception's class | Kotlin code threw and nothing caught it | our first frame in the stack | all |
| `ANR_NOT_RESPONDING` | the app hung and was closed | where the main thread stood | 11+ |
| `NATIVE_CRASH:SIGSEGV` (or another signal) | native code crashed | - | 11+ |
| `START_FAILED` | the process never finished starting | - | 11+ |

The phone's model always ends the detail. Memory reclaimed by the system, a
force stop and an update are not faults and are not reported.

* **A crash on every start is heard of too.** After a crash within five seconds
  of the start, the next start waits for the report, two seconds at most, before
  it builds anything else.
* **Offline is fine.** Without a network, on 429 and on a 5xx the summary stays
  for the next start. The same crash again only raises `count`; a different one
  takes its place.
* **The number in a release build is not a source line**: R8 leaves an
  instruction position there. The `mapping.txt` of the same `app_version` turns
  it into files and lines, inlined calls included. Keep that file for every
  upload (`app/build/outputs/mapping/release/`; Play Console has a copy in App
  bundle explorer ▸ Downloads):

  ```bash
  printf 'crash\n\tat kz.yerek.aireply.MainActivity.onCreate(Unknown Source:43)\n' > trace.txt
  "$ANDROID_HOME/cmdline-tools/latest/bin/retrace" mapping.txt trace.txt
  ```

* **To check the whole path**, crash an installed build and open it again. A
  production build alerts the real channel; debug builds say `debug` after the
  version.

  ```bash
  adb shell am crash kz.yerek.aireply
  ```

Play Console ▸ Android vitals is a second source, for people who share
diagnostics with Google; it is slower, and shows full stacks.

---

## Setting the keyboard up

1. Open Reply AI and go through onboarding (or Settings ▸ Keyboard setup).
2. Tap **Open keyboard settings** — this lands on the system's on-screen
   keyboard list. Turn **Reply AI** on. Android will warn you that a keyboard
   can see what you type; that warning is shown for every third-party keyboard.
3. Tap **Switch keyboard** and pick Reply AI, or use the keyboard button in the
   navigation bar.
4. The checklist on the setup screen turns green as each step completes. It is
   read from the system, not guessed.

### AI configuration

The app ships with no credentials and contains none.

* **Settings ▸ OpenAI ▸ API key** — paste a key beginning with `sk-`. It is
  encrypted with an AES-256/GCM key held in the Android Keystore and stored in
  an app-private file that is excluded from cloud backup and device transfer.
  It is never logged, never shown again, and never leaves the device except in
  the `Authorization` header of a request you asked for.
* **Settings ▸ Model** — `gpt-4o-mini` by default.

This is the *direct* mode, and it is a development mode. A key that reaches a
device is a key the device's owner can extract, and every request is billed to
it with no rate limit but the provider's own. `BackendTransport` is the
production shape, where the key never reaches a device at all;
`docs/AI_REPLY_PLATFORM_ARCHITECTURE.md` is the plan for getting there.

### Voice

The microphone is requested the first time you tap it, never on launch. An input
method cannot show a permission dialog itself, so tapping the microphone briefly
opens a transparent activity that asks on its behalf and closes again.

Recognition uses Android's on-device recogniser where the device has one
(API 33+), and the networked one otherwise. Kazakh coverage is patchy on both;
when a language has no model the keyboard says so rather than leaving you
holding a button that can never produce text.

### Languages

The app, the keyboard's product labels, and the key captions are three separate
questions:

* **App language** — Settings ▸ Language, or the system default. Drives the
  screens, the template chips, Insert, Regenerate and every error message.
* **Keyboard layout** — the `ҚАЗ`/`РУС`/`ENG` key cycles the layouts switched on
  in Settings ▸ Keyboard layouts; hold it for a list. Drives the character keys
  and the space/return captions only.
* **Reply language** — follows the incoming message unless the instruction or
  the reply language in the profile says otherwise. Russian in, Russian out. It
  is never the app's language, so a Kazakh interface can produce a Russian reply
  to a Russian message.

---

## Project structure

```
app/src/main/java/kz/yerek/aireply/
├── AIReplyApplication.kt      the object graph, built once for app and keyboard
├── ServiceLocator.kt          manual DI — no framework on the keyboard's path
├── MainActivity.kt            the only Activity
│
├── core/lang/                 AppLanguage, KeyboardLanguage, LocalizedContext
├── core/text/                 code-point-accurate length limits
│
├── domain/model/              UserProfile, BusinessContext, ReplyTemplate,
│                              WorkingHours, ReplyConfiguration — pure values
│
├── data/settings/             SharedPreferences, readable synchronously
├── data/profile/              the JSON configuration file + its observable view
├── data/secure/               Android Keystore credential storage
│
├── ai/                        AIReplyService, ReplyPromptBuilder, the two
│                              transports, the closed error set
│
├── keyboard/                  ReplyKeyboardService (the IME), theme
│   ├── layout/                layouts, key geometry, shift and auto-capitals —
│   │                          pure Kotlin, unit-tested
│   ├── input/                 clipboard, host field, local text fields, status
│   ├── reply/                 ReplyComposerFlow (the state machine + versions)
│   │                          and the session controller around it
│   └── ui/                    the key surface (one Canvas, one touch handler)
│                              and the reply panel, in Compose
│
├── voice/                     SpeechRecognitionClient + the Android one
├── push/                      installation id and registration, FCM service,
│                              channels, notification links, permission
├── diagnostics/               crash summaries for the operator's alerts
├── platform/                  logging that never carries message text
└── ui/                        design system, navigation, and the app screens
```

Layer rules, in one line each:

* `domain` knows about nothing. `data` knows `domain`. `ai` knows `domain` and
  `data`. `keyboard` and `ui` know everything below them and nothing about each
  other.
* `ui` never touches a transport, and `keyboard` never imports from `ui/feature`.
* Nothing outside `data/secure` reads the credential; nothing outside
  `keyboard/input/ContextTextProvider` reads the clipboard.

### Decisions worth knowing before changing things

**No Hilt.** Half of this app is an input method, started at the moment the user
has switched keyboards and is staring at a blank strip. A generated component
and a reflective entry point on that path, to construct seven objects, is not a
trade worth making.

**No OkHttp or Retrofit.** Two kinds of POST, no interceptors, no converters.
`HttpURLConnection` does it in forty lines, and every class not loaded is
keyboard startup time not spent.

**SharedPreferences, not DataStore.** The keyboard's first frame must be correct
synchronously, and the three values it needs to do that are a few hundred bytes.
DataStore's choices there are `runBlocking` on the main thread or a visible
one-frame swap of the whole chip row. Preferences load once and are an in-memory
map afterwards; `AIReplyApplication` warms them. Observers still get a `Flow`.

**A JSON file, not Room.** The whole configuration is a few kilobytes, written
when a settings screen closes and read when the keyboard appears. `ProfileStore`
skips parsing when the file's modification time has not changed, so a keyboard
that opens repeatedly inside one messenger session pays a `stat`.

**Hand-rolled Keystore crypto, not `androidx.security`.**
`EncryptedSharedPreferences` does exactly this, but the library has been stuck in
alpha, is now deprecated, and pulls Tink in. `SecureCredentialStore` is ~120
lines with no dependency and no upgrade risk.

**The reply panel never takes height from the keys.** The keyboard window grows
instead. This is the rule that keeps typing comfortable in every state, and the
layout in `KeyboardRoot` is arranged so breaking it would take effort.

**The keys are one Canvas with one touch handler.** `KeyboardGeometry` gives
every key a hit box, and the hit boxes tile the whole key area — no gaps between
keys, so no dead zones (a test checks every point). A letter is typed on
release, which is what makes long press (`е` → `ё`) and sliding to the right key
possible; a second finger commits the first letter at once, so fast typing does
not wait. The surface reads only `KeySurfaceState`, so a generation in flight —
spinner, partial voice transcript, growing draft — touches only the panel.

---

## Privacy

These are properties of the code, not intentions:

* The clipboard is read in exactly one function, which runs only when you tap a
  persona or Paste. No polling, no timer, no read on appearance, no background
  access.
* Clips another app has flagged sensitive — a password manager entry, say — are
  refused outright.
* The AI panel is disabled entirely in password fields.
* The copied message, your instruction and the draft versions exist only in
  memory. When the keyboard closes with a reply unfinished they are kept — still
  only in memory — for ten minutes, so you can copy one more message and come
  back, and then dropped.
* `ReplyLog` records lengths and outcomes, never text, and only in debug builds.
* AI requests carry the message, your profile and the selected template. They
  carry no device identifier, no contacts, no chat history, no location, no
  advertising ID, no device model and no OS version. The per-install identifier
  is a random UUID generated locally and discarded on uninstall.
* The push installation registration (only after the terms are accepted) sends
  a random installation id, the app version and build, the OS version, the
  device model and manufacturer, the interface language, the time zone, the
  notification permission, the in-app switch and the FCM token. The account is
  never in it: the server takes it from the access token. Only the logout
  request names the installation in a header.
* A crash sends an anonymous summary: the kind of error, the class and method it
  happened in, how many times, the app and Android versions and the phone's
  model. Never the exception's own message, which could quote typed text, and
  never the account, the installation id or a token.
* Working hours send a wall-clock time and two booleans. No timezone, no city,
  no coordinates.
* There is no accessibility service in this project, and no code that reads
  another app's screen. The only way a message becomes context is that you
  copied it.

---

## Tests

```bash
./gradlew testDebugUnitTest
```

Thirteen classes, 115 tests, covering: the message limit (published by the
server, 400 when it has not said) and code-point counting, backend error
mapping, prompt construction (including that user text never reaches the
developer message), working-hours derivation and weekday grouping, draft
normalization with URLs preserved, configuration repair and tolerant decoding of
older files, the three keyboard layouts and their geometry (no dead zones, one
height for every page), shift, auto-capitals, the double-space full stop and word
delete, the composer's state machine and its versions (Regenerate never loses an
edit, Insert takes the edited text), and **localization parity** — that every
string exists in every language with matching format specifiers, which is the
failure that is otherwise silent until a Kazakh user sees an English sentence.

---

## Known limitations

**Tried on an emulator, not yet on a phone.** `assembleDebug` and
`testDebugUnitTest` pass on macOS, and the keyboard was used on a Pixel 6
emulator (API 34) with the debug mock transport: Kazakh typing, the `?123` page,
long press, and the whole Reply → edit → Regenerate → Insert flow. Not tried
yet: multi-touch rollover, delete repeat, the space-bar trackpad, TalkBack and
landscape. The app and keyboard now always use light appearance; system night
mode and a legacy saved Dark preference were checked during the 1.2.3 hotfix.

**Debug builds can answer without the network.** Settings ▸ Developer ▸ Mock AI
replies (debug builds only) returns canned Kazakh, Russian and English replies;
`#offline`, `#quota` and `#slow` in the instruction simulate failures. Release
builds neither show the switch nor use the mock.

**Other gaps, deliberate:**

* Template reordering is up/down buttons rather than drag-and-drop. Compose has
  no built-in equivalent of `List` + `EditButton`, and a hand-rolled drag in a
  list this short would be more code than the rest of the screen and worse with
  a screen reader.
* Release signing is not configured, on purpose: a keystore in a repository is a
  shipped secret.

---

## Documentation

* `docs/IOS_ANDROID_PARITY.md` — every feature, its iOS implementation, its
  Android equivalent, and its status.
* `docs/AI_REPLY_PLATFORM_ARCHITECTURE.md` — the design for the production
  backend, admin panel, subscriptions, usage metering, payments and analytics.
  **Design only. None of it is implemented, and none of it should be started
  before Phase 2 of the roadmap in that document.**
