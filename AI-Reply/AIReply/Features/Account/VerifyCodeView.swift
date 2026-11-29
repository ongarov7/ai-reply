import SwiftUI

/// Step two of sign-in: the 4-digit code.
struct VerifyCodeView: View {

    @Environment(AppSettings.self) private var settings
    @Environment(AccountModel.self) private var account

    let challenge: AccountModel.SignInCodeChallenge
    /// Called with `true` when the account was created just now.
    let onVerified: (Bool) -> Void

    @State private var code = ""
    @FocusState private var isFocused: Bool

    var body: some View {
        AuthScreen {
            VStack(alignment: .leading, spacing: DS.Spacing.l) {
                VStack(alignment: .leading, spacing: DS.Spacing.s) {
                    Text("account.code.title").font(.title.weight(.semibold))
                    sentTo
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }

                OTPCodeField(code: $code, isFocused: $isFocused, hasError: account.errorKey != nil,
                             hint: codeHint, onComplete: verify)

                if let errorKey = account.errorKey {
                    AuthErrorLabel(key: errorKey)
                }

                Button(action: verify) {
                    if account.isBusy {
                        ProgressView().tint(.white)
                    } else {
                        Text("account.code.confirm")
                    }
                }
                .buttonStyle(.dsPrimary)
                .disabled(account.isBusy || code.count < OTPCode.length)
                .accessibilityIdentifier("auth.code.confirm")

                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .firstTextBaseline) {
                        resendButton
                        Spacer()
                        changeDestinationButton
                    }
                    VStack(alignment: .leading, spacing: DS.Spacing.xs) {
                        resendButton
                        changeDestinationButton
                    }
                }
                .font(.subheadline)
            }
        }
        .onAppear { isFocused = true }
    }

    private var resendButton: some View {
        ResendCodeButton(availableAt: challenge.resendAvailableAt, isBusy: account.isBusy) {
            code = ""
            isFocused = true
            Task { await account.resendSignInCode(locale: settings.effectiveLanguage.rawValue) }
        }
    }

    private var sentTo: Text {
        switch challenge.destination {
        case let .email(email): Text("account.code.sentTo \(email)")
        case let .whatsApp(phone): Text("account.code.sentToWhatsApp \(phone)")
        }
    }

    private var changeDestinationButton: some View {
        let title: LocalizedStringKey = switch challenge.destination {
        case .email: "account.code.changeEmail"
        case .whatsApp: "account.code.changePhone"
        }
        return Button(title) { account.editSignInDestination() }
            .disabled(account.isBusy)
    }

    private var codeHint: LocalizedStringKey {
        switch challenge.destination {
        case .email: "account.code.hint"
        case .whatsApp: "account.whatsapp.codeHint"
        }
    }

    private func verify() {
        guard code.count == OTPCode.length, !account.isBusy else { return }
        let entered = code
        Task {
            switch await account.verifySignInCode(entered) {
            case .signedIn(let isNewUser):
                onVerified(isNewUser)
            case .failed(let clearCode):
                if clearCode { code = "" }
                isFocused = true
            case .cancelled:
                break
            }
        }
    }
}
