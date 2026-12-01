import SwiftUI

/// Decides whether the app shows its normal content or the sign-in flow.
///
/// Тіркелгі қажет болса — кіру экраны, әйтпесе қосымша әдеттегідей ашылады.
///
struct AccountGateView<Content: View>: View {

    @Environment(AccountModel.self) private var account
    @Environment(ReplyConfigurationModel.self) private var configuration

    @ViewBuilder var content: Content

    @AppStorage("tutorial.setup.introDismissed") private var didDismissSetupIntro = false
    @State private var isCompletingRegistration = false
    @State private var phoneForExistingAccount: WhatsAppPhoneNumber?
    @State private var linkSuggestion: LinkSuggestion?
    @State private var showsExistingWhatsApp = false

    private struct LinkSuggestion: Identifiable {
        let method: AccountModel.ContactMethod
        let userID: String
        var phone = WhatsAppPhoneNumber()
        var id: AccountModel.ContactMethod { method }
        var preferenceKey: String { "account.linkSuggestion.\(method.rawValue).\(userID)" }
    }

    var body: some View {
        Group {
            if !didDismissSetupIntro && configuration.needsOnboarding && !account.hasAcceptedLegal {
                SetupPermissionsTutorialView(onContinue: { didDismissSetupIntro = true })
            } else if !account.isBootstrapComplete {
                ProgressView()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color.dsBackground)
            } else if !account.hasAcceptedLegal {
                LegalConsentView()
            } else if isCompletingRegistration {
                RegistrationStepView { isCompletingRegistration = false }
            } else {
                switch account.phase {
                case .signedOut:
                    SignInView { isNewUser in isCompletingRegistration = isNewUser }
                case .enteringEmail:
                    SignInAddressView(method: .email, isLinkingExistingAccount: phoneForExistingAccount != nil)
                case .enteringWhatsApp:
                    SignInAddressView(method: .whatsApp, onLinkExistingWhatsApp: existingAccountAction)
                case let .awaitingCode(challenge):
                    VerifyCodeView(challenge: challenge) { isNewUser in
                        finishCodeSignIn(challenge.destination, isNewUser: isNewUser)
                    }
                case .signedIn:
                    content
                        .sheet(item: $linkSuggestion) { suggestion in
                            LinkContactView(method: suggestion.method, initialPhone: suggestion.phone, isSuggested: true)
                                .onAppear { UserDefaults.standard.set(true, forKey: suggestion.preferenceKey) }
                        }
                }
            }
        }
        .animation(.default, value: account.phase)
        .onChange(of: account.phase) { _, phase in
            if phase == .signedOut {
                isCompletingRegistration = false
                phoneForExistingAccount = nil
                linkSuggestion = nil
            }
        }
        .alert("account.error.whatsappAlreadyOnAccount", isPresented: $showsExistingWhatsApp) {
            Button("common.done", role: .cancel) {}
        }
        // Said once, over whichever screen comes next: "your account has
        // been deleted" lands on the consent or sign-in screen.
        .alert(Text(LocalizedStringKey(account.noticeKey ?? "")), isPresented: noticeBinding) {
            Button("common.done", role: .cancel) { account.dismissNotice() }
        }
        .task {
            await account.bootstrap()
        }
    }

    private var existingAccountAction: ((WhatsAppPhoneNumber) -> Void)? {
        guard account.offersWhatsAppLink else { return nil }
        return { phone in
            phoneForExistingAccount = phone
            account.startEmailSignIn()
        }
    }

    private func finishCodeSignIn(_ destination: AccountModel.SignInCodeDestination, isNewUser: Bool) {
        isCompletingRegistration = isNewUser
        defer { phoneForExistingAccount = nil }
        switch destination {
        case .email:
            if account.canLinkWhatsApp {
                let initialPhone = phoneForExistingAccount ?? WhatsAppPhoneNumber(account.user?.phone ?? "")
                suggestLink(.whatsApp, phone: initialPhone, explicitlyRequested: phoneForExistingAccount != nil)
            } else if let requestedPhone = phoneForExistingAccount?.normalized,
                      let linkedPhone = account.user?.verifiedPhone, requestedPhone != linkedPhone {
                showsExistingWhatsApp = true
            }
        case .whatsApp:
            if account.user?.needsEmail == true, account.features?.emailOTP != false {
                suggestLink(.email)
            }
        }
    }

    private func suggestLink(_ method: AccountModel.ContactMethod, phone: WhatsAppPhoneNumber = WhatsAppPhoneNumber(),
                             explicitlyRequested: Bool = false) {
        guard let userID = account.user?.id else { return }
        let suggestion = LinkSuggestion(method: method, userID: userID, phone: phone)
        guard explicitlyRequested || !UserDefaults.standard.bool(forKey: suggestion.preferenceKey) else { return }
        linkSuggestion = suggestion
    }

    private var noticeBinding: Binding<Bool> {
        Binding(get: { account.noticeKey != nil }, set: { if !$0 { account.dismissNotice() } })
    }
}

private struct LegalConsentView: View {
    @Environment(AppSettings.self) private var settings
    @Environment(AccountModel.self) private var account
    @Environment(\.openURL) private var openURL

    @State private var isAccepted = false
    /// The second, separate consent: the texts go to the AI provider.
    @State private var isAIAccepted = false
    @State private var isSubmitting = false
    @State private var isShowingDecline = false

    var body: some View {
        AuthScreen {
            VStack(alignment: .leading, spacing: DS.Spacing.l) {
                VStack(alignment: .leading, spacing: DS.Spacing.s) {
                    AppMarkView(size: 56)
                    Text("legal.consent.title").font(.title.weight(.semibold))
                    Text("legal.consent.body")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }

                VStack(alignment: .leading, spacing: DS.Spacing.m) {
                    disclosure("legal.consent.recipient.title", body: "legal.consent.recipient.body")
                    disclosure("legal.consent.data.title", body: "legal.consent.ai")
                    disclosure("legal.consent.processing.title", body: "legal.consent.processing.body")
                }
                .padding(DS.Spacing.m)
                .background(RoundedRectangle(cornerRadius: DS.Radius.large).fill(Color.dsSurface))

                VStack(spacing: 0) {
                    legalLink("legal.terms", urlString: account.legalConfig.termsURL)
                    Divider().padding(.leading, 44)
                    legalLink("legal.privacy", urlString: account.legalConfig.privacyURL)
                }
                .padding(.vertical, DS.Spacing.xxs)
                .background(
                    RoundedRectangle(cornerRadius: DS.Radius.large, style: .continuous)
                        .fill(Color.dsSurface)
                )

                checkbox("legal.consent.checkbox", isOn: $isAccepted)
                checkbox("legal.consent.aiCheckbox", isOn: $isAIAccepted)

                Button {
                    isSubmitting = true
                    Task {
                        await account.acceptLegal(locale: settings.effectiveLanguage.rawValue)
                        isSubmitting = false
                    }
                } label: {
                    if isSubmitting { ProgressView().tint(.white) }
                    else { Text("legal.consent.continue") }
                }
                .buttonStyle(.dsPrimary)
                .disabled(!isAccepted || !isAIAccepted || isSubmitting)
                .accessibilityIdentifier("consent.accept")

                Button("legal.consent.decline") {
                    isAIAccepted = false
                    isShowingDecline = true
                }
                .frame(maxWidth: .infinity, minHeight: DS.Layout.minimumTouchTarget)
                .disabled(isSubmitting)
                .accessibilityIdentifier("consent.decline")

                Text("legal.consent.footer")
                    .font(.caption)
                    .foregroundStyle(.secondary)

                // Signed in, nobody is held here: signing out and deleting
                // the account need no consent first (withdrawn, a new version
                // of the documents, or the server asking again).
                if account.isSignedIn {
                    VStack(alignment: .leading, spacing: 0) {
                        Divider()
                        AccountExitActions()
                    }
                    .buttonStyle(ExitActionButtonStyle())
                }
            }
        }
        .alert("legal.consent.declined.title", isPresented: $isShowingDecline) {
            Button("common.done", role: .cancel) { }
        } message: {
            Text("legal.consent.declined.body")
        }
    }

    private func disclosure(_ title: LocalizedStringKey, body: LocalizedStringKey) -> some View {
        VStack(alignment: .leading, spacing: DS.Spacing.xs) {
            Text(title).font(.subheadline.weight(.semibold)).accessibilityAddTraits(.isHeader)
            Text(body).font(.subheadline).fixedSize(horizontal: false, vertical: true)
        }
    }

    private func checkbox(_ title: LocalizedStringKey, isOn: Binding<Bool>) -> some View {
        Button { isOn.wrappedValue.toggle() } label: {
            HStack(alignment: .top, spacing: DS.Spacing.s) {
                Image(systemName: isOn.wrappedValue ? "checkmark.square.fill" : "square")
                    .font(.title3)
                    .foregroundStyle(isOn.wrappedValue ? Color.accentColor : Color.secondary)
                Text(title)
                    .font(.subheadline)
                    .foregroundStyle(.primary)
                    .multilineTextAlignment(.leading)
            }
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isOn.wrappedValue ? .isSelected : [])
    }

    private func legalLink(_ title: LocalizedStringKey, urlString: String) -> some View {
        Button {
            guard var components = URLComponents(string: urlString) else { return }
            components.queryItems = [URLQueryItem(name: "lang", value: settings.effectiveLanguage.rawValue)]
            if let url = components.url { openURL(url) }
        } label: {
            HStack(spacing: DS.Spacing.s) {
                Image(systemName: "doc.text")
                    .frame(width: 24)
                    .foregroundStyle(Color.accentColor)
                Text(title).foregroundStyle(.primary)
                Spacer()
                Image(systemName: "arrow.up.right")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, DS.Spacing.m)
            .frame(minHeight: DS.Layout.minimumTouchTarget)
        }
        .buttonStyle(.plain)
    }
}

/// The quiet ways out under the consent: text only, a full touch target.
private struct ExitActionButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        StyleBody(configuration: configuration)
    }

    private struct StyleBody: View {
        let configuration: ButtonStyleConfiguration
        @Environment(\.isEnabled) private var isEnabled

        var body: some View {
            configuration.label
                .font(.subheadline.weight(.medium))
                .foregroundStyle(configuration.role == .destructive ? Color.red : Color.accentColor)
                .frame(minHeight: DS.Layout.minimumTouchTarget)
                .contentShape(Rectangle())
                .opacity(isEnabled ? (configuration.isPressed ? 0.6 : 1) : 0.4)
        }
    }
}
