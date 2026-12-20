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

    var title: LocalizedStringKey {
        switch self {
        case .keyboardInstallation: "tutorial.setup.keyboardInstallation.title"
        case .keyboardFullAccess: "tutorial.setup.keyboardFullAccess.title"
        case .microphonePermission: "tutorial.setup.microphonePermission.title"
        case .microphoneUse: "tutorial.setup.microphoneUse.title"
        }
    }

    var instructions: LocalizedStringKey {
        switch self {
        case .keyboardInstallation: "tutorial.setup.keyboardInstallation.body"
        case .keyboardFullAccess: "tutorial.setup.keyboardFullAccess.body"
        case .microphonePermission: "tutorial.setup.microphonePermission.body"
        case .microphoneUse: "tutorial.setup.microphoneUse.body"
        }
    }
}

/// The offline guide is available before sign-in and can be reopened from Settings.
struct SetupPermissionsTutorialView: View {
    var onContinue: (() -> Void)? = nil

    @Environment(AppSettings.self) private var settings
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var stepIndex = 0

    private let steps = SetupTutorialStep.allCases
    private var isLastStep: Bool { stepIndex == steps.count - 1 }

    var body: some View {
        let step = steps[stepIndex]
        GeometryReader { geometry in
            let size = geometry.size
            let wide = DS.Layout.fitsColumns(width: size.width, typeSize: typeSize)
            let short = !wide && size.height < 720
            let previewHeight = wide ? min(600, max(250, size.height - 190))
                                     : min(320, max(144, size.height - 490))
            let pinActions = !wide && !typeSize.isAccessibilitySize && size.height >= 440
            ScrollView {
                AdaptiveColumns(isWide: wide, alignment: .center, spacing: DS.Spacing.m) {
                    VStack(alignment: .leading, spacing: wide ? DS.Spacing.l : DS.Spacing.m) {
                        progress
                        VStack(alignment: .leading, spacing: DS.Spacing.xs) {
                            Text(step.title)
                                .font((short ? Font.title2 : .title).bold())
                                .accessibilityAddTraits(.isHeader)
                            Text(step.instructions)
                                .font(short ? .callout : .body)
                                .foregroundStyle(.secondary)
                        }
                        .accessibilityIdentifier("setupTutorial.\(step.rawValue).heading")
                        if step == .microphoneUse {
                            if #unavailable(iOS 18) {
                                Text("tutorial.voice.ios17")
                                    .font(.footnote)
                                    .foregroundStyle(.secondary)
                            }
                        }
                        if wide { actions }
                    }
                } trailing: {
                    VStack(spacing: DS.Spacing.m) {
                        TutorialVideoPlayer(language: settings.effectiveLanguage, guide: .setup(step),
                                            maximumPreviewHeight: previewHeight,
                                            compactPreview: !wide && size.width >= 360 && typeSize <= .xLarge)
                            .dsCard()
                            .frame(maxWidth: wide ? 360 : nil)
                        if !wide && !pinActions { actions }
                    }
                }
                .padding(.vertical, DS.Spacing.m)
                .frame(minHeight: wide ? size.height : nil)
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if pinActions {
                    actions
                        .padding(.horizontal, DS.Spacing.l)
                        .padding(.vertical, DS.Spacing.xs)
                        .frame(maxWidth: DS.Layout.readableWidth)
                        .frame(maxWidth: .infinity)
                        .background(Color.dsBackground)
                }
            }
        }
        .background(Color.dsBackground)
        .id(step)
        .navigationTitle("tutorial.setup.title")
        .navigationBarTitleDisplayMode(.inline)
    }

    private var progress: some View {
        HStack(spacing: DS.Spacing.m) {
            if onContinue != nil {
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
        }
    }

    private var actions: some View {
        VStack(spacing: DS.Spacing.xxs) {
            Button(isLastStep ? "common.done" : "onboarding.next", action: advance)
                .buttonStyle(.dsPrimary)
                .accessibilityIdentifier("setupTutorial.continue")
            HStack(spacing: DS.Spacing.s) {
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
