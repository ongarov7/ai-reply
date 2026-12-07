# Задание для Codex: безлимит по платформе покупки

Ветка `unlimited-platform-scope` (в origin), поверх `main` 8a6ac61. В `main` не влита и не задеплоена.

## Правило владельца

- Безлимит из App Store работает только на iOS и только на одном устройстве.
- Безлимит с сайта (BCC, «для компьютера») работает только на одном компьютере, macOS или Windows.
- Безлимит из Google Play работает на одном Android-телефоне за раз.
- На другой платформе и на лишнем устройстве безлимит не даёт генераций: сервер отказывает до вызова OpenAI. Купленные пакеты ответов там по-прежнему тратятся.

## Что в ветке

| Коммит | Что сделано |
| --- | --- |
| 0642849 `pro: website unlimited works on one computer only` | Подписка сайта стала «покупкой для компьютера» (слот `web`, один macOS или Windows). Отказ по платформе остался `429 DAILY_LIMIT_REACHED`, но в `details` добавлены `reason: "pro_other_platform"` и `pro_platforms` (`ios`, `android`, `desktop`, `macos`). Так отвечают reply, compose, screenshot, polish и transcribe. |
| 76ea480 `site: sell computer Pro to phone-only Pro owners` | При `PRO_STORE_PLATFORM_SCOPE_ENABLED=true` сайт продаёт Pro для компьютера тем, у кого Pro только в App Store (iOS) или Google Play. В ответе `/account/api/session` появился `bank.unlimited_active`, `account.js` на него опирается. |
| 3722c0b `docs: …` | `PRO_DEVICE_LIMITS.md`, `API.md`. |
| 4fa7b7c `ios: …` | Понятные тексты отказов на 4 языках. Ответ 403 `PRO_DEVICE_*` больше не разлогинивает. Для Pro с другой платформы открывается покупка. |
| 170f46b `android: …` | То же для Android. |
| cb364b4 `macos: …` | Карточка «Pro куплен для iPhone…» с кнопкой «Тарифы». |

Миграций нет, схема базы не меняется.

## 1. Обновить инструменты на Mac владельца

После обновления до macOS 27.2.1 остался Xcode 26.6, и сломались две вещи:

- **Go с sqlite (cgo) не линкуется.** Ошибка: `tapi error … unknown architecture arm64e.x1-macos`. Clang берёт SDK MacOSX27.2 из Command Line Tools, а линкер Xcode 26.6 его не читает.
  - Временный обход: `SDKROOT=$(xcrun --sdk macosx --show-sdk-path) go test ./...`.
- **iOS-тесты в симуляторе не стартуют.** Ошибка: «The test runner hung before establishing connection». Так ведут себя и рабочий, и свежий симулятор.

Что сделать:

1. Обновить Xcode до версии с поддержкой macOS 27.2, затем выполнить `xcodebuild -runFirstLaunch`.
2. Проверить, что `go test ./...` проходит без `SDKROOT`.
3. Проверить, что iOS-тесты запускаются.

## 2. Влить ветку

```bash
git fetch origin
git switch main
git merge --ff-only origin/unlimited-platform-scope
```

Если `main` ушёл вперёд, сначала перебазируйте ветку и прогоните тесты заново. `main` пушьте только с согласия владельца.

Проверки:

- **Go:** `go vet ./...`, `go test ./...` и `go test -race ./internal/prodevices ./internal/repository ./internal/payments/bcc ./internal/ai ./cmd/server` в `ai-reply-back-end`.
- **Сайт:** в `internal/transport/web` прогнать `node --test account_browser_test.cjs cabinet_browser_test.cjs landing_browser_test.cjs`. На Mac владельца системного node нет, поэтому `ELECTRON_RUN_AS_NODE=1 "/Applications/Visual Studio Code.app/Contents/MacOS/Code" --test <файл>`.
- **iOS:** `xcodebuild test -project AI-Reply/AIReply.xcodeproj -scheme AIReply -destination 'platform=iOS Simulator,id=…' CODE_SIGNING_ALLOWED=NO`, после обновления Xcode.
- **Android:** `./gradlew :app:testDebugUnitTest` в `AI-Reply-Android`.
- **macOS:** `swift test` в `AirReply-macOS/Packages/AirReplyKit`.

## 3. Перед деплоем сервера

1. Сделать резервную копию обеих баз по `docs/BACKEND_DEPLOYMENT_CHECKLIST.md`.
2. Проверить в боевом окружении значения флагов. Сам `.env` не печатать.

   ```dotenv
   PRO_DEVICE_LIMIT_ENABLED=true
   PRO_DEVICE_LIMIT_SHADOW_MODE=false
   PRO_DEVICE_LIMIT_CLIENTS_READY=true
   PRO_DEVICE_LIMIT_LEGACY_SESSIONS=true
   PRO_STORE_PLATFORM_SCOPE_ENABLED=true
   ```

   Без `PRO_STORE_PLATFORM_SCOPE_ENABLED=true` новое правило сайта и новая проверка покупки не действуют. По умолчанию в коде включён только теневой режим: ничего не блокируется.
3. Выполнить этот read-only запрос на обеих базах, production и sandbox. Он показывает клиентов с действующим безлимитом сайта, которые сейчас пользуются им на телефоне. После деплоя такой телефон перейдёт на пакеты, если у клиента нет своего Pro из App Store или Google Play (`has_app_store_pro` и `has_play_pro`) или ручного Pro от администратора (`has_manual_pro`). Список отдайте владельцу до деплоя.

```sql
WITH now(ms) AS (SELECT CAST(strftime('%s','now') AS INTEGER) * 1000),
web_pro AS (
  SELECT DISTINCT b.user_id FROM bcc_subscriptions b
  JOIN bcc_subscription_periods p ON p.subscription_id = b.id, now
  WHERE p.revoked_at IS NULL AND p.starts_at <= now.ms AND p.expires_at > now.ms
    AND json_extract(b.snapshot_json, '$.unlimited') = 1
)
SELECT a.user_id, a.platform, a.slot_key,
       datetime(a.last_seen_at / 1000, 'unixepoch') AS last_seen_utc,
       EXISTS (SELECT 1 FROM apple_subscriptions s JOIN plans pl ON pl.id = s.plan_id, now
               WHERE s.user_id = a.user_id AND s.revoked_at IS NULL AND s.expires_at > now.ms
                 AND pl.entitlement_kind = 'unlimited') AS has_app_store_pro,
       EXISTS (SELECT 1 FROM google_subscriptions g JOIN plans pl ON pl.id = g.plan_id, now
               WHERE g.user_id = a.user_id AND g.revoked_at IS NULL AND g.superseded_by = ''
                 AND g.expires_at > now.ms AND pl.entitlement_kind = 'unlimited') AS has_play_pro,
       EXISTS (SELECT 1 FROM subscriptions m JOIN plans pl ON pl.id = m.plan_id, now
               WHERE m.user_id = a.user_id AND m.status IN ('active', 'trial')
                 AND (m.expires_at IS NULL OR m.expires_at >= now.ms)
                 AND pl.is_free = 0 AND pl.entitlement_kind = 'unlimited') AS has_manual_pro
FROM pro_device_authorizations a
JOIN web_pro w ON w.user_id = a.user_id
WHERE a.revoked_at IS NULL AND a.category = 'mobile'
ORDER BY a.last_seen_at DESC;
```

## 4. Деплой и проверка после

1. Задеплоить обычным релизом с резервной копией.
2. Проверить `/healthz` и `/readyz`.
3. В sandbox на тестовом аккаунте с безлимитом сайта:
   - **Телефон:** `429 DAILY_LIMIT_REACHED`, в `details` есть `reason: "pro_other_platform"` и `pro_platforms: ["desktop"]`.
   - **Первый компьютер:** генерация с `bucket=unlimited`.
   - **Второй компьютер:** `409 PRO_DEVICE_LIMIT_REACHED`.
4. В sandbox на аккаунте с безлимитом только iOS: в кабинете сайта `bank.unlimited_active=false`, кнопки Pro активны, оформление стартует. Платить реальными деньгами и звать AI-провайдера в production не нужно.

## 5. Выпуск приложений

- **iOS:** поднять номер сборки, прогнать полный набор тестов после обновления Xcode, отправить в App Store.
- **Android:** поднять `versionCode`, выпустить в Google Play.
- **macOS:** собрать AirReply, подписать и нотаризовать как обычно.
- **Windows** (ветка `codex/windows-client`): на 429 с `details.reason == "pro_other_platform"` показывать тот же текст, что macOS (`issue.pro_other_platform`), и кнопку «Тарифы». Ответы `PRO_DEVICE_*` никогда не разлогинивают. Поправить строку про 429 в `AirReply-Windows/Docs/spec/api-contract.md`.

Старые версии приложений продолжат работать и, как раньше, увидят лимит.

## 6. Решения за владельцем

Без его ответа не делать.

1. **Покупка iOS Pro при безлимите с сайта.** iOS-приложение помечает карточку iOS Pro как «Текущий», потому что `current = plan.id` совпадает с планом сайта, и купить iOS Pro нельзя. Предлагаемое решение:
   - сервер отдаёт в usage устройства, почему безлимит здесь не работает (другая платформа или лишнее устройство);
   - клиент считает тариф текущим, только если безлимит работает на этом устройстве;
   - для второго iPhone того же аккаунта оставить «Текущий»: повторная покупка ему не поможет.

   Экран покупки на Android нужно проверить так же.
2. **Перенос безлимита на новый телефон.** Сейчас его можно освободить только двумя способами: с прежнего устройства через `DELETE /api/v1/me/pro-devices/{id}` (в приложениях кнопки нет) или из админки (Pro-устройства → отозвать). Варианты: кнопка «Освободить устройство» в настройках приложений либо автоосвобождение после N дней без активности.
3. **Клиенты из запроса в шаге 3:** предупредить их, выдать ручной Pro или оставить как есть.

## 7. Что уже проверено (7 декабря, после переноса на 8a6ac61)

- **Go:** `go test ./...` прошёл, 35 пакетов, с `SDKROOT` из шага 1. `-race` прошёл по `prodevices`, `repository`, `payments/bcc`, `ai`, `cmd/server` и Pro-тестам `apptest`.
- **Сайт:** account 38, cabinet 48, landing 7 — всё прошло.
- **Android:** 1054 теста, 0 падений.
- **macOS:** 171 тест прошёл, приложение собирается. `main` эту часть не менял.
- **iOS:** до переноса прошёл полный набор, 995 тестов, 0 падений. После переноса проект собирается, но тесты не запустились из-за симулятора (шаг 1).

Ключевые тесты:

- `ai-reply-back-end/internal/apptest/store_platform_web_test.go`
- `ai-reply-back-end/internal/prodevices/service_test.go`
- `ai-reply-back-end/cmd/server/web_platform_scope_test.go`
- `TestPlatformScopedProCheckoutCountsOnlyComputerAccess` в `internal/payments/bcc/eligibility_test.go`
- `AccountAPITests` и `ExhaustedSheetTests` на iOS
- `ProAccessTest` на Android
- `QuickBarModelTests` и `AccountAndGenerationTests` на macOS

Подробности:

- `ai-reply-back-end/docs/PRO_DEVICE_LIMITS.md` (раздел «Verified store platform access»)
- `ai-reply-back-end/docs/STORE_PLATFORM_ACCESS.md`
- `ai-reply-back-end/docs/API.md`
