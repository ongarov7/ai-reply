# Apple Watch integration

Voice instructions on Apple Watch for the Reply AI keyboard: the user speaks on the
wrist, and the reply appears in the keyboard on the iPhone, inside the messaging app.

Status of each part is in [Verification](#verification). Nothing below claims more
than that section does.

## Architecture

```
Apple Watch (AIReplyWatchApp)
   │  WatchConnectivity
   ▼
iPhone app (WatchCompanion)  ──  recording  ──▶  POST /api/v1/ai/transcribe  ──▶  OpenAI
   │  App Group files + Darwin notification
   ▼
Keyboard (WatchVoiceCoordinator)  ──  /api/v1/ai/reply, /api/v1/ai/compose  ──▶  OpenAI
   │  textDocumentProxy.insertText
   ▼
Text field of the messaging app. The user reviews it and sends it.
```

| Decision | Why |
|---|---|
| WatchConnectivity ends in the containing app | The keyboard extension is not where `WCSession` works; a message from an active watch app wakes the iPhone app. |
| One file per command, no shared queue file | iOS kills a process suspended while holding a lock in a shared container (0xdead10cc). Exclusive `open` and atomic `link` need no lock. |
| Generation runs in the keyboard | It is the existing pipeline, the existing quota, and the only process that may read the clipboard and insert text. |
| The watch has no account | Everything goes through the iPhone's session. The server never sees a watch, so it uses no device slot. |
| Speech goes to the server for every language | The owner's decision on 2026-11-09: the same OpenAI microphone as Android, for Russian, English and the chosen language. Apple's dictation is the fallback for typing and has no Kazakh. |

## The short way

Since 2026-12-27 the default is one tap: Speak, the words, and the reply is in the field.

1. **Speak**, the first thing on the watch's home screen (and on every persona's screen),
   starts the recording at once. It does not wait for the link to the phone.
2. The recording ends by itself after a pause (`WatchVoiceSilenceDetector`: 1.8 s of quiet
   after speech, 2.6 s after only a word or two), on **Done**, or at 40 seconds.
3. The recording goes to the phone together with the command it is to become (`commandID`,
   `options` and `previewID` in the `transcribe` envelope). The phone turns it into text and
   queues the command itself (`WatchCompanionCore.transcribed`): one trip between the devices
   less, and nothing depends on the watch app being awake, whose wrist is usually down by then.
4. The keyboard on screen starts the command by itself and puts the answer in the field.

| Before | Now |
|---|---|
| Stop, read the text on the watch, Send | Nothing. "Review before sending" is a switch in the watch's Settings, off by default |
| A command was for the keyboard session the watch last saw; any other meant a tap on Generate | A command confirmed in the last 60 seconds starts in the keyboard on screen, or in the first one to open |
| "iPhone unavailable" in the first seconds after the watch app opened | The microphone does not wait for the link; the recording has 5 seconds after the last word to find it |
| Asked again, the first answer stayed in the field and the composer asked Replace or Add | The new answer takes the place of the keyboard's own last answer, if nothing else was typed |
| An error or a card one command left in the composer held up the next | It gives way to the next command, unless the user touched it |
| A copy iOS refuses to hand over without asking ended in a card on the phone | It counts as nothing copied: what was said is written as a new message |

The text is still shown on the watch first, with Send, when the user turned that switch on,
when the microphone heard no voice in the recording (`heardOnlyNoise`: what a speech model
makes of a silent room is a guess), or when it is too long to send as it is.

## Targets

| Target | Bundle ID | Notes |
|---|---|---|
| `AIReply` | `kz.ai-reply.reply.keyboard.keyboard` | Unchanged. Embeds the watch app in `Watch/`. |
| `ReplyKeyboard` | `….extension` | Unchanged. |
| `AIReplyWatchApp` | `….watchkitapp` | New. Single-target SwiftUI app, watchOS 10.0+, `WKRunsIndependentlyOfCompanionApp = false`. |

The watch target needs no entitlements: no App Group, no Keychain. Version and build must
match the iPhone app (`1.2.0` / `24` today) or App Store Connect refuses the upload.

`project.pbxproj` is the source of truth, because `xcodegen` is not installed on the
development Mac. `project.yml` describes the same target but has not been run.

## Files

| Area | Files |
|---|---|
| Wire format, all targets | `Shared/WatchVoice/WatchVoiceProtocol.swift` |
| App Group store, signals | `Shared/WatchVoice/WatchVoiceStore.swift` |
| Session, link state, insert rule | `Shared/WatchVoice/WatchVoiceSession.swift` |
| Routing to the existing pipelines | `Shared/WatchVoice/WatchVoiceRouting.swift` |
| Keyboard logic | `Shared/WatchVoice/WatchVoiceCoordinator.swift`, `WatchVoiceStrings.swift` |
| Keyboard UI | `ReplyKeyboard/WatchVoiceStripView.swift`, `TemplateBarView`, `KeyboardActionBar`, `KeyboardViewController` |
| iPhone | `AIReply/Features/Watch/` |
| Watch | `AIReplyWatch/` |

## Protocol

Everything is a `WatchVoiceEnvelope` (`version`, `requestID`, `type`, `createdAt`, `source`,
`keyboardSessionID`, `language`, `instruction`, `deliveryStatus`, …). WatchConnectivity sees a
one-key dictionary holding its JSON. Identifiers must match `^[A-Za-z0-9-]{8,64}$`: they become
file names and the server's `Idempotency-Key`.

| Type | Direction | Channel |
|---|---|---|
| `command` | watch → phone | `sendMessage`, acknowledged; after 2 failed attempts `transferUserInfo` |
| `cancel` | watch → phone | as above |
| `statusRequest`, `resultRequest` | watch → phone | `sendMessage` |
| `statusUpdate` | phone → watch | `sendMessage`, or `transferUserInfo` for final states |
| `transcribe` | watch → phone | `sendMessageData`, in parts of up to 56 KB; each part wakes the phone app and is acknowledged (3 attempts, 15 s each). With `commandID`, `options` and `previewID` the phone queues the text as that command |
| `transcript` | phone → watch | as `statusUpdate`. With `commandID` and `deliveryStatus` the command is already queued and the watch only follows it; without, the watch has the text and sends it itself (an older phone, or review before sending) |
| `ping` / `pong` | phone → watch | `sendMessage` (Settings ▸ Test connection) |
| `previewRequest` / `preview` | watch → phone, answered | `sendMessage`, every second while `pending` |

The phone's state goes in every answer and in `updateApplicationContext`.

`transferUserInfo` is not real time, and the watch screen says so. A queued command that
arrives after its 5 minutes is refused as `expired`. One that is more than 60 seconds old
(`WatchVoice.liveCommandWindow`) starts in no keyboard by itself: it waits in the strip for a tap.

A recording that arrives twice (its acknowledgement was lost, or the watch tried again) is
turned into text once: the phone answers the repeat from memory for two minutes, so the day's
voice limit is not counted twice.

Delivery states: `queued`, `received`, `generating`, `ready`, `inserted`, `dismissed`, `failed`,
`expired`, `cancelled`.

### Duplicates

A repeated delivery is stopped three times over:

1. `store.enqueue` refuses a known request ID (an atomic `link`, then the claim marker).
2. `store.claim` is an exclusive file creation: one keyboard wins.
3. The request ID is the `Idempotency-Key`, so the server charges once even if a keyboard died
   and another re-ran the command.

An `.inserted` marker makes text reach a field at most once.

## App Group

Folder `WatchVoice/` in `group.kz.ai-reply.shared`, excluded from backups.

| Path | Writer | Contents |
|---|---|---|
| `inbox/<id>.json` | app | The instruction. `completeFileProtectionUnlessOpen`: can be written while locked, read only after unlock. |
| `outcomes/<id>.json` | keyboard | Status; the generated text only while `ready`. |
| `markers/<id>.claimed`, `.inserted`, `.cancelled` | both | Empty files. |
| `keyboard-session.json` | keyboard | IDs and flags, never field content. Written only with a paired watch. |
| `preview-request.json` | app | The watch's ask: request and session IDs, time. |
| `previews/<id>.json` | keyboard | The copied message for the watch. `completeFileProtectionUnlessOpen`; the app deletes it as it relays it. |
| `watch-link.json` | app | What `WCSession` reports. |

Lifetimes: instruction 5 minutes, result 10 minutes, markers 24 hours, enforced by `purge`
whenever the app or a keyboard runs. A file the lock keeps closed is not treated as damaged: an
instruction is kept up to 7 minutes and a result up to 10 minutes after it was written, then
deleted unread. A readable file that does not decode is deleted at once. The copied message is
written only for the watch to show it (`previews/`, below), and is otherwise kept in the
keyboard's memory.

Signals are Darwin notifications with no payload: `kz.ai-reply.watch.command`, `.link`,
`.outcome`, `.session`, `.preview`. A process hears them only while running, so each side also reads the
store when it comes to life.

## Keyboard

Nothing runs on a keystroke. While on screen the keyboard listens for the signal. The only
timer is a re-read every 2 seconds for at most 3 minutes after the user taps Watch Voice, as a
safety net for a lost notification.

A session is one appearance on one field: another field means another session.

A command starts by itself when it was confirmed on the watch less than 60 seconds ago, the
composer has no user work in it, and Full Access is on: in the keyboard on screen, or in the
first one to open in that time. Which session the phone saw as the command arrived
(`targetSessionID`) is not asked, because a keyboard killed with its app never ends its session
and the command would wait for a tap in the very keyboard the user opened to get the answer;
it only decides which waiting command a keyboard offers first. An older command waits in the
strip for a tap on Generate, which costs nothing until then.

The last thing asked on the watch is the one that runs. What was asked before it and never
reached a field gives way: an answer waiting for Insert, a command waiting for a tap, and an
error or a card an earlier command left in the composer, as long as nobody touched it
(`watchComposerStamp`). The user's own work in the composer is never taken away.

Auto insert (`WatchInsertPolicy`) needs all of: the Auto Insert switch on, the keyboard on
screen, the session and the document the command started in, unchanged text around the caret
and in the selection, and a field that is empty or holds nothing but the keyboard's own last
answer with the caret at its end. In the second case the new answer replaces that one
(`replacingOwnAnswer`): the user asked again instead of sending it. One character typed, removed
or selected makes it the user's text. Anything else is a manual Insert Response.
`documentIdentifier` is not trusted to mean the same chat, which is why the text is compared too.

If the keyboard goes away during generation, the request is stopped and the instruction goes
back to `queued`; the next keyboard takes it up again, by itself while it is fresh and on a tap
on Generate after that, with the same key, so the server does not charge twice. A result waiting in the composer is saved, with the
user's edits, for Insert Response. The copied message read on the Watch Voice tap is reused only
while `UIPasteboard.changeCount` is unchanged; after a new copy it is read again. If the process dies, the command is taken over after 2 minutes and re-run with
the same key, so it is not charged twice.

The control is hidden without a paired watch, and `PersonaRowLayout` is then unchanged.

## Generation

`WatchVoiceRouter` picks one of the two existing pipelines. No new model or endpoint.

| Mode | Path | Input |
|---|---|---|
| Reply | `/ai/reply` | Copied message, instruction, persona |
| Reply, nothing copied | `/ai/compose` | Instruction |
| Reply, iOS refused the paste without asking | `/ai/compose` | Instruction. See [Apple platform limits](#apple-platform-limits) |
| Reply, the user answered "Don't Allow Paste", or a quick reply with no readable message | no request | Reply composer with the instruction and an empty message card |
| New message | `/ai/compose` | Instruction |
| Rewrite, shorten, expand | `/ai/compose` | In the protocol, not offered on the watch: Replace in the composer empties the whole field, more than the command read |

Length: `reply_length` has only `short` and `medium`, so `long` is `medium` plus a sentence in
the instruction. Response language is `profile.reply_language` for a reply and a sentence in
the instruction for a new message.

A typed instruction over the limit is refused, never cut (280 for a reply, the published limit
for a new message). A dictated one has a dictated turn's room (`AILimits.voiceInstructionCharacters`,
as from Reply AI Voice on the iPhone) and, past that, is cut at a word by the phone
(`WatchCompanionCore.fitted`): it must not end in "too long" on a wrist with nothing to edit on.

Quota, plans and packs are the server's existing rules, because the requests are the existing
requests from the existing session.

## Voice and languages

Speech goes: `AVAudioRecorder` on the watch (AAC, 16 kHz mono, 24 kbit/s, 40 s at most) →
iPhone → `POST /api/v1/ai/transcribe`, `purpose=instruction`, `languages=<chosen>,…` → text,
handed to the keyboard at once and shown on the watch while the reply is written; editable on
the watch first only with "Review before sending" on.

The end of speech is heard from `AVAudioRecorder`'s level meter, ten times a second, with
nothing assumed about the room: the quietest level of the last 5 seconds is the background,
the loudest the voice, and the line between them is drawn 40 % of the way up. A voice has to
stand 15 dB above the background and be heard for 0.4 s. With no clear speech the recording
is never ended by itself. "Stop after a pause" is a switch in the watch's Settings, on by default.

- Hints: the chosen language first, then Russian, English, Kazakh, at most three.
- `features.voice_transcription` off, or no iPhone: the microphone is hidden and Type or
  dictate remains.
- The endpoint spends no replies. It has its own daily limit (`VOICE_LIMIT_REACHED`).
- Apple's watchOS dictation lists English and Russian and does not list Kazakh
  ([feature availability](https://www.apple.com/watchos/feature-availability/)).

## Privacy

- A first-use screen on the watch discloses that the recording goes to OpenAI and asks for
  permission before anything is recorded. It can be withdrawn on the watch.
- The microphone is on only from the tap on Speak until the speaker stops, Done, Cancel or the
  40-second limit. The audio file is deleted when the text arrives or the user cancels.
- Nothing is logged but lengths and states. No API key on the watch or the phone.
- See [APPLE_WATCH_APP_REVIEW.md](APPLE_WATCH_APP_REVIEW.md).

## Apple platform limits

- The iPhone cannot open the watch app or its microphone. The user opens it.
- Without an active watch app the phone cannot wake it. `isReachable` on the phone means the
  watch app is in the foreground.
- A suspended iPhone app cannot push progress, so the watch asks, every 2 seconds for 45
  seconds at most, in the foreground only.
- Delivery times are not guaranteed by Apple.
- A keyboard cannot read another app's chat, or know which conversation is open.
- iOS may show "Allow Paste" when the keyboard reads the copied message. Settings ▸ Reply AI ▸
  Paste from Other Apps ▸ Allow removes it.
- iOS refuses a keyboard a copy that is too old, with nobody asked and whatever that setting
  says. Seen in the iOS 27 simulator's pasteboard log (`CopiedTooFarInPast`, "Paste denied
  silently"): the same copy was read 13 minutes after it was made and refused after 17. **To be
  confirmed on a device.** Almost every clipboard holds such a copy, so a refusal that comes at
  once (under 0.3 s: a question to the user takes longer) counts as nothing copied and what was
  said is written as a new message (`WatchVoiceCoordinator.whatWasCopied`). A quick reply
  is the exception: it has nothing to say without the message, and opens the card. Copying the
  message again always makes it readable.
- A force-quit iPhone app may not be woken. This has to be checked on a device.

## Personas and the copied message on the watch

The watch's home screen starts with Speak: what is said there answers the copied message as
the persona the keyboard last used, or writes a new message when nothing is copied. Under it,
one line says whether the keyboard is open on the iPhone. Then come the personas of the
keyboard's row, in its order, custom ones
included (`WatchPhoneSnapshot.templates`, with the keyboard's SF Symbol for each), then New
message and Settings. Until the phone has answered once, the four built-ins are shown from
the watch's own strings.

A persona's screen shows, from the top: the copied message (three lines, a tap shows all of
it), the microphone, typing, and six quick replies (`WatchQuickReply`: Politely, Briefly,
Agree, Decline, Ask details, Thank). A quick reply is an instruction in the spoken language,
sent with its one tap. Whatever is said there is a reply as that persona
(`options.templateID`).

How the message gets to the watch:

1. The persona's screen sends `previewRequest`, and repeats it every second while there is
   no answer, for 30 seconds at most, on screen only.
2. The app answers from the App Group. With no live keyboard session it says `noKeyboard`
   (the watch asks again, so the message appears once the keyboard is opened). Otherwise it
   writes `preview-request.json` (identifiers only), posts `kz.ai-reply.watch.preview` and
   says `pending`.
3. The keyboard on screen answers each ask once. It uses the reply open in its composer, or
   what it already read for this copy (`UIPasteboard.changeCount` unchanged), or the message
   read on the Watch Voice tap, or reads the clipboard now. The tap on the watch is the
   gesture; iOS may show its own Allow Paste prompt on the iPhone, and the watch says so
   after three seconds.
4. The answer goes to `previews/<id>.json` (`completeFileProtectionUnlessOpen`). The app
   relays it in its answer to the next ask and deletes it; `purge` removes any left after
   `WatchVoice.previewLifetime` (60 s). On the watch it stays in memory while the screen is
   open.

A command sent from that screen carries `previewID`. The keyboard then answers exactly the
message it showed, without reading again, but only while it is still the same session and
nothing was copied since. Otherwise the command waits for a tap on Generate, which reads what
is copied now and shows it in the composer. The watch shows at most
`WatchVoice.maximumPreviewScalars` (1500) scalars, cut on a character boundary, and says when
it shows only the start; the reply always answers the whole message.

## Build

```bash
xcodebuild build -project AI-Reply/AIReply.xcodeproj -scheme AIReply -destination 'generic/platform=iOS Simulator'
```

```bash
xcodebuild build -project AI-Reply/AIReply.xcodeproj -scheme AIReplyWatchApp -destination 'generic/platform=watchOS Simulator'
```

The iPhone scheme builds and embeds the watch app. In Xcode, automatic signing will register
`….watchkitapp` the first time.

## Testing

```bash
xcodebuild test -project AI-Reply/AIReply.xcodeproj -scheme AIReply -destination 'platform=iOS Simulator,name=iPhone 17'
```

Debug launch arguments: `-AIReplyMockReplies` on the iPhone app gives canned recognition and
replies, and `-AIReplyWatchSmokeTest` on the watch app runs a dictation with no taps. With it:
`-AIReplyWatchQuick polite` sends that quick reply instead, `-AIReplyWatchListen 20` records
for that many seconds, `-AIReplyWatchReview` goes through the review screen and Send, and
`-AIReplyWatchLevels` logs every reading of the level meter, for tuning the pause on a real
wrist. All are compiled out of release builds.

On a simulator pair: an unsigned build has no App Group, so the keyboard never sees a command;
the watch simulator records from the Mac's microphone; the phone app is killed in the
background by the simulator (`filecoordinationd`), and WatchConnectivity relaunches it without
launch arguments, which turns the canned replies off. Keep the phone app in front.

## Verification

| Scenario from the brief | Status |
|---|---|
| 1 Active keyboard, text inserted | Simulator pair, canned AI |
| 2 Instruction with the keyboard closed | Unit test |
| 3 Another chat or field | Unit test |
| 4 Watch disconnected | Delivery rule unit-tested; needs a device |
| 5 Repeated delivery | Unit test, including concurrent claims |
| 6 Cancel | Unit test |
| 7 Nothing copied | Unit test |
| 8 Generation fails | Unit test |
| 9 Limit reached | Unit test of the mapping; needs a real account |
| 10 Russian and English | **Needs real speech and the real server** |
| 11 Kazakh | **Needs real speech and the real server** |
| 12 iPhone app in the background | Needs a device |
| 13 Install and onboarding | Screens built; needs a device |
| 14 No watch paired | Unit test |
| Personas and the copied message on the watch | Simulator pair, canned AI: RU with the quick reply Politely, KK through the microphone (DEBUG transcript); Allow Paste tapped on the iPhone each time |
| A copy made after the watch showed the message | Unit test: waits for a tap, then reads the new copy |
| One tap: Speak, words, reply in the field | Simulator pair, canned AI: recording ended by the pause, phone queued the command, keyboard inserted. **Real speech and a real wrist still needed** |
| End of speech by the level meter | Unit tests, one of them on 79 real readings; a spoken phrase played to the watch simulator through the Mac's speakers. Thresholds not tried on a watch's own microphone |
| A recording with no voice in it | Simulator pair: goes to the review screen instead of the keyboard |
| Asked again: the new answer replaces the last one | Simulator pair, canned AI: five dictations in a row, each replacing the one before, and an answer with emoji and line breaks; unit tests |
| Asked again after a letter was typed into the field | Simulator pair: nothing replaced, composer with Insert |
| A command for a keyboard that was killed with its app | Simulator pair: starts in the keyboard that opens |
| Keyboard opened after the command, within a minute | Simulator pair: starts by itself |
| A copy too old for iOS, dictated instruction | Simulator pair: written as a new message. Unit test |
| A copy too old for iOS, quick reply | Simulator pair: card on the phone, "copy it again" on the watch. Unit test |
| Asked again over the card or the error of the last command | Simulator pair, both: the new command took the composer and ran; unit tests |

Physical tests still required: real microphone capture, Bluetooth loss, locked iPhone,
suspended and force-quit iPhone app, WhatsApp and Telegram as hosts, battery, and all watch
screen sizes.
