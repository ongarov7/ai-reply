import SwiftUI

/// The account block inside Settings.
///
/// Баптаулардағы тіркелгі бөлімі: тариф, квота, шығу.
///
/// Shows what the user needs to recognise their account and nothing more: the
/// address (or provider) it signs in with, the current plan, what is left
/// today, and the ways out - signing out, or deleting the account.
struct AccountSettingsSection: View {

    @Environment(AppSettings.self) private var settings
    @Environment(AccountModel.self) private var account

    @State private var contactToLink: AccountModel.ContactMethod?

    var body: some View {
        Section {
            if account.isSignedIn {
                contactDetails

                if account.user?.needsEmail == true {
                    Button {
                        contactToLink = .email
                    } label: {
                        Label("settings.account.addEmail", systemImage: "envelope.badge")
                    }
                }
                if account.canLinkWhatsApp {
                    Button {
                        contactToLink = .whatsApp
                    } label: {
                        Label("settings.account.addWhatsApp", systemImage: "phone.badge.plus")
                    }
                }

                NavigationLink {
                    SubscriptionView()
                } label: {
                    LabeledContent {
                        Text(verbatim: planSummary)
                            .foregroundStyle(.secondary)
                    } label: {
                        Label("settings.account.plan", systemImage: "gauge.with.dots.needle.bottom.50percent")
                    }
                }

                AccountExitActions()
            } else {
                Label("settings.account.signedOut", systemImage: "person.crop.circle.badge.questionmark")
                    .foregroundStyle(.secondary)
            }
        } header: {
            Text("settings.account")
        } footer: {
            if account.isSignedIn, account.user?.needsEmail == true {
                Text("settings.account.addEmail.footer")
            } else {
                Text("settings.account.footer")
            }
        }
        .sheet(item: $contactToLink) { method in
            LinkContactView(method: method, initialPhone: WhatsAppPhoneNumber(account.user?.phone ?? ""))
        }
        .task { await account.refresh() }
    }

    @ViewBuilder
    private var contactDetails: some View {
        let email = account.user?.email ?? ""
        let phone = account.user?.verifiedPhone ?? ""
        if email.isEmpty && phone.isEmpty {
            contactRow(value: account.displayIdentifier, title: "settings.account.identifier", icon: "person.crop.circle")
        }
        if !email.isEmpty {
            contactRow(value: email, title: "settings.account.email", icon: "envelope")
        }
        if !phone.isEmpty {
            contactRow(value: phone, title: "WhatsApp", icon: "phone")
        }
    }

    private func contactRow(value: String, title: LocalizedStringKey, icon: String) -> some View {
        LabeledContent {
            Text(verbatim: value).foregroundStyle(.secondary)
        } label: {
            Label(title, systemImage: icon)
        }
    }

    private var planSummary: String {
        guard let plan = account.subscription?.plan else { return "—" }
        let name = plan.localizedName(settings.effectiveLanguage.rawValue)
        if account.usage.unlimited { return "\(name) · ∞" }
        // With a balance beyond the plan, what can be used today in all;
        // otherwise the plan's day as before.
        if account.usage.hasBalance { return "\(name) · \(account.usage.availableNow)" }
        guard account.usage.dailyLimit > 0 else { return name }
        return "\(name) · \(account.usage.remainingToday)/\(account.usage.dailyLimit)"
    }
}

/// Sign out and Delete account, each behind its confirmation.
///
/// Шығу және тіркелгіні жою: баптауларда да, келісім экранында да.
///
/// Settings shows them in the account section. The consent screen shows them
/// to a signed-in user too, so nobody has to agree to anything to sign out
/// or to delete the account.
struct AccountExitActions: View {

    @Environment(AccountModel.self) private var account

    @State private var isConfirmingSignOut = false
    @State private var isConfirmingDeletion = false
    @State private var isDeleting = false
    /// Why the deletion did not happen, shown in an alert.
    @State private var deletionFailureKey: String?

    var body: some View {
        Button(role: .destructive) {
            isConfirmingSignOut = true
        } label: {
            Label("settings.account.signOut", systemImage: "rectangle.portrait.and.arrow.right")
        }
        .confirmationDialog("settings.account.signOut.confirm",
                            isPresented: $isConfirmingSignOut, titleVisibility: .visible) {
            Button("settings.account.signOut", role: .destructive) {
                Task { await account.signOut() }
            }
            Button("common.cancel", role: .cancel) {}
        }

        Button(role: .destructive) {
            isConfirmingDeletion = true
        } label: {
            HStack {
                Label("settings.account.delete", systemImage: "trash")
                if isDeleting {
                    Spacer()
                    ProgressView()
                }
            }
        }
        .disabled(isDeleting)
        .confirmationDialog("settings.account.delete.confirm",
                            isPresented: $isConfirmingDeletion, titleVisibility: .visible) {
            Button("settings.account.delete", role: .destructive) {
                Task {
                    isDeleting = true
                    let outcome = await account.deleteAccount()
                    isDeleting = false
                    if case let .failed(key) = outcome { deletionFailureKey = key }
                }
            }
            Button("common.cancel", role: .cancel) {}
        } message: {
            Text("settings.account.delete.body")
        }
        .alert(Text(LocalizedStringKey(deletionFailureKey ?? "account.delete.failed")),
               isPresented: deletionFailureBinding) {
            Button("common.done", role: .cancel) {}
        }
    }

    private var deletionFailureBinding: Binding<Bool> {
        Binding(get: { deletionFailureKey != nil }, set: { if !$0 { deletionFailureKey = nil } })
    }
}
