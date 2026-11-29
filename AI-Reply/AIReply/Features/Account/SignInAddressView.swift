import SwiftUI

struct SignInAddressView: View {

    enum Method {
        case email
        case whatsApp
    }

    @Environment(AppSettings.self) private var settings
    @Environment(AccountModel.self) private var account

    let method: Method
    @State private var address = ""
    @FocusState private var isFocused: Bool

    var body: some View {
        AuthScreen {
            VStack(alignment: .leading, spacing: DS.Spacing.l) {
                VStack(alignment: .leading, spacing: DS.Spacing.s) {
                    Text(LocalizedStringKey(method == .email ? "account.email.title" : "account.whatsapp.title"))
                        .font(.title.weight(.semibold))
                    Text(LocalizedStringKey(method == .email ? "account.email.subtitle" : "account.whatsapp.subtitle"))
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }

                if method == .email {
                    EmailField(text: $address, isFocused: $isFocused, hasError: account.errorKey != nil,
                               onSubmit: submit)
                } else {
                    phoneField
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

                Button("common.back") { account.cancelCodeSignIn() }
                    .font(.subheadline)
                    .disabled(account.isBusy)
            }
        }
        .onAppear {
            if address.isEmpty { address = method == .email ? account.pendingEmail : account.pendingPhone }
            isFocused = true
        }
    }

    private var phoneField: some View {
        TextField("", text: $address, prompt: Text(verbatim: "+7 701 123 45 67"))
            .keyboardType(.phonePad)
            .textContentType(.telephoneNumber)
            .autocorrectionDisabled()
            .focused($isFocused)
            .padding(.horizontal, DS.Spacing.m)
            .frame(minHeight: 54)
            .background(
                RoundedRectangle(cornerRadius: DS.Radius.large, style: .continuous)
                    .fill(Color.dsSurface)
            )
            .overlay(
                RoundedRectangle(cornerRadius: DS.Radius.large, style: .continuous)
                    .stroke(phoneBorderColor, lineWidth: 2)
            )
            .accessibilityLabel(Text("account.whatsapp.phoneNumber"))
            .accessibilityIdentifier("auth.whatsapp.phone")
    }

    private var phoneBorderColor: Color {
        if account.errorKey != nil { return .red }
        return isFocused ? .accentColor : .clear
    }

    private var destination: AccountModel.SignInCodeDestination? {
        switch method {
        case .email:
            guard EmailAddress.isPlausible(address) else { return nil }
            return .email(EmailAddress.normalized(address))
        case .whatsApp:
            guard let number = WhatsAppPhoneNumber.normalized(address) else { return nil }
            return .whatsApp(number)
        }
    }

    private func submit() {
        guard let destination, !account.isBusy else { return }
        isFocused = false
        Task { await account.requestSignInCode(to: destination, locale: settings.effectiveLanguage.rawValue) }
    }
}
