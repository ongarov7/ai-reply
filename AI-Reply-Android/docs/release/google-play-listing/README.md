# Reply AI on Google Play

Use these assets with the existing `kz.yerek.aireply` app. The configured
main store listing languages are English (United States) and Russian.
English is the default. Google Play uses the shared English listing icon and
feature graphic for both languages.

Each language folder contains the exact title, short and full descriptions, and
eight numbered phone screenshots. Upload the phone screenshots in filename
order. The English folder also contains the 512 × 512 app icon and the
1024 × 500 feature graphic.

Both locale records and all 18 graphics have been checked for the Reply AI
brand. The owner confirmed that generative AI was used for the new icon and
promotional artwork; these were individually declared as AI assets in the
Console. Screenshots of real app UI were not marked as generated assets.

The screenshot set includes updated English and Russian Android emulator
captures of Home, Keyboard setup, and the keyboard connection screen. These
replace older images that showed prices or the retired 500-reply offer. The
full descriptions keep the existing feature and purchase information current
and retain the existing privacy and support URLs.

[Main store listing](https://play.google.com/console/u/0/developers/4669560719422191406/app/4974342352292703805/store-listings/default/edit) ·
[Publishing overview](https://play.google.com/console/u/0/developers/4669560719422191406/app/4974342352292703805/publishing)

## Current submission

On 21 December 2026, the owner Console submitted both localized listings and
production 1.2.8 (12) together: 11 changes in total. Console showed **Changes
in review**. An independent Publisher API read at 11:36:47 Asia/Almaty confirmed
version 12 in review, both titles as Reply AI, and all 18 graphics matching the
prepared hashes. This establishes review submission, not Google approval or
publication.

The submitted screenshots retain bulk upload-completion order. Their exact
order is recorded in the [1.2.8 release report](../1.2.8/RELEASE.md) and
`outputs/android-release-2026-12-21/release-submission-confirmation.json`.
All images were verified; the order did not block submission.

## Console workflow for future updates

The current listing editor has two steps: Assets (Объекты) and Review (Отзыв).
The old `/main-store-listing` URL redirects to the Console home page; use the
editor link above.

1. Sign in with a Play Console account that can manage the existing
   `kz.yerek.aireply` listing and open the editor's Assets step.
2. Select English (United States). Enter the title and both descriptions from
   `en-US`, replace the app icon and feature graphic, and upload the eight
   phone screenshots in order `01.png` through `08.png`.
3. Select Russian. Enter the title and both descriptions from `ru-RU`,
   and replace the eight phone screenshots in the same filename order.
4. Verify each locale's screenshot order in the editor and reorder as needed.
   Bulk uploads can appear in asynchronous upload-completion order instead of
   filename order; selecting all eight files does not establish the final order.
5. Continue to Review. Select the radio option declaring that generative AI
   was used for assets, then mark the corresponding images individually,
   including the new icon and promotional artwork. Check both locale texts,
   shared graphics and screenshot order before saving.
6. Check the saved listing changes in Publishing overview and send them for
   review. Verify the resulting Console status before recording a submission
   as complete.

## Previous submission

The earlier temporary Publisher API edit accepted both locale records and all
18 graphics, but validation returned HTTP 403, `The caller does not have
permission`. This was a permission error, not a content-policy rejection. The
uncommitted edit was discarded and did not change the published listing.

The previous production bundle, version 1.2.7 (11), was published on
12 December 2026. Its store listing draft was separate and had not been sent
for review. No historical moderation rejection was found; the unfinished
listing was completed and submitted with 1.2.8 as recorded above.
