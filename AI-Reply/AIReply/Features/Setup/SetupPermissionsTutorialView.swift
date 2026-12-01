import SwiftUI

enum SetupTutorialStep: String, CaseIterable {
    case keyboardInstallation
    case keyboardFullAccess
    case microphonePermission
    case microphoneUse

    var filePrefix: String {
        switch self {
        case .keyboardInstallation: "ios-keyboard-installation"
        case .keyboardFullAccess: "ios-keyboard-full-access"
        case .microphonePermission: "ios-microphone-permission"
        case .microphoneUse: "ios-microphone-use"
        }
    }

    var title: LocalizedStringKey { LocalizedStringKey("tutorial.setup.\(rawValue).title") }
    var instructions: LocalizedStringKey { LocalizedStringKey("tutorial.setup.\(rawValue).body") }
}

/// The offline guide is available before sign-in and can be reopened from Settings.
struct SetupPermissionsTutorialView: View {
    var onContinue: (() -> Void)? = nil

    @Environment(AppSettings.self) private var settings
    @Environment(\.dismiss) private var dismiss
    @State private var stepIndex = 0

    private let steps = SetupTutorialStep.allCases
    private var isLastStep: Bool { stepIndex == steps.count - 1 }

    var body: some View {
        let step = steps[stepIndex]
        OnboardingPage {
            VStack(alignment: .leading, spacing: DS.Spacing.m) {
                if onContinue != nil && stepIndex == 0 {
                    AppMarkView(size: 44)
                }
                VStack(alignment: .leading, spacing: DS.Spacing.xs) {
                    Text("tutorial.setup.progress \(stepIndex + 1) \(steps.count)")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(.secondary)
                        .accessibilityIdentifier("setupTutorial.progress")
                    ProgressView(value: Double(stepIndex + 1), total: Double(steps.count))
                        .accessibilityHidden(true)
                }
                OnboardingStepTitle(step.title, step.instructions)
                    .accessibilityIdentifier("setupTutorial.\(step.rawValue).heading")
                if step == .microphoneUse {
                    if #unavailable(iOS 18) {
                        Text("tutorial.voice.ios17")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                    }
                }
                TutorialVideoPlayer(language: settings.effectiveLanguage, guide: .setup(step),
                                    maximumPreviewHeight: 300)
                    .dsCard()
            }
        } buttons: {
            Button(isLastStep ? "common.done" : "onboarding.next", action: advance)
                .buttonStyle(.dsPrimary)
                .accessibilityIdentifier("setupTutorial.continue")
            HStack(spacing: DS.Spacing.l) {
                if stepIndex > 0 {
                    Button("common.back") { stepIndex = max(0, stepIndex - 1) }
                        .accessibilityIdentifier("setupTutorial.back")
                }
                if let onContinue, !isLastStep {
                    Button("tutorial.setup.skip", action: onContinue)
                        .accessibilityIdentifier("setupTutorial.skip")
                }
            }
            .buttonStyle(.dsText)
        }
        .id(step)
        .navigationTitle("tutorial.setup.title")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func advance() {
        if !isLastStep {
            stepIndex += 1
        } else if let onContinue {
            onContinue()
        } else {
            dismiss()
        }
    }
}
