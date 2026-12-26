# Reply AI for Android 1.2.10 (14)

Prepared on 26 December 2026 from main at `31fd84f`. Production was running
1.2.8 (12). Code 13 was prepared on another Mac and never uploaded. This build
includes the crash reporting improvements from `fedbac9`.

## What's in this build

- A bell and unread count on Home, personal notification history, local dates,
  pagination, pull to refresh, read-all and repeatable actions. English,
  Russian, Kazakh and Uzbek are supported.
- Server-backed read state, environment- and account-specific offline cache,
  idempotent queued reads and a captured boundary for read-all. The history
  works with Android push permission turned off.
- A system tap resolves the account's notification ID through the authenticated
  detail endpoint. Delivery IDs are used for push-open analytics. Opening a row
  in the inbox does not report a push open.
- Marketing actions recheck visibility with the server. Withdrawing marketing
  consent clears cached promotions. Internal routes and approved first-party
  information pages are validated in the selected environment.
- FCM displays background notification + data messages. The foreground service
  adds the localized action and optional artwork. Marketing uses the normal
  channel. The background notification's body is the action target.

## Verification

- JDK 23.0.2, 1,127 unit tests in 93 suites in each of Debug and Release.
  No failures, errors or skips. Lint passed for both variants with 208 warnings
  and one hint each. Debug app and instrumentation APKs assembled.
- Isolated Android 13 emulator, API 33. Eleven instrumentation tests passed.
  The separate live test requires an explicit phase and is skipped during the
  standard run. UI coverage includes large fonts in all four locales, semantic
  dark colors, offline and recovery states, dismissal, consent and link actions.
- Production review account on a debug build using the production URL.
  OTP, account, history and detail returned HTTP 200. A previously read item
  opened Home. FCM registration was attached and active with existing consent.
  Test sessions were signed out after the check. No production campaign or
  change to user consent was made.
- Two actual FCM sends via the admin self-test endpoint of a separate instance
  of the unchanged Go server, using a fresh SQLite database and one synthetic
  account. A separate debug copy used the loopback API. Both IDs matched
  notifications in the Android shade, one sent in the foreground and one with
  the process closed. Both were opened in reverse order from the Android shade.
  A cold launch reached the subscription screen. The older action launched
  Chrome, which showed its first-run screen. The public destination separately
  returned HTTP 200 with no redirects. Both deliveries recorded an open.
- Repeating single and bulk reads preserved timestamps. Reading through the
  first message kept the second unread. Replaying an identical delivery twice
  via FCM showed one notification. Swiping it away left the history intact.
  Both records returned after reinstall without notification permission, and
  were still available on a cold offline launch. Tests ran without payments.
- No physical handset or simultaneous iPhone was used. Rendering the final
  web page in an initialized mobile browser remains unverified.

Screenshots and local receipts are under the ignored
`outputs/android-notifications-2026-12-26/` directory. The screenshots in
`screens/inbox-fcm.png`, `screens/expanded-pair.png`, `screens/subscription-fcm.png`
and `screens/offline-cold.png` use synthetic messages.

## Production bundle

- Package `kz.yerek.aireply`, version 1.2.10, code 14, target SDK 36,
  production API `https://ai-reply.kz`, Firebase project `ai-reply-4bf8f`.
- Signed with the existing Play upload key. Certificate SHA-256
  `55:D8:6D:5B:8C:5F:DE:F2:53:F5:B7:B2:A1:16:49:95:3D:25:8C:CD:93:4E:F1:DA:B9:97:88:72:70:F9:87:DC`.
- `ReplyAI-1.2.10-code14-production-signed.aab`, 20,916,208 bytes, SHA-256
  `1e4ebf1381db40e91c44862285ee03c28af0203c0df58133405d2b7b74c486fc`.
- `mapping.txt` SHA-256
  `a9d7ca451cb61e99cbba15b37cfc34141e90d2f383f4f143460c97d9015a00a8`.
  The saved mapping matches the one inside the bundle byte for byte.
- Bundletool validation and JAR signature verification passed. Jarsigner
  reported a self-signed certificate and no trusted timestamp. The upload
  certificate fingerprint matches the preceding production release. The AAB,
  mapping and checksums are archived outside Git alongside the test receipts.

## Google Play

The preflight found no pending release on any track. Production 1.2.8 (12)
was published at 100% in KG, KZ and UZ. Managed publishing was off when the
owner's Console was checked. Other published tracks held codes 1 and 6.
Available store languages were en-US and ru-RU. The bundle library contained
codes 1, 2, 3, 4, 6, 7, 8, 10, 11 and 12.

Google accepted the signed upload in a temporary Publisher API edit and
returned code 14 and the exact local SHA-256. The staged production track
matched both release notes and the previous full rollout. Country availability,
store listings, app details and other tracks were unchanged. Both validation
and the guarded submission with `ERROR_IF_IN_REVIEW` returned HTTP 403
`PERMISSION_DENIED` for the service account. The failed temporary edit was
discarded. A separate lifecycle read showed version 12 still published.
No prior review was cancelled. There is no review decision on version 14.

### Bundle saved to the Play library

A separate library-only transaction succeeded. An independent fresh read of
the saved bundle list confirmed code 14 with the exact SHA-256 above. All
tracks, store listings, app details and availability remained unchanged.

The service account also received a 403 when trying to save a draft. Its
uncommitted temporary edit was discarded.

### Owner requested review on 26 December 2026

**The owner submitted the production change for 1.2.10 (14).** At 07:28 UTC
the publishing overview listed the release under “Изменения на проверке”
with a full rollout. Google Play was still checking for common issues. The
Console indicated it would automatically forward the release for review if
the checks passed. Approval and publication remain unconfirmed. The last
published version was 1.2.8 (12).

The release uses code 14 from the bundle library, with the ReTrace mapping
attached and both en-US and ru-RU notes accepted. The rollout is set to
100% across all existing target countries. Managed publishing remains off.
The release editor showed no blocking errors, no newly unsupported devices
and one recommendation to upload native debug symbols.

### Data safety check

On 26 December the public [Data safety page](https://play.google.com/store/apps/datasafety?id=kz.yerek.aireply&hl=en&gl=KZ)
listed Diagnostics in all three countries. Crash logs were absent. The app
sends crash summaries to its backend, including failure category, location
when available and a count. Review Crash logs as collected for app functionality
and diagnostics analytics with the owner. Check phone sign-in, purchase history,
Google sign-in and the purposes for app interactions against the current form.
The October CSV is stale and was not imported. No declaration was modified.
