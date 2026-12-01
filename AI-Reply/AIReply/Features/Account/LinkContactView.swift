import SwiftUI

/// Verifies another sign-in method on the current account.
struct LinkContactView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(AppSettings.self) private var settings
    @Environment(AccountModel.self) private var account

    let method: AccountModel.ContactMethod
    let isSuggested: Bool
    @State private var email = ""
    @State private var phone: WhatsAppPhoneNumber
    @State private var code = ""
    @State private var challenge: AccountModel.SignInCodeChallenge?
    @State private var errorKey: String?
    @State private var isBusy = false
    @FocusState private var addressFocused: Bool
    @FocusState private var codeFocused: Bool

    init(method: AccountModel.ContactMethod, initialPhone: WhatsAppPhoneNumber = WhatsAppPhoneNumber(),
         isSuggested: Bool = false) {
        self.method = method
        self.isSuggested = isSuggested
        _phone = State(initialValue: initialPhone)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: DS.Spacing.l) {
                    if let challenge {
                        codeStep(challenge)
                    } else {
                        addressStep
                    }
                    if let errorKey {
                        AuthErrorLabel(key: errorKey)
                    }
                }
                .padding(DS.Spacing.l)
                .frame(maxWidth: DS.Layout.readableWidth, alignment: .leading)
                .frame(maxWidth: .infinity)
            }
            .background(Color.dsBackground)
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(LocalizedStringKey(isSuggested ? "registration.skip" : "common.cancel")) { dismiss() }
                        .disabled(isBusy)
                }
            }
        }
        .interactiveDismissDisabled(isBusy)
    }

    private var title: LocalizedStringKey {
        method == .email ? "settings.account.addEmail.title" : "settings.account.addWhatsApp.title"
    }

    private var addressStep: some View {
        VStack(alignment: .leading, spacing: DS.Spacing.l) {
            Text(LocalizedStringKey(method == .email ? "settings.account.addEmail.body" : "settings.account.addWhatsApp.body"))
                .font(.subheadline)
                .foregroundStyle(.secondary)
            if method == .email {
                EmailField(text: $email, isFocused: $addressFocused, hasError: errorKey != nil, onSubmit: requestCode)
            } else {
                WhatsAppPhoneField(number: $phone, isFocused: $addressFocused, hasError: errorKey != nil)
            }
            Button(action: requestCode) {
                if isBusy { ProgressView().tint(.white) } else { Text("account.continue") }
            }
            .buttonStyle(.dsPrimary)
            .disabled(isBusy || destination == nil)
        }
        .onAppear { addressFocused = true }
    }

    private func codeStep(_ challenge: AccountModel.SignInCodeChallenge) -> some View {
        VStack(alignment: .leading, spacing: DS.Spacing.l) {
            sentTo(challenge.destination)
                .font(.subheadline)
                .foregroundStyle(.secondary)
            OTPCodeField(code: $code, isFocused: $codeFocused, hasError: errorKey != nil,
                         hint: method == .email ? "account.code.hint" : "account.whatsapp.codeHint", onComplete: verify)
            Button(action: verify) {
                if isBusy { ProgressView().tint(.white) } else { Text("account.code.confirm") }
            }
            .buttonStyle(.dsPrimary)
            .disabled(isBusy || code.count < OTPCode.length)
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline) {
                    resendButton(challenge)
                    Spacer()
                    changeDestinationButton
                }
                VStack(alignment: .leading, spacing: DS.Spacing.xs) {
                    resendButton(challenge)
                    changeDestinationButton
                }
            }
            .font(.subheadline)
        }
        .onAppear { codeFocused = true }
    }

    private func sentTo(_ destination: AccountModel.SignInCodeDestination) -> Text {
        switch destination {
        case let .email(email): Text("account.code.sentTo \(email)")
        case let .whatsApp(phone): Text("account.code.sentToWhatsApp \(phone)")
        }
    }

    private func resendButton(_ challenge: AccountModel.SignInCodeChallenge) -> some View {
        ResendCodeButton(availableAt: challenge.resendAvailableAt, isBusy: isBusy) {
            code = ""
            requestCode()
        }
    }

    private var changeDestinationButton: some View {
        Button(LocalizedStringKey(method == .email ? "account.code.changeEmail" : "account.code.changePhone")) {
            challenge = nil
            code = ""
            errorKey = nil
        }
        .disabled(isBusy)
    }

    private var destination: AccountModel.SignInCodeDestination? {
        switch method {
        case .email:
            guard EmailAddress.isPlausible(email) else { return nil }
            return .email(EmailAddress.normalized(email))
        case .whatsApp:
            return phone.normalized.map(AccountModel.SignInCodeDestination.whatsApp)
        }
    }

    private func requestCode() {
        guard let destination, !isBusy else { return }
        isBusy = true
        errorKey = nil
        Task {
            defer { isBusy = false }
            do {
                challenge = try await account.requestContactLinkCode(
                    to: destination, locale: settings.effectiveLanguage.rawValue)
                addressFocused = false
                codeFocused = true
            } catch {
                errorKey = message(for: error)
            }
        }
    }

    private func verify() {
        guard let challenge, code.count == OTPCode.length, !isBusy else { return }
        isBusy = true
        errorKey = nil
        let entered = code
        Task {
            defer { isBusy = false }
            do {
                try await account.verifyContactLinkCode(entered, for: challenge.destination)
                dismiss()
            } catch {
                errorKey = message(for: error)
                if AccountModel.codeIsSpent(error) { code = "" }
            }
        }
    }

    private func message(for error: Error) -> String {
        if method == .whatsApp {
            switch error as? APIError {
            case .invalidRequest: return "account.error.invalidPhone"
            case .conflict: return "account.error.whatsappAlreadyOnAccount"
            default: break
            }
        }
        return AccountModel.message(for: error)
    }
}
