import Foundation

/// Every user-visible string the AI reply flow needs, keyed by the APP's
/// interface language.
///
/// WHICH LANGUAGE, AND WHY. There are two languages in this product and they
/// answer different questions:
///
/// * the KEYBOARD LAYOUT decides what the character keys type, and what the
///   space and return keys are called - that is `KeyboardLabels`;
/// * the APP LANGUAGE decides what the PRODUCT says - template chips, Insert,
///   Regenerate, statuses and errors - which is this type.
///
/// They are deliberately not the same. A Kazakh user typing on the English
/// layout to write a Russian reply must still see "Кірістіру", because the
/// product is theirs and the layout is just a keyboard. Keying these strings to
/// the layout is exactly the bug this file used to have: the app was in Kazakh
/// and the chips read Friend / Client / Business / Work.
///
/// Resolved from a table rather than `NSLocalizedString` because the keyboard
/// extension has to show the language the user PICKED IN THE APP, which iOS
/// bundle lookup knows nothing about.
/// A one-tap phrasing of a reply INSTRUCTION.
///
/// Quick intents answer "how should I reply", which is a different question
/// from the one `ReplyTemplate` answers ("who am I replying to"). They are not
/// stored per user and never become saved configuration: tapping one writes its
/// `phrase` into the instruction field, where it can be edited, combined with
/// another intent, or deleted. The source message is never touched.
///
/// Phrases never carry the sender's gender («согласен» / «согласна»): the
/// same pill serves everyone, and the reply's own wording follows the
/// profile instead.
struct QuickIntent: Sendable, Equatable, Identifiable {
    let id: String
    /// What the pill says. Short enough to fit a keyboard-width row.
    let label: String
    /// What is written into the instruction field, in the app's language.
    let phrase: String
}

struct AIReplyStrings: Sendable {

    // Actions
    let generate: String
    let regenerate: String
    let insert: String
    let cancel: String
    let replaceExisting: String
    let appendToExisting: String
    let keepTyping: String
    /// Explicit, user-initiated clipboard read inside the composer.
    let pasteMessage: String
    let clearSource: String
    let back: String
    let editReply: String
    /// Shown on the primary button after a failure, so one tap retries with
    /// everything the user typed still there.
    let retry: String
    /// Title of the overflow menu that holds the quick intents which did not
    /// fit the row at this width in this language.
    let moreActions: String
    /// Expand / collapse the quoted source message.
    let showFullMessage: String
    let hideFullMessage: String
    /// Cancels a generation that is still running.
    let stop: String
    /// Leaves edit mode on the reply.
    let doneEditing: String
    /// Moving between the versions Regenerate produced.
    let previousVersion: String
    let nextVersion: String
    /// VoiceOver: "Version 2 of 3". Takes the position and the count.
    let versionPositionFormat: String
    /// VoiceOver for the character counter: takes the count and the limit.
    let characterCountFormat: String

    // Status
    let generating: String
    let draftTitle: String
    let sourceTitle: String
    let chooseTemplate: String
    /// Caption over the quoted source message.
    let copiedMessage: String
    /// Placeholder of the reply-instruction field. This is the sentence that
    /// tells the user the field is for what THEY want said, not for the reply.
    let instructionPlaceholder: String

    /// Placeholder of the message card once the copied message could not be
    /// read: the card takes typing instead.
    let typeSourceMessage: String

    // Errors
    let noSourceMessage: String
    /// iOS refused the paste. Names the setting with the words iOS itself
    /// uses in that language - the keyboard cannot open Settings - and the
    /// way round it: typing the message. The path is the one the app's own
    /// paste help (`pasteHelp.path`) names; iOS has no Uzbek, so Uzbek
    /// names the English labels.
    let pasteDenied: String
    /// Takes the limit, which the server publishes and an administrator can
    /// change: the sentence must never name a number the server no longer uses.
    let messageTooLongFormat: String
    /// Immediate, compact guidance beside the disabled Reply button. The
    /// copied message stays intact so the user can shorten it in place.
    let copiedMessageTooLongFormat: String
    /// Without Full Access a keyboard can neither read the clipboard nor reach
    /// the network, so this covers both - and is said before any request.
    let fullAccessRequired: String
    let notConfigured: String
    let offline: String
    let timedOut: String
    let authenticationFailed: String
    let rateLimited: String
    let emptyResponse: String
    let serviceUnavailable: String
    /// Backend mode only: the session is gone, and a keyboard extension cannot
    /// sign anybody in, so it says where to do it.
    let signInRequired: String
    /// Every available reply is spent, including the permanent balance.
    /// Promises no reset date: more can be bought.
    let quotaExhausted: String
    /// The same for a monthly limit.
    let monthlyQuotaExhausted: String
    /// What the KEYBOARD says after a daily or monthly limit, title then
    /// hint. It can neither sell anything nor open the app, so it says where
    /// to go; the app's own sheet offers the purchase.
    let limitReachedTitle: String
    let limitReachedHint: String
    /// The current terms are not accepted (or the consent was withdrawn).
    let consentRequired: String

    // Host-field conflict
    let hostFieldNotEmpty: String

    // Quick intents
    let quickIntents: [QuickIntent]

    /// Which table this is.
    let appLanguage: AppLanguage

    /// The "Create" mode: writing a new message from a description.
    var compose: ComposeStrings { ComposeStrings.forLanguage(appLanguage) }

    /// The suggestion strip and the instruction suggestion.
    var typing: TypingStrings { TypingStrings.forLanguage(appLanguage) }

    /// Reporting a generated text.
    var report: ReportStrings { ReportStrings.forLanguage(appLanguage) }

    /// Where unlimited Pro works and why it does not here.
    var pro: ProAccessStrings { ProAccessStrings.forLanguage(appLanguage) }

    static func forLanguage(_ language: AppLanguage) -> AIReplyStrings {
        switch language {
        case .english: return .english
        case .russian: return .russian
        case .kazakh:  return .kazakh
        case .uzbek:   return .uzbek
        }
    }

    /// Maps an error onto the sentence the user actually sees. Short, plain,
    /// actionable, and free of status codes, JSON and provider names.
    func message(for error: AIReplyError) -> String {
        switch error {
        case .noSourceMessage:            return noSourceMessage
        case .pasteDenied:                return pasteDenied
        case .messageTooLong(let limit):  return messageTooLong(limit: limit)
        case .fullAccessRequired:         return fullAccessRequired
        case .notConfigured:              return notConfigured
        case .offline:                    return offline
        case .timedOut:                   return timedOut
        case .cancelled:                  return ""
        case .authenticationFailed:       return signInRequired
        case .rateLimited:                return rateLimited
        case .quotaExhausted:             return quotaExhausted
        case .monthlyQuotaExhausted:      return monthlyQuotaExhausted
        case .consentRequired:            return consentRequired
        case .emptyResponse:              return emptyResponse
        case .serviceUnavailable:         return serviceUnavailable
        case .noInstruction:              return compose.noInstruction
        case .instructionTooLong(let limit): return compose.instructionTooLong(limit: limit)
        case .proDeviceLimit:             return pro.deviceLimit
        case .proDeviceRevoked:           return pro.deviceRevoked
        case .proDeviceIdentity:          return pro.deviceIdentity
        case .proOtherPlatform(let platforms): return pro.otherPlatform(platforms)
        }
    }

    /// What the keyboard shows for an error: `message(for:)`, except that a
    /// spent limit names the way out, which only the app offers.
    func keyboardMessage(for error: AIReplyError) -> String {
        switch error {
        case .quotaExhausted, .monthlyQuotaExhausted:
            return limitReachedTitle + "\n" + limitReachedHint
        case .proOtherPlatform(let platforms):
            return pro.otherPlatform(platforms) + "\n" + pro.otherPlatformHint
        default:
            return message(for: error)
        }
    }

    func messageTooLong(limit: Int) -> String {
        String(format: messageTooLongFormat, limit)
    }

    func copiedMessageTooLong(limit: Int) -> String {
        String(format: copiedMessageTooLongFormat, limit)
    }

    func versionPosition(_ position: Int, of count: Int) -> String {
        String(format: versionPositionFormat, position, count)
    }

    func characterCount(_ count: Int, limit: Int) -> String {
        String(format: characterCountFormat, count, limit)
    }

    private static let english = AIReplyStrings(
        generate: "Reply",
        regenerate: "Another reply",
        insert: "Insert",
        cancel: "Cancel",
        replaceExisting: "Replace",
        appendToExisting: "Add",
        keepTyping: "Cancel",
        pasteMessage: "Paste message",
        clearSource: "Clear message",
        back: "Back",
        editReply: "Edit reply",
        retry: "Try again",
        moreActions: "More",
        showFullMessage: "Show full message",
        hideFullMessage: "Collapse message",
        stop: "Stop",
        doneEditing: "Done",
        previousVersion: "Previous version",
        nextVersion: "Next version",
        versionPositionFormat: "Version %d of %d",
        characterCountFormat: "%d of %d characters",
        generating: "Generating…",
        draftTitle: "Your reply",
        sourceTitle: "Reply to",
        chooseTemplate: "Choose who you are replying to",
        copiedMessage: "Copied message",
        instructionPlaceholder: "How should I reply?",
        typeSourceMessage: "Type or paste the message you are replying to",
        noSourceMessage: "Copy a message first",
        pasteDenied: "iOS blocked the paste. Copy the message again or type it in. Or: Settings ▸ Reply AI ▸ Paste from Other Apps ▸ Allow.",
        messageTooLongFormat: "Message is too long. Copy up to %d characters.",
        copiedMessageTooLongFormat: "Copied text exceeds %d characters.",
        fullAccessRequired: "Turn on Full Access for Reply AI in iOS Settings to read copied text and get replies.",
        notConfigured: "Open the Reply AI app and finish setup first.",
        offline: "No internet connection.",
        timedOut: "That took too long. Try again.",
        authenticationFailed: "Your session could not be verified. Sign in again in the Reply AI app.",
        rateLimited: "Too many requests. Wait a moment and try again.",
        emptyResponse: "No reply came back. Try again.",
        serviceUnavailable: "The service is unavailable right now. Try again.",
        signInRequired: "Open the Reply AI app and sign in to keep replying.",
        quotaExhausted: "You have used all available replies.",
        monthlyQuotaExhausted: "Your reply balance is empty.",
        limitReachedTitle: "Reply limit reached",
        limitReachedHint: "Open Reply AI to buy more replies or choose a plan.",
        consentRequired: "Open Reply AI and accept the terms to use AI replies.",
        hostFieldNotEmpty: "There is already text in this field.",
        quickIntents: [
            QuickIntent(id: "agree", label: "Agree", phrase: "Reply that I agree."),
            QuickIntent(id: "decline", label: "Decline", phrase: "Decline politely."),
            QuickIntent(id: "details", label: "Ask details", phrase: "Ask for more details."),
            QuickIntent(id: "brief", label: "Briefly", phrase: "Keep the reply short."),
            QuickIntent(id: "professional", label: "Professional", phrase: "Answer professionally."),
            QuickIntent(id: "friendly", label: "Friendly", phrase: "Answer in a warm, friendly way."),
            QuickIntent(id: "thanks", label: "Thank them", phrase: "Thank them."),
            QuickIntent(id: "reschedule", label: "Another time", phrase: "Suggest a different time.")
        ],
        appLanguage: .english
    )

    private static let russian = AIReplyStrings(
        generate: "Ответить",
        regenerate: "Другой вариант",
        insert: "Вставить",
        cancel: "Отмена",
        replaceExisting: "Заменить",
        appendToExisting: "Добавить",
        keepTyping: "Отмена",
        pasteMessage: "Вставить сообщение",
        clearSource: "Очистить сообщение",
        back: "Назад",
        editReply: "Изменить ответ",
        retry: "Повторить",
        moreActions: "Ещё",
        showFullMessage: "Показать полностью",
        hideFullMessage: "Свернуть сообщение",
        stop: "Остановить",
        doneEditing: "Готово",
        previousVersion: "Предыдущий вариант",
        nextVersion: "Следующий вариант",
        versionPositionFormat: "Вариант %d из %d",
        characterCountFormat: "%d из %d символов",
        generating: "Создаю ответ…",
        draftTitle: "Ваш ответ",
        sourceTitle: "Ответ на",
        chooseTemplate: "Выберите, кому вы отвечаете",
        copiedMessage: "Скопированное сообщение",
        instructionPlaceholder: "Как ответить?",
        typeSourceMessage: "Введите или вставьте сообщение, на которое отвечаете",
        noSourceMessage: "Сначала скопируйте сообщение",
        pasteDenied: "iOS запретила вставку. Скопируйте сообщение ещё раз или введите вручную. Или: «Настройки» ▸ Reply AI ▸ «Вставка из других приложений» ▸ «Разрешать».",
        messageTooLongFormat: "Сообщение слишком длинное. Скопируйте не более %d символов.",
        copiedMessageTooLongFormat: "Скопировано больше %d символов.",
        fullAccessRequired: "Включите полный доступ для Reply AI в настройках iOS, чтобы читать скопированный текст и получать ответы.",
        notConfigured: "Откройте приложение Reply AI и завершите настройку.",
        offline: "Нет подключения к интернету.",
        timedOut: "Слишком долго. Попробуйте ещё раз.",
        authenticationFailed: "Не удалось проверить сессию. Войдите снова в приложении Reply AI.",
        rateLimited: "Слишком много запросов. Подождите немного.",
        emptyResponse: "Ответ не получен. Попробуйте ещё раз.",
        serviceUnavailable: "Сервис сейчас недоступен. Попробуйте позже.",
        signInRequired: "Откройте приложение Reply AI и войдите, чтобы продолжить.",
        quotaExhausted: "Доступные ответы закончились.",
        monthlyQuotaExhausted: "Баланс ответов исчерпан.",
        limitReachedTitle: "Лимит ответов исчерпан",
        limitReachedHint: "Откройте Reply AI, чтобы докупить ответы или выбрать тариф.",
        consentRequired: "Откройте Reply AI и примите условия, чтобы пользоваться AI-ответами.",
        hostFieldNotEmpty: "В этом поле уже есть текст.",
        quickIntents: [
            QuickIntent(id: "agree", label: "Согласиться", phrase: "Ответь согласием."),
            QuickIntent(id: "decline", label: "Отказать", phrase: "Вежливо откажи."),
            QuickIntent(id: "details", label: "Уточнить", phrase: "Уточни детали."),
            QuickIntent(id: "brief", label: "Коротко", phrase: "Ответь коротко."),
            QuickIntent(id: "professional", label: "По-деловому", phrase: "Ответь по-деловому."),
            QuickIntent(id: "friendly", label: "Дружелюбно", phrase: "Ответь тепло и дружелюбно."),
            QuickIntent(id: "thanks", label: "Поблагодарить", phrase: "Поблагодари."),
            QuickIntent(id: "reschedule", label: "Другое время", phrase: "Предложи другое время.")
        ],
        appLanguage: .russian
    )

    private static let kazakh = AIReplyStrings(
        generate: "Жауап беру",
        regenerate: "Басқа нұсқа",
        insert: "Кірістіру",
        cancel: "Бас тарту",
        replaceExisting: "Ауыстыру",
        appendToExisting: "Қосу",
        keepTyping: "Бас тарту",
        pasteMessage: "Хабарламаны қою",
        clearSource: "Хабарламаны тазалау",
        back: "Артқа",
        editReply: "Жауапты өңдеу",
        retry: "Қайталау",
        moreActions: "Тағы",
        showFullMessage: "Толық көрсету",
        hideFullMessage: "Хабарламаны жию",
        stop: "Тоқтату",
        doneEditing: "Дайын",
        previousVersion: "Алдыңғы нұсқа",
        nextVersion: "Келесі нұсқа",
        versionPositionFormat: "%d-нұсқа, барлығы %d",
        characterCountFormat: "%d / %d таңба",
        generating: "Жауап дайындалуда…",
        draftTitle: "Сіздің жауабыңыз",
        sourceTitle: "Хабарламаға жауап",
        chooseTemplate: "Кімге жауап беретініңізді таңдаңыз",
        copiedMessage: "Көшірілген хабарлама",
        instructionPlaceholder: "Қалай жауап беру керек?",
        typeSourceMessage: "Жауап беретін хабарламаны теріңіз не қойыңыз",
        noSourceMessage: "Алдымен хабарламаны көшіріңіз",
        pasteDenied: "iOS қоюға рұқсат бермеді. Хабарламаны қайта көшіріңіз не қолмен теріңіз. Не: «Реттеулер» ▸ Reply AI ▸ «Басқа қолданбалардан көшіріп қою» ▸ «Рұқсат бар».",
        messageTooLongFormat: "Хабарлама тым ұзын. %d таңбаға дейінгі мәтінді көшіріңіз.",
        copiedMessageTooLongFormat: "Көшірілген мәтін %d таңбадан ұзын.",
        fullAccessRequired: "Көшірілген мәтінді оқып, жауап алу үшін iOS баптауларында Reply AI пернетақтасына толық рұқсат беріңіз.",
        notConfigured: "Reply AI қолданбасын ашып, баптауды аяқтаңыз.",
        offline: "Интернет байланысы жоқ.",
        timedOut: "Тым ұзаққа созылды. Қайталап көріңіз.",
        authenticationFailed: "Сеанс расталмады. Reply AI қолданбасына қайта кіріңіз.",
        rateLimited: "Сұраныс тым көп. Сәл күте тұрыңыз.",
        emptyResponse: "Жауап келмеді. Қайталап көріңіз.",
        serviceUnavailable: "Қызмет қазір қолжетімсіз. Кейінірек көріңіз.",
        signInRequired: "Жалғастыру үшін Reply AI қолданбасын ашып, кіріңіз.",
        quotaExhausted: "Қолжетімді жауаптар таусылды.",
        monthlyQuotaExhausted: "Жауаптар балансы таусылды.",
        limitReachedTitle: "Жауап лимиті таусылды",
        limitReachedHint: "Қосымша жауап сатып алу не тариф таңдау үшін Reply AI қолданбасын ашыңыз.",
        consentRequired: "AI жауаптары үшін Reply AI қосымшасын ашып, шарттарды қабылдаңыз.",
        hostFieldNotEmpty: "Бұл өрісте мәтін бар.",
        quickIntents: [
            QuickIntent(id: "agree", label: "Келісу", phrase: "Келісетінімді жаз."),
            QuickIntent(id: "decline", label: "Бас тарту", phrase: "Сыпайы түрде бас тарт."),
            QuickIntent(id: "details", label: "Нақтылау", phrase: "Толығырақ сұра."),
            QuickIntent(id: "brief", label: "Қысқа", phrase: "Қысқа жауап бер."),
            QuickIntent(id: "professional", label: "Іскери", phrase: "Іскери тілмен жауап бер."),
            QuickIntent(id: "friendly", label: "Достық", phrase: "Жылы, достық үнмен жауап бер."),
            QuickIntent(id: "thanks", label: "Алғыс айту", phrase: "Алғыс айт."),
            QuickIntent(id: "reschedule", label: "Басқа уақыт", phrase: "Басқа уақыт ұсын.")
        ],
        appLanguage: .kazakh
    )

    private static let uzbek = AIReplyStrings(
        generate: "Javob berish",
        regenerate: "Boshqa variant",
        insert: "Kiritish",
        cancel: "Bekor qilish",
        replaceExisting: "Almashtirish",
        appendToExisting: "Qo‘shish",
        keepTyping: "Bekor qilish",
        pasteMessage: "Xabarni joylash",
        clearSource: "Xabarni tozalash",
        back: "Orqaga",
        editReply: "Javobni tahrirlash",
        retry: "Qayta urinish",
        moreActions: "Yana",
        showFullMessage: "To‘liq ko‘rsatish",
        hideFullMessage: "Xabarni yig‘ish",
        stop: "To‘xtatish",
        doneEditing: "Tayyor",
        previousVersion: "Oldingi variant",
        nextVersion: "Keyingi variant",
        versionPositionFormat: "%d-variant, jami %d",
        characterCountFormat: "%d / %d belgi",
        generating: "Javob tayyorlanmoqda…",
        draftTitle: "Javobingiz",
        sourceTitle: "Xabarga javob",
        chooseTemplate: "Kimga javob berayotganingizni tanlang",
        copiedMessage: "Nusxalangan xabar",
        instructionPlaceholder: "Qanday javob beraman?",
        typeSourceMessage: "Javob beradigan xabarni yozing yoki joylang",
        noSourceMessage: "Avval xabarni nusxalang",
        pasteDenied: "iOS joylashga ruxsat bermadi. Xabarni qayta nusxalang yoki qoʻlda yozing. Yoki: Settings ▸ Reply AI ▸ Paste from Other Apps ▸ Allow.",
        messageTooLongFormat: "Xabar juda uzun. %d belgigacha matnni nusxalang.",
        copiedMessageTooLongFormat: "Nusxalangan xabar %d belgidan uzun.",
        fullAccessRequired: "Nusxalangan matnni o‘qish va javob olish uchun iOS sozlamalarida Reply AI klaviaturasiga to‘liq ruxsat bering.",
        notConfigured: "Reply AI ilovasini ochib, sozlashni yakunlang.",
        offline: "Internet aloqasi yo‘q.",
        timedOut: "Juda uzoq davom etdi. Qayta urinib ko‘ring.",
        authenticationFailed: "Seansni tekshirib bo‘lmadi. Reply AI ilovasiga qayta kiring.",
        rateLimited: "So‘rovlar juda ko‘p. Biroz kutib qayta urinib ko‘ring.",
        emptyResponse: "Javob kelmadi. Qayta urinib ko‘ring.",
        serviceUnavailable: "Xizmat hozir mavjud emas. Keyinroq urinib ko‘ring.",
        signInRequired: "Davom etish uchun Reply AI ilovasini ochib, tizimga kiring.",
        quotaExhausted: "Mavjud javoblar tugadi.",
        monthlyQuotaExhausted: "Javoblar balansi tugadi.",
        limitReachedTitle: "Javoblar limiti tugadi",
        limitReachedHint: "Qo\u{02BB}shimcha javob sotib olish yoki tarif tanlash uchun Reply AI ilovasini oching.",
        consentRequired: "AI javoblar uchun Reply AI ilovasini ochib, shartlarni qabul qiling.",
        hostFieldNotEmpty: "Bu maydonda matn bor.",
        quickIntents: [
            QuickIntent(id: "agree", label: "Rozilik", phrase: "Rozi ekanimni yoz."),
            QuickIntent(id: "decline", label: "Rad etish", phrase: "Muloyim rad et."),
            QuickIntent(id: "details", label: "Aniqlashtirish", phrase: "Batafsil so‘ra."),
            QuickIntent(id: "brief", label: "Qisqa", phrase: "Qisqa javob ber."),
            QuickIntent(id: "professional", label: "Ishchan", phrase: "Ishchan uslubda javob ber."),
            QuickIntent(id: "friendly", label: "Do‘stona", phrase: "Iliq, do‘stona javob ber."),
            QuickIntent(id: "thanks", label: "Minnatdorchilik", phrase: "Minnatdorchilik bildir."),
            QuickIntent(id: "reschedule", label: "Boshqa vaqt", phrase: "Boshqa vaqt taklif qil.")
        ],
        appLanguage: .uzbek
    )
}

/// The words of the keyboard's typing help, by APP language like every
/// product string: the suggestion strip above the keys (smart correction) and
/// the cleaner version of an instruction offered after a pause.
///
/// The strip itself shows words, not labels; these are what VoiceOver says
/// about them, the quotation marks around the typed word, and the two states
/// of the instruction suggestion.
struct TypingStrings: Sendable {

    /// The typed word in the strip, in the language's own quotation marks:
    /// “…” in English, «…» in Russian, Kazakh and Uzbek - as on Android.
    let typedFormat: String
    /// VoiceOver for the quoted word in the strip: tapping keeps it as typed.
    let keepTypedFormat: String
    /// VoiceOver for the word the next space will put in place of the typed one.
    let correctionFormat: String
    /// VoiceOver for the suggested version of the instruction.
    let polishSuggestionFormat: String
    let polishSuggestionHint: String
    /// The chip after a suggestion was used: puts the user's text back.
    let undo: String
    let undoAccessibility: String

    func typed(_ word: String) -> String { String(format: typedFormat, word) }
    func keepTyped(_ word: String) -> String { String(format: keepTypedFormat, word) }
    func correction(_ word: String) -> String { String(format: correctionFormat, word) }
    func polishSuggestion(_ text: String) -> String { String(format: polishSuggestionFormat, text) }

    static func forLanguage(_ language: AppLanguage) -> TypingStrings {
        switch language {
        case .english: return .english
        case .russian: return .russian
        case .kazakh:  return .kazakh
        case .uzbek:   return .uzbek
        }
    }

    private static let english = TypingStrings(
        typedFormat: "\u{201C}%@\u{201D}",
        keepTypedFormat: "Keep as typed: %@",
        correctionFormat: "Autocorrection: %@",
        polishSuggestionFormat: "Suggested correction: %@",
        polishSuggestionHint: "Replaces your request with this version.",
        undo: "Undo",
        undoAccessibility: "Undo the correction"
    )

    private static let russian = TypingStrings(
        typedFormat: "«%@»",
        keepTypedFormat: "Оставить как есть: %@",
        correctionFormat: "Автоисправление: %@",
        polishSuggestionFormat: "Предлагаемое исправление: %@",
        polishSuggestionHint: "Заменит ваш запрос этим вариантом.",
        undo: "Отменить",
        undoAccessibility: "Отменить исправление"
    )

    private static let kazakh = TypingStrings(
        typedFormat: "«%@»",
        keepTypedFormat: "Жазылғандай қалдыру: %@",
        correctionFormat: "Автотүзету: %@",
        polishSuggestionFormat: "Ұсынылған түзету: %@",
        polishSuggestionHint: "Сұранысыңызды осы нұсқамен ауыстырады.",
        undo: "Қайтару",
        undoAccessibility: "Түзетуді қайтару"
    )

    private static let uzbek = TypingStrings(
        typedFormat: "«%@»",
        keepTypedFormat: "Yozilganicha qoldirish: %@",
        correctionFormat: "Avtotuzatish: %@",
        polishSuggestionFormat: "Taklif etilgan tuzatish: %@",
        polishSuggestionHint: "So‘rovingizni shu variant bilan almashtiradi.",
        undo: "Bekor qilish",
        undoAccessibility: "Tuzatishni bekor qilish"
    )
}

/// Unlimited Pro is sold per platform and serves one device: an App Store
/// purchase works on one iPhone, a Google Play purchase on one Android phone,
/// a website purchase on one computer. These sentences say why it does not
/// work on this device and what to do, by APP language like every product
/// string. The server's words for platforms are `ios`, `android`, `desktop`
/// and `macos`.
struct ProAccessStrings: Sendable {

    /// Another device of this kind already uses unlimited Pro.
    let deviceLimit: String
    let deviceRevoked: String
    let deviceIdentity: String
    /// Takes where the purchase works ("iPhone", "a computer", …).
    let otherPlatformFormat: String
    /// What the keyboard adds: the purchase itself is in the app.
    let otherPlatformHint: String
    let platformIOS: String
    let platformAndroid: String
    let platformDesktop: String
    let platformMac: String
    /// Joins two places: "iPhone and a computer".
    let and: String

    func otherPlatform(_ platforms: [String]) -> String {
        let names = platforms.compactMap { platform -> String? in
            switch platform {
            case "ios":     return platformIOS
            case "android": return platformAndroid
            case "desktop": return platformDesktop
            case "macos":   return platformMac
            default:        return nil
            }
        }
        let place: String
        switch names.count {
        case 0:  place = platformOther
        case 1:  place = names[0]
        default: place = names.dropLast().joined(separator: ", ") + " " + and + " " + names[names.count - 1]
        }
        return String(format: otherPlatformFormat, place)
    }

    /// A platform this build does not know yet.
    let platformOther: String

    static func forLanguage(_ language: AppLanguage) -> ProAccessStrings {
        switch language {
        case .english: return .english
        case .russian: return .russian
        case .kazakh:  return .kazakh
        case .uzbek:   return .uzbek
        }
    }

    private static let english = ProAccessStrings(
        deviceLimit: "Unlimited Pro is already in use on another device. To move it here, write to support.",
        deviceRevoked: "Unlimited Pro is off on this device. Write to support to get it back.",
        deviceIdentity: "This device could not be confirmed for Pro. Update the app or write to support.",
        otherPlatformFormat: "Your unlimited Pro is for %@ and does not work here. You can buy replies or a plan for this device.",
        otherPlatformHint: "Buy them in Reply AI.",
        platformIOS: "iPhone", platformAndroid: "Android", platformDesktop: "a computer", platformMac: "Mac",
        and: "and", platformOther: "another device"
    )

    private static let russian = ProAccessStrings(
        deviceLimit: "Безлимит Pro уже работает на другом устройстве. Чтобы перенести его сюда, напишите в поддержку.",
        deviceRevoked: "Безлимит Pro на этом устройстве отключён. Напишите в поддержку, чтобы вернуть его.",
        deviceIdentity: "Не удалось подтвердить устройство для Pro. Обновите приложение или напишите в поддержку.",
        otherPlatformFormat: "Безлимит Pro куплен для %@ и здесь не действует. Для этого устройства можно купить ответы или тариф.",
        otherPlatformHint: "Купить их можно в Reply AI.",
        platformIOS: "iPhone", platformAndroid: "Android", platformDesktop: "компьютера", platformMac: "Mac",
        and: "и", platformOther: "другого устройства"
    )

    private static let kazakh = ProAccessStrings(
        deviceLimit: "Pro шексіз жоспары басқа құрылғыда қолданылуда. Оны осында ауыстыру үшін қолдау қызметіне жазыңыз.",
        deviceRevoked: "Бұл құрылғыда Pro шексіз жоспары өшірілген. Қайтару үшін қолдау қызметіне жазыңыз.",
        deviceIdentity: "Құрылғыны Pro үшін растау мүмкін болмады. Қолданбаны жаңартыңыз немесе қолдау қызметіне жазыңыз.",
        otherPlatformFormat: "Pro шексіз жоспарыңыз %@ үшін, мұнда жұмыс істемейді. Бұл құрылғыға жауаптар немесе тариф сатып алуға болады.",
        otherPlatformHint: "Оларды Reply AI қолданбасында сатып алыңыз.",
        platformIOS: "iPhone", platformAndroid: "Android", platformDesktop: "компьютер", platformMac: "Mac",
        and: "және", platformOther: "басқа құрылғы"
    )

    private static let uzbek = ProAccessStrings(
        deviceLimit: "Cheksiz Pro boshqa qurilmada ishlatilmoqda. Uni bu yerga o\u{02BB}tkazish uchun qo\u{02BB}llab-quvvatlash xizmatiga yozing.",
        deviceRevoked: "Bu qurilmada cheksiz Pro o\u{02BB}chirilgan. Uni qaytarish uchun qo\u{02BB}llab-quvvatlash xizmatiga yozing.",
        deviceIdentity: "Qurilmani Pro uchun tasdiqlab bo\u{02BB}lmadi. Ilovani yangilang yoki qo\u{02BB}llab-quvvatlash xizmatiga yozing.",
        otherPlatformFormat: "Cheksiz Pro tarifingiz %@ uchun, bu yerda ishlamaydi. Bu qurilma uchun javoblar yoki tarif sotib olish mumkin.",
        otherPlatformHint: "Ularni Reply AI ilovasida sotib oling.",
        platformIOS: "iPhone", platformAndroid: "Android", platformDesktop: "kompyuter", platformMac: "Mac",
        and: "va", platformOther: "boshqa qurilma"
    )
}

/// The words of reporting a generated text, by APP language like every
/// product string: the Report control under a reply or a written message,
/// the reasons the server takes, and what is said afterwards. The app's own
/// report sheet uses the same table, so both say the same thing.
struct ReportStrings: Sendable {

    let report: String
    private(set) var title: String
    let offensive: String
    let harmful: String
    let falseInfo: String
    let wrongLanguage: String
    let other: String
    /// The switch that sends the reply's text along (on by default).
    private(set) var includeText: String
    let send: String
    private(set) var thanks: String
    let failed: String
    /// Create mode writes a message, not a reply: the title, the switch and
    /// the thanks name the message there.
    let messageTitle: String
    let messageIncludeText: String
    let messageThanks: String

    /// The table for a report's mode: Create names the message, Reply keeps
    /// the reply's words.
    func forMode(_ mode: AIReport.Mode) -> ReportStrings {
        guard mode == .compose else { return self }
        var words = self
        words.title = messageTitle
        words.includeText = messageIncludeText
        words.thanks = messageThanks
        return words
    }

    func reason(_ reason: AIReport.Reason) -> String {
        switch reason {
        case .offensive:     return offensive
        case .harmful:       return harmful
        case .falseInfo:     return falseInfo
        case .wrongLanguage: return wrongLanguage
        case .other:         return other
        }
    }

    static func forLanguage(_ language: AppLanguage) -> ReportStrings {
        switch language {
        case .english: return .english
        case .russian: return .russian
        case .kazakh:  return .kazakh
        case .uzbek:   return .uzbek
        }
    }

    private static let english = ReportStrings(
        report: "Report",
        title: "Report this reply",
        offensive: "Offensive or hateful",
        harmful: "Harmful or dangerous",
        falseInfo: "False information",
        wrongLanguage: "Wrong language",
        other: "Something else",
        includeText: "Send the reply text with the report",
        send: "Send report",
        thanks: "Thanks. We'll review this reply.",
        failed: "Couldn't send the report. Try again.",
        messageTitle: "Report this message",
        messageIncludeText: "Send the message text with the report",
        messageThanks: "Thanks. We'll review this message."
    )

    private static let russian = ReportStrings(
        report: "Пожаловаться",
        title: "Пожаловаться на ответ",
        offensive: "Оскорбительный",
        harmful: "Вредный или опасный",
        falseInfo: "Ложная информация",
        wrongLanguage: "Не тот язык",
        other: "Другое",
        includeText: "Отправить текст ответа вместе с жалобой",
        send: "Отправить",
        thanks: "Спасибо, мы проверим этот ответ.",
        failed: "Не удалось отправить жалобу. Попробуйте ещё раз.",
        messageTitle: "Пожаловаться на сообщение",
        messageIncludeText: "Отправить текст сообщения вместе с жалобой",
        messageThanks: "Спасибо, мы проверим это сообщение."
    )

    private static let kazakh = ReportStrings(
        report: "Шағымдану",
        title: "Жауапқа шағым",
        offensive: "Қорлайтын",
        harmful: "Зиянды не қауіпті",
        falseInfo: "Жалған ақпарат",
        wrongLanguage: "Тілі дұрыс емес",
        other: "Басқа",
        includeText: "Жауап мәтінін шағыммен бірге жіберу",
        send: "Жіберу",
        thanks: "Рақмет, бұл жауапты тексереміз.",
        failed: "Шағымды жіберу мүмкін болмады. Қайталап көріңіз.",
        messageTitle: "Хабарламаға шағым",
        messageIncludeText: "Хабарлама мәтінін шағыммен бірге жіберу",
        messageThanks: "Рақмет, бұл хабарламаны тексереміз."
    )

    private static let uzbek = ReportStrings(
        report: "Shikoyat qilish",
        title: "Javob ustidan shikoyat",
        offensive: "Haqoratli",
        harmful: "Zararli yoki xavfli",
        falseInfo: "Notoʻgʻri maʼlumot",
        wrongLanguage: "Til notoʻgʻri",
        other: "Boshqa",
        includeText: "Javob matnini shikoyat bilan birga yuborish",
        send: "Yuborish",
        thanks: "Rahmat, bu javobni tekshiramiz.",
        failed: "Shikoyatni yuborib boʻlmadi. Qayta urinib koʻring.",
        messageTitle: "Xabar ustidan shikoyat",
        messageIncludeText: "Xabar matnini shikoyat bilan birga yuborish",
        messageThanks: "Rahmat, bu xabarni tekshiramiz."
    )
}
