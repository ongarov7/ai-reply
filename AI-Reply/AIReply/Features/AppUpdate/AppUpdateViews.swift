import SwiftUI

/// Keep the whole navigation bar behind the prompt. System presentations,
/// deep links and dictation can take over without dismissing a modal first.
struct AppUpdatePrompt: ViewModifier {
    @Environment(AppUpdateModel.self) private var updates
    @Environment(AppRouter.self) private var router
    @Environment(VoiceAssistantController.self) private var voice
    @Environment(\.scenePhase) private var scenePhase

    func body(content: Content) -> some View {
        let show = scenePhase == .active && updates.showsUpdateCard
            && router.path.isEmpty && router.pending == nil
            && router.webPage == nil && !router.isShowingTutorial
            && !voice.isPresented && !voice.isBusy
        content
            .allowsHitTesting(!show)
            .accessibilityHidden(show)
            .overlay {
                if show, let release = updates.availableRelease {
                    AppUpdateCard(release: release)
                }
            }
    }
}

private struct AppUpdateCard: View {
    let release: AppStoreRelease
    @Environment(AppUpdateModel.self) private var updates
    @Environment(AppSettings.self) private var settings

    var body: some View {
        GeometryReader { geometry in
            ScrollView {
                VStack(spacing: DS.Spacing.l) {
                    AppMarkView(size: 80)
                    VStack(spacing: DS.Spacing.s) {
                        Text("updates.title")
                            .font(.title.bold())
                            .accessibilityAddTraits(.isHeader)
                        Text(verbatim: String(format: settings.localized("updates.body %@"), release.version))
                            .font(.body)
                            .foregroundStyle(.secondary)
                        if updates.status == .openFailed {
                            Text("updates.openFailed")
                                .font(.callout)
                                .foregroundStyle(.red)
                        }
                    }

                    VStack(spacing: DS.Spacing.xxs) {
                        AppStoreUpdateButton(release: release)
                            .buttonStyle(.dsPrimary)
                            .accessibilityIdentifier("updates.card.update")
                        Button("updates.later", action: updates.remindLater)
                            .buttonStyle(.dsText)
                            .keyboardShortcut(.cancelAction)
                            .accessibilityIdentifier("updates.card.later")
                    }
                }
                .multilineTextAlignment(.center)
                .padding(DS.Spacing.l)
                .frame(maxWidth: 440)
                .background(Color.dsSurface, in: RoundedRectangle(cornerRadius: 28, style: .continuous))
                .accessibilityElement(children: .contain)
                .accessibilityAddTraits(.isModal)
                .accessibilityAction(.escape, updates.remindLater)
                .accessibilityIdentifier("updates.card")
                .padding(DS.Spacing.m)
                .frame(maxWidth: .infinity, minHeight: geometry.size.height)
            }
            .scrollBounceBehavior(.basedOnSize)
        }
        .background(Color.black.opacity(0.45).ignoresSafeArea())
    }
}

private struct AppStoreUpdateButton: View {
    let release: AppStoreRelease
    @Environment(AppUpdateModel.self) private var updates
    @Environment(\.openURL) private var openURL

    var body: some View {
        Button("updates.update") {
            openURL(release.storeURL) { accepted in
                updates.appStoreOpenCompleted(for: release, accepted: accepted)
            }
        }
    }
}

struct AppUpdateSettingsSection: View {
    @Environment(AppUpdateModel.self) private var updates
    @Environment(AppSettings.self) private var settings

    var body: some View {
        Section("updates.about") {
            LabeledContent("updates.version", value: updates.installedVersion)
            Button {
                Task { await updates.checkForUpdates(manual: true) }
            } label: {
                HStack {
                    Text(LocalizedStringKey(updates.isChecking ? "updates.checking" : "updates.check"))
                    if updates.isChecking {
                        Spacer()
                        ProgressView()
                    }
                }
            }
            .disabled(updates.isChecking)
            .accessibilityIdentifier("updates.settings.check")

            if let release = updates.availableRelease {
                AppStoreUpdateButton(release: release)
                    .accessibilityIdentifier("updates.settings.update")
                if updates.status == .available {
                    Text(verbatim: String(format: settings.localized("updates.body %@"), release.version))
                        .font(.footnote).foregroundStyle(.secondary)
                }
            }
            if let key = updates.statusKey {
                Text(LocalizedStringKey(key))
                    .font(.footnote).foregroundStyle(.secondary)
                    .accessibilityIdentifier("updates.settings.status")
            }
        }
    }
}
