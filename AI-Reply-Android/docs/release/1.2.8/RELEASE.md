# Android 1.2.8 (12): Reply AI and foldable displays

Prepared on 21 December 2026 from `313bf47` plus the Android release changes.
This includes the latest foldable display, keyboard, voice control, and text
entry improvements pulled from `origin/main`.

The default version and guarded production build helper now target 1.2.8 (12).
The application ID remains `kz.yerek.aireply`. App, activity, and keyboard
labels resolve to Reply AI. Branding was checked across English, Russian,
Kazakh, and Uzbek, including the icon and prepared store graphics. The existing
store locales are English (United States) and Russian.

The keyboard help in all four app languages now accurately distinguishes local
typing suggestions from optional instruction improvement through the Reply AI
server and OpenAI. The earlier help incorrectly said text was sent only after
Reply or Write. This correction has not been established as the reason for any
Google Play rejection.

## Previous release status

A fresh official Publisher API read on 21 December confirmed production
1.2.7 (11) as `RELEASE_LIFECYCLE_STATE_PUBLISHED`, with its original bundle
SHA-256. Both committed store listing titles were still `AI-Reply`. The
existing countries remain Kyrgyzstan, Kazakhstan, and Uzbekistan.

The owner Console subsequently confirmed all nine historical submissions as
published. Submission 9 contained only the production rollout of 1.2.7 (11),
submitted on 11 December and published on 12 December at 10:02 AM in the
Console's displayed time. The store listing still had an unfinished draft
dated 11 December. No moderation rejection was found. The previous rebrand
attempt failed to finish and submit the listing; its API permission errors
were not a content-policy rejection.

Evidence is under `outputs/android-release-2026-12-21/`, excluded from Git.

## Validation and submission

Signed bundle:
`outputs/android-release-2026-12-21/ReplyAI-1.2.8-code12-production-signed.aab`.
Size: 20,805,715 bytes. SHA-256:
`188fc90ea5671dd8e313df7358c5f7e065a5c6a964c2291198d60b92896f3846`.

Debug and release each passed 1,064 tests in 87 suites, without failures,
errors, or skips. Release lint passed with zero errors, 179 warnings, and one
hint. These final checks used JDK 23.0.2. The laptop's local Gradle override
selected JDK 21.0.1 when only JAVA_HOME was set; its old time-zone database
incorrectly retains UTC+6 for Almaty in 2026, failing two chat-time tests.
The production helper now explicitly selects its JAVA_HOME for Gradle as well
as signing. No tests or time-zone expectations were weakened.

Bundletool validation, ZIP integrity, and signature verification passed.
The package is non-debuggable, uses production `https://ai-reply.kz`, and
declares version 1.2.8 (12), minimum SDK 26 and target SDK 36. All three labels
reference the single Reply AI resource. All seven embedded video hashes match
their sources, the R8 mapping is embedded, and all 415 recorded Android build
inputs stayed unchanged. The existing upload certificate remains SHA-256
`55:D8:6D:5B:8C:5F:DE:F2:53:F5:B7:B2:A1:16:49:95:3D:25:8C:CD:93:4E:F1:DA:B9:97:88:72:70:F9:87:DC`.

Pure unit tests cover narrow cover and wide inner display sizes, landscape,
large fonts, composing text, and touch cancellation on resize. Physical Samsung
Flip/Fold continuity and hinge callbacks were not exercised in this session.

The combined Publisher API edit accepted the bundle and all prepared listing
text/graphics, with exact readback, but validation returned HTTP 403
`PERMISSION_DENIED` / `The caller does not have permission`. That owned,
uncommitted edit was explicitly deleted. No API commit or review submission
was attempted for that edit.

Through the owner Console, both localized titles/descriptions, the shared icon
and feature graphic, and eight screenshots per locale were saved. Independent
API reads confirmed the exact 18 graphic hashes and both Reply AI titles.
The Console then showed ten listing changes not yet sent for review. Bulk
image upload produced completion order rather than filename order; that order
still needs correction. The owner confirmed generative AI was used for the
icon and promotional artwork, so the asset-specific AI declaration must be
completed before submission.

Native Mac browser control repeatedly became unavailable, including
`noWindowsAvailable`, blocking the remaining Console operations. Submission is
pending. Preparation and temporary API staging alone do not establish upload
to the committed library, review, or publication.

A separate bundle-only upload also returned the exact code 12 hash. Its attempt
to save without review was refused with HTTP 400: Google requires automatic
review and prohibits `changesNotSentForReview` for this app. The flag was not
removed, because the remaining asset declaration must be completed first. The
owned edit was explicitly deleted. Version 12 is therefore not committed to
the bundle library, and production remains version 11. The saved store listing
changes have not been sent for review. Continue in an authenticated owner
Console session, complete the AI labels and screenshot order, upload the signed
bundle, and submit the production and listing changes together.
