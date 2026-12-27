package web

import (
	"fmt"
	"html/template"
	"strings"

	"github.com/aireply/ai-reply-back-end/config"
	"github.com/aireply/ai-reply-back-end/internal/notifications"
)

// LEGAL TEXTS. The public offer and the privacy policy are rendered from
// here in four languages. Everything that depends on the deployment comes from
// the configuration: the operator (LEGAL_OPERATOR_NAME / _DETAILS, shown only
// when set — no entity is ever made up), the contact address (CONTACT_EMAIL;
// without it the support page is named instead, production requires it), the
// retention windows the server actually applies (RETENTION_*) and whether
// deleting an account revokes Sign in with Apple (APPLE_TEAM_ID / _KEY_ID /
// _PRIVATE_KEY; without the key the texts promise only what the person can do
// in their Apple ID settings). Consent versioning is reviewed separately:
// changing legal.PrivacyVersion or legal.TermsVersion makes every account
// accept again before AI replies work. Website purchase conditions must be
// presented at checkout without silently invalidating mobile AI consent.

// legalInfo — заң мәтіндеріне баптаудан келетін мәндер.
type legalInfo struct {
	OperatorName    string
	OperatorDetails string
	ContactEmail    string
	SupportURL      string
	DeletionURL     string
	Retention       config.Retention
	// NotificationDays — RETENTION_NOTIFICATIONS_DAYS (аяқталған жеткізулер).
	NotificationDays int
	// NotificationRowDays — хабарламалардың өзі: кемінде notifications.MinNotificationRetentionDays
	// (бір оқиғаға бір хабарлама кепілі); 0 — өшірілмейді.
	NotificationRowDays int
	// AppleRevocation — тіркелгі жойылғанда Sign in with Apple токені кері қайтарыла ма.
	AppleRevocation bool
}

func (s *Server) legalInfo() legalInfo {
	base := s.cfg.App.PublicBaseURL
	return legalInfo{
		OperatorName:        s.cfg.Legal.OperatorName,
		OperatorDetails:     s.cfg.Legal.OperatorDetails,
		ContactEmail:        s.cfg.App.ContactEmail(),
		SupportURL:          base + "/support",
		DeletionURL:         base + "/account/delete",
		Retention:           s.cfg.Retention,
		NotificationDays:    s.cfg.Push.RetentionDays,
		NotificationRowDays: notificationRowDays(s.cfg.Push.RetentionDays),
		AppleRevocation:     s.cfg.OAuth.AppleRevocation(),
	}
}

// notificationRowDays — хабарлама жолдары қанша күн сақталады (жеткізулерден ұзағырақ болуы мүмкін).
func notificationRowDays(days int) int {
	if days <= 0 {
		return 0
	}
	return max(days, notifications.MinNotificationRetentionDays)
}

// legalWords — тілге тәуелді шағын бөліктер (оператор, байланыс, мерзім).
type legalWords struct {
	operator    string // %s — LEGAL_OPERATOR_NAME
	details     string // %s — LEGAL_OPERATOR_DETAILS
	noOperator  string
	contact     string // %s — пошта
	contactPage string // %s — қолдау беті
	// writeTo / usePage — сөйлемнің соңы: «… хабарласыңыз».
	writeTo string
	usePage string
	// after — «N күннен кейін»; never — мерзімі 0 болғанда.
	after func(days int) string
	never string
}

var words = map[string]legalWords{
	"en": {
		operator: "The service is operated by %s.", details: "Operator details: %s.",
		noOperator: "In this policy “Reply AI”, “we” and “us” mean the operator of the service.",
		contact:    "Contact: %s.", contactPage: "Contact: the support page %s.",
		writeTo: "write to %s", usePage: "use the support page %s",
		after: func(n int) string {
			if n == 1 {
				return "after 1 day"
			}
			return fmt.Sprintf("after %d days", n)
		},
		never: "not removed automatically",
	},
	"ru": {
		operator: "Оператор сервиса — %s.", details: "Реквизиты: %s.",
		noOperator: "В этой политике «Reply AI» и «мы» означают оператора сервиса.",
		contact:    "Контакты: %s.", contactPage: "Контакты: страница поддержки %s.",
		writeTo: "напишите на %s", usePage: "воспользуйтесь страницей поддержки %s",
		after: func(n int) string { return fmt.Sprintf("через %d %s", n, russianDays(n)) },
		never: "не удаляются автоматически",
	},
	"kk": {
		operator: "Сервис операторы — %s.", details: "Деректемелері: %s.",
		noOperator: "Бұл саясатта «Reply AI» және «біз» деген сөздер сервис операторын білдіреді.",
		contact:    "Байланыс: %s.", contactPage: "Байланыс: %s қолдау беті.",
		writeTo: "%s мекенжайына жазыңыз", usePage: "%s қолдау бетін пайдаланыңыз",
		after: func(n int) string { return fmt.Sprintf("%d күннен кейін", n) },
		never: "автоматты түрде жойылмайды",
	},
	"uz": {
		operator: "Xizmat operatori — %s.", details: "Rekvizitlar: %s.",
		noOperator: "Ushbu siyosatda «Reply AI» va «biz» soʻzlari xizmat operatorini anglatadi.",
		contact:    "Aloqa: %s.", contactPage: "Aloqa: %s yordam sahifasi.",
		writeTo: "%s manziliga yozing", usePage: "%s yordam sahifasidan foydalaning",
		after: func(n int) string { return fmt.Sprintf("%d kundan keyin", n) },
		never: "avtomatik oʻchirilmaydi",
	},
}

// wordsFor — тілдің бөліктері; белгісіз тіл — ағылшынша.
func wordsFor(locale string) legalWords {
	if w, ok := words[locale]; ok {
		return w
	}
	return words["en"]
}

// russianDays — «день / дня / дней» санға қарай.
func russianDays(n int) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return "день"
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return "дня"
	default:
		return "дней"
	}
}

func (w legalWords) period(days int) string {
	if days <= 0 {
		return w.never
	}
	return w.after(days)
}

// who — оператор (берілсе) және байланыс сөйлемдері.
func (w legalWords) who(info legalInfo, withoutOperator bool) string {
	var parts []string
	switch {
	case info.OperatorName != "":
		parts = append(parts, fmt.Sprintf(w.operator, info.OperatorName))
	case withoutOperator:
		parts = append(parts, w.noOperator)
	}
	if info.OperatorDetails != "" {
		parts = append(parts, fmt.Sprintf(w.details, info.OperatorDetails))
	}
	if info.ContactEmail != "" {
		parts = append(parts, fmt.Sprintf(w.contact, info.ContactEmail))
	} else {
		parts = append(parts, fmt.Sprintf(w.contactPage, info.SupportURL))
	}
	return strings.Join(parts, " ")
}

// reach — «… мекенжайына жазыңыз» не «… қолдау бетін пайдаланыңыз».
func (w legalWords) reach(info legalInfo) string {
	if info.ContactEmail != "" {
		return fmt.Sprintf(w.writeTo, info.ContactEmail)
	}
	return fmt.Sprintf(w.usePage, info.SupportURL)
}

// contactValue — офертадағы байланыс: пошта не қолдау беті.
func (w legalWords) contactValue(locale string, info legalInfo) string {
	if info.ContactEmail != "" {
		return info.ContactEmail
	}
	switch locale {
	case "ru":
		return "страница поддержки " + info.SupportURL
	case "kk":
		return info.SupportURL + " қолдау беті"
	case "uz":
		return info.SupportURL + " yordam sahifasi"
	default:
		return "the support page " + info.SupportURL
	}
}

// offerer — офертаны ұсынушы (тек LEGAL_OPERATOR_NAME берілсе).
func offerer(locale string, info legalInfo) string {
	if info.OperatorName == "" {
		return ""
	}
	phrase := map[string]string{
		"en": " The offer is made by %s.", "ru": " Оферту предлагает %s.",
		"kk": " Офертаны ұсынушы — %s.", "uz": " Ofertani taklif qiluvchi — %s.",
	}[locale]
	out := fmt.Sprintf(phrase, info.OperatorName)
	if info.OperatorDetails != "" {
		out += " " + fmt.Sprintf(words[locale].details, info.OperatorDetails)
	}
	return out
}

func termsBody(locale string, info legalInfo) string {
	sections := map[string][][2]string{}
	for _, l := range []string{"kk", "ru", "en", "uz"} {
		contact, by := words[l].contactValue(l, info), offerer(l, info)
		switch l {
		case "kk":
			sections[l] = [][2]string{
				{"1. Жалпы ережелер", "Бұл құжат Reply AI цифрлық қызметін — мобильді қосымшаны, оның пернетақтасын және осы сайтты — пайдалану туралы жария оферта болып табылады. «Қабылдаймын» түймесін басу, тіркелу немесе қызметті пайдалану осы офертаның толық акцепті болып саналады." + by},
				{"2. Қызмет", "Reply AI — мессенджерлерге арналған жауап пен хабарлама жобаларын жасауға көмектесетін мобильді қосымша мен пернетақта. Мәтінді Құпиялық саясатында сипатталғандай OpenAI-дың AI моделі автоматты түрде жазады; қызмет мәтінді пайдаланушы әрекетінсіз алушыға жібермейді."},
				{"3. Есептік жазба", "Кіру Apple, Google арқылы немесе поштаға келетін бір реттік код арқылы орындалады. Пайдаланушы өз құрылғысы мен есептік жазбасына қолжетімділіктің қауіпсіздігіне жауап береді. Есептік жазбаны кез келген уақытта қосымшада немесе аккаунтты жою бетінде (" + info.DeletionURL + ") жоюға болады."},
				{"4. Тарифтер мен төлем", strings.Join([]string{
					"Жаңа аккаунтқа 10 тегін жауап бір рет беріледі. Олардың жарамдылық мерзімі шектелмеген және бұл күн сайын жаңаратын лимит емес. Нақты қалдық аккаунтта, қосымшада және пернетақтада көрсетіледі.",
					"Қолжетімді ақылы ұсыныстың бағасы, валютасы, жауап саны, мерзімі мен лимиттері сатып алуды растағанға дейін көрсетіледі. App Store не Google Play арқылы сатып алуларға тиісті дүкеннің төлем, жазылымды ұзарту және қайтару ережелері қолданылады.",
					"Base тұрақты балансына есептелген жауаптардың мерзімі шектелмейді. Пайдаланылмаған жауаптар жиналады және жазылым тоқтатылғаннан, мерзімі аяқталғаннан немесе тариф өзгергеннен кейін де қолжетімді болады. Жазылым аяқталғанда жаңа жауаптар есептелмейді; Pro шексіз қолжетімділігі тек төленген кезеңде жарамды.",
					"Сайттағы төлем қолжетімді болса, Банк ЦентрКредит (BCC) арқылы бір реттік жауап пакетін сатып алуға болады. Бұл жазылым емес, автоматты түрде қайта төлем алынбайды. Жауаптардың пайдалану мерзімі шектелмейді, сатып алынған пакеттердің қалдығы қосылады. Баланс сайтта, қосымшада және пернетақтада бір аккаунтпен кіргенде ғана ортақ болады.",
					"Сайтта Base/Pro жазылымы қолжетімді болса, оның бағасы мен 30 немесе 365 күндік кезеңі төлем алдында көрсетіледі. Автоматты ұзарту бөлек келісіммен ғана қосылады және карта мерзімімен (бес жылдан аспайды) шектеледі. Келесі төлемдерді жеке кабинетте тоқтатуға болады; төленген кезең сақталады. Банкке жіберілген төлем әлі аяқталуы мүмкін.",
					"Жауаптар сервер банктен сәтті төлемнің түпкілікті растауын алғаннан кейін ғана қосылады. Банктің бетінен сайтқа қайту өздігінен төлемді растамайды.",
					"Карта нөмірі мен CVC банктің қорғалған төлем бетінде енгізіледі және Reply AI серверіне түспейді. Ұзартуға келісім берілсе, Reply AI сол келісімнің аяқталу күнін сақтайды.",
					"Сайттағы сатып алудың төлемі немесе қайтарымы туралы сұрақтар: " + contact + ". Дүкен арқылы сатып алудың қайтарымы сол дүкеннің ережелерімен қаралады.",
				}, "\n")},
				{"5. Пайдалану шарттары", "Қызметті заңсыз, зиянды, алдамшы контент жасауға немесе басқа тұлғалардың құқықтарын бұзуға пайдалануға болмайды. Елеулі бұзушылық кезінде қолжетімділік шектелуі мүмкін."},
				{"6. Жауапкершілік", "Жасалған мәтін — тек жоба. AI қателесуі мүмкін: деректерді, аттарды, бағалар мен күндерді тексеріңіз. Пайдаланушы мәтінді жіберер алдында тексереді және жіберілген мазмұнға өзі жауап береді. Қызмет үздіксіз немесе қатесіз жұмыс істейтініне кепілдік берілмейді."},
				{"7. Деректер мен зияткерлік құқықтар", "Дербес деректер бөлек Құпиялық саясатына сәйкес өңделеді. Қосымшаға, дизайнға және бағдарламалық кодқа құқықтар Reply AI құқық иесіне тиесілі; пайдаланушыға жеке пайдалану үшін шектеулі құқық беріледі."},
				{"8. Өзгерту және тоқтату", "Офертаның жаңа редакциясы осы бетте жарияланады. Ол AI өңдеу ережелерін өзгертсе, қосымша оны қайта қабылдауды сұрайды. Пайдаланушы қызметті пайдалануды кез келген уақытта тоқтатып, есептік жазбасын жоя алады; офертаны елеулі бұзған жағдайда қолжетімділік шектелуі мүмкін."},
				{"9. Байланыс", "Оферта немесе есептік жазба бойынша сұрақтар: " + contact + "."},
			}
		case "ru":
			sections[l] = [][2]string{
				{"1. Общие положения", "Настоящий документ является публичной офертой на использование цифрового сервиса Reply AI: мобильного приложения, его клавиатуры и этого сайта. Нажатие кнопки согласия, регистрация или использование сервиса означают полный и безоговорочный акцепт оферты." + by},
				{"2. Предмет оферты", "Reply AI предоставляет мобильное приложение и клавиатуру для подготовки черновиков ответов и сообщений в мессенджерах. Тексты автоматически пишет AI-модель OpenAI, как описано в Политике конфиденциальности; сервис не отправляет их получателю без действия пользователя."},
				{"3. Аккаунт", "Вход выполняется через Apple, Google или по одноразовому коду, который приходит на почту. Пользователь отвечает за сохранность доступа к своему устройству и аккаунту. Удалить аккаунт можно в любой момент в приложении или на странице удаления аккаунта (" + info.DeletionURL + ")."},
				{"4. Тарифы и оплата", strings.Join([]string{
					"Новому аккаунту один раз предоставляются 10 бесплатных ответов без срока действия. Это не ежедневный лимит и он не обновляется каждый день. Фактический остаток показан в аккаунте, приложении и клавиатуре.",
					"Цена, валюта, количество ответов, срок и лимиты доступного платного предложения показаны до подтверждения покупки. Для покупок через App Store или Google Play действуют правила соответствующего магазина, включая оплату, продление подписок и возврат.",
					"Ответы, начисленные на постоянный баланс Base, не имеют срока действия. Неиспользованный остаток накапливается и остаётся доступным после отмены, окончания подписки или смены тарифа. Окончание подписки прекращает будущие начисления; безлимитный доступ Pro действует только в оплаченный период.",
					"Когда оплата на сайте доступна, через Банк ЦентрКредит (BCC) можно купить разовый пакет ответов. Это не подписка: автоматических повторных списаний нет. Ответы не имеют срока действия, остатки купленных пакетов складываются. Общий баланс сайта, приложения и клавиатуры доступен только при входе в один и тот же аккаунт.",
					"Если на сайте доступна подписка Base/Pro, её цена и период 30 или 365 дней показываются до оплаты. Автопродление включается только с отдельного согласия и ограничено сроком карты (не более пяти лет). Будущие списания можно отключить в кабинете; оплаченный период сохраняется. Уже отправленный банку платёж может завершиться.",
					"Ответы зачисляются только после получения сервером окончательного подтверждения успешной оплаты от банка. Возвращение с банковской страницы на сайт само по себе не подтверждает оплату.",
					"Номер карты и CVC вводятся на защищённой платёжной странице банка и не поступают на сервер Reply AI. При согласии на продление Reply AI сохраняет дату окончания этого согласия.",
					"По вопросам оплаты и возврата покупок на сайте обращайтесь в поддержку: " + contact + ". Возврат покупок через магазин рассматривается по правилам этого магазина.",
				}, "\n")},
				{"5. Правила использования", "Запрещено использовать сервис для незаконного, вредоносного или вводящего в заблуждение контента и нарушения прав третьих лиц. При существенном нарушении доступ может быть ограничен."},
				{"6. Ответственность", "Сгенерированный текст является черновиком. AI может ошибаться: проверяйте факты, имена, цены и даты. Пользователь проверяет текст до отправки и самостоятельно отвечает за отправленное содержание. Бесперебойная и безошибочная работа сервиса не гарантируется."},
				{"7. Данные и интеллектуальные права", "Персональные данные обрабатываются по отдельной Политике конфиденциальности. Права на приложение, дизайн и программный код принадлежат правообладателю Reply AI; пользователю предоставляется ограниченное право личного использования."},
				{"8. Изменение и прекращение", "Новая редакция оферты публикуется на этой странице. Если она меняет правила AI-обработки, приложение попросит принять её снова. Пользователь может в любой момент прекратить использование сервиса и удалить аккаунт; при существенном нарушении оферты доступ может быть ограничен."},
				{"9. Контакты", "Вопросы по оферте или аккаунту: " + contact + "."},
			}
		case "en":
			sections[l] = [][2]string{
				{"1. General", "This document is a public offer governing use of the Reply AI digital service: the mobile app, its keyboard and this website. Selecting the consent control, registering, or using the service constitutes full acceptance of this offer." + by},
				{"2. Service", "Reply AI provides a mobile app and keyboard that prepare draft replies and messages for messengers. The texts are written automatically by an AI model of OpenAI, as described in the Privacy Policy, and are never sent to a recipient without a user action."},
				{"3. Account", "You sign in with Apple, Google or a one-time code sent to your e-mail. You are responsible for keeping access to your device and account secure. You can delete the account at any time in the app or on the account deletion page (" + info.DeletionURL + ")."},
				{"4. Plans and payment", strings.Join([]string{
					"A new account receives 10 free replies once, with no expiry. This is not a daily allowance and does not reset each day. Your actual balance is shown in your account, the app and the keyboard.",
					"The price, currency, reply quantity, term and limits of an available paid offer are shown before you confirm a purchase. Purchases through the App Store or Google Play follow the respective store's rules, including payment, subscription renewal and refunds.",
					"Replies credited to the permanent Base balance do not expire. Unused replies accumulate and remain available after cancellation, subscription expiry or a plan change. The end of the subscription stops future grants; unlimited Pro access lasts only for the paid period.",
					"When website payments are available, you can buy a one-time reply pack through Bank CenterCredit (BCC). This is not a subscription and has no automatic recurring charges. The replies do not expire, and the balances of purchased packs accumulate. The website, app and keyboard share a balance only when you sign in to the same account.",
					"When Base/Pro subscriptions are available on the website, the price and 30- or 365-day period are shown before payment. Automatic renewal requires separate consent and ends by the card expiry date (up to five years). Cancel future charges in your account; already paid access remains available. A payment already submitted to the bank may still complete.",
					"Replies are added only after the server receives final confirmation of successful payment from the bank. Returning from the bank's page to the website does not by itself confirm payment.",
					"The card number and CVC are entered on the bank's secure payment page and do not reach the Reply AI server. If you consent to renewal, Reply AI stores the end date of that consent.",
					"For questions about website payments or refunds, contact support: " + contact + ". Refunds for store purchases follow that store's rules.",
				}, "\n")},
				{"5. Acceptable use", "The service must not be used for illegal, harmful, or deceptive content or to violate third-party rights. Access may be restricted for a material violation."},
				{"6. Responsibility", "Generated text is a draft. AI can be wrong: check facts, names, prices and dates. You review the text before sending it and remain responsible for what you send. Uninterrupted or error-free operation is not guaranteed."},
				{"7. Data and intellectual property", "Personal data is handled under the separate Privacy Policy. Rights in the app, design, and software belong to the Reply AI rights holder; users receive a limited right of personal use."},
				{"8. Changes and termination", "A new version of this offer is published on this page. If it changes the rules for AI processing, the app asks you to accept it again. You may stop using the service and delete your account at any time; access may be restricted for a material violation of this offer."},
				{"9. Contact", "Questions about this offer or your account: " + contact + "."},
			}
		case "uz":
			sections[l] = [][2]string{
				{"1. Umumiy qoidalar", "Ushbu hujjat Reply AI raqamli xizmatidan — mobil ilova, uning klaviaturasi va ushbu saytdan — foydalanish boʻyicha ommaviy ofertadir. Rozilik tugmasini bosish, roʻyxatdan oʻtish yoki xizmatdan foydalanish ofertani toʻliq qabul qilishni anglatadi." + by},
				{"2. Xizmat", "Reply AI messenjerlar uchun javob va xabar qoralamalarini tayyorlaydigan mobil ilova va klaviaturani taqdim etadi. Matnlarni Maxfiylik siyosatida tavsiflanganidek OpenAI’ning AI modeli avtomatik yozadi; xizmat ularni foydalanuvchi harakatisiz oluvchiga yubormaydi."},
				{"3. Hisob", "Kirish Apple, Google orqali yoki pochtaga keladigan bir martalik kod orqali amalga oshiriladi. Foydalanuvchi qurilmasi va hisobiga kirish xavfsizligi uchun javob beradi. Hisobni istalgan vaqtda ilovada yoki hisobni oʻchirish sahifasida (" + info.DeletionURL + ") oʻchirish mumkin."},
				{"4. Tarif va toʻlov", strings.Join([]string{
					"Yangi hisobga bir marta 10 ta bepul javob beriladi, ularning amal qilish muddati cheklanmagan. Bu kunlik limit emas va har kuni yangilanmaydi. Haqiqiy qoldiq hisobda, ilovada va klaviaturada koʻrsatiladi.",
					"Mavjud pullik taklifning narxi, valyutasi, javoblar soni, muddati va limitlari xaridni tasdiqlashdan oldin koʻrsatiladi. App Store yoki Google Play orqali xaridlarga tegishli doʻkonning toʻlov, obunani uzaytirish va pulni qaytarish qoidalari qoʻllanadi.",
					"Base doimiy balansiga qoʻshilgan javoblar muddatsiz. Ishlatilmagan javoblar toʻplanadi va obuna bekor qilinganidan, muddati tugaganidan yoki tarif oʻzgarganidan keyin ham mavjud boʻlib qoladi. Obuna tugaganda yangi javoblar qoʻshilmaydi; Pro cheksiz kirishi faqat toʻlangan davrda amal qiladi.",
					"Saytda toʻlov mavjud boʻlsa, Bank CenterCredit (BCC) orqali bir martalik javoblar paketini sotib olish mumkin. Bu obuna emas, avtomatik takroriy toʻlovlar yoʻq. Javoblarning amal qilish muddati cheklanmagan, sotib olingan paketlar qoldigʻi qoʻshiladi. Sayt, ilova va klaviatura balansi faqat bir xil hisobga kirilganda umumiy boʻladi.",
					"Saytda Base/Pro obunasi mavjud boʻlsa, narxi va 30 yoki 365 kunlik davri toʻlovdan oldin koʻrsatiladi. Avtomatik yangilash alohida rozilikni talab qiladi va karta muddati bilan (besh yildan oshmaydi) cheklanadi. Kelgusi toʻlovlarni hisobda bekor qilish mumkin; toʻlangan davr saqlanadi. Bankka yuborilgan toʻlov hali yakunlanishi mumkin.",
					"Javoblar faqat server bankdan muvaffaqiyatli toʻlovning yakuniy tasdigʻini olganidan keyin qoʻshiladi. Bank sahifasidan saytga qaytishning oʻzi toʻlovni tasdiqlamaydi.",
					"Karta raqami va CVC bankning himoyalangan toʻlov sahifasida kiritiladi va Reply AI serveriga kelib tushmaydi. Yangilashga rozilik bersangiz, Reply AI shu rozilik tugash sanasini saqlaydi.",
					"Saytdagi toʻlov yoki xarid pulini qaytarish boʻyicha yordam xizmatiga murojaat qiling: " + contact + ". Doʻkon orqali xarid pulini qaytarish tegishli doʻkon qoidalari asosida koʻrib chiqiladi.",
				}, "\n")},
				{"5. Foydalanish qoidalari", "Xizmatdan noqonuniy, zararli yoki chalgʻituvchi kontent yaratish va uchinchi shaxslar huquqlarini buzish uchun foydalanish mumkin emas. Jiddiy buzilishda kirish cheklanishi mumkin."},
				{"6. Javobgarlik", "Yaratilgan matn qoralamadir. AI xato qilishi mumkin: faktlar, ismlar, narxlar va sanalarni tekshiring. Foydalanuvchi matnni yuborishdan oldin tekshiradi va yuborilgan mazmun uchun oʻzi javob beradi. Xizmat uzluksiz yoki xatosiz ishlashi kafolatlanmaydi."},
				{"7. Maʼlumotlar va intellektual huquqlar", "Shaxsiy maʼlumotlar alohida Maxfiylik siyosatiga muvofiq qayta ishlanadi. Ilova, dizayn va dasturiy kod huquqlari Reply AI huquq egasiga tegishli; foydalanuvchiga shaxsiy foydalanish uchun cheklangan huquq beriladi."},
				{"8. Oʻzgartirish va bekor qilish", "Ofertaning yangi tahriri ushbu sahifada eʼlon qilinadi. Agar u AI ishlov berish qoidalarini oʻzgartirsa, ilova uni qayta qabul qilishni soʻraydi. Foydalanuvchi istalgan vaqtda xizmatdan foydalanishni toʻxtatishi va hisobini oʻchirishi mumkin; oferta jiddiy buzilganda kirish cheklanishi mumkin."},
				{"9. Aloqa", "Oferta yoki hisob boʻyicha savollar: " + contact + "."},
			}
		}
	}
	return renderSections(sections, locale)
}

func privacyBody(locale string, info legalInfo) string {
	r := info.Retention
	sections := map[string][][2]string{}
	for _, l := range []string{"kk", "ru", "en", "uz"} {
		w := words[l]
		who, reach := w.who(info, true), w.reach(info)
		p := w.period
		// Жеткізулер мен хабарламалардың мерзімі бірдей болса — бір жол, әйтпесе екеуі бөлек.
		notices := func(both, deliveries, rows string) string {
			if info.NotificationRowDays == info.NotificationDays {
				return both + " — " + p(info.NotificationDays)
			}
			return deliveries + " — " + p(info.NotificationDays) + "; " + rows + " — " + p(info.NotificationRowDays)
		}
		// Apple: кері қайтару кілті бар болса ғана «ажыратамыз» дейміз.
		apple := func(revoked, manual string) string {
			if info.AppleRevocation {
				return revoked
			}
			return manual
		}
		switch l {
		case "kk":
			sections[l] = [][2]string{
				{"Біз кімбіз", "Бұл саясат iPhone мен Android-қа арналған Reply AI қосымшасында, оның пернетақтасында және осы сайтта дербес деректер қалай өңделетінін түсіндіреді. " + who},
				{"Қандай деректер жинаймыз", strings.Join([]string{
					"Аккаунт: пошта мекенжайы немесе WhatsApp арқылы кірсеңіз, телефон нөміріңіз; Apple не Google арқылы кірсеңіз — олар беретін аккаунт идентификаторы мен олар бөлісетін пошта (Apple-де бұл жасырын жіберу мекенжайы болуы мүмкін); атыңыз, егер оны өзіңіз енгізсеңіз не Apple немесе Google берсе.",
					"Профиль: қосымшада толтыратыныңыз — рөл, өзіңіз туралы қысқаша сипаттама, қалаған тон, бизнестің не ұсынатыны, сипаттамасы мен ережелері, орысша жауаптардағы грамматикалық тек, жауап тілі, таңдалған қосымша тілі, локаль және уақыт белдеуі.",
					"AI-профиль: сайттағы жеке кабинетте толтыратыныңыз — рөлдер мен кәсібіңіз, сөйлесу стилі, өзіңіз туралы әңгіме, аудиторияңыз және достарға, клиенттерге, әріптестер мен серіктестерге қалай жазатыныңыз туралы жазбалар. Ол біздің серверде сіз өзгерткенше не аккаунт жойылғанша сақталады.",
					"Құрылғы және орнату: қосымша жасайтын кездейсоқ құрылғы және орнату идентификаторлары, платформа, жүйе нұсқасы, қосымша нұсқасы, құрылғы моделі мен өндірушісі, push-токен (шифрланып сақталады) және хабарламаларға рұқсат бар-жоғы.",
					"Қолданыс: күндік және айлық жауап санағыштары және әр сұраныс бойынша тек метадерек — уақыты, ұзақтығы, токен саны, болжамды құны, қате коды, тілі, мәтін ұзындығы, режимі (жауап, жазу не түзету) және тариф.",
					"Қосымша оқиғалары: онбординг пен баптау қадамдары, мысалы «пернетақта қосылды», — мәтінсіз.",
					"Келісім жазбалары: шарттар мен осы саясаттың қай нұсқасын, қашан, қай платформа мен қосымша нұсқасынан қабылдағаныңыз, сондай-ақ AI өңдеуге келісімді қашан кері қайтарғаныңыз.",
					"Шағымдар: жауапқа шағымдансаңыз — себеп, пікіріңіз және «Жауап мәтінін шағыммен бірге жіберу» қосулы қалса ғана, жасалған мәтін.",
					"Төлемдер: сатып алынған ұсыныс, сома, валюта, төлем мен қайтарым күйі және транзакция нөмірлері. Қолжетімді сатып алу App Store, Google Play немесе сайтта BCC арқылы өтеді. Карта нөмірі мен CVC банк бетінде енгізіледі және Reply AI серверінде сақталмайды. Ұзартуға келісімнің нұсқасы мен аяқталу күні сақталады. Төлем мен қайтарым жазбалары салыстырып тексеру үшін сақталады және автоматты түрде жойылмайды; аккаунт жойылғанда оған байланысы жойылады.",
				}, "\n")},
				{"AI жауаптары қалай жазылады", strings.Join([]string{
					"«Жауап беру» батырмасын басқанда көшірілген хабарлама не ағымдағы өрісте өзіңіз белгілеген мәтін (пернетақта оны тек осы сәтте оқиды), нұсқауыңыз, профиль деректері және таңдалған үлгі біздің сервер арқылы OpenAI-ға (АҚШ) жіберіледі, мәтінді соның моделі жазады. «Жазу» батырмасын басқанда тек нұсқауыңыз бен грамматикалық тегіңіз жіберіледі; көшірілген хабарлама «Көшірілгенге жауап беру» таңдасаңыз ғана, жауап ретінде жіберіледі. Ақылды түзету қосулы болса, Reply AI-дың өз өрісінде терген нұсқауыңыз түзету ұсыну үшін теру кезінде де жіберіледі.",
					"Біздің сервер бұл мәтіндерді сұранысты өңдеу кезінде ғана жадта ұстайды, оларды дерекқорға да, журналға да жазбайды. OpenAI-ға олар сақтау өшірілген API арқылы (store=false) жіберіледі; OpenAI оларды өзінің API ережелері бойынша өңдейді: мысалы, теріс пайдалануды анықтау үшін шектеулі уақыт сақтай алады және әдепкіде API деректерін модельдерді үйретуге пайдаланбайды.",
					"Жеке кабинетте AI-профильді толтырып, оны өшірмесеңіз, кез келген құрылғыдан әр «Жауап беру» мен «Жазу» кезінде оның сұранысқа қатысты бөлігі де OpenAI-ға жіберіледі: сіз туралы жалпы мәліметтер және таңдалған сұхбаттасқа арналған жазба. AI-профильмен жасалған жауап пакеттен бірнеше жауап алуы мүмкін; қаншасы — кабинетте көрсетіледі. Кабинетте AI-профильді дауыспен де айтуға болады: аудиожазба мәтінге айналу үшін біздің сервер арқылы OpenAI-ға (АҚШ) жіберіледі; сервер оны тек сұранысты өңдеу кезінде жадта ұстайды, аудиожазбаны да, мәтінді де дерекқорға не журналға жазбайды, ал мәтін профильге тек сіз сақтағанда түседі.",
					"Бұл тек келісім экранында келісім бергеннен кейін болады. Келісімді кез келген уақытта Параметрлер → Құпиялылық бөлімінде кері қайтаруға болады.",
					"Android-та нұсқауды дауыспен айтуға болады. Қосымшада сөз мүмкін болса телефонның өзінде, болмаса телефонның сөйлеуді тану қызметімен (әдетте Google) танылады, Reply AI тек танылған мәтінді алады. Reply AI пернетақтасындағы микрофон басқаша жұмыс істейді: жазба мәтінге айналу үшін біздің сервер арқылы OpenAI-ға (АҚШ) жіберіледі. Сервер оны сұранысты өңдеу кезінде ғана жадта ұстайды, жазбаны да, мәтінді де дерекқорға не журналға жазбайды.",
					"iPhone қосымшасында жауап берілетін хабарламаны, профильді не үлгіні дауыспен айтуға болады. Сөз мүмкін болса iPhone-ның өзінде Apple сөйлеуді тану жүйесімен, болмаса Apple сөйлеуді тану қызметінде танылады; Reply AI тек танылған мәтінді алады, дауыс жазбасын емес.",
					iPhoneVoicePrivacy[l],
					retiredScreenshotPrivacy[l],
					"Apple Watch-та нұсқауды дауыспен айтуға болады. «Сөйлеу» түймесін басып, сағатта келіскен соң жазба мәтінге айналу үшін iPhone мен біздің сервер арқылы OpenAI-ға (АҚШ) жіберіледі. Сервер жазбаны сұранысты өңдеу кезінде ғана жадта ұстайды, жазбаны да, мәтінді де дерекқорға не журналға жазбайды. Мәтін бірден iPhone-дағы Reply AI пернетақтасына беріледі және жауап жазылып жатқанда сағатта көрсетіледі; сағаттағы қолданбаның баптауларында оны жібермес бұрын оқып, түзетуді таңдауға болады. Сағатта теріп не Apple диктовкасын қолдансаңыз, дауыс жазбасы Reply AI-ға келмейді. Сағаттан нұсқау жіберу пернетақтадағы «Жауап беру» батырмасын басқанмен бірдей: iPhone-да ашық тұрған Reply AI пернетақтасы сол сәтте көшірілген хабарламаны оқиды, ол нұсқауыңызбен бірге жоғарыда сипатталғандай жіберіледі. Пернетақта ашық болмаса, оны бір минут ішінде ашқаныңызда көшірілген хабарлама оқылады; одан кейін онда «Жасау» түймесін баспайынша ештеңе оқылмайды. Сағатта персонаны ашқанда, ашық тұрған Reply AI пернетақтасы көшірілген хабарламаны дәл солай оқып, не нәрсеге жауап беретініңізді көруіңіз үшін оны сағатта көрсетеді. Ол iPhone-нан сағатқа олардың арасындағы шифрланған байланыс арқылы жіберіледі; iPhone-да ол берілгенше қорғалған қоймада бір минуттан аспай сақталады, ал сағат оны тек сол экран ашық тұрғанда ұстайды. Біздің серверге ол кейін нұсқау жіберсеңіз ғана жетеді.",
				}, "\n")},
				{"iPhone-да жарнама тиімділігін өлшеу", "iOS жүйесінің App Tracking Transparency сұрауында рұқсат берсеңіз, iPhone-дағы Reply AI жарнаманың тиімділігін өлшеу үшін Meta App Events қызметін қолданады. Meta қолданбаның орнатылғаны мен ашылғаны, жаңа аккаунттың тіркелу тәсілі, App Store өнімі, сатып алу немесе жазылым сомасы және валютасы туралы оқиғаларды алады. Meta SDK құрылғы моделі, iOS және қолданба нұсқалары сияқты техникалық мәліметтерді және Apple берген жарнама идентификаторын (IDFA) жібере алады. Бұл интеграция арқылы Meta-ға пошта мекенжайы, телефон нөмірі, аккаунт пен транзакция идентификаторлары, хабарламалар, нұсқаулар және дауыстық жазбалар жіберілмейді. Рұқсат бермеу негізгі функцияларға әсер етпейді. Оны кез келген уақытта iOS жүйесінің құпиялылық және бақылау параметрлерінен қайтарып алуға болады. Meta деректерді қалай өңдейтінін оның құпиялылық саясатынан қараңыз (https://www.facebook.com/privacy/policy/)."},
				{"Нені жинамаймыз", "Біз контактілерді және геолокация деректерін жинамаймыз. Басқа қосымшаларда тергеніңізден ештеңе жіберілмейді, тек «Жауап беру» басқанда, Apple Watch-тан нұсқау жібергенде не Reply AI Voice-қа хабарламаны өзіңіз бергенде көшірілген не өзіңіз белгілеген хабарлама және Reply AI-дың өз өрісінде терген нұсқауыңыз жіберіледі. Алмасу буфері мен белгіленген мәтін оларды қолданатын әрекетті басқанда (мысалы «Жауап беру», «Көшірілгенге жауап беру», үлгі не қою батырмасы) немесе Reply AI пернетақтасы ашық тұрғанда Apple Watch-та персонаны ашқанда не одан нұсқау жібергенде ғана оқылады. Құпиясөздер мен қорғалған өрістер ешқашан өңделмейді."},
				{"Біздің атымыздан деректерді кім өңдейді", "OpenAI — жауаптарды, хабарламаларды және түзетулерді жазады, Android пернетақтасы, Apple Watch және сайттағы жеке кабинеттегі дауыс жазбаларын мәтінге айналдырады. Google — Google арқылы кіру, Firebase Cloud Messaging (екі платформадағы хабарламалар) және Android-та, егер қолданылса, телефонның сөйлеуді тану қызметі. Apple — Apple арқылы кіру, iPhone-ға хабарлама жеткізу (Firebase арқылы Apple Push Notification service) және iPhone қосымшасында дауыспен айтсаңыз, Apple сөйлеуді тану жүйесі. Resend — кіру кодтары мен аккаунт хаттарын электрондық поштаға жібереді. WhatsApp арқылы кіруді таңдасаңыз, кодты жеткізу үшін телефон нөміріңіз бен бір реттік кодты GREEN-API қызметіне жібереміз. Серверіміздің хостинг провайдері — дерекқорды сақтайды. Әрқайсысы тек өз міндетіне қажеттіні алады."},
				{"Сыртқы қызметтердің деректерді қорғауы", "Жеке деректерді алатын әрбір сыртқы өңдеушіден осы саясатпен бірдей немесе тең дәрежелі қорғауды талап етеміз: тек көрсетілген мақсатта өңдеу, құпиялылық, тиісті қауіпсіздік шаралары, сақтау мерзімін шектеу және жою мен басқа дерек құқықтарын қолдау. OpenAI API арқылы өңдеу оның деректерді өңдеу және қауіпсіздік міндеттемелеріне бағынады (https://openai.com/policies/data-processing-addendum/). Әдепкіде API деректері модель үйретуге қолданылмайды; store=false болса да, теріс пайдалануды тексеру үшін сақталуы мүмкін. Өңдеушілерді таңдау мен жіберілетін деректерді қорғауға біз жауаптымыз."},
				{"Деректерді басқа елдерге беру", "OpenAI, Google, Apple және Resend деректерді АҚШ-та және басқа елдерде өңдейді. Сондықтан оларға берілген деректер сіздің еліңізден тыс шығуы мүмкін; олар деректерді өздерінің деректерді қорғау және қауіпсіздік міндеттемелеріне сәйкес өңдейді."},
				{"Деректер қанша сақталады", "Аккаунт деректері — пошта мен кіру тәсілдері, профиль мен баптаулар, келісім жазбалары, құрылғылар, санағыштар, шағымдар, хабарлама баптаулары, сондай-ақ сізге жеке жіберілген хабарламаның алушылар тізіміндегі поштаңыз не аккаунт нөміріңіз — аккаунт жойылғанға дейін сақталады. Басқа деректер автоматты түрде жойылады: " + strings.Join([]string{
					"сұраныс метадеректері — " + p(r.AIUsageEventsDays),
					"қосымша оқиғалары — " + p(r.ProductEventsDays),
					"кіру және жою кодтары (берілген сәттен) — " + p(r.OTPDays),
					"аяқталған сессиялар (мерзімі біткеннен не шыққаннан бастап) — " + p(r.RefreshTokenDays),
					"аккаунтқа байланбаған қосымша орнатуы (соңғы рет көрінгеннен бастап) — " + p(r.AnonInstallationsDays),
					notices("аяқталған хабарламалар мен жеткізулер", "аяқталған хабарлама жеткізулері", "хабарламалардың өзі"),
				}, "; ") + ". Әкімшінің аккаунтқа қатысты әрекеттерінің журналы (мысалы, бұғаттау не тарифті ауыстыру) аккаунттың кездейсоқ нөмірін поштаңызсыз сақтайды және автоматты түрде жойылмайды, аккаунт жойылғаннан кейін де. Көшірілген хабарламалар, нұсқаулар және жасалған жауаптар мүлде сақталмайды, тек өзіңіз жіберген шағымдағы жауап мәтіні қалады."},
				{"Қолжетімділік және қауіпсіздік", "Әкімші панеліне тек уәкілетті әкімшілер кіре алады. Онда поштасының бір бөлігі жасырылған аккаунттар, тарифтер, санағыштар, сұраныс метадеректері және жіберілген шағымдар көрінеді; сұраныс мәтіндерінің экраны жоқ, өйткені олар сақталмайды. Байланыстар шифрланады, push-токендер шифрланып, кіру кодтары тек хэш түрінде сақталады."},
				{"Сіздің таңдауыңыз бен құқықтарыңыз", "Қосымшада профиліңізді көріп, өзгерте аласыз, хабарлама санаттарын қосып-өшіре аласыз (жарнама хабарламалары өзіңіз қоспайынша өшірулі) және Параметрлер → Құпиялылық бөлімінде AI өңдеуге келісімді кері қайтара аласыз: қайта келісім бергенше AI жауаптары жұмыс істемейді, аккаунт сақталады. AI-профильді сайттағы жеке кабинетте көріп, өзгертіп не өшіре аласыз. Аккаунтты Параметрлер → Тіркелгі → Тіркелгіні жою бөлімінде немесе " + info.DeletionURL + " бетінде жоюға болады — ол бірден жойылады. " + apple(
					"Apple арқылы кірген болсаңыз, iPhone қосымшасында аккаунтты жойғанда Apple-ден Apple арқылы кіруді ажыратуды да сұраймыз; Reply AI-ды Apple ID баптауларындағы «Apple арқылы кіру» бөлімінен өзіңіз де кез келген уақытта алып тастай аласыз.",
					"Apple арқылы кірген болсаңыз, Reply AI-ды Apple ID баптауларындағы «Apple арқылы кіру» бөлімінен алып тастай аласыз.") + " Деректеріңіздің көшірмесін алу, оларды түзету немесе сұрақ қою үшін " + reach + "."},
				{"Балалар", "Reply AI 13 жасқа толмаған балаларға арналмаған."},
				{"Саясаттың өзгеруі", "Саясаттың жаңа редакциясы осы бетте күнімен жарияланады. Өзгеріс мәтіндерді өңдеуге қатысты болса, AI жауаптары қайта жұмыс істеуі үшін қосымша жаңа нұсқаны қабылдауды сұрайды."},
			}
		case "ru":
			sections[l] = [][2]string{
				{"Кто мы", "Эта политика объясняет, как обрабатываются персональные данные в приложении Reply AI для iPhone и Android, его клавиатуре и на этом сайте. " + who},
				{"Какие данные мы собираем", strings.Join([]string{
					"Аккаунт: адрес почты или номер телефона, если вы входите через WhatsApp; при входе через Apple или Google — идентификатор аккаунта, который они передают, и почта, которой они делятся (у Apple это может быть скрытый адрес для пересылки); имя, если вы его укажете или его передаст Apple или Google.",
					"Профиль: то, что вы заполняете в приложении, — роль, краткое описание, предпочитаемый тон, что предлагает ваш бизнес, его описание и правила, грамматический род для ответов на русском, язык ответов, выбранный язык приложения, локаль и часовой пояс.",
					"AI-профиль: то, что вы заполняете в личном кабинете на сайте, — роли и род занятий, стиль общения, рассказ о себе, аудитория и заметки о том, как вы пишете друзьям, клиентам, коллегам и партнёрам. Он хранится на нашем сервере, пока вы его не измените или не удалите аккаунт.",
					"Устройство и установка: случайные идентификаторы устройства и установки, которые создаёт приложение, платформа, версия системы, версия приложения, модель и производитель устройства, push-токен (хранится в зашифрованном виде) и разрешены ли уведомления.",
					"Использование: дневной и месячный счётчики ответов и по каждому запросу только метаданные — время, длительность, число токенов, расчётная стоимость, код ошибки, язык, длина текста, режим (ответ, написание или коррекция) и тариф.",
					"События приложения: шаги онбординга и настроек, например «клавиатура включена», — без текста.",
					"Записи о согласии: какие версии условий и этой политики вы приняли, когда, с какой платформы и версии приложения, а также когда вы отозвали согласие на AI-обработку.",
					"Жалобы: если вы пожалуетесь на ответ — причина, ваш комментарий и, только если вы оставили включённым «Отправить текст ответа вместе с жалобой», сгенерированный текст.",
					"Платежи: купленное предложение, сумма, валюта, статус оплаты и возврата, номера транзакций. Доступные покупки проходят через App Store, Google Play или BCC на сайте. Номер карты и CVC вводятся на странице банка и не хранятся на сервере Reply AI. Сохраняются версия согласия на продление и дата его окончания. Записи о платеже и возврате сохраняются для сверки и не удаляются автоматически; при удалении аккаунта их привязка к нему удаляется.",
				}, "\n")},
				{"Как пишутся AI-ответы", strings.Join([]string{
					"Когда вы нажимаете «Ответить», скопированное сообщение или текст, который вы выделили в текущем поле (клавиатура читает его только в этот момент), ваша инструкция, данные профиля и выбранный шаблон передаются через наш сервер в OpenAI (США), модель которой пишет текст. Когда вы нажимаете «Написать», отправляются только ваша инструкция и грамматический род; скопированное сообщение отправляется, только если вы выберете «Ответить на скопированное», — тогда это обычный ответ. Если включена умная коррекция, инструкция, которую вы набираете в собственном поле Reply AI, отправляется и во время набора, чтобы предложить исправление.",
					"Наш сервер держит эти тексты только в памяти на время обработки запроса и не записывает их ни в базу, ни в логи. В OpenAI они передаются через API с отключённым хранением (store=false); OpenAI обрабатывает их по своим правилам для API: например, может хранить ограниченное время для выявления злоупотреблений и по умолчанию не использует данные API для обучения моделей.",
					"Если вы заполнили AI-профиль в личном кабинете и не выключили его, при каждом «Ответить» и «Написать» с любого устройства в OpenAI передаётся и его часть, относящаяся к запросу: общие сведения о вас и заметка для выбранного собеседника. Ответ с AI-профилем может списать из пакета несколько ответов; сколько — показано в кабинете. В кабинете AI-профиль можно надиктовать: запись идёт через наш сервер в OpenAI (США) для распознавания; сервер держит её только в памяти на время обработки и не записывает ни запись, ни текст в базу или логи, а текст попадает в профиль, только когда вы его сохраните.",
					"Это происходит только после того, как вы дали согласие на экране согласия. Отозвать его можно в любой момент в разделе Настройки → Конфиденциальность.",
					"На Android инструкцию можно надиктовать. В приложении речь распознаётся на самом телефоне, если это возможно, иначе — системной службой распознавания речи (обычно Google), и Reply AI получает только распознанный текст. Микрофон на клавиатуре Reply AI работает иначе: запись через наш сервер идёт в OpenAI (США), чтобы превратиться в текст. Сервер держит её в памяти только на время обработки запроса и не записывает ни запись, ни текст в базу или логи.",
					"В приложении для iPhone можно надиктовать сообщение, на которое нужно ответить, профиль или шаблон. Речь распознаёт система распознавания речи Apple на самом iPhone, если это возможно, иначе — сервис распознавания речи Apple; Reply AI получает только распознанный текст, но не запись голоса.",
					iPhoneVoicePrivacy[l],
					retiredScreenshotPrivacy[l],
					"На Apple Watch инструкцию можно сказать голосом. Когда вы нажимаете «Говорить» и соглашаетесь на часах, запись через iPhone и наш сервер идёт в OpenAI (США), чтобы превратиться в текст. Сервер держит запись в памяти только на время обработки запроса и не записывает ни её, ни текст в базу или логи. Текст сразу передаётся в клавиатуру Reply AI на iPhone и показывается на часах, пока пишется ответ; в настройках приложения на часах можно включить проверку, чтобы прочитать и исправить его перед отправкой. Если вы вводите текст на часах или пользуетесь диктовкой Apple, запись голоса в Reply AI не попадает. Отправка инструкции с часов — то же, что нажатие «Ответить» в клавиатуре: открытая на iPhone клавиатура Reply AI в этот момент читает скопированное сообщение, и оно передаётся вместе с инструкцией, как описано выше. Если клавиатура не открыта, скопированное сообщение читается, когда вы откроете её в течение минуты; позже ничего не читается, пока вы не нажмёте в ней «Создать». Когда вы открываете персону на часах, открытая клавиатура Reply AI так же читает скопированное сообщение и показывает его на часах, чтобы вы видели, на что отвечаете. Оно идёт с iPhone на часы по зашифрованному соединению между ними; на iPhone оно хранится не дольше минуты в защищённом хранилище, пока не будет передано, а часы держат его, только пока открыт этот экран. На наш сервер оно попадает, только если вы затем отправите инструкцию.",
				}, "\n")},
				{"Измерение эффективности рекламы на iPhone", "Если вы разрешите отслеживание в системном запросе App Tracking Transparency, Reply AI на iPhone использует Meta App Events для измерения эффективности рекламы. Meta получает события установки и открытия приложения, способ регистрации нового аккаунта, идентификатор продукта App Store, сумму и валюту покупки или подписки. SDK Meta может передавать технические сведения, в том числе модель устройства, версии iOS и приложения, и рекламный идентификатор Apple (IDFA). Через эту интеграцию мы не передаём Meta адрес электронной почты, номер телефона, идентификаторы аккаунта и транзакции, сообщения, инструкции или аудиозаписи. Отказ не влияет на основные функции. Разрешение можно отозвать в любое время в разделе «Настройки → Конфиденциальность и безопасность → Отслеживание» на iPhone. Подробнее об обработке данных Meta см. в её политике конфиденциальности (https://www.facebook.com/privacy/policy/)."},
				{"Что мы не собираем", "Мы не собираем контакты и геолокацию. Из того, что вы набираете в других приложениях, ничего не отправляется, кроме скопированного или выделенного вами сообщения, когда вы нажимаете «Ответить», отправляете инструкцию с Apple Watch или явно передаёте сообщение в Reply AI Voice, и инструкции в собственном поле Reply AI. Буфер обмена и выделенный текст читаются, только когда вы нажимаете действие, которое их использует (например «Ответить», «Ответить на скопированное», шаблон или кнопку вставки), или открываете персону на Apple Watch либо отправляете с часов инструкцию при открытой клавиатуре Reply AI. Пароли и защищённые поля никогда не обрабатываются."},
				{"Кто обрабатывает данные по нашему поручению", "OpenAI — пишет ответы, сообщения и исправления и превращает в текст записи голоса с клавиатуры Android, Apple Watch и из личного кабинета на сайте. Google — вход через Google, Firebase Cloud Messaging (уведомления на обеих платформах) и на Android — служба распознавания речи телефона, если она используется. Apple — вход через Apple, доставка уведомлений на iPhone (Apple Push Notification service через Firebase) и, если вы диктуете в приложении для iPhone, распознавание речи Apple. Resend — отправляет коды входа и письма об аккаунте по электронной почте. При входе через WhatsApp мы передаём номер телефона и одноразовый код в GREEN-API для доставки сообщения. Хостинг-провайдер нашего сервера — хранит базу данных. Каждый из них получает только то, что нужно для его задачи."},
				{"Защита данных сторонними сервисами", "Мы требуем от каждого стороннего обработчика персональных данных такую же или равноценную защиту, как в этой политике: обработку только для раскрытой цели, конфиденциальность, надлежащие меры безопасности, ограничение хранения и поддержку удаления и других прав на данные. Обработка через API OpenAI регулируется его обязательствами по обработке и безопасности данных (https://openai.com/policies/data-processing-addendum/). По умолчанию данные API не используются для обучения моделей; даже при store=false возможно хранение для проверки злоупотреблений. Мы отвечаем за выбор обработчиков и защиту передаваемых данных."},
				{"Передача данных в другие страны", "OpenAI, Google, Apple и Resend обрабатывают данные в США и других странах. Поэтому переданные им данные могут покидать вашу страну; они обрабатывают их в соответствии со своими обязательствами по защите данных и безопасности."},
				{"Сколько хранятся данные", "Данные аккаунта — почта и способы входа, профиль и настройки, записи о согласии, устройства, счётчики, жалобы, настройки уведомлений, а также ваша почта или номер аккаунта в списке получателей уведомления, отправленного лично вам, — хранятся до удаления аккаунта. Остальные данные удаляются автоматически: " + strings.Join([]string{
					"метаданные запросов — " + p(r.AIUsageEventsDays),
					"события приложения — " + p(r.ProductEventsDays),
					"коды входа и удаления (с момента выдачи) — " + p(r.OTPDays),
					"завершённые сессии (с окончания срока или выхода) — " + p(r.RefreshTokenDays),
					"установка приложения без привязки к аккаунту (с последнего появления) — " + p(r.AnonInstallationsDays),
					notices("завершённые уведомления и доставки", "завершённые доставки уведомлений", "сами уведомления"),
				}, "; ") + ". Журнал действий администраторов с аккаунтом (например, блокировка или смена тарифа) хранит случайный номер аккаунта без вашей почты и не удаляется автоматически, в том числе после удаления аккаунта. Скопированные сообщения, инструкции и сгенерированные ответы не хранятся вовсе, кроме текста ответа в жалобе, которую вы решили отправить."},
				{"Доступ и безопасность", "В админ-панель могут войти только уполномоченные администраторы. Там видны аккаунты со скрытой частью почты, тарифы, счётчики, метаданные запросов и присланные жалобы; экрана с текстами запросов нет, потому что они не хранятся. Соединения шифруются, push-токены хранятся в зашифрованном виде, коды входа — только в виде хэшей."},
				{"Ваш выбор и права", "В приложении можно посмотреть и изменить профиль, включить или выключить категории уведомлений (рекламные выключены, пока вы их не включите) и отозвать согласие на AI-обработку в разделе Настройки → Конфиденциальность: AI-ответы перестанут работать, пока вы снова не дадите согласие, а аккаунт сохранится. AI-профиль можно посмотреть, изменить или выключить в личном кабинете на сайте. Удалить аккаунт можно в разделе Настройки → Аккаунт → Удалить аккаунт или на странице " + info.DeletionURL + " — он удаляется сразу. " + apple(
					"Если вы входили через Apple, при удалении аккаунта в приложении для iPhone мы также просим Apple отключить вход с Apple; удалить Reply AI самостоятельно можно в любой момент в настройках Apple ID в разделе «Вход с Apple».",
					"Если вы входили через Apple, Reply AI можно удалить в настройках Apple ID в разделе «Вход с Apple».") + " Чтобы получить копию своих данных, исправить их или задать вопрос, " + reach + "."},
				{"Дети", "Reply AI не предназначен для детей младше 13 лет."},
				{"Изменения политики", "Новая редакция политики публикуется на этой странице с датой. Если изменение касается обработки текстов, приложение попросит принять новую версию, прежде чем AI-ответы снова заработают."},
			}
		case "en":
			sections[l] = [][2]string{
				{"Who we are", "This policy explains how personal data is processed in the Reply AI app for iPhone and Android, its keyboard and on this website. " + who},
				{"What we collect", strings.Join([]string{
					"Account: your e-mail address or your phone number if you sign in with WhatsApp; if you sign in with Apple or Google, the account identifier they give us and the e-mail they share (with Apple this can be a private relay address); your name, if you enter it or Apple or Google shares it.",
					"Profile: what you fill in in the app — role, a short description of yourself, preferred tone, what your business offers, its summary and rules, the grammatical gender for replies in Russian, reply language, the app language you choose, locale and time zone.",
					"AI profile: what you fill in in the account area on the website — roles and occupation, communication style, a few words about yourself, your audience and notes on how you write to friends, clients, colleagues and partners. It is stored on our server until you change it or delete the account.",
					"Device and installation: random device and installation identifiers created by the app, platform, operating-system version, app version, device model and manufacturer, the push token (stored encrypted) and whether notifications are allowed.",
					"Usage: daily and monthly reply counters and, for each request, metadata only — time, duration, token counts, estimated cost, error code, language, text length, mode (reply, write or correction) and plan.",
					"App events: onboarding and settings steps such as “keyboard enabled” — never text.",
					"Consent records: which versions of the terms and of this policy you accepted, when, from which platform and app version, and when you withdrew consent to AI processing.",
					"Reports: when you report a reply — the reason, your comment and, only if you leave “Send the reply text with the report” on, the generated text.",
					"Payments: the purchased offer, amount, currency, payment and refund status, and transaction references. Available purchases use the App Store, Google Play or BCC on the website. The card number and CVC are entered on the bank's page and are not stored on the Reply AI server. The renewal consent version and end date are stored. Payment and refund records are kept for reconciliation and are not removed automatically; deleting the account removes their link to it.",
				}, "\n")},
				{"How AI replies are written", strings.Join([]string{
					"When you tap Reply, the message you copied or the text you selected in the current field (the keyboard reads it only at that moment), your instruction, your profile details and the template you chose go through our server to OpenAI (USA), whose model writes the text. When you tap Write, only your instruction and your grammatical gender are sent; the copied message goes only if you choose Reply to copied, and then as a reply. With Smart correction on, the instruction you type in Reply AI's own field is also sent while you type it, to suggest a correction.",
					"Our server keeps these texts only in memory while it handles the request and does not write them to the database or the logs. They are sent to OpenAI through its API with storage turned off (store=false); OpenAI processes them under its own API policies: for example, it may keep them for a limited time to detect abuse, and by default it does not use API data to train its models.",
					"If you have filled in the AI profile in the account area and have not switched it off, the part of it that applies is also sent to OpenAI with every Reply and Write from any device: the general details about you and the note for the chosen recipient. A reply with the AI profile can use several replies from your pack; the account area shows how many. In the account area you can also dictate the AI profile: the recording goes through our server to OpenAI (USA) to be turned into text; the server keeps it in memory only while handling the request, never writes the recording or the text to the database or logs, and the text reaches your profile only when you save it.",
					"This happens only after you accept it on the consent screen. You can withdraw that consent at any time in Settings → Privacy.",
					"On Android you can dictate the instruction. In the app, speech is recognised on the phone when possible, otherwise by the phone's speech recognition service (usually Google), and Reply AI receives only the recognised text. The microphone on the Reply AI keyboard works differently: the recording goes through our server to OpenAI (USA) to be turned into text. Our server holds it in memory only while processing the request and writes neither the recording nor the text to the database or logs.",
					"In the iPhone app you can dictate a message to reply to, your profile or a template. Speech is recognised by Apple speech recognition on the iPhone when possible, otherwise by Apple's speech recognition service; Reply AI receives only the recognised text, never the audio.",
					iPhoneVoicePrivacy[l],
					retiredScreenshotPrivacy[l],
					"On Apple Watch you can say your instruction. When you tap Speak and agree on the watch, the recording goes through your iPhone and our server to OpenAI (USA) to be turned into text. Our server holds the recording in memory only while processing the request and writes neither it nor the text to the database or logs. The text goes to the Reply AI keyboard on your iPhone at once and is shown on the watch while the reply is written; in the watch app's settings you can choose to read and correct it before it is sent. If you type on the watch or use Apple's dictation, no voice recording reaches Reply AI. Sending an instruction from the watch counts as tapping Reply in the keyboard: the Reply AI keyboard open on your iPhone reads the message you copied at that moment, and it is sent with your instruction as described above. If the keyboard is not open, the copied message is read when you open the keyboard within a minute; later, nothing is read until you tap Generate in it. When you open a persona on the watch, the open Reply AI keyboard reads the message you copied in the same way and shows it on the watch, so you can see what you are answering. It goes from your iPhone to your watch over the encrypted connection between them; on the iPhone it is held for at most a minute in protected storage until it is passed on, and the watch keeps it only while that screen is open. It reaches our server only if you then send an instruction.",
				}, "\n")},
				{"Advertising measurement on iPhone", "If you allow tracking in the iOS App Tracking Transparency prompt, Reply AI on iPhone uses Meta App Events to measure advertising performance. Meta receives app install and launch events, the method used to register a new account, the App Store product identifier, and the amount and currency of a purchase or subscription. The Meta SDK can send technical information, including the device model and iOS and app versions, and the Apple advertising identifier (IDFA). Through this integration, we do not send Meta your email address, phone number, account or transaction identifiers, messages, instructions or audio recordings. Declining permission leaves the core features available. You can revoke permission at any time under Settings → Privacy & Security → Tracking on your iPhone. For details on how Meta handles this data, see its privacy policy (https://www.facebook.com/privacy/policy/)."},
				{"What we do not collect", "We do not collect contacts or location. Nothing else you type in other apps is sent: only the message you copied or selected yourself, when you tap Reply, send an instruction from Apple Watch or explicitly supply message context to Reply AI Voice, and the instruction you type in Reply AI's own field. The clipboard and the selected text are read only when you tap an action that uses them, such as Reply, Reply to copied, a template or the paste button, or open a persona on Apple Watch or send an instruction from it while the Reply AI keyboard is open. Passwords and secure fields are never processed."},
				{"Who processes data for us", "OpenAI — writes replies, messages and corrections, and turns voice recordings from the Android keyboard, Apple Watch and the account area on the website into text. Google — Sign in with Google, Firebase Cloud Messaging (notifications on both platforms) and, on Android, the phone's speech recognition service if it is used. Apple — Sign in with Apple, delivery of notifications to iPhone (Apple Push Notification service, through Firebase) and, if you dictate in the iPhone app, Apple speech recognition. Resend — sends sign-in codes and account messages by e-mail. If you choose WhatsApp sign-in, we send your phone number and one-time code to GREEN-API to deliver the message. The hosting provider of our server — stores the database. Each of them receives only what its task needs."},
				{"Third-party data protection", "We require every third-party service provider receiving personal data to provide the same or equal protection as this policy: processing only for the disclosed purpose, confidentiality, appropriate security safeguards, limited retention and support for deletion and other data rights. OpenAI API processing is subject to its data processing and security commitments (https://openai.com/policies/data-processing-addendum/). API data is not used for model training by default; abuse-monitoring retention may still apply even with store=false. We remain responsible for selecting providers and protecting the data we share."},
				{"Transfers to other countries", "OpenAI, Google, Apple and Resend process data in the USA and other countries. Data sent to them may therefore leave your country; they process it under their own data protection and security commitments."},
				{"How long we keep data", "Account data — e-mail and sign-in methods, profile and settings, consent records, devices, counters, reports, notification settings and your e-mail or account number in the recipient list of a notification sent to you personally — is kept until you delete the account. Other data is removed automatically: " + strings.Join([]string{
					"request metadata — " + p(r.AIUsageEventsDays),
					"app events — " + p(r.ProductEventsDays),
					"sign-in and deletion codes (from when they are issued) — " + p(r.OTPDays),
					"ended sessions (from expiry or sign-out) — " + p(r.RefreshTokenDays),
					"an app installation not linked to an account (from when it was last seen) — " + p(r.AnonInstallationsDays),
					notices("finished notifications and deliveries", "finished notification deliveries", "the notifications themselves"),
				}, "; ") + ". A log of administrator actions on an account (for example a block or a plan change) keeps the random account number, without your e-mail, and is not removed automatically, including after the account is deleted. Copied messages, instructions and generated replies are not kept at all, except the reply text in a report you choose to send."},
				{"Access and security", "Only authorised administrators can sign in to the admin panel. It shows accounts with a partly hidden e-mail, plans, counters, request metadata and the reports people send; it has no screen for the texts of requests, because they are not stored. Connections are encrypted, push tokens are stored encrypted and sign-in codes only as hashes."},
				{"Your choices and rights", "In the app you can see and change your profile, turn notification categories on or off (marketing is off until you turn it on) and withdraw consent to AI processing in Settings → Privacy: AI replies then stop until you accept again, and the account stays. You can see, change or switch off the AI profile in the account area on the website. You can delete your account in Settings → Account → Delete account or on the page " + info.DeletionURL + "; it is deleted right away. " + apple(
					"If you signed in with Apple, deleting the account in the iPhone app also asks Apple to disconnect Sign in with Apple; you can always remove Reply AI yourself in your Apple ID settings under Sign in with Apple.",
					"If you signed in with Apple, you can remove Reply AI in your Apple ID settings under Sign in with Apple.") + " To get a copy of your data, correct it or ask a question, " + reach + "."},
				{"Children", "Reply AI is not intended for children under 13."},
				{"Changes to this policy", "A new version of this policy is published on this page with its date. When a change affects how texts are processed, the app asks you to accept the new version before AI replies work again."},
			}
		case "uz":
			sections[l] = [][2]string{
				{"Biz kimmiz", "Ushbu siyosat iPhone va Android uchun Reply AI ilovasida, uning klaviaturasida va ushbu saytda shaxsiy maʼlumotlar qanday qayta ishlanishini tushuntiradi. " + who},
				{"Qanday maʼlumotlarni yigʻamiz", strings.Join([]string{
					"Hisob: pochta manzili yoki WhatsApp orqali kirsangiz, telefon raqamingiz; Apple yoki Google orqali kirsangiz — ular beradigan hisob identifikatori va ular ulashadigan pochta (Apple’da bu yashirin uzatish manzili boʻlishi mumkin); ismingiz, agar uni oʻzingiz kiritsangiz yoki Apple yoki Google bersa.",
					"Profil: ilovada toʻldiradiganingiz — rol, oʻzingiz haqingizda qisqa tavsif, afzal koʻrgan ohang, biznesingiz nimani taklif qilishi, uning tavsifi va qoidalari, rus tilidagi javoblar uchun grammatik jins, javob tili, tanlangan ilova tili, lokal va vaqt mintaqasi.",
					"AI-profil: saytdagi shaxsiy kabinetda toʻldiradiganingiz — rollar va kasbingiz, muloqot uslubi, oʻzingiz haqingizda hikoya, auditoriyangiz hamda doʻstlar, mijozlar, hamkasblar va hamkorlarga qanday yozishingiz haqidagi qaydlar. U serverimizda siz uni oʻzgartirguningizcha yoki hisob oʻchirilguncha saqlanadi.",
					"Qurilma va oʻrnatish: ilova yaratadigan tasodifiy qurilma va oʻrnatish identifikatorlari, platforma, tizim versiyasi, ilova versiyasi, qurilma modeli va ishlab chiqaruvchisi, push-token (shifrlangan holda saqlanadi) va bildirishnomalarga ruxsat bor-yoʻqligi.",
					"Foydalanish: kunlik va oylik javob hisoblagichlari va har bir soʻrov boʻyicha faqat metamaʼlumot — vaqt, davomiylik, token soni, taxminiy narx, xato kodi, til, matn uzunligi, rejim (javob, yozish yoki tuzatish) va tarif.",
					"Ilova hodisalari: onboarding va sozlash qadamlari, masalan «klaviatura yoqildi», — matnsiz.",
					"Rozilik yozuvlari: shartlar va ushbu siyosatning qaysi versiyalarini, qachon, qaysi platforma va ilova versiyasidan qabul qilganingiz, shuningdek AI ishlov berishga rozilikni qachon qaytarib olganingiz.",
					"Shikoyatlar: javob ustidan shikoyat qilsangiz — sabab, izohingiz va faqat «Javob matnini shikoyat bilan birga yuborish» yoqilgan qolsa, yaratilgan matn.",
					"Toʻlovlar: sotib olingan taklif, summa, valyuta, toʻlov va qaytarish holati hamda tranzaksiya raqamlari. Mavjud xaridlar App Store, Google Play yoki saytda BCC orqali amalga oshiriladi. Karta raqami va CVC bank sahifasida kiritiladi va Reply AI serverida saqlanmaydi. Yangilash roziligi versiyasi va tugash sanasi saqlanadi. Toʻlov va qaytarish yozuvlari solishtirib tekshirish uchun saqlanadi va avtomatik oʻchirilmaydi; hisob oʻchirilganda unga bogʻlanish olib tashlanadi.",
				}, "\n")},
				{"AI javoblari qanday yoziladi", strings.Join([]string{
					"«Javob berish» tugmasini bosganingizda nusxalangan xabar yoki joriy maydonda oʻzingiz belgilagan matn (klaviatura uni faqat shu paytda oʻqiydi), koʻrsatmangiz, profil maʼlumotlaringiz va tanlangan shablon serverimiz orqali OpenAI’ga (AQSH) yuboriladi va matnni uning modeli yozadi. «Yozish» tugmasini bosganingizda faqat koʻrsatmangiz va grammatik jinsingiz yuboriladi; nusxalangan xabar faqat «Nusxalanganga javob berish»ni tanlasangiz, javob sifatida yuboriladi. Aqlli tuzatish yoqilgan boʻlsa, Reply AI’ning oʻz maydonida yozayotgan koʻrsatmangiz tuzatish taklif qilish uchun yozish paytida ham yuboriladi.",
					"Serverimiz bu matnlarni faqat soʻrovni qayta ishlash vaqtida xotirada saqlaydi va ularni na bazaga, na jurnalga yozadi. OpenAI’ga ular saqlash oʻchirilgan API orqali (store=false) yuboriladi; OpenAI ularni oʻzining API qoidalari boʻyicha qayta ishlaydi: masalan, suiisteʼmolni aniqlash uchun cheklangan muddat saqlashi mumkin va sukut boʻyicha API maʼlumotlarini modellarni oʻqitishda ishlatmaydi.",
					"Agar shaxsiy kabinetda AI-profilni toʻldirgan boʻlsangiz va uni oʻchirmagan boʻlsangiz, istalgan qurilmadan har bir «Javob berish» va «Yozish»da uning soʻrovga tegishli qismi ham OpenAI’ga yuboriladi: siz haqingizdagi umumiy maʼlumotlar va tanlangan suhbatdosh uchun qayd. AI-profil bilan javob paketdan bir nechta javob sarflashi mumkin; qanchaligi kabinetda koʻrsatiladi. Kabinetda AI-profilni ovoz bilan ham aytish mumkin: yozuv matnga aylantirish uchun serverimiz orqali OpenAI’ga (AQSH) yuboriladi; server uni faqat soʻrovni qayta ishlash vaqtida xotirada saqlaydi, yozuvni ham, matnni ham maʼlumotlar bazasiga yoki jurnallarga yozmaydi, matn esa profilga faqat siz saqlaganingizda tushadi.",
					"Bu faqat rozilik ekranida rozilik berganingizdan keyin sodir boʻladi. Rozilikni istalgan vaqtda Sozlamalar → Maxfiylik boʻlimida qaytarib olish mumkin.",
					"Android’da koʻrsatmani ovoz bilan aytish mumkin. Ilovada nutq imkon boʻlsa telefonning oʻzida, aks holda telefonning nutqni tanish xizmati (odatda Google) tomonidan aniqlanadi va Reply AI faqat aniqlangan matnni oladi. Reply AI klaviaturasidagi mikrofon boshqacha ishlaydi: yozuv matnga aylantirish uchun serverimiz orqali OpenAI’ga (AQSh) yuboriladi. Server uni faqat soʻrovni qayta ishlash vaqtida xotirada saqlaydi va yozuvni ham, matnni ham maʼlumotlar bazasiga yoki jurnallarga yozmaydi.",
					"iPhone ilovasida javob beriladigan xabarni, profilni yoki shablonni ovoz bilan aytish mumkin. Nutq imkon boʻlsa iPhone’ning oʻzida Apple nutqni tanish tizimi, aks holda Apple nutqni tanish xizmati tomonidan aniqlanadi; Reply AI faqat aniqlangan matnni oladi, ovoz yozuvini emas.",
					iPhoneVoicePrivacy[l],
					retiredScreenshotPrivacy[l],
					"Apple Watch’da koʻrsatmani ovoz bilan aytish mumkin. «Gapirish»ni bosib, soatda rozilik berganingizdan keyin yozuv matnga aylantirish uchun iPhone va serverimiz orqali OpenAI’ga (AQSh) yuboriladi. Server yozuvni faqat soʻrovni qayta ishlash vaqtida xotirada saqlaydi va uni ham, matnni ham maʼlumotlar bazasiga yoki jurnallarga yozmaydi. Matn darhol iPhone’dagi Reply AI klaviaturasiga uzatiladi va javob yozilayotganda soatda koʻrsatiladi; soatdagi ilova sozlamalarida uni yuborishdan oldin oʻqib, tuzatishni tanlash mumkin. Soatda matn yozsangiz yoki Apple diktovkasidan foydalansangiz, ovoz yozuvi Reply AI’ga kelmaydi. Soatdan koʻrsatma yuborish klaviaturada «Javob berish»ni bosish bilan bir xil: iPhone’da ochiq turgan Reply AI klaviaturasi shu paytda nusxalangan xabarni oʻqiydi va u yuqorida tavsiflanganidek koʻrsatmangiz bilan birga yuboriladi. Klaviatura ochiq boʻlmasa, uni bir daqiqa ichida ochganingizda nusxalangan xabar oʻqiladi; keyinroq unda «Yaratish»ni bosmaguningizcha hech narsa oʻqilmaydi. Soatda personani ochganingizda, ochiq turgan Reply AI klaviaturasi nusxalangan xabarni xuddi shunday oʻqiydi va nimaga javob berayotganingizni koʻrishingiz uchun uni soatda koʻrsatadi. U iPhone’dan soatga ular orasidagi shifrlangan aloqa orqali yuboriladi; iPhone’da u uzatilgunicha himoyalangan xotirada bir daqiqadan oshmay saqlanadi, soat esa uni faqat shu ekran ochiq turganda saqlaydi. Serverimizga u faqat keyin koʻrsatma yuborsangiz yetib boradi.",
				}, "\n")},
				{"iPhone’da reklama samaradorligini oʻlchash", "iOS tizimining App Tracking Transparency soʻrovida kuzatishga ruxsat bersangiz, iPhone’dagi Reply AI reklama samaradorligini oʻlchash uchun Meta App Events xizmatidan foydalanadi. Meta ilovaning oʻrnatilishi va ochilishi, yangi hisobni roʻyxatdan oʻtkazish usuli, App Store mahsuloti identifikatori, xarid yoki obuna summasi va valyutasi haqida maʼlumot oladi. Meta SDK qurilma modeli, iOS va ilova versiyalari kabi texnik maʼlumotlarni hamda Apple reklama identifikatorini (IDFA) yuborishi mumkin. Bu integratsiya orqali Meta’ga elektron pochta manzili, telefon raqami, hisob yoki tranzaksiya identifikatorlari, xabarlar, koʻrsatmalar yoki audioyozuvlarni yubormaymiz. Ruxsat bermaslik asosiy funksiyalarga taʼsir qilmaydi. Ruxsatni iOS tizimining maxfiylik va kuzatuv sozlamalarida istalgan vaqtda bekor qilishingiz mumkin. Meta bu maʼlumotlarni qanday qayta ishlashi uning maxfiylik siyosatida tushuntirilgan (https://www.facebook.com/privacy/policy/)."},
				{"Nimalarni yigʻmaymiz", "Biz kontaktlar va geolokatsiya maʼlumotlarini yigʻmaymiz. Boshqa ilovalarda yozganlaringizdan hech narsa yuborilmaydi, faqat «Javob berish»ni bosganingizda, Apple Watch’dan koʻrsatma yuborganingizda yoki Reply AI Voice’ga xabarni oʻzingiz berganingizda nusxalangan yoki oʻzingiz belgilagan xabar va Reply AI’ning oʻz maydonidagi koʻrsatmangiz yuboriladi. Almashish buferi va belgilangan matn faqat ulardan foydalanadigan amalni bosganingizda (masalan «Javob berish», «Nusxalanganga javob berish», shablon yoki qoʻyish tugmasi) yoki Reply AI klaviaturasi ochiq turganda Apple Watch’da personani ochganingizda yoki undan koʻrsatma yuborganingizda oʻqiladi. Parollar va himoyalangan maydonlar hech qachon qayta ishlanmaydi."},
				{"Maʼlumotlarni biz uchun kim qayta ishlaydi", "OpenAI — javoblar, xabarlar va tuzatishlarni yozadi hamda Android klaviaturasi, Apple Watch va saytdagi shaxsiy kabinetdagi ovoz yozuvlarini matnga aylantiradi. Google — Google orqali kirish, Firebase Cloud Messaging (ikkala platformadagi bildirishnomalar) va Android’da, agar ishlatilsa, telefonning nutqni tanish xizmati. Apple — Apple orqali kirish, iPhone’ga bildirishnomalarni yetkazish (Firebase orqali Apple Push Notification service) va iPhone ilovasida ovoz bilan aytsangiz, Apple nutqni tanish tizimi. Resend — kirish kodlari va hisob xatlarini elektron pochta orqali yuboradi. WhatsApp orqali kirishni tanlasangiz, xabarni yetkazish uchun telefon raqamingiz va bir martalik kodni GREEN-API xizmatiga yuboramiz. Serverimizning xosting provayderi — maʼlumotlar bazasini saqlaydi. Ularning har biri faqat oʻz vazifasi uchun keraklisini oladi."},
				{"Uchinchi tomonlarda maʼlumotlar himoyasi", "Shaxsiy maʼlumotlarni oladigan har bir uchinchi tomon xizmatidan ushbu siyosat bilan bir xil yoki teng darajadagi himoyani talab qilamiz: faqat koʻrsatilgan maqsadda qayta ishlash, maxfiylik, tegishli xavfsizlik choralari, cheklangan saqlash va oʻchirish hamda boshqa maʼlumot huquqlarini qoʻllab-quvvatlash. OpenAI API orqali qayta ishlash uning maʼlumotlarni qayta ishlash va xavfsizlik majburiyatlariga boʻysunadi (https://openai.com/policies/data-processing-addendum/). API maʼlumotlari odatda modelni oʻqitish uchun ishlatilmaydi; store=false boʻlsa ham, suiisteʼmolni tekshirish uchun saqlanishi mumkin. Xizmatlarni tanlash va yuborilgan maʼlumotlarni himoyalash uchun biz javobgarmiz."},
				{"Maʼlumotlarni boshqa davlatlarga uzatish", "OpenAI, Google, Apple va Resend maʼlumotlarni AQSH va boshqa davlatlarda qayta ishlaydi. Shu sababli ularga uzatilgan maʼlumotlar mamlakatingizdan tashqariga chiqishi mumkin; ular maʼlumotlarni oʻzlarining maʼlumotlarni himoya qilish va xavfsizlik majburiyatlariga muvofiq qayta ishlaydi."},
				{"Maʼlumotlar qancha saqlanadi", "Hisob maʼlumotlari — pochta va kirish usullari, profil va sozlamalar, rozilik yozuvlari, qurilmalar, hisoblagichlar, shikoyatlar, bildirishnoma sozlamalari, shuningdek shaxsan sizga yuborilgan bildirishnomaning qabul qiluvchilar roʻyxatidagi pochtangiz yoki hisob raqamingiz — hisob oʻchirilgunga qadar saqlanadi. Boshqa maʼlumotlar avtomatik oʻchiriladi: " + strings.Join([]string{
					"soʻrov metamaʼlumotlari — " + p(r.AIUsageEventsDays),
					"ilova hodisalari — " + p(r.ProductEventsDays),
					"kirish va oʻchirish kodlari (berilgan paytdan) — " + p(r.OTPDays),
					"tugagan seanslar (muddati tugagan yoki chiqilgan paytdan) — " + p(r.RefreshTokenDays),
					"hisobga bogʻlanmagan ilova oʻrnatilishi (oxirgi marta koʻringan paytdan) — " + p(r.AnonInstallationsDays),
					notices("tugagan bildirishnomalar va yetkazishlar", "tugagan bildirishnoma yetkazishlari", "bildirishnomalarning oʻzi"),
				}, "; ") + ". Administratorlarning hisob bilan bogʻliq harakatlari jurnali (masalan, bloklash yoki tarifni oʻzgartirish) hisobning tasodifiy raqamini pochtangizsiz saqlaydi va avtomatik oʻchirilmaydi, hisob oʻchirilgandan keyin ham. Nusxalangan xabarlar, koʻrsatmalar va yaratilgan javoblar umuman saqlanmaydi, faqat oʻzingiz yuborgan shikoyatdagi javob matni bundan mustasno."},
				{"Kirish va xavfsizlik", "Admin panelga faqat vakolatli administratorlar kira oladi. Unda pochtasining bir qismi yashirilgan hisoblar, tariflar, hisoblagichlar, soʻrov metamaʼlumotlari va yuborilgan shikoyatlar koʻrinadi; soʻrov matnlari ekrani yoʻq, chunki ular saqlanmaydi. Ulanishlar shifrlanadi, push-tokenlar shifrlangan holda, kirish kodlari esa faqat xesh koʻrinishida saqlanadi."},
				{"Tanlovingiz va huquqlaringiz", "Ilovada profilingizni koʻrish va oʻzgartirish, bildirishnoma toifalarini yoqish yoki oʻchirish (reklama bildirishnomalari oʻzingiz yoqmaguningizcha oʻchiq) va Sozlamalar → Maxfiylik boʻlimida AI ishlov berishga rozilikni qaytarib olish mumkin: yana rozilik bermaguningizcha AI javoblar ishlamaydi, hisob saqlanadi. AI-profilni saytdagi shaxsiy kabinetda koʻrish, oʻzgartirish yoki oʻchirish mumkin. Hisobni Sozlamalar → Hisob → Hisobni oʻchirish boʻlimida yoki " + info.DeletionURL + " sahifasida oʻchirish mumkin — u darhol oʻchiriladi. " + apple(
					"Apple orqali kirgan boʻlsangiz, iPhone ilovasida hisobni oʻchirganingizda Apple’dan Apple orqali kirishni uzishni ham soʻraymiz; Reply AI’ni Apple ID sozlamalaridagi «Apple orqali kirish» boʻlimidan istalgan vaqtda oʻzingiz ham olib tashlashingiz mumkin.",
					"Apple orqali kirgan boʻlsangiz, Reply AI’ni Apple ID sozlamalaridagi «Apple orqali kirish» boʻlimidan olib tashlashingiz mumkin.") + " Maʼlumotlaringiz nusxasini olish, ularni tuzatish yoki savol berish uchun " + reach + "."},
				{"Bolalar", "Reply AI 13 yoshga toʻlmagan bolalar uchun moʻljallanmagan."},
				{"Siyosatdagi oʻzgarishlar", "Siyosatning yangi tahriri ushbu sahifada sanasi bilan eʼlon qilinadi. Agar oʻzgarish matnlarni qayta ishlashga taalluqli boʻlsa, AI javoblar yana ishlashi uchun ilova yangi versiyani qabul qilishni soʻraydi."},
			}
		}
	}
	return renderSections(sections, locale)
}

// renderSections — тақырып пен мәтін; мәтіндегі әр жол — бөлек абзац.
func renderSections(all map[string][][2]string, locale string) string {
	sections, ok := all[locale]
	if !ok {
		sections = all["en"]
	}
	var b strings.Builder
	for _, s := range sections {
		b.WriteString("<h2>")
		b.WriteString(template.HTMLEscapeString(s[0]))
		b.WriteString("</h2>")
		for _, paragraph := range strings.Split(s[1], "\n") {
			b.WriteString("<p>")
			b.WriteString(template.HTMLEscapeString(paragraph))
			b.WriteString("</p>")
		}
	}
	return b.String()
}
