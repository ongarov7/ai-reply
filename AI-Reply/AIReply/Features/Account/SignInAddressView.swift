import SwiftUI

struct SignInAddressView: View {

    enum Method {
        case email
        case whatsApp
    }

    @Environment(AppSettings.self) private var settings
    @Environment(AccountModel.self) private var account

    let method: Method
    var isLinkingExistingAccount = false
    var onLinkExistingWhatsApp: ((WhatsAppPhoneNumber) -> Void)? = nil
    @State private var address = ""
    @State private var phone = WhatsAppPhoneNumber()
    @FocusState private var isFocused: Bool

    var body: some View {
        AuthScreen {
            VStack(alignment: .leading, spacing: DS.Spacing.l) {
                VStack(alignment: .leading, spacing: DS.Spacing.s) {
                    Text(LocalizedStringKey(method == .email ? "account.email.title" : "account.whatsapp.title"))
                        .font(.title.weight(.semibold))
                    Text(subtitle)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }

                if method == .email {
                    EmailField(text: $address, isFocused: $isFocused, hasError: account.errorKey != nil,
                               onSubmit: submit)
                } else {
                    WhatsAppPhoneField(number: $phone, isFocused: $isFocused, hasError: account.errorKey != nil)
                }

                if let errorKey = account.errorKey {
                    AuthErrorLabel(key: errorKey)
                }

                Button(action: submit) {
                    if account.isBusy {
                        ProgressView().tint(.white)
                    } else {
                        Text("account.continue")
                    }
                }
                .buttonStyle(.dsPrimary)
                .disabled(account.isBusy || destination == nil)
                .accessibilityIdentifier(method == .email ? "auth.email.continue" : "auth.whatsapp.continue")

                if let onLinkExistingWhatsApp {
                    Button("account.whatsapp.linkExisting") {
                        isFocused = false
                        onLinkExistingWhatsApp(phone)
                    }
                    .font(.subheadline)
                    .frame(minHeight: DS.Layout.minimumTouchTarget)
                    .disabled(account.isBusy)
                    .accessibilityIdentifier("auth.whatsapp.linkExisting")
                }

                Button("common.back") { account.cancelCodeSignIn() }
                    .font(.subheadline)
                    .disabled(account.isBusy)
            }
        }
        .onAppear {
            if method == .email, address.isEmpty { address = account.pendingEmail }
            if method == .whatsApp, phone.text.isEmpty { phone = WhatsAppPhoneNumber(account.pendingPhone) }
            isFocused = true
        }
    }

    private var subtitle: LocalizedStringKey {
        switch method {
        case .email: isLinkingExistingAccount ? "account.whatsapp.existingEmail" : "account.email.subtitle"
        case .whatsApp: "account.whatsapp.subtitle"
        }
    }

    private var destination: AccountModel.SignInCodeDestination? {
        switch method {
        case .email:
            guard EmailAddress.isPlausible(address) else { return nil }
            return .email(EmailAddress.normalized(address))
        case .whatsApp:
            guard let number = phone.normalized else { return nil }
            return .whatsApp(number)
        }
    }

    private func submit() {
        guard let destination, !account.isBusy else { return }
        isFocused = false
        Task { await account.requestSignInCode(to: destination, locale: settings.effectiveLanguage.rawValue) }
    }
}
