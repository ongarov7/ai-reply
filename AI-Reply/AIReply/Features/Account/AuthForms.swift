import SwiftUI

// MARK: - Pure rules

/// E-mail input as the app sees it. The server normalizes and validates for
/// real; this only decides when Continue can be tapped.
///
/// Пошта: бос орынсыз, кіші әріппен. Нақты тексеру — серверде.
enum EmailAddress {

    /// Trimmed and lowercased, the same rule the server applies.
    static func normalized(_ raw: String) -> String {
        raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }

    /// Looks like one address: something@domain.tld, no spaces.
    static func isPlausible(_ raw: String) -> Bool {
        let value = normalized(raw)
        guard !value.isEmpty, value.count <= 254, !value.contains(where: \.isWhitespace) else { return false }
        let parts = value.split(separator: "@", omittingEmptySubsequences: false)
        guard parts.count == 2, !parts[0].isEmpty else { return false }
        let domain = parts[1]
        return domain.contains(".") && !domain.hasPrefix(".") && !domain.hasSuffix(".") && !domain.contains("..")
    }
}

/// The editable national or international number. The server also checks the
/// country and mobile prefix before sending a code.
struct WhatsAppPhoneNumber: Equatable {
    enum Format: CaseIterable, Hashable {
        case kazakhstan
        case uzbekistan
        case kyrgyzstan
        case international

        var prefix: String { "+" + countryCode }

        var countryCode: String {
            switch self {
            case .kazakhstan: "7"
            case .uzbekistan: "998"
            case .kyrgyzstan: "996"
            case .international: ""
            }
        }

        var digitGroups: [Int] {
            switch self {
            case .kazakhstan: [3, 3, 2, 2]
            case .uzbekistan: [2, 3, 2, 2]
            case .kyrgyzstan: [3, 3, 3]
            case .international: []
            }
        }

        var maximumDigits: Int { self == .international ? 15 : digitGroups.reduce(0, +) }

        var placeholder: String {
            switch self {
            case .kazakhstan: "747 123 45 67"
            case .uzbekistan: "90 123 45 67"
            case .kyrgyzstan: "555 123 456"
            case .international: "992 90 123 45 67"
            }
        }

        var menuLabel: LocalizedStringKey {
            switch self {
            case .kazakhstan: "account.whatsapp.country.kazakhstan"
            case .uzbekistan: "account.whatsapp.country.uzbekistan"
            case .kyrgyzstan: "account.whatsapp.country.kyrgyzstan"
            case .international: "account.whatsapp.otherCountryCode"
            }
        }

        static func matching(_ internationalDigits: String) -> Format? {
            allCases.first { $0 != .international && internationalDigits.hasPrefix($0.countryCode) }
        }
    }

    private(set) var format: Format = .kazakhstan
    private var digits = ""

    init(_ text: String = "") { replaceText(text) }

    var text: String {
        guard format != .international else { return digits }
        var rest = digits[...]
        return format.digitGroups.compactMap { width -> Substring? in
            guard !rest.isEmpty else { return nil }
            let group = rest.prefix(width)
            rest = rest.dropFirst(group.count)
            return group
        }.joined(separator: " ")
    }

    var normalized: String? {
        guard digits.first != "0" else { return nil }
        if format == .international {
            guard (7...format.maximumDigits).contains(digits.count) else { return nil }
            if let country = Format.matching(digits) {
                guard digits.count == country.countryCode.count + country.maximumDigits else { return nil }
            }
        } else {
            guard digits.count == format.maximumDigits else { return nil }
        }
        return format.prefix + digits
    }

    mutating func selectFormat(_ newFormat: Format) {
        guard newFormat != format else { return }
        format = newFormat
        digits = ""
    }

    mutating func replaceText(_ raw: String) {
        let compact = raw.filter { !$0.isWhitespace && !"().-".contains($0) }
        let explicitPrefixLength: Int
        if compact.hasPrefix("+") {
            explicitPrefixLength = 1
        } else {
            explicitPrefixLength = compact.hasPrefix("00") ? 2 : 0
        }
        let entered = String(compact.dropFirst(explicitPrefixLength))
        guard entered.allSatisfy({ ("0"..."9").contains($0) }) else { return }

        let hasKazakhstanTrunkPrefix = format == .kazakhstan && entered.first == "8"
        let isFullNumberWithoutInternationalPrefix = format != .international
            && entered.count == format.countryCode.count + format.maximumDigits
            && (entered.hasPrefix(format.countryCode) || hasKazakhstanTrunkPrefix)
        let isAppendingExtraDigit = digits.count == format.maximumDigits && entered.hasPrefix(digits)
        if explicitPrefixLength > 0 {
            let newFormat = Format.matching(entered) ?? .international
            let nationalDigits = entered.dropFirst(newFormat.countryCode.count)
            guard nationalDigits.count <= newFormat.maximumDigits else { return }
            format = newFormat
            digits = String(nationalDigits)
        } else if isFullNumberWithoutInternationalPrefix, !isAppendingExtraDigit {
            digits = String(entered.dropFirst(format.countryCode.count))
        } else if entered.count <= format.maximumDigits {
            digits = entered
        }
    }
}

/// A sign-in code: exactly four ASCII digits.
///
/// Код — тек 4 ASCII цифр.
enum OTPCode {

    static let length = 4

    /// The first four ASCII digits of whatever was typed, pasted or autofilled:
    /// "Code: 4821" becomes "4821". Other scripts' digits ("٤٨٢١") are not
    /// accepted — the server would reject them, so the field does too.
    static func sanitize(_ raw: String) -> String {
        String(raw.filter { ("0"..."9").contains($0) }.prefix(length))
    }
}

/// The countdown next to "Resend code". Display only: the server enforces
/// the wait and says how long it is.
enum ResendCountdown {

    /// Whole seconds until a new code may be requested, rounded up; 0 once it may.
    static func secondsRemaining(until date: Date, now: Date = Date()) -> Int {
        max(0, Int(date.timeIntervalSince(now).rounded(.up)))
    }
}

// MARK: - Fields

/// The e-mail field used by sign-in and by "Add e-mail" in Settings.
struct EmailField: View {
    @Binding var text: String
    var isFocused: FocusState<Bool>.Binding
    let hasError: Bool
    let onSubmit: () -> Void

    var body: some View {
        TextField("account.email.placeholder", text: $text)
            .keyboardType(.emailAddress)
            .textContentType(.emailAddress)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .submitLabel(.continue)
            .onSubmit(onSubmit)
            .focused(isFocused)
            .padding(.horizontal, DS.Spacing.m)
            .frame(minHeight: 54)
            .background(
                RoundedRectangle(cornerRadius: DS.Radius.large, style: .continuous)
                    .fill(Color.dsSurface)
            )
            .overlay(
                RoundedRectangle(cornerRadius: DS.Radius.large, style: .continuous)
                    .stroke(borderColor, lineWidth: 2)
            )
            .accessibilityIdentifier("auth.email")
    }

    private var borderColor: Color {
        if hasError { return .red }
        return isFocused.wrappedValue ? .accentColor : .clear
    }
}

/// The phone number field used for signing in and linking WhatsApp.
struct WhatsAppPhoneField: View {
    @Binding var number: WhatsAppPhoneNumber
    var isFocused: FocusState<Bool>.Binding
    let hasError: Bool

    var body: some View {
        HStack(spacing: DS.Spacing.s) {
            Menu {
                Picker("account.whatsapp.countryCode",
                       selection: Binding(get: { number.format }, set: selectFormat)) {
                    ForEach(WhatsAppPhoneNumber.Format.allCases, id: \.self) { format in
                        Text(format.menuLabel).tag(format)
                    }
                }
                .pickerStyle(.inline)
            } label: {
                HStack(spacing: DS.Spacing.xxs) {
                    Text(verbatim: number.format.prefix)
                        .fontWeight(.semibold)
                    Image(systemName: "chevron.down")
                        .font(.caption2.weight(.semibold))
                        .accessibilityHidden(true)
                }
                .foregroundStyle(.primary)
                .frame(minHeight: DS.Layout.minimumTouchTarget)
            }
            .accessibilityLabel(Text("account.whatsapp.countryCode"))
            .accessibilityValue(Text(verbatim: number.format.prefix))
            .accessibilityIdentifier("auth.whatsapp.countryCode")

            Divider().frame(height: 24)

            TextField("", text: Binding(get: { number.text }, set: { number.replaceText($0) }),
                      prompt: Text(verbatim: number.format.placeholder))
                .keyboardType(.phonePad)
                .textContentType(.telephoneNumber)
                .autocorrectionDisabled()
                .focused(isFocused)
                .accessibilityLabel(Text("account.whatsapp.phoneNumber"))
                .accessibilityIdentifier("auth.whatsapp.phone")
        }
        .padding(.horizontal, DS.Spacing.m)
        .frame(minHeight: 54)
        .background(RoundedRectangle(cornerRadius: DS.Radius.large).fill(Color.dsSurface))
        .overlay(RoundedRectangle(cornerRadius: DS.Radius.large).strokeBorder(borderColor, lineWidth: 2))
    }

    private var borderColor: Color {
        if hasError { return .red }
        return isFocused.wrappedValue ? .accentColor : .clear
    }

    private func selectFormat(_ format: WhatsAppPhoneNumber.Format) {
        number.selectFormat(format)
        isFocused.wrappedValue = true
    }
}

/// The 4-digit code field.
///
/// One real text field, so the system's one-time-code autofill (from Mail and
/// Messages) and paste both work; input is filtered to four ASCII digits and
/// `onComplete` fires when the fourth arrives.
struct OTPCodeField: View {
    @Binding var code: String
    var isFocused: FocusState<Bool>.Binding
    let hasError: Bool
    var hint: LocalizedStringKey = "account.code.hint"
    let onComplete: () -> Void

    var body: some View {
        TextField("", text: $code, prompt: Text(verbatim: "····"))
            .keyboardType(.numberPad)
            .textContentType(.oneTimeCode)
            .font(.title.weight(.semibold).monospacedDigit())
            .multilineTextAlignment(.center)
            .kerning(12)
            .focused(isFocused)
            .frame(maxWidth: .infinity)
            .frame(height: 64)
            .background(
                RoundedRectangle(cornerRadius: DS.Radius.large, style: .continuous)
                    .fill(Color.dsSurface)
            )
            .overlay(
                RoundedRectangle(cornerRadius: DS.Radius.large, style: .continuous)
                    .stroke(borderColor, lineWidth: 2)
            )
            .onChange(of: code) { _, newValue in
                let clean = OTPCode.sanitize(newValue)
                guard clean == newValue else {
                    code = clean
                    return
                }
                if clean.count == OTPCode.length { onComplete() }
            }
            .accessibilityLabel(Text("account.code.field"))
            .accessibilityHint(Text(hint))
            .accessibilityIdentifier("auth.code")
    }

    private var borderColor: Color {
        if hasError { return .red }
        return isFocused.wrappedValue ? .accentColor : .clear
    }
}

/// "Resend code in 32s", then "Resend code".
struct ResendCodeButton: View {
    let availableAt: Date
    let isBusy: Bool
    let action: () -> Void

    var body: some View {
        TimelineView(.periodic(from: .now, by: 1)) { context in
            let remaining: Int = ResendCountdown.secondsRemaining(until: availableAt, now: context.date)
            if remaining > 0 {
                Text("account.code.resendIn \(remaining)")
                    .foregroundStyle(.secondary)
                    .monospacedDigit()
                    .accessibilityIdentifier("auth.resend.countdown")
            } else {
                Button("account.code.resend", action: action)
                    .disabled(isBusy)
                    .accessibilityIdentifier("auth.resend")
            }
        }
    }
}

/// An error under a field. Always a localization key, never a server sentence.
struct AuthErrorLabel: View {
    let key: String

    var body: some View {
        Label(LocalizedStringKey(key), systemImage: "exclamationmark.triangle")
            .font(.footnote)
            .foregroundStyle(.red)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityIdentifier("auth.error")
    }
}

// MARK: - Provider buttons

enum AuthButton {
    /// One height for the sign-in buttons.
    static let height: CGFloat = 50
}

/// Label for the custom sign-in buttons.
struct AuthButtonLabel: View {
    let title: LocalizedStringKey
    let systemImage: String

    var body: some View {
        HStack(spacing: DS.Spacing.xs) {
            Image(systemName: systemImage)
                .font(.title3)
                .accessibilityHidden(true)
            Text(title)
        }
    }
}

/// Neutral outlined button that sits under Apple's own black/white one.
struct AuthButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        StyleBody(configuration: configuration)
    }

    private struct StyleBody: View {
        let configuration: ButtonStyleConfiguration
        @Environment(\.isEnabled) private var isEnabled

        var body: some View {
            configuration.label
                .font(.body.weight(.semibold))
                .foregroundStyle(Color.primary)
                .frame(maxWidth: .infinity, minHeight: AuthButton.height)
                .background(
                    RoundedRectangle(cornerRadius: DS.Radius.medium, style: .continuous)
                        .fill(Color.dsSurface)
                )
                .overlay(
                    RoundedRectangle(cornerRadius: DS.Radius.medium, style: .continuous)
                        .strokeBorder(Color.dsSeparator, lineWidth: 1)
                )
                .contentShape(Rectangle())
                .opacity(isEnabled ? (configuration.isPressed ? 0.7 : 1) : 0.4)
        }
    }
}
