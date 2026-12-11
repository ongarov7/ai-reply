import SwiftUI
import UIKit

/// Genuine Simulator footage accompanies the written setup steps. Watching the
/// guide never starts dictation, changes consent or grants a system permission.
struct VoiceTutorialView: View {
    var isInVoiceScreen = false

    @Environment(AppSettings.self) private var settings
    @Environment(VoiceAssistantController.self) private var voice
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: DS.Spacing.l) {
                OnboardingStepTitle("tutorial.voice.title", "tutorial.voice.body")

                VStack(alignment: .leading, spacing: DS.Spacing.m) {
                    step(1, "permission")
                    Button("tutorial.voice.openDictation") {
                        if isInVoiceScreen { dismiss() } else { voice.open() }
                    }
                    .buttonStyle(.dsText)
                    .accessibilityIdentifier("voiceTutorial.openDictation")
                }
                .dsCard()

                if #available(iOS 18, *) {
                    VStack(alignment: .leading, spacing: DS.Spacing.m) {
                        Text("tutorial.voice.controlCenter.title")
                            .font(.headline)
                            .accessibilityAddTraits(.isHeader)
                        VoiceControlCenterPracticeLink()
                        VoiceControlCenterSteps(startingAt: 2)
                        step(7, "try")
                    }
                    .dsCard()

                    TutorialVideoPlayer(language: settings.effectiveLanguage, guide: .voice)
                } else {
                    Text("tutorial.voice.ios17")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }

                VStack(alignment: .leading, spacing: DS.Spacing.s) {
                    Text("tutorial.voice.denied")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                    if #available(iOS 18, *) {
                        VStack(alignment: .leading, spacing: DS.Spacing.xxs) {
                            Text("tutorial.voice.activity.title")
                                .font(.footnote.weight(.semibold))
                            Text("tutorial.voice.activity.body")
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                        }
                    }
                    Button("tutorial.voice.settings") {
                        guard let url = URL(string: UIApplication.openSettingsURLString) else { return }
                        openURL(url)
                    }
                    .frame(minHeight: DS.Layout.minimumTouchTarget)
                    .accessibilityIdentifier("voiceTutorial.settings")
                }
                .dsCard()

                Text("tutorial.voice.privacy")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            .padding(DS.Spacing.l)
            .frame(maxWidth: DS.Layout.readableWidth, alignment: .leading)
            .frame(maxWidth: .infinity)
        }
        .background(Color.dsBackground)
        .navigationTitle("tutorial.voice.nav")
        .navigationBarTitleDisplayMode(.inline)
        .accessibilityIdentifier("voiceTutorial.screen")
    }

    private func step(_ number: Int, _ name: String) -> some View {
        let prefix = "tutorial.voice." + name
        return DSStepRow(index: number, text: LocalizedStringKey(prefix + ".title"),
                         detail: LocalizedStringKey(prefix + ".body"))
            .accessibilityIdentifier("voiceTutorial.step.\(name)")
    }
}

struct VoiceControlCenterHelp: View {
    var body: some View {
        DisclosureGroup {
            VStack(alignment: .leading, spacing: DS.Spacing.m) {
                VoiceControlCenterPracticeLink()
                VoiceControlCenterSteps()
                Text("tutorial.voice.try.body")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
            .padding(.top, DS.Spacing.s)
            .padding(.bottom, DS.Spacing.xs)
        } label: {
            Label("tutorial.voice.controlCenter.title", systemImage: "switch.2")
                .font(.subheadline.weight(.semibold))
                .fixedSize(horizontal: false, vertical: true)
                .frame(minHeight: DS.Layout.minimumTouchTarget, alignment: .leading)
        }
    }
}

struct VoiceControlCenterSteps: View {
    var startingAt = 1

    var body: some View {
        VStack(alignment: .leading, spacing: DS.Spacing.m) {
            DSStepRow(index: startingAt, text: "tutorial.voice.openControlCenter.title",
                      detail: "tutorial.voice.openControlCenter.body")
                .accessibilityIdentifier("voiceTutorial.step.openControlCenter")
            DSStepRow(index: startingAt + 1, text: "tutorial.voice.openControlGallery.title",
                      detail: "tutorial.voice.openControlGallery.body")
                .accessibilityIdentifier("voiceTutorial.step.openControlGallery")
            DSStepRow(index: startingAt + 2, text: "tutorial.voice.searchControl.title",
                      detail: "tutorial.voice.searchControl.body")
                .accessibilityIdentifier("voiceTutorial.step.searchControl")
            DSStepRow(index: startingAt + 3, text: "tutorial.voice.control.title",
                      detail: "tutorial.voice.control.body")
                .accessibilityIdentifier("voiceTutorial.step.control")
            DSStepRow(index: startingAt + 4, text: "tutorial.voice.finishControl.title",
                      detail: "tutorial.voice.finishControl.body")
                .accessibilityIdentifier("voiceTutorial.step.finishControl")
        }
    }
}

private struct VoiceControlCenterPracticeLink: View {
    @State private var isShowingPractice = false

    var body: some View {
        Button {
            isShowingPractice = true
        } label: {
            Label("tutorial.voice.practice.launch", systemImage: "hand.tap")
                .frame(minHeight: DS.Layout.minimumTouchTarget)
        }
        .buttonStyle(.dsText)
        .accessibilityIdentifier("voiceControlCenter.practice")
        .sheet(isPresented: $isShowingPractice) {
            VoiceControlCenterPractice()
        }
    }
}

private struct VoiceControlCenterPractice: View {
    private enum Step: Int, CaseIterable {
        case open, edit, gallery, search, finish, start, dictation, done
    }

    @Environment(\.dismiss) private var dismiss
    @State private var step = Step.open
    @State private var search = ""

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: DS.Spacing.l) {
                    ProgressView(value: Double(step.rawValue + 1), total: Double(Step.allCases.count))
                    let copy = instruction
                    OnboardingStepTitle(copy.title, copy.body)
                    VStack(alignment: .leading, spacing: DS.Spacing.m) {
                        controls
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .dsCard()
                }
                .padding(DS.Spacing.l)
                .frame(maxWidth: DS.Layout.readableWidth)
                .frame(maxWidth: .infinity)
            }
            .scrollDismissesKeyboard(.interactively)
            .background(Color.dsBackground)
            .navigationTitle("tutorial.voice.practice.title")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("common.close") { dismiss() }
                }
            }
        }
    }

    private var instruction: (title: LocalizedStringKey, body: LocalizedStringKey) {
        switch step {
        case .open: ("tutorial.voice.openControlCenter.title", "tutorial.voice.openControlCenter.body")
        case .edit, .gallery: ("tutorial.voice.openControlGallery.title", "tutorial.voice.openControlGallery.body")
        case .search: ("tutorial.voice.searchControl.title", "tutorial.voice.searchControl.body")
        case .finish: ("tutorial.voice.finishControl.title", "tutorial.voice.finishControl.body")
        case .start: ("tutorial.voice.try.title", "tutorial.voice.try.body")
        case .dictation: ("tutorial.voice.practice.recording.title", "tutorial.voice.practice.recording.body")
        case .done: ("tutorial.voice.practice.done.title", "tutorial.voice.practice.done.body")
        }
    }

    @ViewBuilder
    private var controls: some View {
        switch step {
        case .open:
            action("tutorial.voice.practice.open", icon: "arrow.down", next: .edit)
        case .edit:
            Button {
                step = .gallery
            } label: {
                Image(systemName: "plus")
                    .font(.headline)
                    .frame(width: DS.Layout.minimumTouchTarget, height: DS.Layout.minimumTouchTarget)
                    .background(Color.accentColor.opacity(0.12), in: Circle())
            }
            .buttonStyle(.plain)
            .foregroundStyle(Color.accentColor)
            .accessibilityLabel("tutorial.voice.openControlGallery.title")
            .accessibilityIdentifier("voiceControlCenter.practice.plus")
        case .gallery:
            action("tutorial.voice.practice.add", icon: "plus", next: .search)
        case .search:
            TextField("tutorial.voice.practice.search", text: $search)
                .textFieldStyle(.roundedBorder)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            let query = search.trimmingCharacters(in: .whitespacesAndNewlines)
            if !query.isEmpty, "Reply AI".localizedCaseInsensitiveContains(query) {
                action("Reply AI Voice", icon: "mic.fill", next: .finish)
            } else {
                Button("tutorial.voice.practice.typeName") { search = "Reply AI" }
                    .buttonStyle(.dsText)
            }
        case .finish:
            Label("Reply AI Voice", systemImage: "mic.fill")
                .font(.headline)
            action("tutorial.voice.practice.finish", icon: "checkmark", next: .start)
        case .start:
            action("Reply AI Voice", icon: "mic.fill", next: .dictation)
        case .dictation:
            action("common.done", icon: "checkmark", next: .done)
        case .done:
            Button("common.close") { dismiss() }
                .buttonStyle(.dsPrimary)
        }
    }

    private func action(_ title: LocalizedStringKey, icon: String, next: Step) -> some View {
        Button {
            step = next
        } label: {
            Label(title, systemImage: icon)
        }
        .buttonStyle(.dsPrimary)
    }
}
