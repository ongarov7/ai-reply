# API

Базовый префикс — `/api/v1`. Все ответы — JSON, ошибки в одном конверте:

```json
{ "error": { "code": "DAILY_LIMIT_REACHED", "message": "Daily generation limit reached.",
             "details": { "daily_limit": 7, "used_today": 7, "resets_at": "2026-03-11T19:00:00Z" } } }
```

Клиент реагирует на `code`, а не на текст: `message` — только для отладки,
локализация живёт в приложении.

## Коды ошибок

`INVALID_REQUEST`, `INVALID_OTP`, `OTP_EXPIRED`, `UNAUTHORIZED`, `TOKEN_EXPIRED`,
`ACCOUNT_DISABLED`, `DAILY_LIMIT_REACHED`, `MONTHLY_LIMIT_REACHED`,
`SUBSCRIPTION_EXPIRED`, `RATE_LIMITED`, `AI_PROVIDER_UNAVAILABLE`, `AI_TIMEOUT`,
`AI_EMPTY_RESPONSE`, `PAYMENT_REQUIRED`, `PLAN_UNAVAILABLE`, `PURCHASES_DISABLED`,
`CONSENT_REQUIRED`, `NOT_FOUND`, `CONFLICT`, `INTERNAL_ERROR`, `VOICE_LIMIT_REACHED`,
`PUSH_DISABLED` (409, только админ-панель: отправка push выключена или FCM не настроен),
`IAP_UNAVAILABLE`, `PURCHASE_INVALID`, `PURCHASE_BELONGS_TO_ANOTHER_ACCOUNT`, `STORE_UNAVAILABLE`
(покупки в приложении — см. «Покупки в приложении»).

Коды, на которые приложения реагируют своим текстом:

| Код | HTTP | Когда | Что делает приложение |
|---|---|---|---|
| `DAILY_LIMIT_REACHED` | 429 | дневной лимит ответов исчерпан, и других источников (пропуск, бесплатные ответы, кредиты) не осталось | «Ответы на сегодня закончились…» |
| `MONTHLY_LIMIT_REACHED` | 429 | месячный лимит тарифа исчерпан (`monthly_message_limit > 0`), других источников не осталось | своё сообщение «…на этот месяц» |
| `CONSENT_REQUIRED` | 403 | нет согласия на **текущие** версии условий и политики (не давали, старая версия или отозвано) | возвращается на экран согласия; клавиатура просит открыть приложение |
| `VOICE_LIMIT_REACHED` | 429 | дневной лимит голосового ввода исчерпан (`LIMIT_TRANSCRIBE_PER_DAY`, квота ответов ни при чём); `details { daily_limit, resets_at }` | клавиатура сообщает, что голосовой ввод на сегодня закончился; набор текстом и ответы работают |

Старые сборки и `CONSENT_REQUIRED`: сборки до `ea80a49` (iOS, в том числе TestFlight build 4)
и до `e28bf9d` (Android) этого кода не знают и читают `403` как недействительную сессию: после
смены версий документов на `2026-10-08` у каждого аккаунта согласие только на `2026-09-19`,
клавиатура на каждое нажатие обновляет токен, снова получает `403` и пишет «войдите снова в
приложении AI Reply». Ничего не ломается: экран согласия появляется при холодном запуске
приложения (bootstrap идёт один раз на процесс), после согласия AI снова работает. Поэтому
бэкенд выкатывается после того, как сборки с экраном согласия есть в TestFlight и internal
track, а тестерам говорят закрыть приложение и открыть заново (выход и повторный вход в
тёплом процессе build 4 экран согласия не возвращает). Статус и код ответа не меняются —
новые клиенты различают его по `code`.

Ошибка конкретного поля — `400 INVALID_REQUEST` с `details { field, reason }`
(например, `preferred_language`, `push.token`, `title.kk`, `audience.segment`).

Вход по почте и через Google/Apple:

| Код | HTTP | Когда | `details` |
|---|---|---|---|
| `INVALID_EMAIL` | 400 | адрес не прошёл нормализацию | — |
| `INVALID_OTP` | 400 | неверный код | `attempts_remaining` |
| `OTP_EXPIRED` | 400 | код старше 5 минут | — |
| `OTP_ALREADY_USED` | 400 | код уже использован или заменён новым | — |
| `OTP_ATTEMPTS_EXCEEDED` | 429 | 5 неверных попыток — нужен новый код | — |
| `OTP_RESEND_COOLDOWN` | 429 | новый код раньше чем через 32 с | `retry_after_seconds` (+ заголовок `Retry-After`) |
| `EMAIL_DELIVERY_FAILED` | 503 | Resend не принял письмо | — |
| `EMAIL_ALREADY_IN_USE` | 409 | адрес принадлежит другому аккаунту | — |
| `INVALID_ID_TOKEN` | 401 | Google/Apple токен не прошёл проверку (это **не** истёкшая сессия: refresh не нужен) | — |
| `AUTH_PROVIDER_UNAVAILABLE` | 503 | провайдер входа не настроен, недоступен или не принял запрос на отправку | — |

## Аутентификация

На iOS доступны Apple, Google, почта и WhatsApp. На Android доступны Google,
почта и WhatsApp. Клиенты показывают WhatsApp при `features.whatsapp_otp: true`.
Демо-режим разрешён только при `APP_ENV=development` или `test`.
Каждый успешный вход отвечает
одной и той же сессией: `access_token`, `refresh_token`, `expires_in`,
`device_id`, `is_new_user`, `user` (с `auth_providers`), `profile`,
`subscription`, `usage`, `legal_consent`.

`device` во всех запросах входа:
```json
{ "device_id": "", "platform": "ios", "app_version": "1.2.0",
  "os_version": "18.2", "locale": "kk", "timezone": "Asia/Almaty" }
```
`device_id` можно не присылать — сервер вернёт сгенерированный, его нужно
сохранить и присылать дальше. Если присланный `device_id` принадлежит другому
аккаунту, его запись не меняется: сервер заводит устройство под новым id и
возвращает его в `device_id`.

### POST /api/v1/auth/email/otp/request
```json
{ "email": "Aigerim@Mail.kz", "locale": "kk" }
```
→ `{ "masked_email": "a***m@mail.kz", "expires_in": 300, "resend_after": 32, "code_length": 4 }`

- Адрес нормализуется одной функцией (`auth.NormalizeEmail`: trim, lower-case,
  RFC 5322 без display name, ≤ 254 символов).
- Код — ровно 4 цифры из `crypto/rand` (ведущие нули сохраняются), в БД только
  HMAC-SHA256; живёт 5 минут (`OTP_TTL`), 5 попыток (`OTP_MAX_ATTEMPTS`).
- Новый код аннулирует предыдущий. Повторный запрос раньше `OTP_RESEND_COOLDOWN`
  (32 с) → `OTP_RESEND_COOLDOWN` с `retry_after_seconds`.
- Лимиты на адрес (в БД): `RATE_OTP_REQUEST_PER_ADDRESS_PER_HOUR` (5) и `RATE_OTP_REQUEST_PER_DAY`
  (10) кодов; недоставленные (`EMAIL_DELIVERY_FAILED`) не считаются. Мягкий лимит на IP —
  `RATE_OTP_REQUEST_PER_HOUR` (30). Адрес, на котором за 24 ч набралось `OTP_MAX_FAILED_PER_DAY`
  (10) неверных кодов, получает `429 RATE_LIMITED` с `retry_after_seconds` и на запрос, и на проверку.
- `REVIEW_LOGIN_EMAIL` (для App Review / Google Play) получает `REVIEW_LOGIN_CODE` без письма;
  ответ и все лимиты — как у любого адреса ([AUTH.md](AUTH.md#вход-для-проверки-app-review--google-play)).
- Ответ одинаков для известного и нового адреса — перечислить аккаунты нельзя.
- Письмо уходит через Resend (HTML + plain text, язык из `locale`). Если Resend
  отказал, код сразу гасится и приходит `EMAIL_DELIVERY_FAILED`; ждать 32 с не нужно.

### POST /api/v1/auth/email/otp/verify
```json
{ "email": "aigerim@mail.kz", "code": "0384", "device": { … } }
```
→ сессия. Аккаунт создаётся при первом входе. Проверка атомарна: код, введённый
одновременно с двух устройств, срабатывает ровно один раз (второе получает
`OTP_ALREADY_USED`). Ошибки: `INVALID_OTP` (+ `attempts_remaining`), `OTP_EXPIRED`,
`OTP_ALREADY_USED`, `OTP_ATTEMPTS_EXCEEDED`, `RATE_LIMITED` (IP: `RATE_OTP_VERIFY_PER_HOUR`, 60;
адрес: `OTP_MAX_FAILED_PER_DAY` неверных кодов за 24 ч).

### POST /api/v1/auth/google
```json
{ "id_token": "eyJ…", "nonce": "<тот же nonce, что передан в Google>", "device": { … } }
```
Сервер проверяет подпись по JWKS Google (`RS256`, кэш по `Cache-Control`),
`iss` (`accounts.google.com`), `aud` (`GOOGLE_CLIENT_ID_IOS` или
`GOOGLE_CLIENT_ID_WEB`), `exp`/`iat`, `sub` и `nonce`. Ошибки:
`INVALID_ID_TOKEN`, `AUTH_PROVIDER_UNAVAILABLE`, `EMAIL_ALREADY_IN_USE`, `ACCOUNT_DISABLED`.

### POST /api/v1/auth/apple
```json
{ "identity_token": "eyJ…", "nonce": "<сырой nonce>", "full_name": "Aigerim S.", "device": { … } }
```
В запрос к Apple уходит `SHA256(nonce)` в hex, серверу — сырой `nonce`; сервер
сверяет хэш с claim `nonce`. `iss` = `https://appleid.apple.com`, `aud` =
`APPLE_CLIENT_ID` (bundle id). `full_name` Apple отдаёт только при первом входе —
сохраняется, только если имя в профиле пустое (если первый вход не прошёл на сервере, имени
больше не будет, пока человек не уберёт AI Reply в настройках Apple ID).

Диагностика: каждый отклонённый Google/Apple токен — ровно одно предупреждение
`identity token rejected` с `provider` и `reason`: `audience_mismatch` (+ `token_aud`,
`token_azp`, `configured_aud`), `issuer_mismatch` (+ `token_iss`, `configured_iss`),
`bad_signature` / `unknown_key_id` (+ `kid`), `expired` / `not_yet_valid` (+ `seconds`),
`nonce_mismatch` (+ `nonce_form`: `absent`, `sent_value` — в токене ровно то, что пришло на
сервер, т. е. клиент не захэшировал nonce для Apple или прислал хэш вместо сырого значения,
`hashed` — Google получил хэш, `uppercase_hash`, `different`), `missing_nonce`,
`missing_email` (+ `email_in_token`), `malformed`. Это публичные идентификаторы: ни токена,
ни `sub`, ни почты, ни nonce в журнале нет. Ответ клиенту прежний — `401 INVALID_ID_TOKEN`.
При старте сервер пишет `sign-in client ids` (списки Google и Apple) и предупреждает, если
`APPLE_CLIENT_ID` не похож на bundle id.

### Как связываются аккаунты

- Ключ личности — `(provider, provider_subject)` в `auth_identities`,
  `UNIQUE(provider, subject)`: повторный вход с тем же Google/Apple `sub`
  всегда попадает в тот же аккаунт, даже если почта у провайдера изменилась.
- Новый `sub` привязывается к существующему аккаунту по почте **только** если
  провайдер является источником истины для этого адреса: Google — `@gmail.com`
  или корпоративный домен с claim `hd`; Apple — `@icloud.com`, `@me.com`,
  `@mac.com` и private relay. Почта при этом должна быть подтверждена провайдером
  (`email_verified`).
- Иначе, если адрес уже занят другим аккаунтом, — `EMAIL_ALREADY_IN_USE`:
  пользователь входит по коду на эту почту и больше ничего не теряет.
- Без подтверждённой почты новый аккаунт не создаётся (`INVALID_ID_TOKEN`).

### POST /api/v1/auth/request-otp · POST /api/v1/auth/verify-otp

Для входа по номеру через WhatsApp `request-otp` принимает
`{ "identifier": "+77011234567", "locale": "ru" }` и возвращает `kind: "phone"`,
`masked_identifier`, `channel: "whatsapp"`, `expires_in`, `resend_after` и
`demo_mode`. Сервер нормализует номер в E.164 и отправляет четырёхзначный код
через GREEN-API. `verify-otp` принимает `identifier`, `code` (строка с четырьмя
цифрами, например `"0384"`) и `device`, возвращает сессию. Действуют TTL, лимиты
отправки и попыток, а также одноразовое погашение кода. Новый код на тот же
номер — не раньше чем через 60 с (`resend_after: 60`); при слишком раннем
повторном запросе с любого устройства и IP сервер возвращает `429 OTP_RESEND_COOLDOWN`,
`Retry-After` и `details.retry_after_seconds` с оставшимися секундами.
Успешный ответ означает, что GREEN-API принял сообщение в очередь. Если
провайдер отключён или отправку не принял, сервер возвращает `503 AUTH_PROVIDER_UNAVAILABLE`.

Для совместимости с установленными сборками `identifier` также может быть
адресом почты. Такой запрос обрабатывается тем же способом, что `/auth/email/otp/*`.

### POST /api/v1/auth/refresh
`{ "refresh_token": "…" }` → новая пара. Старый refresh сразу отзывается;
повторное использование отзывает всю цепочку сессии (признак кражи токена).

### POST /api/v1/auth/logout
`{ "refresh_token": "…" }` → `{ "ok": true }` (идемпотентно).
Закрывается вся цепочка сессии (`revoked_reason = logout`): выход со старым, уже
ротированным refresh-токеном закрывает и его новейший токен. Другие устройства аккаунта
не затрагиваются.
С заголовком `X-Installation-ID: <id установки>` установка сразу отвязывается от
аккаунта — даже если refresh-токен уже истёк: push этого аккаунта на телефон больше
не приходят. Это единственный запрос, где клиент шлёт этот заголовок.

## Профиль и лимиты

| Метод | Путь | Описание |
|---|---|---|
| GET | `/api/v1/me` | профиль + тариф + квота одним запросом |
| PATCH | `/api/v1/me` | частичное обновление профиля (все поля опциональны; `POST` — то же для Android) |
| GET | `/api/v1/me/usage` | `daily_limit`, `used_today`, `remaining_today`, `resets_at`, баланс (см. «Баланс ответов») |
| GET | `/api/v1/me/credits` | баланс сверх тарифа и последние 50 записей журнала (`features.credits`) |
| GET | `/api/v1/me/subscription` | текущий тариф и статус |
| GET | `/api/v1/me/devices` | список устройств |
| POST | `/api/v1/devices` | регистрация устройства (для старых сборок; push — через `/installations`) |
| DELETE | `/api/v1/devices/{id}` | отозвать устройство |
| GET | `/api/v1/plans` | видимые тарифы (публично); у каждого `purchasable` |
| GET | `/api/v1/config` | лимиты, языки, режимы, `features.*`, `legal.*` (публично, см. ниже) |
| POST | `/api/v1/me/consents` | согласие на текущие версии условий и политики |
| DELETE | `/api/v1/me/consents` | отзыв согласия на AI-обработку → `{ "ok": true }` |
| DELETE | `/api/v1/me` | удаление аккаунта (`POST /api/v1/me/delete` — то же самое) |
| POST | `/api/v1/me/email/otp/request` | код на почту, которую нужно добавить к аккаунту (для старых аккаунтов «только телефон») |
| POST | `/api/v1/me/email/otp/verify` | `{ "email", "code" }` → почта привязана, ответ как у `GET /me`; `CONFLICT`, если почта у аккаунта уже есть; `EMAIL_ALREADY_IN_USE`, если адрес занят |
| POST | `/api/v1/me/phone/otp/request` | `{ "phone", "locale" }` → такой же код WhatsApp и время ожидания, как при входе по номеру |
| POST | `/api/v1/me/phone/otp/verify` | `{ "phone", "code" }` → обновлённый `GET /me` с `user.verified_phone` |

Чтобы добавить WhatsApp к существующему аккаунту, сначала войдите в него
прежним способом. Клиент показывает привязку при `features.whatsapp_link=true`.
Код действует для привязки к текущему аккаунту. После подтверждения входы
по номеру и по прежнему способу ведут к одному аккаунту с теми же подпиской,
историей и лимитами. Номер другого аккаунта даёт `409 IDENTITY_ALREADY_LINKED`
только после проверки кода. При наличии другого номера в текущем аккаунте
сервер возвращает `409 CONFLICT`. Для подтверждённого номера `user.verified_phone`
содержит номер в E.164 и присутствует в ответах входа и `GET /me`.

### GET /api/v1/config

```json
{ "features": { "email_otp": true, "whatsapp_otp": true, "whatsapp_link": true, "google_sign_in": true, "apple_sign_in": true, "compose": true,
                "reply_preferences": true, "sender_profile": true, "instruction_polish": true,
                "voice_transcription": true,
                "product_events": true, "installations": true, "push_notifications": true, "notification_inbox": true,
                "preferred_language": true, "purchases": false, "ai_reports": true, "account_deletion": true,
                "welcome_bonus": true, "credits": true, "idempotent_generation": true,
                "permission_diagnostics": true, "push_reminders": false, "support_chat": true,
                "iap_ios": false, "iap_android": false },
  "payment_mode": "off",
  "legal": { "terms_version": "2026-10-08", "privacy_version": "2026-10-08",
             "terms_url": "https://ai-reply.kz/offer", "privacy_url": "https://ai-reply.kz/privacy",
             "contact_email": "", "support_url": "https://ai-reply.kz/support",
             "account_deletion_url": "https://ai-reply.kz/account/delete", "ai_provider": "OpenAI" },
  "…": "…" }
```

- `features.whatsapp_otp` — показывать вход по номеру через WhatsApp.
- `features.purchases` — купить тариф можно прямо сейчас (переключатель в админке +
  проверенная интеграция оплаты). Релизные сборки кнопку покупки не показывают вовсе
  (StoreKit / Play Billing пока нет); debug-сборки — только у тарифа с `purchasable: true`.
- `features.voice_transcription` — голосовой ввод клавиатуры (`POST /api/v1/ai/transcribe`):
  `true`, когда задан `OPENAI_API_KEY` и `TRANSCRIBE_ENABLED` не `false`. При `false` клавиатура
  не показывает микрофон (эндпоинт отвечает `404 NOT_FOUND`).
- `features.ai_reports` — показывать кнопку «Пожаловаться» (`POST /api/v1/ai/reports`).
- `features.account_deletion` — показывать «Удалить аккаунт».
- `features.welcome_bonus` — новые аккаунты получают бесплатные ответы (настройка админки
  `welcome_bonus_units` больше 0).
- `features.credits` — в `usage` есть `welcome`, `credits`, `pass`, `remaining_total`, `bucket`,
  работает `GET /api/v1/me/credits`, в лимитных ошибках — `welcome_remaining`,
  `credits_remaining`, `pass_active`, `can_buy`.
- `features.idempotent_generation` — `/ai/reply` и `/ai/compose` принимают заголовок
  `Idempotency-Key` (см. ниже).
- `features.permission_diagnostics` — приложение может слать
  `PUT /api/v1/installations/{installation_id}/diagnostics`.
- `features.push_reminders` — админ включил напоминания (`reminders.enabled`).
- `features.support_chat` — чат с поддержкой (`/api/v1/support/*`, см. «Чат поддержки»).
- `features.iap_ios`, `features.iap_android` — на этой платформе можно купить пакет ответов
  или пропуск: магазин подключён на сервере, администратор включил продажи и создал хотя бы
  один активный товар с Product ID этого магазина (см. «Покупки в приложении»). Пока флаг
  `false`, приложение не показывает покупки вовсе.
- `payment_mode` — строка `off | demo | live` (по умолчанию `off`).
- `legal.contact_email` — `CONTACT_EMAIL`, пустая строка, если не задан (тогда приложение
  ведёт на `support_url`). `legal.ai_provider` — кому уходят тексты (экран согласия).

### Согласие на условия и AI-обработку

Версии условий и политики — `2026-10-08`. `POST /api/v1/ai/reply`, `/ai/compose`,
`/ai/polish` и `/ai/transcribe` отвечают `403 CONSENT_REQUIRED`, если у аккаунта нет действующей записи
`legal_consents` ровно для текущих `terms_version` **и** `privacy_version` (не давал,
принимал прошлую версию или отозвал). Проверка — до квоты и провайдера: ничего не
резервируется и в OpenAI не уходит.

- `POST /api/v1/me/consents` — `{ "terms_version", "privacy_version", "locale", "platform", "app_version" }`
  (только текущие версии, иначе `400`). Повтор не меняет `accepted_at`; после отзыва
  запись восстанавливается с новым `accepted_at`.
- `DELETE /api/v1/me/consents` → `{ "ok": true }` (идемпотентно). Запись остаётся с
  `withdrawn_at` (миграция `0014`), `GET /me` возвращает `legal_consent: null`,
  AI-запросы — `CONSENT_REQUIRED`, пока приложение снова не отправит `POST`. Аккаунт не трогается.
- Жалобы (`/ai/reports`) согласия не требуют — в OpenAI они не уходят.

### Удаление аккаунта

`DELETE /api/v1/me` или `POST /api/v1/me/delete` (для клиентов, которые не умеют
отправлять тело с DELETE). Токен обязателен. Тело необязательно:

```json
{ "apple_authorization_code": "<свежий authorization code от Sign in with Apple>" }
```
→ `{ "deleted": true, "apple_token_revoked": true }`

- Всё удаляется сразу, одной транзакцией: коды входа (`otp_codes` по почте и телефону
  аккаунта), затем строка `users` и каскадом профиль, способы входа, устройства,
  refresh-токены, подписки, счётчики, `ai_usage_events`, платежи, согласия, события
  приложения, настройки и уведомления, жалобы. Установки приложения отвязываются
  (`user_id = NULL`), их push-токен стирается, недоставленные push отменяются.
  Из получателей кампаний (`audience.user_ids`, `audience.emails`) убираются id аккаунта
  и все его адреса (в том числе от Google/Apple); вместо них растёт счётчик
  `audience.redacted_people`, поэтому кампания, где был только этот человек, никому не уходит.
- Сразу после этого любой access- и refresh-токен аккаунта отвечает `401`.
- Отзыв Apple: если в теле есть код, у аккаунта есть вход через Apple и на сервере
  заданы `APPLE_TEAM_ID`, `APPLE_KEY_ID`, `APPLE_PRIVATE_KEY` (+ `APPLE_CLIENT_ID`),
  сервер подписывает ES256 `client_secret`, меняет код на refresh token
  (`https://appleid.apple.com/auth/token`) и отзывает его (`/auth/revoke`). Ошибка Apple
  не мешает удалению: `apple_token_revoked: false` и предупреждение в логе (без кода и токенов).
- Неизвестное поле в теле — `400`. В логе одна строка `account deleted` с id аккаунта,
  без почты.

Без приложения (страница `/account/delete`, `/delete-account` → редирект):

- `POST /api/v1/account/delete/request` `{ "email", "locale" }` → всегда `200 { "ok": true }`
  (перечислить аккаунты нельзя). Письмо с кодом уходит, только если аккаунт с этой почтой есть:
  та же машина e-mail OTP с отдельным `purpose = "delete"`, те же лимиты и пауза
  `OTP_RESEND_COOLDOWN`; письмо говорит, что это код удаления. Для адреса без аккаунта
  выдаётся такой же код, только без письма (`channel = 'none'`), — пауза, лимиты,
  `attempts_remaining`, `OTP_ATTEMPTS_EXCEEDED` и блокировка за неверные коды для него те же,
  и пауза запроса кода входа тоже. Некорректный адрес — `400 INVALID_EMAIL`.
- `POST /api/v1/account/delete/confirm` `{ "email", "code" }` → `200 { "deleted": true }`;
  ошибки как у входа: `INVALID_OTP` (+ `attempts_remaining`), `OTP_EXPIRED`, `OTP_ALREADY_USED`,
  `OTP_ATTEMPTS_EXCEEDED`. Код входа здесь не подходит, код удаления не подходит для входа.

### Профиль: род отправителя и версия онбординга

`profile` (в `GET /me`, в ответе входа и в `/me/email/otp/verify`) содержит, кроме
прежних полей, `grammatical_gender` (`male` | `female` | `unspecified`) и
`onboarding_version` (целое). Клиенты декодируют оба поля как необязательные.

`PATCH /api/v1/me` (и `POST` для Android) принимает их же — только когда сервер
объявил `features.sender_profile = true` (тело читается с `DisallowUnknownFields`,
старый сервер ответит 400):

```json
{ "grammatical_gender": "female", "onboarding_version": 2 }
```

- `grammatical_gender` — только `male`, `female`, `unspecified`; иное → `400 INVALID_REQUEST`.
  Нужен только для русской грамматики («рад/рада», «сделал/сделала»): никогда не
  угадывается по имени, почте или аккаунту, не пишется в логи, события и admin JSON.
  По умолчанию у всех `unspecified` (миграция `0009`) — ответы нейтральны.
- `onboarding_version` — `0…1000`, хранится максимум из старого и нового: устройство
  со старой версией не откатит значение. Вне диапазона → `400`. Миграция `0009`
  ставит `1` тем, у кого `onboarding_completed = true`.
- Тело без новых полей (старые клиенты) их не меняет.

### Язык уведомлений: `preferred_language`

`user.preferred_language` в `GET /me` и в ответе входа: `kk` | `ru` | `en` | `uz` | `""`
(пусто — пользователь не выбирал). `PATCH /api/v1/me` (и `POST`) принимает поле, только
когда сервер объявил `features.preferred_language = true`:

```json
{ "preferred_language": "ru" }
```

- Код нормализуется: регистр и регион отбрасываются (`ru-KZ` → `ru`); всё, кроме четырёх
  языков (и пустая строка), → `400 INVALID_REQUEST` с `details.field = "preferred_language"`.
- Пишется только этим запросом: вход обновляет `users.locale`, но не выбор пользователя.
- Клиент шлёт значение, когда человек сам сменил язык приложения («Системный» — фактический
  язык), и один раз после входа, если на сервере пусто. Иначе не трогает (устройства не спорят).
- Язык push и писем решает сервер: `preferred_language` → язык последнего устройства
  аккаунта (`locale` установки) → `users.locale` → `en`.

### Баланс ответов

`usage` (в `/me`, `/me/usage`, ответах входа и обновления сессии, ответах `/ai/reply` и
`/ai/compose`) сохраняет все прежние поля с прежним смыслом — `remaining_today`,
`used_today` и `used_month` относятся только к тарифу — и добавляет:

```json
"welcome": { "total": 50, "remaining": 35 },
"credits": 0,
"pass": { "expires_at": "2026-10-21T15:00:00+05:00", "remaining": 40 },
"remaining_total": 42,
"bucket": "welcome"
```

- `welcome` — бесплатные ответы нового аккаунта; поля нет, если их у аккаунта не было
  (старые аккаунты, install-токены, симулятор). Отозванные администратором показываются с
  `remaining: 0`.
- `credits` — остаток начислений администратора и купленных пакетов.
- С миграции `0036` сюда также входят бессрочные ежедневные начисления **Apple Base**.
  Для подписки Base из App Store `daily_limit = 0`, `remaining_today = 0`,
  `daily_credit_grant = 40` во время оплаченного периода, `credits_never_expire = true`.
  `purchased_credits` и `remaining_total` включают накопленный остаток; он доступен
  после окончания подписки с любого устройства аккаунта. После окончания периода
  `daily_credit_grant` отсутствует/равен нулю. В `/iap/products?platform=ios` товар Base
  сохраняет `daily_limit = 40` и добавляет `credits_never_expire = true`.
  Эти поля также приходят в успешных ответах `/ai/reply` и `/ai/compose`.
  Ручные и банковские Base-подписки сохраняют прежний дневной лимит.
  Границы начислений — календарные дни часового пояса сервера; восстановление,
  повтор транзакции и продление в тот же день не создают второй дневной пакет.
  Детали миграции и восстановления истории: `APPLE_BASE_ROLLOVER.md`.
- **Base из Google Play** начисляется так же, как Base Monthly из App Store: каждый оплаченный
  заказ добавляет один постоянный пакет на `monthly_message_limit` ответов. В usage
  `daily_limit = 0`, `monthly_limit = 0`, `credits_never_expire = true`, как только на аккаунте
  есть такой пакет; ответы входят в `purchased_credits`, `credits` и `remaining_total`.
  Настройка и правила: `GOOGLE_PLAY.md`.
- `pass` — действующий пропуск (`expires_at` в часовом поясе приложения); поля нет, если
  пропуска нет. Пропуск, у которого кончились ответы, остаётся до `expires_at` с `remaining: 0`.
- `remaining_total` = `remaining_today` + пропуск + бесплатные ответы + `credits`.
- `bucket` — только в ответах `/ai/reply` и `/ai/compose`: чем оплачен этот ответ —
  `daily | pass | welcome | admin | pack`.

Порядок списания: дневной лимит тарифа → действующий пропуск (раньше истекающий первым) →
бесплатные ответы → начисления администратора → пакеты (старые первыми). Всё списание —
одна транзакция с проверкой остатка в самом `UPDATE`: параллельные запросы не берут одну
единицу дважды, баланс не уходит в минус. Месячный лимит тарифа закрывает только тариф и
не мешает остальным источникам; ответы из них считаются в `usage_daily.extra_used` /
`usage_monthly.extra_used`, а не в `used`. Ошибка провайдера или ушедший клиент возвращают
единицу ровно в тот источник, из которого она взята. Резерв, который остался «в работе»
после падения процесса, через 5 минут (`max(5 мин, 4 × OPENAI_TIMEOUT)`) возвращает
фоновая задача раз в 15 минут.

`429 DAILY_LIMIT_REACHED` / `MONTHLY_LIMIT_REACHED` приходит, только когда закончилось всё;
коды прежние, в `details` добавлены `welcome_remaining`, `credits_remaining`,
`pass_active` (идёт пропуск, у которого кончились ответы) и `can_buy` (можно предложить
докупить ответы на этой платформе — то же, что `features.iap_ios` / `features.iap_android`
для платформы запроса: `platform` из тела, иначе из токена).

Если безлимит Pro аккаунта куплен для другой платформы (`PRO_STORE_PLATFORM_SCOPE_ENABLED`),
код тот же, а в `details` есть `"reason": "pro_other_platform"` и `pro_platforms` — где безлимит
работает: `ios`, `android`, `desktop` (покупка на сайте, один компьютер) или `macos`. Так же
отвечают compose, скриншот, polish и расшифровка голоса; до провайдера такой запрос не доходит.

Бесплатные ответы: один раз на аккаунт (`kind = 'account'`), созданный не раньше
`system_settings.welcome_bonus_since` (сохранённый момент начала выдачи), в количестве
`welcome_bonus_units` (по умолчанию 10 после миграции `0044`, `0` — выключено, меняется в админке и действует
на ещё не выданный бонус без изменения существующих начислений). Включение из `0` в той же записи переносит
`welcome_bonus_since` на момент включения: аккаунты, созданные, пока ответы были выключены,
не получают их и позже. Смена одного ненулевого значения на другое и выключение срез не
двигают. Выдаются при регистрации; если запись не удалась,
вход всё равно проходит, а `/me` или следующий ответ сессии выдают их позже по текущей настройке.
Миграция `0035` сохраняет срез, отключение/нестандартный размер администратора и все прежние начисления;
потраченные 10 ответов не превращаются в новый бонус 20. Подробности: [FREE_WELCOME.md](FREE_WELCOME.md).
Повторный вход,
переустановка и другая платформа второй раз не выдают. Удалённый аккаунт не хранит ничего
о человеке, поэтому новая регистрация после удаления получит бесплатные ответы снова —
известное ограничение.

`GET /api/v1/me/credits`:

```json
{ "balance": { "welcome": { "total": 50, "remaining": 35 }, "credits": 0 },
  "entries": [ { "entry": "consume", "delta": -1, "kind": "welcome", "created_at": "2026-10-20T10:00:00Z" },
               { "entry": "grant", "delta": 50, "kind": "welcome", "created_at": "2026-10-20T09:00:00Z" } ] }
```

`entries` — последние 50, новые первыми: `entry` — `grant | consume | refund | revoke`,
`kind` — `welcome | admin | pack | pass`. Ответы из тарифа в журнал не пишутся.

## Установки и push-уведомления

Схема, настройка Firebase, повторы и тестирование — [docs/notifications.md](../../docs/notifications.md).
Доставка на обе платформы идёт через FCM (iOS — FCM через APNs).

### POST /api/v1/installations

Регистрирует установку приложения — с входом (Bearer) или без. Приложения вызывают её только
после принятия условий: при запуске/возврате (если данные изменились), после входа, при новом
FCM-токене, смене языка, разрешения или внутреннего переключателя.

```json
{ "installation_id": "0b7c9a52-4f5e-4d0a-9c1e-1d2f3a4b5c6d", "platform": "ios",
  "app_version": "1.0", "app_build": "4", "os_name": "iOS", "os_version": "26.5",
  "device_model": "iPhone17,1", "manufacturer": "Apple", "locale": "kk", "timezone": "Asia/Almaty",
  "notification_permission": "authorized", "notifications_enabled": true,
  "push": { "provider": "fcm", "token": "<FCM registration token>" } }
```
→
```json
{ "installation_id": "0b7c9a52-…", "attached": true, "push_status": "active", "push_available": true,
  "notifications_enabled": true,
  "preferences": { "account": true, "subscription": true, "security": true, "system": true, "marketing": false } }
```

- `installation_id` — `[A-Za-z0-9-]{8,64}`, генерирует приложение один раз (UUID).
- `notification_permission`: `authorized | denied | not_determined | provisional | ephemeral | unknown`.
- `push` необязателен (нет токена — не присылать). `provider` — только `fcm` (или не указывать) на
  **обеих** платформах; токен — 20–1024 символа `[A-Za-z0-9_:.-]`. Неизвестные поля (в том числе
  прежний `push.environment`) → `400`.
- Аккаунт берётся **только** из access-токена: с токеном установка привязывается к аккаунту, без
  токена становится анонимной (и отвязывается от прежнего владельца телефона), недействительный
  токен → `401`, ничего не меняется.
- Токен хранится зашифрованным (AES-256-GCM) и уникален: тот же токен с другой установки
  переезжает на новую, старая получает `push_status = replaced`. Наружу — только отпечаток
  `fcm:1a2b3c4d` в админке.
- `push_status = invalid` — FCM отклонил токен. Тот же токен при повторной регистрации так и
  остаётся `invalid`: приложение должно получить новый. Исключение — `SENDER_ID_MISMATCH`
  (причиной может быть проект Firebase сервера): тот же токен снова становится `active`.
- `push_available` — сервер сейчас может отправлять push; `preferences` — только с входом.
- Лимит: `RATE_GENERIC_PER_MINUTE` на установку (по `installation_id` из тела или пути, общий с
  `/notifications/opened` и `/detach`) и мягкий ×20 на IP (операторский NAT). За reverse proxy
  нужен `TRUST_PROXY=true`.

### POST /api/v1/installations/{installation_id}/detach

Отвязать установку от аккаунта. С токеном — только свою, без токена — как анонимная
регистрация. → `{ "ok": true, "detached": true }`.

### PUT /api/v1/installations/{installation_id}/diagnostics

Что приложение последний раз видело на этом устройстве. Тот же лимит и необязательный вход,
что у других запросов установки. Только статусы и время — никогда содержимое буфера. Тело
строгое (неизвестное поле → `400`):

```json
{ "keyboard_setup_status": "verified_enabled", "keyboard_selected_status": "unsupported",
  "full_access_status": "not_verified", "clipboard_status": "unknown", "onboarding_status": "in_progress",
  "status_source": "app_check", "last_successful_paste_at": null,
  "last_keyboard_check_at": "2026-10-20T10:00:00Z" }
```
→ те же поля, как сохранены, плюс `notification_authorization_status` (из установки:
`verified_enabled` — разрешено, `observed_denied` — запрещено в системе, `not_verified` —
ещё не спрашивали, `user_reported_disabled` — выключено в приложении, `unknown`) и
`updated_at`.

- Статусы: `unknown | not_verified | verified_enabled | observed_denied |
  user_reported_disabled | unsupported`; пустой — `unknown`. Онбординг: `unknown |
  not_started | in_progress | completed | skipped`. `status_source` (обязателен): `app_check |
  keyboard_check | user_report`. Неизвестное значение → `400`, `details.field`.
- Время — RFC 3339 или `null`; приводится к интервалу [первое появление установки, сейчас +
  5 мин]. `last_successful_paste_at` хранится максимальное.
- Установка должна быть зарегистрирована (`404`) и не принадлежать другому аккаунту — без
  входа можно писать только в анонимную установку (`409 CONFLICT`, `details.field =
  installation_id`).
- Что значат статусы на iOS и Android — `docs/AI_REPLY_PRODUCT_IMPLEMENTATION_AUDIT.md` §3.4.
  Клиент шлёт отчёт при выходе на передний план, если значения изменились или прошло 24 ч,
  и только при `features.permission_diagnostics = true`.
- Подтверждённый успех навсегда закрывает напоминание того же вида. Отчёты удаляются вместе
  с установкой и при удалении аккаунта.

### GET · PUT /api/v1/me/notification-preferences

```json
{ "preferences": { "marketing": false } }
```
→ `{ "preferences": { "account": true, "subscription": true, "security": true, "system": true, "marketing": false },
     "optional": ["account", "subscription", "system", "marketing"] }`

Пустой объект, неизвестная категория или `security: false` → `400` с `details.field`.
Выключенная категория выключает push и письма этой категории. Исключение — письмо
`subscription_activated`: оно подтверждает покупку или выдачу тарифа и уходит всегда.

`marketing` — только с явного согласия: пока человек сам не включил категорию
(`PUT … { "marketing": true }`), `GET` возвращает `marketing: false`, маркетинговые
кампании и уведомления этого аккаунта не достигают (в предпросмотре аудитории он не
считается). Остальные категории без сохранённого выбора включены.

### История уведомлений iOS и Android

Все запросы к `/me/notifications` требуют Bearer текущего аккаунта. Признак
поддержки в `GET /api/v1/config` — `features.notification_inbox: true`.
Старый сервер может вернуть 404. Кэш принадлежит паре (окружение, аккаунт)
и очищается при выходе. Смена аккаунта отменяет отложенные переходы.

#### GET /api/v1/me/notifications?limit=20&cursor=…

В первом запросе опустите `cursor`. Передавайте полученный непрозрачный
`next_cursor` без изменений как значение query-параметра, пока он не станет
`null`. `limit` от 1 до 100, по умолчанию 20. Неверный курсор или лимит → 400.
Новые записи идут первыми, при совпадении времени порядок однозначен.
Вставки в начало между страницами не сдвигают следующую страницу.
`unread_count` охватывает всю доступную историю, включая незагруженные страницы.

```json
{
  "items": [
    {
      "id": "n1",
      "title": "Что нового в Reply AI",
      "body": "Посмотри, как настроить клавиатуру.",
      "category": "marketing",
      "type": "campaign",
      "link": "https://ai-reply.kz/app",
      "button": "details",
      "created_at": "2026-12-26T09:00:00Z",
      "read_at": null
    }
  ],
  "next_cursor": null,
  "unread_count": 1
}
```

Время UTC RFC 3339, возможны доли секунды. `read_at: null` означает
непрочитанное сообщение, `link: null` — открыть само сообщение. Строковый
`id` совпадает с `data.nid` нового push для аккаунта на всех его устройствах.
Повторы доставки сохраняют этот ID, каждый ежедневный выпуск получает свой.
Снимок текста фиксируется до обращения к FCM у подходящего получателя.
Ошибка провайдера не удаляет сообщение. В ленте нет черновиков, будущих
выпусков, исключённых получателей, писем без push и технических данных.

#### GET /api/v1/me/notifications/{id}

Возвращает один объект той же формы, что элемент `items`, без обёртки.
Подходит для перехода из push после восстановления сессии. Оба GET
оставляют состояние чтения без изменений. Для чужого или недоступного
сообщения GET и POST возвращают 404 без данных владельца.

#### POST /api/v1/me/notifications/{id}/read

Отметить одно сообщение прочитанным. Тело не требуется.

#### POST /api/v1/me/notifications/read-all

```json
{ "through_id": "n1" }
```

Передайте ID **самого нового** сообщения, показанного на момент нажатия.
Сервер отмечает его и более старые записи, в том числе за пределами страницы.
Появившиеся позже записи остаются непрочитанными даже в ту же миллисекунду.
Пустая граница → 400. Оба POST идемпотентны, сохраняют первую отметку и
возвращают фактический остаток, например `{"unread_count": 0}`.
Чтение синхронизируется по аккаунту. Только нажатие на системное уведомление
дополнительно вызывает отдельный `/notifications/opened` с `did` конкретной
доставки. Переход из истории этот запрос не вызывает.

### POST /api/v1/notifications/opened

`{ "installation_id": "…", "delivery_id": "<did из push>" }` → `{ "ok": true, "recorded": true }`.
Вход не обязателен. `opened_at` ставится, только если доставка ушла именно на эту установку;
клиент вызывает это при нажатии на push с `did` и не повторяет при ошибке.

### Что приходит на устройство

`notification` — `title`, `body` (уже на языке получателя). `data` — плоские строки:
`nid` (уведомление), `did` (доставка), `type`, `category`, `link` (всегда есть, `""` — без
ссылки) и данные кампании. Android: `priority HIGH|NORMAL`, канал `important|general`,
`tag = nid`. iOS (блок `apns` того же сообщения FCM): `apns-push-type: alert`,
`apns-priority 10|5`, `apns-collapse-id = nid`, `aps.sound = default`, `aps.thread-id = category`.

- Категории: `account`, `subscription`, `security` (не отключается), `system`, `marketing`.
  Важные — `account`, `subscription`, `security`.
- Дополнительные поля `conversation_id` для ответа оператора и
  `marketing_image` для баннера сохраняются. Без картинки показывается текст.

#### Кнопка в push и истории

Поле `button` необязательно. Один код в `data.button` и в объекте истории.
Текст локализует клиент. И кнопка, и нажатие на уведомление открывают
один проверенный `link`. Кнопка не содержит второго адреса. При отсутствии
или неизвестном коде сохраняется обычная обработка уведомления.

| Код | Подпись (ru) | Назначение |
|---|---|---|
| `open` | Открыть | Любая разрешённая ссылка |
| `details` | Подробнее | Любая разрешённая ссылка |
| `pro` | Посмотреть Pro | Только `aireply://purchase` |
| `subscribe` | Оформить Pro | Только `aireply://purchase` |
| `rules` | Условия акции | Только страница `/giveaway` своего окружения |

В iOS 1.3.8 (57) для раскрытого уведомления `aps.category` содержит
`REPLY_AI_` и код в верхнем регистре, например `REPLY_AI_SUBSCRIBE`.
`aps.thread-id` и `data.category` сохраняют категорию сообщения.
На Android код доступен обработчику FCM. Отрисовка действия на конкретной
версии Android требует поддержки в клиенте. Обе кнопки Pro открывают
магазин в приложении. Покупку пользователь подтверждает отдельно.

#### Ссылки в push и истории

Открывать только после нажатия и повторной проверки в клиенте, максимум 512
символов. Ссылка без назначения в push — пустая строка, в истории — `null`.

- `aireply://<экран>` без аргументов. Экраны — `home`, `subscription`,
  `settings`, `notifications` (настройки уведомлений), `inbox` (история),
  `templates`, `profile`, `keyboard`, `compose`, `onboarding`, `permissions`,
  `paste_help`, `support`, `purchase` (встроенная покупка).
- Только `https://ai-reply.kz`, без поддоменов, логина, пароля, порта и фрагмента.
  Разрешены точные пути `/app`, `/offer`, `/terms`, `/privacy`, `/support`,
  `/account/delete`, `/giveaway`. На sandbox к пути добавляется префикс
  `/sandbox`, например `https://ai-reply.kz/sandbox/app?lang=kk`.
  Единственный необязательный параметр — `?lang=ru`, `?lang=kk`, `?lang=en`
  или `?lang=uz`. Кодированные варианты, параметры перенаправления и
  страницы оплаты исключены. Настройка `PUSH_LINK_HOSTS` может сузить список.
- `https://ai-reply.kz/giveaway` доступна только для опубликованной акции
  при действующем согласии и на маркетинг, и на уведомления об акции.
  Участие в акции само по себе разрешения на push не даёт.

### Автоматические уведомления

| `type` | Когда | Канал |
|---|---|---|
| `subscription_activated` | оплата подтверждена; админ выдал платный тариф | push + письмо |
| `subscription_expiring` | платный тариф закончится в ближайшие 72 ч (проверка каждые 15 мин) | push |
| `subscription_expired` | закончился за последние 24 ч, другого платного тарифа нет | push |
| `quota_low` | после ответа осталось `0 < остаток ≤ max(1, ⌈лимит × PUSH_QUOTA_LOW_PERCENT / 100⌉)` (7 → 1, 30 → 3, 50 → 5) | push |
| `quota_exhausted` | после ответа остаток 0 или запрос упёрся в лимит | push |
| `onboarding_incomplete` · `keyboard_setup_incomplete` · `clipboard_help` | напоминание по свежему (≤ 14 дней) отчёту диагностики, если админ включил напоминания; категория `system`, ключ `<type>:<номер попытки>` | push |
| `account_info` | только из админки («Отправить напоминание») | push |

Пока остались пропуск, бесплатные ответы или кредиты, квотные уведомления не отправляются:
`quota_exhausted` придёт, когда закончится всё. Фильтр аудитории `quota` в кампаниях тоже
считает общий остаток (тариф + пропуск + бесплатные ответы + кредиты).

Каждое событие создаёт не больше одного уведомления — ключ уникален в БД
(`notifications.dedupe_key = user:<uid>:<ключ>`):

| Ключ | Значит |
|---|---|
| `subscription_activated:payment:<payment_id>` · `subscription_activated:sub:<subscription_id>` | одно на платёж / на выдачу админом |
| `subscription_expiring:<subscription_id>:<expires_ms>` · `subscription_expired:<…>` | одно на срок (продлили — новый срок, новое напоминание) |
| `quota_low:day:<YYYY-MM-DD>` · `quota_exhausted:day:<YYYY-MM-DD>` | одно в день; `…:month:<YYYY-MM>` — в месяц |

Категория у всех — `subscription`, ссылка — `aireply://subscription`; квотные уведомления
на бесплатном тарифе ведут на `aireply://home` (покупать нечего). «Тариф подключён» за
демо-оплату уходит только при `PAYMENT_DEMO_CHECKOUT` вне production. Раз в 15 минут
сервер сверяет платные тарифы, выданные оплатой или админом за последние 24 ч: если
уведомление с их ключом не записалось, оно создаётся (один раз). Повторная выдача
админом того же действующего тарифа только переносит срок — без нового уведомления. Бесплатный тариф,
системная выдача при регистрации, аккаунт симулятора и старые install-токены уведомлений не
получают. Месячные — только при `monthly_message_limit > 0`; дата и месяц — в часовом поясе
приложения (`DEFAULT_TIMEZONE`). Сбой уведомления никогда не ломает оплату, выдачу тарифа или
ответ AI — он только пишется в журнал. Без настроенного push событие всё равно записывается
(`skipped`, `push_disabled` / `no_devices` / `no_reachable_device` — установки есть, но
доставить нельзя), письмо уходит, если настроен Resend. Push, пролежавший в очереди дольше
своего срока (квота — до конца дня/месяца, напоминание — 12 ч, остальное — 24 ч), не
отправляется (`skipped expired`). Напоминания о сроке тарифа и из обхода ждут конца тихих
часов получателя.

## Генерация ответа

### POST /api/v1/ai/reply
```json
{
  "source_text": "Здравствуйте! Сколько стоит доставка?",
  "instruction": "Ответь вежливо, скажи что уточню",
  "language": "ru",
  "template_id": "client",
  "template": { "name": "Клиент", "relationship": "client", "tone": "professional",
                "instructions": "", "reply_length": "short", "emoji_policy": "minimal",
                "working_hours_behaviour": "mention_when_relevant" },
  "business_context": { "enabled": true, "is_within_working_hours": false,
                        "current_local_time": "22:40", "next_working_period": "завтра 10:00" },
  "input_language": "ru",
  "profile": { "grammatical_gender": "female" },
  "platform": "ios", "app_version": "1.2.0"
}
```
→
```json
{ "reply": "…", "detected_language": "ru",
  "usage": { "daily_limit": 7, "used_today": 1, "remaining_today": 6,
             "monthly_limit": 0, "used_month": 1,
             "resets_at": "2026-03-11T19:00:00Z", "timezone": "Asia/Almaty",
             "welcome": { "total": 50, "remaining": 50 }, "credits": 0,
             "remaining_total": 56, "bucket": "daily" } }
```

Порядок на сервере: аутентификация → согласие (`CONSENT_REQUIRED`) → валидация
размера → тариф и баланс (атомарный резерв в одном из источников, см. «Баланс ответов») →
промпт → провайдер → учёт токенов → ответ.

Заголовок `Idempotency-Key` (`^[A-Za-z0-9-]{8,64}$`, `features.idempotent_generation`;
у `/ai/compose` — то же самое). Приложение создаёт один ключ на действие пользователя
(Reply, «Создать», «Другой вариант») и повторяет его только при автоматическом повторе того
же действия:

- тот же ключ после успеха — второго списания нет; в течение 10 минут сервер генерирует
  ещё раз бесплатно (`usage.bucket` — источник первой оплаты), следующий повтор —
  `409 CONFLICT`, `details { field: "idempotency_key", reason: "used" }`; так же и через 10 минут
  или с тем же ключом на другом эндпоинте;
- тот же ключ, пока первый запрос выполняется, — `409`, `reason: "in_progress"`;
- неудачная генерация возвращается, и ключ можно использовать снова (одно списание);
- текст ответа для повторов не хранится — повтор генерирует заново;
- неверный формат — `400 INVALID_REQUEST`, `details { field: "idempotency_key", reason: "format" }`;
- без заголовка всё как раньше: каждый запрос оплачивается.
При ошибке провайдера резерв возвращается, счётчик не растёт — и тогда, когда клиент
ушёл, не дождавшись ответа (клавиатуру закрыли): возврат квоты, токены и событие
пишутся в отдельном контексте с коротким таймаутом.

`usage.monthly_limit` (0 — без месячного лимита) и `used_month` — как в `GET /me/usage`.
При месячном лимите `remaining_today` не больше того, что осталось на месяц. В
`429 DAILY_LIMIT_REACHED` / `MONTHLY_LIMIT_REACHED` `details` — `daily_limit`, `used_today`,
`resets_at`, `welcome_remaining`, `credits_remaining`, `pass_active`, `can_buy` и, если у
тарифа есть месячный лимит, `monthly_limit` и `used_month`.

Профиль берётся с сервера; блок `profile` в запросе допускается для клиентов,
которые держат его локально, и имеет приоритет.

`template_id` — id шаблона: у встроенных он равен `template.relationship`
(`friend` — «Друг», `client` — «Клиент», `work` — «Коллега», `business` —
«Партнёр»), у своих шаблонов — UUID с `relationship: "custom"`. Эти значения не
меняются никогда. Сервер дополнительно принимает `colleague` (= `work`) и
`partner` (= `business`); неизвестное значение получает стиль своего шаблона.
Регистр задаёт сервер: клиенту и партнёру — всегда «Вы» / «Сіз», даже если они
пишут на «ты»; другу — всегда «ты» / «сен»; коллеге — как пишет он сам, а если по
сообщению не понять — «Вы» / «Сіз». Язык ответа от этого не меняется.
Подробно — [AI_QUALITY.md](AI_QUALITY.md#кому-отвечаем).

Поля под `features.sender_profile` (без флага клиент их не шлёт):

- `input_language` — раскладка клавиатуры в момент нажатия Reply (`kk` | `ru` | `en`).
- `profile.grammatical_gender` — `male` | `female` | `unspecified`; приоритет:
  значение из запроса → сохранённое в профиле → `unspecified`.
- Неизвестные значения этих полей игнорируются (не 400). Неизвестные **ключи** —
  по-прежнему `400 INVALID_REQUEST`.

Язык ответа решает **входящее сообщение**: скопировали сообщение на казахском —
ответ на казахском, даже если телефон, приложение, раскладка и инструкция (или
быстрая кнопка вроде «Ответь согласием.») на русском. Порядок:
`profile.reply_language` (постоянный выбор) → уверенно определённый язык входящего
сообщения → `input_language` → `language` (интерфейс). Последние два решают только
когда язык сообщения не ясен (эмодзи, числа, «ok»). Язык самой `instruction` не
влияет; другой язык даёт только явная просьба в ней («ответь на русском»,
«қазақша жаз», "in English") — такой ответ не исправляется на язык сообщения.
Казахский узнаётся и без казахских букв («Калайсын?», «Кайдасын?») и латиницей
(«Salem! Qalaisyn?»), а сообщение, где казахские слова смешаны с русскими,
считается казахским. Сокращённые просьбы («на англ», «на каз», "in eng",
"qazaqsha") — тоже просьбы. Когда язык сообщения нельзя определить уверенно
(русский латиницей, смешанное, эмодзи), сервер его не угадывает: модель отвечает
на языке сообщения, язык ответа не проверяется. Подробно —
[AI_QUALITY.md](AI_QUALITY.md#язык-ответа).

После ответа модели сервер чистит текст (кавычки, «Ответ:», «Вот вариант ответа:»,
markdown, приписка модели «Примечание: …» о самом ответе) и проверяет: род отправителя в русском, язык,
остатки служебного текста. Если проверка нашла проблему, делается **одна**
исправляющая попытка; её результат принимается только если проходит ту же
проверку. Квота списывается один раз, токены обеих попыток учитываются. Ответ
клиенту не меняется: `reply`, `detected_language`, `usage`.

### POST /api/v1/ai/compose

Второй режим клавиатуры — «Создать»: пользователь описывает, что нужно написать,
и получает готовое сообщение. Это не ответ: `source_text` нет, буфер обмена не
участвует, промпт свой (без блока `incoming_message` и правил ответа).

```json
{
  "instruction": "Поздравь директора Сакена Бакпакбековича с 55-летием. Тепло, добавь эмодзи.",
  "language": "ru",
  "regenerate": false,
  "platform": "ios", "app_version": "1.3.0"
}
```
→
```json
{ "text": "Уважаемый Сакен Бакпакбекович! …", "detected_language": "ru",
  "usage": { "daily_limit": 7, "used_today": 2, "remaining_today": 5,
             "monthly_limit": 0, "used_month": 2,
             "resets_at": "2026-03-11T19:00:00Z", "timezone": "Asia/Almaty" } }
```

- Язык сообщения — язык инструкции (или тот, что в ней назван: «на казахском»).
  Если язык инструкции не ясен (только имена или эмодзи) — `input_language`, затем
  `language` (язык интерфейса; он же — метаданные).
- Под `features.sender_profile`: `input_language` (`kk` | `ru` | `en`) и
  `profile: { "grammatical_gender": … }` — в `profile` нет других полей. Сервер
  загружает сохранённый профиль: значение из запроса → сохранённое → `unspecified`.
- `regenerate: true` — тот же запрос, другая версия текста.
- Длина инструкции — `max_instruction_length` из `/api/v1/config` (по умолчанию 400).
  Длиннее — `400 INVALID_REQUEST` с `details { field: "instruction", max_characters: N }`;
  пустая — `details { field: "instruction" }`. Не обрезается молча.
- Квота общая с `/ai/reply`: одна генерация (и каждое «Заново») — одна единица
  дневного и месячного лимита; те же коды `DAILY_LIMIT_REACHED`, `RATE_LIMITED`,
  `AI_TIMEOUT`, `AI_PROVIDER_UNAVAILABLE`, `AI_EMPTY_RESPONSE`; при ошибке провайдера резерв возвращается.
- Лимит токенов ответа — не меньше 700 (поздравление на казахском или русском
  длиннее короткого ответа), но не больше 1024; если в админке задано больше 700, берётся оно.
- Ни инструкция, ни текст не сохраняются: в `ai_usage_events` пишется
  `mode = 'compose'` и длина инструкции (`source_chars`). Миграция `0006` добавляет
  колонку `mode` со значением по умолчанию `'reply'` — старые записи и старые сборки
  сервера не затронуты.
- `GET /api/v1/config` объявляет `features.compose = true`.
- Та же очистка, проверка и одна исправляющая попытка, что у `/ai/reply`.

### POST /api/v1/ai/polish

Подсказка «чище» для текста, который пользователь пишет **для ассистента**
(инструкция ответа, описание в «Создать»). Это не генерация: квота не
резервируется и не тратится.

```json
{ "text": "ответь ему вежливо я сегодня не могу завтра могу",
  "input_language": "ru", "platform": "ios", "app_version": "1.5.0" }
```
→ `{ "text": "Ответь ему вежливо: я сегодня не могу, завтра могу.", "changed": true }`

- `changed: false` — подсказки нет (текст уже чистый или защитная проверка
  сервера отклонила ответ модели); `text` тогда равен исходному. Клиент ничего не показывает.
- Модель исправляет только опечатки, пунктуацию, заглавные буквы, пробелы и явное
  согласование. Детерминированная проверка после модели отклоняет ответ, если
  изменилось или появилось любое число, ссылка, домен, почта, `@имя`, `#тег`, имя
  с заглавной буквы, текст в кавычках; если длина ушла за 0.6–1.6× исходной;
  сменился язык; появился перенос строки.
- Ошибки: `400 INVALID_REQUEST` (пустой текст — `details { field: "text" }`;
  длиннее `max_instruction_length` — `details { field: "text", max_characters: N }`),
  `401`, `429 RATE_LIMITED` (отдельный лимит `RATE_POLISH_PER_MINUTE`, по умолчанию
  20 в минуту на пользователя — не делит лимит с генерацией), `502` / `504` от провайдера.
  Клиенты игнорируют любые ошибки polish молча.
- Если клиент прерывает запрос, пока сервер его обрабатывает, такое прерывание
  записывается как `499`, а не как сбой сервера.
- Выключается `AI_POLISH_ENABLED=false`: тогда `features.instruction_polish = false`,
  а эндпоинт отвечает `404 NOT_FOUND`.
- Дневной потолок на пользователя — `LIMIT_POLISH_PER_DAY` (100, сутки сервера): после него
  ответ `200 { "text": <исходный>, "changed": false }` без обращения к провайдеру.
- Ни текст, ни подсказка не сохраняются и не логируются: в `ai_usage_events`
  пишется `mode = 'polish'`, `prompt_version = 'polish_v1'`, длина и токены
  (токены и стоимость учитываются в `usage_daily` / `usage_monthly`, `used` не растёт).
  Графики «генераций» в админке polish не считают.

### POST /api/v1/ai/transcribe

Голосовой ввод клавиатуры: запись → текст, который человек проверяет и правит сам. Это не
генерация: квота ответов не резервируется и не тратится, ответ AI строится только по
отдельному нажатию. Токен и согласие обязательны (как у `/ai/polish`). Работает, когда
`features.voice_transcription = true`, иначе `404 NOT_FOUND`.

`multipart/form-data`, тело целиком не больше 5 MiB:

| Поле | Обязательно | Что |
|---|---|---|
| `audio` | да | файл записи, ≤ 4 MiB. Формат определяется по байтам, `Content-Type` части не читается: MP4/M4A (байты 4..8 — `ftyp`) или WAV (`RIFF`…`WAVE`, PCM) |
| `duration_ms` | да | целое 300…40500 — длительность активного звука по часам клиента (только для логов) |
| `request_id` | да | `^[A-Za-z0-9-]{8,64}$` — ключ идемпотентности, новый на каждую запись |
| `languages` | нет | подсказки через запятую, самый вероятный первым: `kk`, `ru`, `en`, `uz`. Регистр не важен, `kk-KZ` → `kk`, повторы и неизвестные коды молча отбрасываются, максимум 3 |
| `purpose` | нет | `dictation` (по умолчанию — текст сообщения) или `instruction` (указание ассистенту, как ответить) |

→ `200 { "text": "Сәлем! Ертең кездесейік.", "languages": ["kk"], "duration_ms": 3021 }`

- `text` — обрезан по краям, может быть пустым (тишина). `languages` — языки, которые
  распознала модель (может быть `[]`). `duration_ms` — длительность **из контейнера**
  (MP4: `moov/mvhd` версии 0 и 1, не меньше любого трека по `mdhd`/`stts`; WAV: размер `data` /
  byte rate из `fmt`), а не цифра клиента.
- Ошибки поля — `400 INVALID_REQUEST` с `details.field` (`request_id`, `duration_ms`, `purpose`,
  `languages` — длиннее 256 байт). Запись: `details { field: "audio", reason, max_seconds: 40,
  max_bytes: 4194304 }`, где `reason` — `required` (нет части), `too_large` (> 4 MiB),
  `format` (не M4A/WAV, фрагментированный MP4, сжатый WAV), `unreadable` (длительность не
  читается), `too_short` (< 0,2 с), `too_long` (> 41 с). Тело не `multipart` — `400 INVALID_REQUEST`.
- `429 RATE_LIMITED` — своя корзина `RATE_TRANSCRIBE_PER_MINUTE` (10 в минуту на пользователя,
  не делит лимит с генерацией и polish); `429 VOICE_LIMIT_REACHED` — `LIMIT_TRANSCRIBE_PER_DAY`
  (100 на пользователя за сутки сервера, считаются вызовы провайдера, в том числе неудачные),
  `details { daily_limit, resets_at }`. Ответ AI при этом работает как обычно.
- От провайдера: `502 AI_PROVIDER_UNAVAILABLE`, `504 AI_TIMEOUT` (30 с на запрос, включая
  повтор; клиент отключился — запрос в OpenAI тоже отменяется), `429 RATE_LIMITED` (OpenAI ответил 429).
- Повтор: тот же `request_id` того же пользователя, пока первый запрос ещё идёт, ждёт его
  результат; успешный результат 10 минут возвращается повторам без нового вызова OpenAI и
  без учёта в дневном лимите. Ошибки не запоминаются — повтор с тем же `request_id` после
  ошибки снова идёт в OpenAI. Кэш в памяти процесса (как rate limit): один инстанс.
- В OpenAI: `POST {OPENAI_BASE_URL}/audio/transcriptions`, `model = OPENAI_TRANSCRIBE_MODEL`
  (`gpt-transcribe`), `response_format = json`, файл `voice.m4a` (`audio/mp4`) или `voice.wav`
  (`audio/wav`), `languages[]` — все подсказки (поле `language` не отправляется никогда),
  `prompt` — короткое описание на языке первой подсказки (сообщение для мессенджера или
  указание ассистенту; казахский перечисляет буквы ә ғ қ ң ө ұ ү һ і; ни слова о переводе или
  переписывании). Без подсказок нет ни `languages[]`, ни `prompt`. Если OpenAI ответил `400`,
  запрос повторяется ровно один раз без `languages[]` и `prompt`.
- Ни запись, ни текст не пишутся на диск, в БД и в логи: тело читается `MultipartReader` в
  память с жёстким лимитом. В `ai_usage_events` — `mode = 'transcribe'`,
  `prompt_version = 'transcribe_v1'`, модель, длительность в секундах (в `source_chars`),
  язык, задержка, статус и токены, если OpenAI их вернул (`used` не растёт). Графики
  «генераций» в админке голос не считают. Лог `ai_voice_transcribed` / `ai_voice_failed`:
  user_id, байты, длительность из контейнера и от клиента, подсказки, задержка, статус.

### POST /api/v1/ai/reports

Жалоба на сгенерированный текст (кнопка «Пожаловаться» в приложении и клавиатуре;
только при `features.ai_reports = true`). Токен обязателен, согласие — нет.

```json
{ "mode": "reply", "reason": "offensive", "comment": "…", "text": "<сгенерированный текст>",
  "platform": "ios", "app_version": "1.4.0" }
```
→ `201 { "id": "…" }`

- `mode` — `reply` | `compose`; `reason` — `offensive` | `harmful` | `false_info` |
  `wrong_language` | `other`; `comment` ≤ 500 символов, `text` ≤ 2000 (оба необязательны);
  `platform` — `ios` | `android` (или пусто). Иное, длиннее или неизвестное поле —
  `400 INVALID_REQUEST` с `details.field`; ничего не обрезается молча.
- `text` присылается, только если человек оставил включённым «Отправить текст ответа
  вместе с жалобой». Скопированное сообщение и инструкция в жалобу не попадают никогда.
- Лимит — `RATE_AI_REPORTS_PER_HOUR` (20 в час на пользователя) → `429 RATE_LIMITED`.
- Таблица `ai_reports` (миграция `0013`) удаляется вместе с аккаунтом. В лог пишется
  только id, причина и есть ли текст — без комментария и текста.

### Версии промптов и логи

Каждое событие `ai_usage_events` хранит `prompt_version`: `reply_v3`,
`reply_v3+repair_v1` (принят исправленный ответ; в событиях до регистра по получателю —
`reply_v2`, `reply_v2+repair_v1`), `compose_v2`, `compose_v2+repair_v1`,
`polish_v1`, `transcribe_v1`; суффикс `+account_context_v1` — в промпте был AI-профиль аккаунта.
С миграции `0042` событие хранит и `units` (сколько ответов списано) и `context_chars`
(сколько символов AI-профиля было в запросе). В admin JSON это поле не выводится. Структурные логи без текста и без рода:
`ai_reply_generated` (mode, prompt_version, target_language, language_source,
latency_ms, токены, repaired, truncated; у polish — changed), `ai_reply_failed`
(request_id, mode, prompt_version, code, latency_ms; у пустого ответа провайдера — `empty_reason`),
`ai_reply_repaired` (коды проблем, accepted), `ai_reply_empty_retry` (результат повтора).
Для reply и compose пустой ответ без указанной причины можно запросить повторно
один раз в пределах времени, отведённого на исправление. Ответы с явным отказом,
фильтрацией или исчерпанным лимитом токенов не повторяются. Кредиты списываются
только за успешную генерацию, не за каждое обращение к провайдеру.

у голоса — `ai_voice_transcribed` / `ai_voice_failed` (bytes, duration_ms, client_duration_ms,
languages, purpose, latency_ms, status, code, retried), `ai_voice_reused` (повтор `request_id`) и
`ai_voice_rejected` (reason, bytes, duration_ms — запись не прошла проверку контейнера).
Подробно — [AI_QUALITY.md](AI_QUALITY.md).

## Продуктовые события

### POST /api/v1/analytics/events

События онбординга и настроек из приложений — только для подсчёта. Клавиатуры
ничего не отправляют. Клиент шлёт события, только если видел
`features.product_events = true`; без входа — `401`.

```json
{ "platform": "ios", "app_version": "2.0.1",
  "events": [
    { "name": "onboarding_started", "ts": "2026-10-05T09:30:00Z",
      "props": { "version": 2, "trigger": "auto" } },
    { "name": "keyboard_enabled_detected" }
  ] }
```
→ `{ "accepted": 2, "rejected": 0 }`

- `platform` — `ios` | `android`; `app_version` — версия вида `1.0`, `2.0.1` или
  `2.0.1 (57)` (необязательно);
  в пакете 1–20 событий. Нарушение любого из этого — `400 INVALID_REQUEST` с
  `details { field }` (для `events` ещё `max_events: 20`). Неизвестный ключ верхнего
  уровня — тоже `400`.
- Каждое событие проверяется отдельно по закрытому списку сервера: имя, ключи
  `props` и тип каждого значения. Неподходящее событие отклоняется и считается в
  `rejected`, остальные из пакета сохраняются. Свободный текст сохранить нельзя.
- `ts` — время на устройстве (RFC 3339, необязательно), хранится как `client_ts`.

| Событие | `props` (все необязательны) |
|---|---|
| `onboarding_started` | `version`: 0…1000, `trigger`: `auto` \| `settings` |
| `onboarding_step_viewed`, `onboarding_skipped` | `step`: `welcome` \| `gender` \| `keyboard` \| `fullAccess` \| `copyReply` \| `practice` \| `done` \| `tutorial_copy` \| `tutorial_recipient` \| `tutorial_reply` \| `permissions` |
| `onboarding_completed` | `version`: 0…1000, `skipped`: bool |
| `gender_selected` | `source`: `onboarding` \| `settings`, `skipped`: bool (сам род не передаётся) |
| `onboarding_keyboard_step_viewed`, `keyboard_enabled_detected`, `full_access_enabled_detected`, `paste_tutorial_viewed`, `onboarding_practice_completed`, `onboarding_reopened`, `autocorrect_enabled`, `autocorrect_disabled`, `keyboard_settings_opened`, `paste_denied_observed`, `paste_succeeded`, `onboarding_resumed` | — |

- `429 RATE_LIMITED` — отдельный лимит `RATE_EVENTS_PER_MINUTE` (по умолчанию 30
  запросов в минуту на пользователя), не делит лимит с генерацией.
- `PRODUCT_EVENTS_ENABLED=false` выключает приём: `features.product_events = false`,
  эндпоинт отвечает `404 NOT_FOUND`.
- Таблица `product_events` (миграция `0010`) удаляется вместе с аккаунтом.
  В админке `GET /api/v1/admin/dashboard` отдаёт `series.product_events` — число
  событий каждого имени за выбранный период.

## Чат поддержки

Переписка с оператором (только при `features.support_chat = true`). Токен и согласие с
текущими условиями обязательны (как для AI), без согласия — `403 CONSENT_REQUIRED`. У
аккаунта один чат; он появляется с первым сообщением.

| Метод | Путь | Что делает |
|---|---|---|
| GET | `/api/v1/support/conversation` | `{ "conversation": { "id", "status": "open\|resolved", "unread_count", "created_at", "updated_at" } }`; до первого сообщения — `{ "conversation": null }` |
| GET | `/api/v1/support/messages?before=<id>\|after=<id>&limit=30` | `{ "messages": [{ "id", "sender": "user\|operator", "text", "created_at", "read_at" }], "has_more" }` — всегда по возрастанию времени; без курсора — последняя страница; `limit` до 100 |
| POST | `/api/v1/support/messages` | `{ "text", "client_message_id" }` → `201 { "message" }` |
| POST | `/api/v1/support/read` | `{ "up_to_message_id" }` → `{ "unread_count" }` |

- `text` обрезается по краям, 1–2000 символов, иначе `400 INVALID_REQUEST` (`details.field = text`).
  `client_message_id` — UUID: повтор с тем же значением возвращает уже сохранённое сообщение
  (тот же `201`), второго не будет. Сообщение в решённый чат снова открывает его.
- `before` и `after` вместе или чужой/неизвестный id — `400 INVALID_REQUEST`. `has_more` —
  есть ли ещё сообщения в ту же сторону. Порядок стабилен: внутри чата `created_at` строго растёт.
- `read` отмечает прочитанными сообщения оператора до указанного (включительно);
  `unread_count` — сколько ещё не прочитано.
- Кто из операторов ответил, не сообщается: `sender` — только `user` или `operator`, приложение
  показывает «Поддержка AI Reply».
- Лимит отправки — `RATE_SUPPORT_PER_MINUTE` (20 в минуту на пользователя) → `429 RATE_LIMITED`;
  чтение не ограничено: приложение опрашивает `after=` каждые 5 с, пока чат открыт.
- Ответ оператора присылает push `support_reply` (категория `account`, ссылка
  `aireply://support`, `data.conversation_id`) — один на «пачку» непрочитанного: ключ
  `support_reply:<conversation_id>:<первое непрочитанное сообщение оператора>`. Следующие ответы до
  прочтения нового push не дают; после `read` следующий ответ — снова push. Текст ответа в push не попадает.
  Это ответ на вопрос самого человека: уходит сразу, тихие часы напоминаний его не откладывают;
  в очереди живёт 24 ч, потом `skipped expired`.
- Хранение: таблицы `support_conversations` и `support_messages` (миграция `0017`) живут, пока
  существует аккаунт, и удаляются вместе с ним. Текст сообщений в лог не пишется — только id и длина.

## Предложения сайта и Mac

Опубликованный `GET /api/v1/billing/catalog` определяет предложения сайта. Товар
`pack500` — разовый пакет 500 ответов за 990 ₸ без автосписаний; `pack30` — 30 ответов
за 130 ₸. Купленные ответы не имеют срока действия, остатки пакетов складываются.
Pro стоит 3 990 ₸ в месяц или 39 990 ₸ в год. Новые подписки Base на сайте не предлагаются.
Доступность оплаты отдельно определяется конфигурацией BCC. Mac получает права и баланс
того же аккаунта из основного API; тестовая сборка и сайт `/sandbox` используют отдельный контур.
Сохранённые заказы и банковские подписки исполняются по исходным снимкам предложения;
новый каталог не меняет ранее оплаченные условия, остатки или магазинные Product ID.

## AI-профиль аккаунта и личный кабинет

Полный контракт — [docs/web-cabinet-ai-context.md](../../docs/web-cabinet-ai-context.md).
Пользователь заполняет AI-профиль в кабинете сайта (`/account`): роли и стиль общения
(коды из каталога), род занятий, «о себе», аудиторию и заметку для каждого получателя
(`friend`, `client`, `colleague`, `partner`). Сервер сам добавляет его в каждый
`/ai/reply` и `/ai/compose` любого приложения (блоки `<account_context>` и
`<recipient_notes>` в user-сообщении, версия промпта `…+account_context_v1`); обновлять
приложения не нужно. Получатель берётся из `template_id` (`work` → `colleague`,
`business` → `partner`), иначе из `template.relationship`; у своих персон — только общая часть.

Списание (решение владельца): ответ стоит `1 + min(потолок, ⌈(символы − бесплатные) / 400⌉)`.
Считаются символы «о себе», рода занятий, аудитории и заметки выбранного получателя;
роли и стиль бесплатны. Pro (безлимит) — без доплаты. Если на доплату не хватает
ответов, ответ пишется без AI-профиля за 1 ответ. Доплата — отдельные брони
`usage_reservations.mode = 'context'`; при ошибке провайдера возвращается всё.
Настройки — `ai_context_chars_per_reply` (400), `ai_context_free_chars` (0),
`ai_context_max_extra_replies` (2) в админке «Настройки».

| Метод | Путь | Вход |
|---|---|---|
| GET | `/api/v1/me/ai-context` | Bearer |
| PUT, POST | `/api/v1/me/ai-context` | Bearer; `{"context": {...}, "expected_revision": N}` |
| GET | `/account/api/ai-context` | cookie сайта |
| POST | `/account/api/ai-context` | cookie + same-origin |
| GET | `/account/api/usage?days=30` | cookie; график: ответы и списания по дням, платформы |
| POST | `/account/api/consent` | cookie + same-origin; согласие с платформой `web` |
| POST | `/account/api/transcribe` | cookie + Origin + `X-Requested-With: AIReplyAccount`, multipart (WAV/M4A) |
| POST | `/api/v1/admin/settings/ai-context` | админ; `{"chars_per_reply","free_chars","max_extra_replies"}` |

Сохранение заменяет документ целиком; устаревший `expected_revision` → `409 AI_CONTEXT_CHANGED`
(`details.revision`), ошибка поля → `400 INVALID_REQUEST` (`details.field`, `reason`
`too_long|too_many|unknown|invalid_text|required`, `max`). `GET /api/v1/config` отдаёт
`features.ai_context` и `ai_context_pricing`; `/account/api/session` — `features` и
`legal.consent_required`. Ответы `/ai/reply` и `/ai/compose` получили `units` (сколько
ответов списано; 0 у бесплатного повтора) и `context_applied`. `POST /api/v1/web/payment-handoff`
принимает `"target": "account"` (ссылка на `/account`). Документ — личные данные: не
пишется в лог, удаляется вместе с аккаунтом (таблица `ai_contexts`, миграция `0042`).

## Покупки в приложении

Пакеты ответов (`kind = pack`, не сгорают) и пропуск (`kind = pass`: `units` ответов на
`duration_hours` часов) продаются только через магазины: iOS — StoreKit 2 (пакет —
Consumable, пропуск — Non-Renewing Subscription), Android — Google Play Billing (одноразовые
товары). Подписки Base/Pro продаются через StoreKit и, когда администратор укажет Google Product ID
и включит Android, через Google Play. Цены сервер не знает: приложение показывает `displayPrice` / `formattedPrice`
магазина. Включено, только когда `features.iap_ios` / `features.iap_android` = `true`.

| Метод | Путь | Тело | Ответ |
|---|---|---|---|
| GET | `/api/v1/iap/products?platform=ios\|android` | — | `{ "products": [ { "code", "kind", "units", "duration_hours", "store_product_id", "name", … } ], "account_token": "<uuid>", "recommendation": { … } }` (`recommendation` — только когда есть) |
| POST | `/api/v1/iap/apple/transactions` | `{ "signed_transaction": "<jwsRepresentation>" }` | `200 { "status": "granted" \| "already_granted", "usage": {…} }` |
| POST | `/api/v1/iap/google/purchases` | `{ "product_id", "purchase_token" }` | `200` как выше, `202 { "status": "pending" }` |
| POST | `/api/v1/iap/apple/notifications` | App Store Server Notifications V2: `{ "signedPayload" }` | `200 { "ok": true }` |

- `products` — только товары, которые администратор настроил (количество ответов, Product ID
  этого магазина), включил и не отправил в архив; порядок — `sort_order`. `name` — на языке
  аккаунта (`preferred_language`, иначе `locale`), запасной — ru → en → код. Без `platform`
  берётся платформа из токена. Пока продажи на платформе закрыты — `403 IAP_UNAVAILABLE`.
- Подписка (`kind = subscription`) — ещё `plan_id`, `billing_period` (`month` \| `year`),
  `entitlement_kind`, `daily_limit`, `monthly_limit`, `price`, `currency`. На Android подписка есть
  в списке, только если администратор задал ей Google Product ID и включил Android. У
  `base_monthly` — `entitlement_kind = monthly`, `monthly_limit = 1000` и `credits_never_expire = true`
  на обеих платформах; `monthly_limit` здесь — размер пакета за оплаченный месяц, а не квота.
- `recommendation` — бесплатному тарифу после 4 или 5 купленных пакетов: `{ "id", "purchase_count",
  "spent_minor", "currency", "base_price_minor", "base_store_product_id" }`, где
  `base_store_product_id` — Product ID подписки Base в магазине этой платформы. iOS считает пакеты
  App Store. Android, пока на нём продаётся подписка, — пакеты обоих магазинов; пакет Play
  считается по цене каталога, потому что Google не сообщает цену разовой покупки.
- `account_token` — постоянный UUID аккаунта (HMAC id аккаунта ключом сервера): одинаковый на
  всех устройствах и после переустановки, ничего не говорит об аккаунте.
- Тела запросов строгие (неизвестное поле — `400 INVALID_REQUEST`), кроме уведомлений Apple.
- `usage` — тот же объект, что в `/me` (`credits` включает купленные пакеты, `pass` — идущий
  пропуск). Пропуск, купленный во время другого, начинается, когда тот закончится, и до этого
  в `usage.pass` не виден. Пропуск без оставшихся ответов никого не держит: купленный после
  него начинается сразу, а ждущий в очереди стартует (с той же длительностью), как только в
  идущем кончились ответы или его отозвали (возврат, администратор).
- Лимит — `RATE_IAP_PER_MINUTE` (20) на аккаунт для двух POST подтверждения; согласие на
  AI-обработку не требуется (текст никуда не уходит).

Порядок на iOS (StoreKit 2):

1. `GET /api/v1/iap/products?platform=ios`, затем `Product.products(for: [store_product_id…])`
   — цену и название показывает StoreKit.
2. `product.purchase(options: [.appAccountToken(UUID(uuidString: account_token)!)])`.
3. При `.success(.verified(transaction))` — `POST /api/v1/iap/apple/transactions` с
   `verificationResult.jwsRepresentation`.
4. `transaction.finish()` — **только после `200`** (`granted` или `already_granted`). Любой
   другой ответ оставляет транзакцию незавершённой; при `PURCHASE_INVALID` с `reason`
   `revoked`, `product_type` или `bundle_mismatch` её можно завершить — сервер её не начислит.
5. На каждом запуске перебрать `Transaction.unfinished` и слушать `Transaction.updates`,
   отправляя каждую так же (повтор безопасен — `already_granted`).

Порядок на Android (Play Billing):

1. `GET /api/v1/iap/products?platform=android`, затем `queryProductDetailsAsync` по
   `store_product_id` (`ProductType.INAPP`).
2. `BillingFlowParams.newBuilder()….setObfuscatedAccountId(account_token)` — строка ровно как
   пришла.
3. В `onPurchasesUpdated` для каждой покупки — `POST /api/v1/iap/google/purchases`
   `{ "product_id": <products[0]>, "purchase_token": purchase.purchaseToken }`.
4. **Клиент никогда не вызывает `consumeAsync` / `acknowledgePurchase`**: сервер сначала
   начисляет, потом потребляет покупку сам и повторяет потребление в фоне.
5. `202 pending` — оплата ещё не прошла (наличные, перевод): ничего не начислено; отправить
   снова, когда `purchaseState` станет `PURCHASED`. На каждом запуске — `queryPurchasesAsync`
   (`INAPP`) и отправить все покупки (уже начисленные вернут `already_granted`).

Подписки на Android (`kind = subscription`, `store_product_id` — Product ID подписки Play с
одним базовым планом с автопродлением; запрос и ответ те же):

1. `queryProductDetailsAsync` с `ProductType.SUBS`, в покупку передать тот же `account_token`
   через `setObfuscatedAccountId`.
2. После покупки — `POST /api/v1/iap/google/purchases` с `product_id` и `purchase_token`.
   **Клиент не вызывает `acknowledgePurchase`**: сервер сначала выдаёт подписку, потом сам её
   подтверждает и повторяет подтверждение в фоне.
3. При каждом возвращении в приложение — `queryPurchasesAsync(SUBS)` и отправить активные
   покупки: так продление доходит сразу, не дожидаясь фоновой проверки.
4. Смена тарифа — обычная покупка с заменой старой: новый токен приходит с
   `linkedPurchaseToken`, старый сервер закрывает.
5. Повторная подписка из центра подписок Google приходит без аккаунта, и отправлять её надо
   всё равно: сервер определит владельца по истёкшей подписке.

Ошибки:

| Код | HTTP | Когда | Что делать клиенту |
|---|---|---|---|
| `IAP_UNAVAILABLE` | 403 | магазин этой платформы не подключён на сервере; для `products` — продажи на платформе закрыты | скрыть покупки; транзакцию не завершать |
| `PURCHASE_INVALID` | 400 | магазин не подтвердил покупку: `details.reason` — `expired`, `on_hold`, `paused` (подписка Google сейчас не даёт доступа), `malformed`, `signature`, `bundle_mismatch`, `environment` (Sandbox или тестовая покупка Google на сервере, который их не принимает), `product_type`, `product_unknown`, `account_mismatch`, `revoked`, `canceled`, `not_found`, `already_consumed`, `unsupported_type`, `quantity` | показать «покупка не подтверждена»; не повторять |
| `PURCHASE_BELONGS_TO_ANOTHER_ACCOUNT` | 409 | транзакция уже начислена другому (или удалённому) аккаунту | предложить войти в тот аккаунт |
| `STORE_UNAVAILABLE` | 503 | API Google временно не ответил | повторить позже; ничего не потреблять |
| `RATE_LIMITED` | 429 | больше `RATE_IAP_PER_MINUTE` в минуту | повторить позже |

Что проверяет сервер:

- **Apple**: JWS `alg = ES256`, `x5c` из трёх сертификатов, цепочка до встроенного
  Apple Root CA - G3 (SHA-256 `63343ABF…3E9179`, закреплён), маркеры Apple
  (`1.2.840.113635.100.6.11.1` у листа, `1.2.840.113635.100.6.2.1` у промежуточного), цепочка
  действительна на `signedDate`, подпись r‖s по `header.payload`; затем `bundleId =
  APPLE_IAP_BUNDLE_ID`, `environment` — `Production`, `Sandbox` только при
  `APPLE_IAP_ACCEPT_SANDBOX=true` (по умолчанию в production — нет), `type` — `Consumable` или
  `Non-Renewing Subscription`, `appAccountToken = account_token`, нет `revocationDate`,
  `productId` — товар из админки (в том числе выключенный или в архиве: оплаченное начисляется).
  Начисление — `units × quantity`. Запросов к Apple нет.
- **Google**: `purchases.products.get` (androidpublisher v3) сервисным аккаунтом;
  `obfuscatedExternalAccountId = account_token`, `purchaseState = 0` (`2` — pending, `1` —
  отменён), не потреблён кем-то другим, `product_id` — товар из админки, и `productId` в ответе
  Google (если есть) тот же (иначе `product_unknown`). `purchaseType = 0` (лицензионный
  тестер, бесплатно) принимается только при `GOOGLE_PLAY_ACCEPT_TEST=true` (по умолчанию в
  production — нет, иначе `environment`) и записывается как `environment = Test`, `1`
  (промокод) — `Promo`. Сначала начисление, потом `consume`; неудачный consume повторяется
  каждые 15 минут, считая от начисления (pending-покупка — от оплаты), до 4 суток (Google
  возвращает деньги за неподтверждённую покупку через 3 дня).
- **Google, подписка**: `purchases.subscriptionsv2.get`; строка покупки с этим `product_id`
  (иначе `product_unknown`), `externalAccountIdentifiers.obfuscatedExternalAccountId =
  account_token` либо, у повторной подписки из центра подписок Google, по
  `outOfAppPurchaseContext` или уже сохранённой подписке этого аккаунта, `testPurchase` — как
  выше. `ACTIVE` и `IN_GRACE_PERIOD` выдают тариф,
  `CANCELED` — до `expiryTime`, `PENDING` — `202`, `ON_HOLD`, `PAUSED`, `EXPIRED` — `400` и ничего
  не дают. Состояние хранится в `google_subscriptions` (SHA-256 токена, зашифрованный токен,
  тариф, срок, автопродление, состояние, связанный токен); источник в `subscription.source` —
  `google_play`. Сначала выдача, потом `purchases.subscriptions.acknowledge`; неудачное
  подтверждение повторяется до 4 суток от выдачи. `linkedPurchaseToken` закрывает старый токен
  в любом порядке получения: повторно он ничего не даёт. Рядом с автопродляемой подпиской Google
  банковское автопродление не оформляется.
- **Google, Base**: каждый оплаченный заказ (первый и каждое продление) один раз добавляет
  `monthly_message_limit` тарифа постоянным пакетом (`kind = pack`, `expires_at = NULL`,
  `product_code = google_base_monthly`, привязка к строке заказа в `iap_purchases`). Повтор
  запроса, чтение фоновой задачей и восстановление ничего не добавляют. Отмена, окончание и
  переход на Pro остаток не трогают. Смена тарифа денег сразу не берёт, поэтому первый заказ
  заменяющего токена добавляет пакет, только если у аккаунта не было пакета Google Base за
  последний месяц. Pro — безлимит до конца оплаченного периода, постоянные ответы не расходует.
- **Google, продление и потеря**: push от Google пока нет. Фоновая задача (каждые 15 минут,
  партии по 100) читает подписки, которым осталось меньше суток или срок уже вышел, и
  обновляет срок и состояние. При недоступности Google состояние не меняется, строка
  откладывается с удвоением паузы до 6 часов, раунд останавливается. Подписка с автопродлением
  сохраняет доступ за прежним концом периода, пока его не проверит успешное чтение, но не дольше
  48 часов. Позже можно подключить Real-time developer notifications: они лишь ускорят то же чтение.
- Одна транзакция начисляется один раз: `UNIQUE (provider, transaction_id)`, где
  `transaction_id` — `transactionId` Apple или SHA-256 токена Google (сам токен в открытом
  виде не хранится; до consume — зашифрованная копия, потом стирается). Транзакция,
  привязанная к аккаунту, другому аккаунту не начисляется (`409`).

Возвраты:

- `POST /api/v1/iap/apple/notifications` — URL для App Store Connect ▸ App Information ▸
  App Store Server Notifications, **Version 2**, Production и Sandbox:
  `<PUBLIC_BASE_URL>/api/v1/iap/apple/notifications` (`https://ai-reply.kz/api/v1/iap/apple/notifications`).
  Подпись проверяется той же цепочкой; неподписанное — `400`. После проверки ответ всегда
  `200`, каждое `notificationUUID` обрабатывается один раз. `REFUND` / `REVOKE` — покупка
  `refunded` / `revoked`, остаток начисления снимается (потраченное остаётся, баланс не
  уходит в минус, в журнале `revoke` с остатком); `REFUND_REVERSED` возвращает снятое;
  `TEST`, `CONSUMPTION_REQUEST`, `REFUND_DECLINED` — только в журнал. Возврат транзакции,
  которую сервер ещё не видел, записывается заранее: потом её не начислить. Если Apple такой
  возврат отменит (`REFUND_REVERSED`), запись снимается (в журнале уведомлений — `cleared`), и
  транзакция начисляется, когда приложение её отправит, — только аккаунту из `appAccountToken`.
- Google: опрос `purchases.voidedpurchases` раз в `IAP_GOOGLE_VOIDED_POLL` (по умолчанию час;
  первый опрос после старта — за 30 дней, дальше — за 72 часа); результат тот же. В списке и
  подписки (`type=1`). У продлений один токен, поэтому заказ различается по `orderId`: возврат
  последнего оплаченного заказа снимает доступ, возврат более раннего записывается и запускает
  чтение подписки: её судьбу решает состояние у Google. Новый оплаченный заказ доступ возвращает.
  Возврат заказа Base снимает только остаток пакета этого заказа.

Удаление аккаунта: запись о покупке остаётся с `user_id = NULL` (финансовая запись, без
данных о человеке); начисление и журнал удаляются с аккаунтом. Таблицы — миграция `0018_iap`.

Что создать владельцу (подробно — README, «Покупки в приложении»):

- App Store Connect: пакеты — **Consumable**, пропуск — **Non-Renewing Subscription**, с теми
  же Product ID, что в админке; App Store Server Notifications — **Version 2**, Production и
  Sandbox, URL выше; активный Paid Applications Agreement.
- Play Console: **одноразовые товары** (managed products) с теми же Product ID; сервисный
  аккаунт Google Cloud, приглашённый в Play Console с правами «Просмотр финансовых данных» и
  «Управление заказами и подписками»; лицензионные тестеры для проверки (их покупки на
  production-сервере принимаются только при `GOOGLE_PLAY_ACCEPT_TEST=true`).
- Сервер: `APPLE_IAP_ENABLED=true`, `GOOGLE_PLAY_SERVICE_ACCOUNT_FILE` (или
  `GOOGLE_PLAY_CLIENT_EMAIL` + `GOOGLE_PLAY_PRIVATE_KEY`), на время ревью
  `APPLE_IAP_ACCEPT_SANDBOX=true`; затем в админке товары и переключатель продаж.

## Платежи (demo)

| Метод | Путь |
|---|---|
| POST | `/api/v1/payments/checkout` → `{ "plan_id": "…" }` |
| POST | `/api/v1/payments/{id}/confirm` |

`PAYMENT_MODE` — `off` (по умолчанию: ничего не продаётся), `demo` или `live`; в
production только `off` или `live`. Демо-оплата (`PAYMENT_DEMO_CHECKOUT=true`) работает
только при `PAYMENT_MODE=demo` и только при `APP_ENV=development` или `test` (staging и
production с ней не стартуют). В `PAYMENT_MODE=demo` подтверждение сразу
переводит пользователя на тариф. Без интеграции checkout отвечает `403 PURCHASES_DISABLED`.
Реальный эквайринг подключается одной реализацией `payments.Provider`.
После подтверждения пользователь получает `subscription_activated` (push и письмо) —
один раз на платёж, даже если подтверждение повторили. Статус `succeeded` и новый тариф
пишутся одной транзакцией и не зависят от обрыва запроса: если запись не удалась, платёж
остаётся незавершённым, и повторный `confirm` выдаёт тариф; повтор после успеха возвращает
текущую подписку без второго уведомления. Завершается только платёж в статусе `created` или
`pending`: `confirm` неудавшегося или возвращённого платежа отвечает `409 CONFLICT`
(`details { field: "payment", reason: "failed" | "refunded" }`) и тариф не выдаёт.

## Совместимость со старыми сборками

По умолчанию выключено (`LEGACY_API_ENABLED=false`). Пока `LEGACY_API_ENABLED=true`
работают эндпоинты прежнего бэкенда — байт в байт (у этих сборок нет экрана согласия,
поэтому `CONSENT_REQUIRED` к ним не применяется). При `APP_ENV=production` значение `true`
не даёт серверу стартовать. `/v1/*` принимает только install-token из `/v1/auth/register`:
access-токен `/api/v1` там отвечает `401`, чтобы пользователь без согласия не попал к
провайдеру в обход проверки:

- `POST /v1/auth/register` — `{ "install_id": "…" }` → `{ "token", "expires_at" }`
- `POST /v1/reply/generate` — прежний формат, включая `keyboard_language`,
  `user_instruction` (Android) и `business_context`; ответ `{ "reply", "detected_language" }`;
  ошибки прежними кодами (`rate_limited`, `message_too_long` + `limit`/`actual`, …).

Отличие одно: запросы теперь учитываются в квоте и статистике. `install_id`
хранится только как HMAC — исходное значение в БД не попадает.

## Админ API

`/api/v1/admin/*` — cookie-сессия + заголовок `X-CSRF-Token` на любые изменения.
`session`, `dashboard`, `users`, `users/{id}`, `users/{id}/status|plan|reset-quota|revoke-sessions`,
`plans` (GET/POST/PATCH/archive), `audit`, `settings`, `settings/pricing`, `notifications`, `locale`,
`reports`, `iap/products`, `iap/purchases`, `settings/iap`.
`users/{id}` отдаёт `user.preferred_language`. Отключение пользователя и «отозвать сессии»
отвязывают его установки (`devices_detached` в аудите).

`users/{id}` также отдаёт `subscription` с реальным состоянием (`status` — статус
действующей подписки; если её нет — последней записи, истёкшая — `expired`, записей нет —
`none`; `usable` — даёт ли она лимиты сейчас), `balances { welcome { total, remaining } | null,
credits, admin, packs, pass { expires_at, remaining } | null, remaining_total }`, `grants`
(до 50: `id`, `kind`, `units_total`, `units_remaining`, `status` `active | revoked`,
`created_at`, `expires_at`, `reason`, `by` `system | admin`, `revoked_at`, `revoke_reason`) и
`ledger` (последние 50: `at`, `entry`, `kind`, `delta`, `by`, `reason`). Список `users`
отдаёт `remaining_total` (дневной остаток тарифа с учётом месячного лимита + все остальные
источники); `daily_limit` и `remaining_total` считаются как в карточке: истёкшая подписка
даёт тариф по умолчанию, а `plan_code` и `sub_status` показывают саму запись подписки.
`sort` — `created_at | last_active | used_today`, `dir` — `asc | desc` (по умолчанию
`created_at`, `desc`); поиск `q` ищет `%` и `_` как обычные символы.

| Метод | Путь | Что делает |
|---|---|---|
| POST | `/settings/welcome-bonus` | `{ "units": 0…1000 }` — бесплатные ответы новых аккаунтов (`0` — выкл.); действует только на аккаунты, созданные после изменения (включение из `0` переносит `since` на этот момент); аудит `settings.welcome_bonus.update { before, after, since_before, since_after }`; `GET /settings` отдаёт `welcome_bonus { units, default, since, range }` |
| POST | `/users/{id}/credits` | `{ "units": 1…10000, "reason": "…" }` (причина обязательна, до 200 символов) — начисление `admin` без срока; 60 в час на администратора; аудит `credits.grant { grant_id, kind, units, reason }` |
| POST | `/users/{id}/credits/{grant_id}/revoke` | `{ "reason": "…" }` (необязательно) — остаток начисления любого вида обнуляется, потраченное остаётся; повтор — `409` (`details.field = grant_id`); аудит `credits.revoke { grant_id, kind, units_revoked, reason }` |

### Покупки (`/api/v1/admin/iap…`)

| Метод | Путь | Что делает |
|---|---|---|
| GET | `/iap/products` | все товары (архивные в конце): `id`, `code`, `kind`, `units`, `duration_hours`, `apple_product_id`, `google_product_id`, `name { kk, ru, en, uz }`, `is_active`, `sort_order`, `archived`, `archived_at`, `sales` (начисленные покупки), `offered_ios`, `offered_android`; и `iap { enabled, configured, apple, google, apple_sandbox, google_test, bundle_id, package_name, voided_polling, available_ios, available_android, notification_url, ranges }` |
| POST | `/iap/products` | создать: `code` (`^[a-z0-9][a-z0-9_]{1,39}$`, уникален), `kind` `pack \| pass`, `units` 1…100000, `duration_hours` 1…720 только у пропуска (у пакета `0`), `apple_product_id` (`[A-Za-z0-9._-]`, до 100), `google_product_id` (`^[a-z0-9][a-z0-9._]{0,99}$`), `name` (до 60 символов на язык), `is_active` (нужен хотя бы один Product ID), `sort_order` 0…10000 → `201 { "product" }`; занятый код или Product ID — `409 CONFLICT` (`details.field`, `reason: taken`); аудит `iap_product.create` |
| PATCH | `/iap/products/{id}` | то же тело (строку списка можно отправить как есть); `code` и `kind` не меняются (`400`, `reason: immutable`); новое количество и часы — только для новых покупок; архивный — `409`; аудит `iap_product.update { before, after }` |
| POST | `/iap/products/{id}/archive` | в архив: больше не продаётся, Product ID остаётся занятым (оплаченные покупки находят свой товар); повтор — `409`; аудит `iap_product.archive` |
| GET | `/iap/purchases?provider=&status=&environment=&user_id=&page=&limit=` | покупки, новые первыми: `id`, `user_id` (`""` — аккаунт удалён), `identifier` (маска), `provider`, `environment`, `product_code`, `store_product_id`, `transaction_id`, `order_id`, `quantity`, `units`, `status` `pending \| granted \| refunded \| revoked \| rejected`, `consumed`, `purchased_at`, `created_at` (у начисленной — время начисления, в том числе для оплаченной позже pending-покупки), `revoked_at`, `revoke_reason`; и `stats` — группы `{ provider, environment, status, count, units }` (выручка — только `Production`) |
| POST | `/settings/iap` | `{ "enabled": bool }` — продажи; включить без подключённого магазина — `409 IAP_UNAVAILABLE` (`reason: store_not_configured`); аудит `settings.iap.update { before, after }`; `GET /settings` отдаёт `iap` (как выше) |

`users/{id}` отдаёт `iap_purchases` (до 50, новые первыми): `id`, `provider`, `environment`,
`product_code`, `quantity`, `units`, `status`, `consumed`, `purchased_at`, `created_at`,
`revoked_at`, `revoke_reason` — без Product ID и id транзакций (они на странице «Покупки»).

Дашборд: «сегодня» везде — день часового пояса приложения; отказы по лимиту не считаются
неудачными генерациями (`stats.refused` отдельно от `stats.failed`, в среднюю задержку не
входят); `requests_today` включает ответы из всех источников.

Вход (`POST /admin/login`, `/simulator/login`): `RATE_ADMIN_LOGIN_PER_HOUR` на IP, 5 попыток
за 15 минут на пару адрес+IP (считаются до проверки пароля) и 20 неудач в час на адрес —
пока они не истекли, отказ получают только IP, которые сами ошибались с этим адресом, а
«чистый» IP проверяется как обычно, поэтому чужие неудачи не запирают администратора
(всё общее для админки и симулятора) → `429`. Неизвестный адрес проверяется
против фиктивного хэша (время ответа то же). Каждая неудача — `admin.login_failed` в аудите
с IP и причиной (`wrong_password`, `unknown_email`, `disabled`), без пароля и без
неизвестного адреса. Выход (`POST /admin/logout`, `/simulator/logout`) требует `csrf` сессии
(поле формы или `X-CSRF-Token`), иначе `403`. Новый `ADMIN_PASSWORD` при старте — ротация:
хэш обновляется, сессии этого админа закрываются, `admin.password_rotated` в аудите.

### Жалобы на AI-ответы (`/api/v1/admin/reports`)

| Метод | Путь | Что делает |
|---|---|---|
| GET | `/reports?status=open\|resolved&page=` | жалобы, новые первыми (25 на страницу; без `status` — все): `id`, `user_id`, `identifier` (маска почты), `mode`, `reason`, `comment`, `text`, `platform`, `app_version`, `status`, `created_at`, `resolved_at`, `resolved_by` |
| POST | `/reports/{id}/resolve` | отметить решённой (CSRF) → `{ "ok": true, "changed": true }`; повтор — `changed: false`; аудит `report.resolve` |

Текст жалобы виден администратору — человек сам решил его отправить.

### Поддержка (`/api/v1/admin/support…`)

| Метод | Путь | Что делает |
|---|---|---|
| GET | `/support/summary` | `{ "open", "unread" }` — открытые чаты и чаты с непрочитанным для оператора (значок в меню, опрос раз в 30 с) |
| GET | `/support/conversations?status=open\|resolved\|all&unread=1&q=&page=` | список, свежие первыми (25 на страницу): `id`, `user_id`, `identifier` (маска), `status`, `unread`, `user_unread`, `last_message_at`, `last_sender`, `preview` (120 символов); `q` — телефон, почта или id (`%` и `_` буквально) |
| GET | `/support/conversations/{id}?before=\|after=&limit=` | `conversation`, `user` (маска, тариф, платформа/версия/ОС последней установки, `last_seen`), `diagnostics` (устройства с диагностикой клавиатуры и разрешений — как `devices` в `/users/{id}/diagnostics`; `null`, если недоступна), `messages`, `has_more` |
| POST | `/support/conversations/{id}/messages` | `{ "text" }` → `201 { "message" }`: ответ оператора, сообщения пользователя считаются прочитанными, уходит push; 60 в минуту на админа; аудит `support.reply` (только `length`) |
| POST | `/support/conversations/{id}/resolve` · `/reopen` | `{ "ok", "changed" }`; аудит `support.resolve` / `support.reopen` при изменении |
| POST | `/support/conversations/{id}/read` | отметить сообщения пользователя прочитанными |

Все POST — с `X-CSRF-Token`. Переписка доступна только здесь, в карточке пользователя
(`/users/{id}`) её нет. Операторов о новых сообщениях оповещает только админ-панель.

### Уведомления (`/api/v1/admin/notifications…`)

| Метод | Путь | Что делает |
|---|---|---|
| GET | `/notifications` | состояние (`status: { enabled, worker, fcm, email, link_hosts }`) и справочники формы: категории кампаний (`subscription`, `system`, `marketing`), экраны, языки (`content_locales`, `required_locales`, `fallback_locale: "ru"`), сегменты, фильтры, платформы, каналы, типы, лимиты |
| POST | `/notifications/audience/preview` | `{ audience, category }` → `{ preview: { matched_users, matched_devices, users, devices, android, ios, by_language, by_platform, exclusions, empty_reason, records, unresolved }, audience }`; только считает, 30 в минуту на админа |
| POST | `/notifications/test` | Как создание кампании с ключом идемпотентности. Сервер заменяет аудиторию на аккаунт с почтой текущего администратора и сохраняет ограничения акции. До 12 проверок в час |
| GET | `/notifications/campaigns?status=&page=&limit=` | список с live-статистикой |
| POST | `/notifications/campaigns` | создать (и при `send: true` — отправить); заголовок `Idempotency-Key` обязателен |
| GET | `/notifications/campaigns/{id}` | кампания + `stats` (в т.ч. `by_language`) + `errors: [{ code, count }]` |
| POST | `/notifications/campaigns/{id}/send` · `/cancel` | отправить черновик / отменить (неотправленные доставки отменяются, отправка «в полёте» не повторяется) |
| GET | `/notifications/deliveries?campaign_id=&user_id=&status=&platform=&channel=push\|email&type=&source=campaign\|automatic&locale=` | журнал доставок push и писем; `push` — отпечаток токена, на который ушла попытка |
| GET | `/notifications/devices?q=&user_id=&platform=&push_status=&auth=&app_version=` | реестр установок: только отпечаток токена и первые 8 символов `installation_id` |
| POST | `/notifications/reminders` | `{ "type": "keyboard_setup_incomplete", "audience": { "diagnostics": "keyboard_not_verified", "platforms": ["ios"] } }` → кампания с `notification_type` = тип напоминания (тексты `push.<type>.*` на четырёх языках, категория `system`); `Idempotency-Key` обязателен; аудитория — фильтр диагностики или `user_ids`/`emails` (иначе `400`); тип — `onboarding_incomplete`, `keyboard_setup_incomplete`, `clipboard_help`, `account_info`. Аудит `campaign.create` / `campaign.send` с `reminder_type` |
| GET | `/diagnostics?filter=&platform=&q=&page=&limit=` | отчёты диагностики: строки как в реестре устройств (замаскированный пользователь) + `diagnostics`; `counts` по фильтрам; `filter`: `setup_incomplete`, `keyboard_not_verified`, `paste_problems`, `full_access_disabled`, `notifications_disabled`, `unknown` (пусто или `all` — все) |
| GET | `/users/{id}/diagnostics` | `{ devices: [… + diagnostics], reminders: [{ type, send_count, last_sent_at, last_source, resolved_at }] }` |
| GET · POST | `/settings/reminders` | `{ current, defaults, ranges, types }`; тело POST — `{ enabled, types: { <type>: { cooldown_hours, max_sends } }, min_account_age_hours, quiet_start_hour, quiet_end_hour }` (все три типа); аудит `settings.reminders.update` |

Предпросмотр читает один снимок БД. `matched_users` включает активные аккаунты без
установок, если они подходят под фильтры; `users` и `devices` — только доступные для push.
`exclusions` — причина → `{ users, devices }`: `no_devices`, `token_inactive`,
`missing_token`, `disabled_in_app`, `permission_denied`, `provider_unavailable`,
`stale_device`, `category_not_opted_in`, `category_disabled`. У устройства одна основная
причина; уникальных людей нельзя суммировать между причинами. `empty_reason`:
`no_matching_users`, `no_devices` или `no_eligible_devices`. `records` — до 20 подходящих
устройств: внутренние `user_id`/`device_id`, замаскированный `user`, `platform`, `locale`,
отпечаток `push`; полного токена и клиентского installation ID нет. Анонимные установки
видны в реестре устройств, но не входят в кампании. Маркетинг требует opt-in.

`by_platform.ios` и `by_platform.android` содержат `matched_users`, `matched_devices`,
`users`, `devices` и `exclusions` в том же формате. Это объясняет ноль на одной платформе,
даже когда на другой есть получатели. Все счётчики учитывают текущие фильтры кампании;
аккаунты без установок и анонимные установки в разбиение по платформам не входят.
Один аккаунт с устройствами обеих платформ учитывается по одному разу на каждой из них,
но только один раз в общем `users` и в общем счётчике пользователей одной причины.

При отправке `recipient_count`, `device_count`, `recipient_snapshot_at` и строки outbox
фиксируются одной транзакцией; провайдер вызывается только рабочим процессом. Устройства,
добавленные позже, не попадут в эту отправку. Перед попыткой ещё раз проверяются аккаунт,
разрешение и категория. `status.fcm` означает настройку провайдера, а не проверку ключа
у Firebase и не подтверждённую доставку. Неизменённые API-клиенты могут отправить пустую
аудиторию (снимок 0, без push); админка блокирует подтверждение и объясняет причины.

Кампания:

```json
{ "name": "Осенняя новость", "category": "marketing", "fallback_locale": "ru",
  "title": { "kk": "Жаңалық", "ru": "Новость", "en": "News", "uz": "" },
  "body":  { "kk": "Жаңа мүмкіндік", "ru": "Новая функция", "en": "A new feature", "uz": "" },
  "link": "aireply://compose", "button": "open", "data": {},
  "audience": { "segment": "paid", "plan_ids": [], "subscription": "", "platforms": ["ios"],
                "languages": ["kk", "ru"], "quota": "", "user_ids": [], "emails": [] },
  "send": false }
```

- Текст — по языкам: у языка заполнены и заголовок (≤ 80), и текст (≤ 400), либо ничего;
  язык `fallback_locale` обязателен. Каждый получатель получает свой язык
  (`preferred_language` → язык устройства → язык аккаунта → `en`), пустой язык заменяется
  `fallback_locale`.
- Аудитория — только установки активных обычных аккаунтов; все условия через И:
  `segment` (`free` | `paid` | `demo`; `all` = без условия), `plan_ids` (тарифы из `GET /plans`),
  `subscription` (`active` — платный тариф действует, `expired` — был, сейчас нет), `platforms`,
  `languages` (язык уведомления), `quota` (`has_remaining` | `near_exhaustion` | `exhausted`,
  сегодняшний остаток по тому же порогу, что `quota_low`), `user_ids` + `emails` (≤ 500 вместе,
  конкретные люди). Неизвестное значение → `400` с `details.field` (`audience.segment`, …).
- Для произвольных текстов доступна только категория `marketing` (по умолчанию).
  Справочник и расчёт аудитории также сохраняют `subscription` и `system`.
  Служебные напоминания создаёт сервер из шаблонов через `/notifications/reminders`.
- В обеих панелях `button` задаётся на верхнем уровне запроса. Несовместимость
  с `link` даёт 400. В ответе администратора код хранится в `data.button`,
  в ответе маркетолога — в `button`. Передавать свой `data.button`,
  `data.marketing_image` или `data.conversation_id` в кампании нельзя.
- `audience.giveaway: true` требует публикации акции и двух согласий.
  Ссылка на `/giveaway`, кнопка `rules` и `image: true` автоматически включают
  этот фильтр. Название и тексты на всех языках не влияют на выбор аудитории.
  При копировании и тесте действуют те же проверки.
- `data` — до 10 строк, ключ `^[a-z][a-z0-9_]{0,31}$`. Служебные ключи (`nid`, `did`, `type`,
  `category`, `link`, `from`, `message_type`, …) и всё, что начинается с `google` или `gcm`
  (FCM отклонил бы сообщение целиком) → `400`, `details.field = data.<ключ>`.
- Повтор с тем же `Idempotency-Key` (`^[A-Za-z0-9_:.-]{8,128}$`) → та же кампания (`200`,
  `created: false`); тот же ключ с другим содержимым → `409 CONFLICT` (`details.field =
  "idempotency_key"`). Отправка с выключенным push → `409 PUSH_DISABLED`; чаще
  `RATE_PUSH_CAMPAIGNS_PER_HOUR` на админа → `429` с `retry_after_seconds`. Лимит тратит только
  вызов, который действительно ставит черновик в очередь; повтор уже отправленной — нет.
- Аудит: `campaign.create` (аудитория кратко: условия и `people` — число людей, без их
  адресов и id), `campaign.send`, `campaign.cancel`.
- У отменённой кампании итог тоже сохраняется в `final_stats`, когда её последняя отправка
  записана: после удаления доставок по сроку хранения статистика остаётся.
- `stats.provider_accepted` показывает принятые провайдером доставки,
  `stats.opened` — открытия push, `stats.read` — число аккаунтов, прочитавших
  сообщение. Прочтение с другого устройства повторно не засчитывается.

Ни один admin-эндпоинт не отдаёт текст сообщений — такой функции нет (исключение — текст
ответа в жалобе, который человек сам решил отправить, `GET /reports`).
`dashboard` → `series.product_events`: `[{ "label": "onboarding_completed", "value": 12 }, …]`.

## Служебное

`GET /healthz` — живость (`{ "ok": true }`, без имени окружения), `GET /readyz` — готовность (пинг БД).
`X-Request-ID` клиента принимается, только если это `[A-Za-z0-9-]{1,64}`; иначе сервер ставит свой.
С `TRUST_PROXY=true` IP клиента — последний адрес `X-Forwarded-For` (его добавил прокси),
`X-Real-IP` не используется. Симулятор (`/simulator`, `/api/v1/simulator/*`) регистрируется
только при `SIMULATOR_ENABLED=true` (по умолчанию — в development/test), иначе `404`.
