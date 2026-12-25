# Firebase release checklist

## 1.3.8 (58) · 2026-12-26

- Проверить production APNs только у основного таргета, Firebase и совпадение
  версий приложения, клавиатуры, виджета и Watch после экспорта.
- Для ленты требуются миграции 0048 и 0049 и флаг `features.notification_inbox`.
  Проверить отдельно [историю и кнопки](notifications.md#история-и-чтение).
- На разрешённом тестовом iPhone проверить привязку установки, согласие, одну
  доставку, нажатие и сохранность истории. Ответ FCM `validate_only` проверяет
  запрос. Для подтверждения доставки нужны наблюдение на устройстве или
  зарегистрированное открытие. Симулятор не проверяет APNs.
- Проверить обычный баннер и действие раскрытого уведомления. При повторном
  открытии из истории число нажатий на push не должно меняться.
- Перед запуском акции проверить действующие правила
  [Apple](https://developer.apple.com/app-store/review/guidelines/) и
  [Google Play](https://support.google.com/googleplay/android-developer/answer/9877032).
  Условия должны быть доступны участникам, маркетинговые push требуют согласия.

### Что проверено для 1.3.8

- В экспортированном IPA проверены подписи, production APNs, основной
  адрес сервера и подписи всех пяти действий на четырёх языках.
- На тестовом iPhone со сборкой 56 два сообщения через панель прошли
  весь путь от FCM до открытия и отметки чтения. Для веб-ссылки
  подтверждены изменение счётчика с 1 до 0 и успешный GET страницы.
- Персональное оповещение напрямую через FCM без идентификатора
  не проверяет историю. В 56 оно приводило к экрану ошибки.
  В 58 оно открывает историю без смены счётчика и перехода по чужой ссылке.
- На iOS 26.5 и 27.2 проверены переходы, защита от повторов, обновление
  при возврате в приложение и счётчик 1 → 2 → 3 → 2 → 0. На каждом
  симуляторе 1046 успешных тестов, один пропуск проверки Data Protection.
  На физическом устройстве остаётся проверить системную кнопку в 58.
- В первом релизе Android с историей отдельно проверить открытие
  `aireply://inbox`, действия, доступ к правилам и разбор `button`.

## Архив проверок от 2026-10-09

Статус: **production APNs настроен; iOS 1.0 (6) из main доступна в AI-Reply Internal; владелец развернул backend, публичные health/config возвращают 200 и push включён; реальные устройства ещё требуют проверки**.
Рабочая ветка: `notification`. Основной мануал: [FIREBASE_SETUP.md](FIREBASE_SETUP.md).

| Проверка | Статус / следующий шаг |
|---|---|
| Существующий проект | `ai-reply-4bf8f`, Sender ID `307300959376`, Spark; billing не менялся |
| Android registration | Готово: `kz.yerek.aireply`; настоящий `app/google-services.json` включён в Git |
| iOS registration | Готово: `kz.ai-reply.reply.keyboard.keyboard`; настоящий `Config/Firebase/GoogleService-Info.plist` включён в Git |
| Firebase SDK / подключение конфигов | Уже реализованы Claude; повторной интеграции нет; валидатор проходит |
| FCM HTTP v1 | Enabled; legacy API Disabled |
| Backend service account | `ai-reply-fcm-sender@ai-reply-4bf8f.iam.gserviceaccount.com`; только `roles/firebasecloudmessaging.admin` |
| Backend JSON | Создан с разрешения владельца, локально `ai-reply-back-end/secrets/firebase-service-account.json`, права `600`; Git и Docker исключают secrets |
| Server deployment | Владелец перенёс JSON и перезапустил Docker; production `-check` OK, логи сообщают о миграциях 0011–0014. Codex подтвердил публичные health/config HTTP 200, `demo_mode=false`, `payment_mode=off`, `installations=true`, `push_notifications=true`; реальная доставка ещё не проверена |
| Apple Team / App ID | Проверены в Developer portal: `2PK6339Q47` / основной bundle ID совпадают |
| Apple Push Notifications capability | Включена с разрешения владельца 9 октября; новый development profile содержит `aps-environment=development`, подписанный archive создан |
| APNs Production | Владелец зарегистрировал и скачал ключ `J2YCR8N32P`: только APNs, Production / Topic Specific / основной bundle. Защищённая копия `AI-Reply/Config/Secrets/APNs/AuthKey_J2YCR8N32P.p8`, права 600, вне Git. Firebase UI подтвердил production-ключ и Team `2PK6339Q47`; реальная доставка ещё не проверена |
| APNs Sandbox | Отдельный Sandbox-ключ ещё не настроен. Production-ключ используется для TestFlight, не для Debug push |
| Sign in with Apple | Capability присутствует в подписанном archive; backend audience правильный. Владелец создал отдельный Sign in with Apple key `F7Y9SJDM6R`, UI подтвердил сервис, локальная `.p8`-копия защищена и проверена OpenSSL. Скрипт добавления трёх Apple env подготовлен; активация на сервере и вход/удаление на iPhone ещё не проверены |
| Google iOS sign-in | Настоящий iOS OAuth client и reversed scheme встроены; владелец подтвердил совпадающий backend audience, публичный feature включён; вход на iPhone ещё не проверен. Google App Check enforcement не включён. Код запрашивает только базовый вход (`additionalScopes: nil`); для него Google допускает пользователей вне test-user list даже в Testing |
| Notification permissions | Существующие flows сохранены; реальная проверка Android 13+ и iPhone не выполнена |
| Backend regressions | 9 октября Codex: `go test ./... -count=1`, 17 тестируемых пакетов OK; предыдущий race-результат Claude сохранён в аудите |
| Android regressions | Claude: 512 tests, 0 failures; release Kotlin / lint / Google Services OK. Исторический результат; Android-код в текущем продолжении не менялся |
| iOS regressions | 9 октября Codex: `xcodebuild test`, 463 passed, 0 failed; iPhone 17 Pro iOS 26.4.1. Firebase plist, OAuth ID и URL scheme подтверждены в собранном app |
| Live push / logout / account deletion | Нужны отдельные тестовые устройства после настройки APNs/backend; живые кампании не отправлялись |
| Backend P1 review | Исправления Claude уже в `b111181`; повторные backend-тесты прошли. Требуется отдельный deployment владельцем с production env; на live server изменения не применялись Codex |
| Текущий iOS build number | 1.0 (6), одинаковый у приложения и расширения. App Store Connect: обработка завершена, сборка `9c00493c-0daf-40b4-b1ec-a7714730e206` в существующей AI-Reply Internal, статус «Тестируется», 90 дней. Создана 9 октября 14:22 |
| Distribution signing | Финальный archive из чистого main `468fd14` и App Store export успешны; strict-подписи приложения/расширения, profiles, App Group, keychain, Apple sign-in и production APNs проверены. Приватных ключей и `.env` в IPA нет |
| Live backend check | Только публичные GET: `/healthz` и `/api/v1/config` HTTP 200; env=staging, demo_mode=true, payment_mode=demo. Нет installations/push_notifications и других новых feature flags; deployment нового backend ещё необходим |
| App Store / Google Play | Поля приватности, production config, оператор/контакт и физические устройства ещё требуют проверки. Цель текущего этапа — TestFlight из финального main; public store review / release не выполнялись |

## Передача на второй ноутбук

1. Сохранить незакоммиченную работу Claude и проверить его историю; не заменять её этим checkout.
2. На чистой ветке `notification`: `git fetch origin` → `git pull --ff-only origin notification`.
3. Если Claude работает в другой ветке, изучить Firebase-коммит и перенести его через `git cherry-pick <commit>` с проверкой конфликтов. Не применять force push или reset.
4. Запустить `python3 tools/validate_firebase_config.py` из корня. Это локальная проверка идентификаторов и подключения, не тест доставки.
5. Серверный JSON и APNs `.p8` переносить отдельно защищённым каналом. Их нет в Git. Не создавать новые ключи ради переноса уже существующих.

Для следующего инженера: восстановленные Claude-коммиты и список 21 находки уже находятся в репозитории. Актуальный прогресс — в конце `STORE_RELEASE_AUDIT.md`; server env diff и порядок deployment — в `BACKEND_DEPLOYMENT_CHECKLIST.md`. Не применять старую временную recovery patch поверх готового `b111181`. Не считать исторические тесты проверкой новых изменений.

Google's [Audience documentation](https://support.google.com/cloud/answer/15549945?hl=en) documents the Testing exception for basic Sign in with Google. App Check [enforcement is a separate action](https://developers.google.com/identity/sign-in/ios/appcheck/enable-enforcement); it was not enabled during this continuation.
