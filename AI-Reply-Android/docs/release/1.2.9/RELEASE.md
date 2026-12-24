# Android 1.2.9 (13): crash alerts as on iOS

Prepared on 25 December 2026 from `c7464a7` (1.2.8 plus its release record).
**Not signed with the upload key and not uploaded yet**: that happens on the
Mac that holds the key.

## What changed

Android has sent crash summaries to the server's Telegram alerts since November,
but a release build could not say what broke, and the worst failures were
silent. Checked by breaking release builds of both versions on an emulator, with
a local copy of the server and a stand-in for Telegram:

| What breaks | Up to 1.2.8 | 1.2.9 |
|---|---|---|
| A screen or the keyboard throws | alert, but with R8's names: `code: e`, `detail: null:43 onCreate` | `code: IllegalStateException`, `detail: MainActivity onCreate:48` |
| The app crashes on every start | nothing until a start succeeds | every start reports the crash before it |
| Native code crashes | nothing | `NATIVE_CRASH:SIGSEGV` (Android 11+) |
| The app hangs and is closed | nothing | `ANR_NOT_RESPONDING` and where the main thread stood (Android 11+) |
| A crash before `Application.onCreate` | nothing | reported |

The alert also carries the version and build that crashed, and the phone's
model. It never carries the exception's message, the account or typed text. How
to read an alert: README ▸ Crash alerts.

Nothing changes on the screens. The server is unchanged and needs no deployment.
Keeping our own class names readable adds 115 KB to the APK (17.93 MB).

A crash that happened in an older version and was not sent yet is reported once
after the update, with an empty `app_version`.

## Validation

- Debug and release unit tests: 1,072 each in 87 suites, no failures, errors or
  skips (Android Studio's JDK 21.0.10).
- Lint, debug and release: no errors, 195 warnings, one hint.
- Release build on an emulator (API 36), each crash provoked for real: an
  exception on a screen, one with a long name, a crash on every start, a native
  crash, a hang, the keyboard inside another app, and an update over 1.2.8 with
  a crash still unsent. One alert per crash, none repeated.
- The keyboard: typed in another app, crashed, was back in five seconds and
  typed on. Its alert arrived without opening Reply AI.
- `retrace` with the build's `mapping.txt` turned `onCreate:43` into the source
  file and line.

Not checked: a physical phone, and an alert in the real Telegram channel.

## Building and uploading

1. Look at 1.2.8 (12) in Play Console first. It was sent for review on
   21 December with ten listing changes (the Reply AI name and graphics). If it
   is still in review, wait for it.
2. `./scripts/build-play-production.sh /absolute/path/existing-upload.jks EXISTING_ALIAS`
   with the existing upload key. If code 13 is already taken in Play Console,
   raise it here, in `app/build.gradle.kts` and in the script.
3. Production, the same three countries, release notes from this folder
   (`en-US` and `ru-RU` are the store's languages).
4. App content ▸ Data safety must list *Crash logs* and *Diagnostics* as
   collected, not shared, for app functionality. The app reported crashes before
   this version too.
5. Keep `app/build/outputs/mapping/release/mapping.txt` with the bundle.
6. With 1.2.9 installed from Play, run `adb shell am crash kz.yerek.aireply` and
   open the app. The channel must show `platform: android` and
   `app_version: 1.2.9 (13)`.

## Submission

Not submitted yet.
