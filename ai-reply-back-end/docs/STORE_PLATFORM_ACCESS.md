# Store subscription platform access

The backend keeps the paid account plan and the right to use unlimited
generation on a particular device separate. No client route or purchase payload
changes are required.

| Client | Purchase verification | Generation API |
| --- | --- | --- |
| iOS and its keyboard | `POST /api/v1/iap/apple/transactions` | `/api/v1/ai/reply`, `/api/v1/ai/compose`, `/api/v1/ai/screenshot/reply`; separate polish and transcription limits |
| Android and its keyboard | `POST /api/v1/iap/google/purchases` | `/api/v1/ai/reply`, `/api/v1/ai/compose`; separate polish and transcription limits |
| macOS / Windows | The released desktop clients have no native subscription checkout | `/api/v1/ai/reply`, `/api/v1/ai/compose`, `/api/v1/ai/transcribe` |

Apple verifies the signed transaction and its app bundle, environment, account
token, product and lifecycle. Google Play verifies the configured package,
account and purchase/subscription status. The subscription repositories retain
the original transaction or Google purchase lineage. An optional distinct,
verified Mac App Store application bundle can establish a Mac subscription;
the iOS App Store bundle never qualifies as a Mac purchase. Migration 0045
recognizes only the shipped historical iOS Pro SKUs with a corresponding granted
purchase record. Historical Apple records without that evidence, and manual
(administrator) grants with no store platform, retain their prior device policy;
an unidentified Apple subscription is logged for review. Website (BCC) Pro is
sold for a computer: it is a scoped purchase with its own `web` slot, held by
one macOS or Windows registration and never by a phone.

With `PRO_STORE_PLATFORM_SCOPE_ENABLED=true` and strict device enforcement
enabled, the verified store platform is compared with the persisted device
registration bound to the signed access session. A request header or request
body cannot change this comparison. Mac authorization uses the existing device
registration and a persistent slot for the Apple original transaction; renewals
and expiration do not pick a different device. Explicit device revocation
remains the route to release that slot. Published clients still cannot prove
physical hardware identity or distinguish a deliberately cloned registration.
An iOS binary running in compatibility mode on a Mac still identifies as iOS
with the published client payload; the server does not infer hardware from a
model string or IP address.

A matching authorized device uses unlimited access without touching shared
packs. A non-matching device can only fund generation from that account's
purchased packs, using the normal limited pricing. Credits are reserved
atomically before AI work, including screenshot token counting; provider
failure releases the reservation. A cross-platform request with no packs
cannot reach the AI provider, even with a previously successful request key.
Polish and transcription retain their separate existing usage caps and require
a positive purchased balance on a cross-platform fallback.

A refused platform keeps `429 DAILY_LIMIT_REACHED` (or the monthly code) with its
usual counters, so published apps open their purchase screen. Its `details` add
`"reason": "pro_other_platform"` and `"pro_platforms"`: where the account's
unlimited works (`ios`, `android`, `desktop` for the website, `macos`). Updated
iOS, Android and macOS clients show that instead of a spent-limit message.

Website checkout follows the same rule: with scoping on, a new website Pro is
refused as a duplicate only while the account already has unlimited access that
works on a computer (website, Mac App Store, an administrator's grant or an
unidentified historical Apple record). A phone's App Store or Google Play Pro,
renewing or not, no longer blocks it. The account page reads this from
`bank.unlimited_active`.

The admin panel's current offers are separated by sales channel, while the
purchase dashboard keeps historical counts and receipt prices. The iOS monthly
reference price of 990 KZT is display-only; the configured price and actual
store charge are not overwritten. The reference is not substituted if the
configured iOS price is 9,990 KZT. Native retired offers remain excluded from
their active channels without deleting history or shared credits.

To disable the rollout, turn off `PRO_STORE_PLATFORM_SCOPE_ENABLED` and restart
the backend; leave the existing device-limit flags, additive migration and data
in place. Do not roll back a billing database to undo this setting.

## Production rollout — 29 November 2026

The normal backed-up Compose release enabled platform scoping with image
`ai-reply-backend:platform-scope-20261129`. The stopped-service backup of both
databases is at `/home/ai-reply-backups/20261129T090159Z`. Read-only checks
after restart found both databases healthy, with the same purchase, credit and
device authorization records as before. Both existing active Apple Pro
subscriptions mapped to the shipped iOS product and retained their iPhone
registrations. No separate Mac App Store application is configured in production.

The public production and sandbox health, readiness, config and catalog routes,
the authenticated production admin views and historical purchase detail passed
the smoke test. The iOS reference was 990 KZT and the unchanged production store
setting was 999 KZT. Go integration tests used a fake AI provider to check
same-platform allowance, desktop metering, a concurrent last-credit race,
zero-balance refusal and a second Mac. The live smoke test did not buy products
or call the AI provider.
