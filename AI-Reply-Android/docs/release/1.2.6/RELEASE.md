# Android 1.2.6 (10): video tutorials and keyboard stability

Four bundled Russian video guides cover keyboard setup, copying text, replies,
and dictation. They work offline; the dictation recording includes audio.
English, Kazakh, and Uzbek retain their existing localized guides. This build
also includes the sign-in and account-linking changes already present in main.

Before submission, Play Console reported a production 1.2.4 (8)
`StackOverflowError` in `HostField.selectionChanged`. The repeating trace ran
through `RecordingInputConnection.finishComposingText`, selection updates,
`ReplyKeyboardService.onUpdateSelection`, and back into `HostField`.
The fix clears local composing state before calling the editor in
`selectionChanged`, `finishComposing`, and restarting `startInput`.
Three regression tests reproduced re-entrant finishing before the fix and
passed afterward, along with the existing composing and host-field suites.

## Artifact and validation

Final signed bundle:
`outputs/android-video-2026-12-01/AIReply-1.2.6-code10-production-signed.aab`.
Size: 24,392,474 bytes. SHA-256:
`fa8ffc7ce9ca62dca83d1e0680ad5b1ff38bd22e359bf76fc0a3cab7b3c24cc9`.

The source is HEAD `68009e443b7c6745d037e293b7b05c0964013926` plus the
HostField fix and regression test. The output directory preserves the complete
patch and hashes of 410 build input files, unchanged during the final build.
The earlier bundle without the crash fix is isolated in `pre-fix-artifacts/`
and must not be used for this release.

Debug and release each passed 1,047 tests with no failures, errors, or skips.
Release lint passed with zero errors, 179 warnings, and one hint. Bundletool
validation and signature verification passed. The manifest confirms package
`kz.yerek.aireply`, version 1.2.6 (10), SDK 26/36, and `debuggable=false`.
The backend is production `https://ai-reply.kz`.
All four new MP4 files match their source hashes in the bundle and fully decode.
The original Play upload certificate matches SHA-256
`55:D8:6D:5B:8C:5F:DE:F2:53:F5:B7:B2:A1:16:49:95:3D:25:8C:CD:93:4E:F1:DA:B9:97:88:72:70:F9:87:DC`.

## Submission: 1 December 2026

The final bundle was committed to the Play library through Publisher API and
independently read back with the exact SHA-256 above. In the owner Console,
bundle 10 was selected from the library, localized en-US/ru-RU notes were saved,
and the production release was saved for 100% rollout in the existing countries.
Supported-device counts were unchanged. Play showed two non-blocking warnings:
increased download size from the bundled videos, and recommended native debug
symbols. ReTrace mapping is attached to the bundle.

The publishing overview then confirmed **one change sent for review** and showed
**Changes in review** for `1.2.6 (10) – Video tutorials`. Automatic preliminary
checks were still running at that observation. Managed publishing is off, so
successful review permits the saved full rollout. Submission does not establish
Google approval or publication.

Independent Publisher API verification at 18:50 Asia/Almaty confirmed production
version 10 in `RELEASE_LIFECYCLE_STATE_IN_REVIEW`, the exact bundle SHA-256,
matching en-US/ru-RU notes, and unchanged KG/KZ/UZ availability and other tracks.
Version 8 remains published pending review. The verification edit was deleted.
Evidence: `outputs/android-video-2026-12-01/publisher-final-verification.json`.

At 19:50 Asia/Almaty on the same day, an independent Publisher API read confirmed
`RELEASE_LIFECYCLE_STATE_PUBLISHED` for production 1.2.6 (10). The bundle SHA-256
still matches the final artifact. Evidence:
`outputs/app-update-check-2026-12-01/google-play-status.json`.

Store prices, subscriptions, server configuration, and country availability
were not changed by this release. The separate pricing work documented for
1.2.5 remains separate from this video update.

Build evidence, release notes, source patch, mapping, and Publisher API responses
are preserved in `outputs/android-video-2026-12-01/`.
