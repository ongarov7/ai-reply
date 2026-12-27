# Apple Watch: App Review

What changes for review, and what still has to be done by hand in App Store Connect.

## Done in the code

| Requirement | Where |
|---|---|
| 5.1.2(i): disclose third-party AI and get explicit permission | First-use screen on the watch names OpenAI, with Allow and Not now, before anything is recorded. It can be withdrawn on the watch. |
| 5.1.1: purpose string | `NSMicrophoneUsageDescription` in the watch app, in en, ru, kk and uz, names OpenAI |
| In-app disclosure | `legal.consent.ai` and `settings.privacy.body` mention the Apple Watch microphone |
| Privacy policy | `/privacy` in all four languages has an Apple Watch paragraph (`legal_texts.go`). It was reworded on 2026-12-27 for the one-tap flow: the text goes to the keyboard at once, and a keyboard opened within a minute reads the copied message. **Needs a backend deploy.** |
| Privacy manifest | New `AIReplyWatch/PrivacyInfo.xcprivacy`; `NSPrivacyCollectedDataTypeAudioData` added to the iPhone app's manifest |
| 4.4.1: keyboards | The keyboard works without a watch and without Full Access as before. It never presses Send |
| Copied message | Read only by the Reply AI keyboard on screen, when the user asks for a reply on the watch (Speak, a quick reply) or opens a persona there, which shows it on the watch; iOS's own Allow Paste prompt applies. Disclosed in the policy and in Settings ▸ Privacy. Goes to the watch over WatchConnectivity, not to the server |

The privacy policy version was not raised, on purpose. Raising `legal.PrivacyVersion` makes
every user accept the terms again, and this feature has its own permission screen at the point
of use. If legal review prefers a new version, it is one constant.

## By hand in App Store Connect

1. **App Privacy**: add **Audio Data**, purpose **App Functionality**, linked to the user, not
   used for tracking. Recordings pass through OpenAI, whose API may retain data for a limited
   time, so "collected" is the honest answer under Apple's definition.
2. **Screenshots**: Apple Watch screenshots are required once the build contains a watch app.
3. **Description**: mention the Apple Watch companion.
4. **Deploy the backend first**, so the published policy matches the build.

## Notes for the reviewer

Paste into App Review Information ▸ Notes. Attach a screen recording: a reviewer may not have a
paired watch.

```text
Apple Watch companion (optional feature)

Reply AI includes a watchOS companion that lets the user dictate an instruction for the Reply AI keyboard. The app works fully without an Apple Watch.

How to test
1. Sign in with the demo account above and enable the Reply AI keyboard with Full Access.
2. In any messaging app copy a message, focus the text field and switch to the Reply AI keyboard.
3. Open Reply AI on the paired Apple Watch and tap Speak. Say what the reply should contain. The recording ends by itself when you stop speaking; Done ends it at once. iOS may ask on the iPhone to allow the paste.
4. The generated reply appears in the text field. The app never sends a message; the user reviews it and sends it.
5. Optional: choose a persona (Friend, Client, Colleague, Partner or a custom one) to see the copied message on the watch and to use a quick reply such as Politely. In the watch app's Settings, "Review before sending" shows the recognised text first.

Microphone and third-party AI
The microphone is used only after a user tap on Speak, until the user stops speaking, taps Done or cancels, and for 40 seconds at most. Before the first recording the watch shows a screen stating that the recording is sent through the iPhone and the Reply AI server to OpenAI (USA) to be turned into text, and asks for permission. The user can decline and type instead, and can withdraw permission on the watch. Reply AI does not store the audio or the transcript.

Copied message
When the user says an instruction on the watch, or opens a persona there, the Reply AI keyboard open on the iPhone reads the copied message, as it does for a tap on Reply: to answer it and, on a persona's screen, to show on the watch what is being answered. iOS's own paste permission prompt applies. What the watch shows goes from the iPhone over WatchConnectivity and is not sent to the Reply AI server unless the user then sends an instruction.

The Apple Watch app has no account of its own and uses the iPhone app's session.

A demo video is attached in case a paired Apple Watch is not available.
```

## Before submitting

- [ ] Real device test: microphone, Russian, English, Kazakh, through the production server
- [ ] Backend deployed with the new policy text
- [ ] App Privacy updated
- [ ] Watch screenshots and demo video attached
- [ ] Watch app version and build match the iPhone app
