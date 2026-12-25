import SwiftUI

struct NotificationInboxView: View {
    @Environment(NotificationInbox.self) private var inbox

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: DS.Spacing.m) {
                if let issue = inbox.issue {
                    VStack(alignment: .leading, spacing: DS.Spacing.s) {
                        Text(issue.title).foregroundStyle(.secondary)
                        if issue != .unavailable {
                            Button("common.retry") { Task { await inbox.retry() } }
                        }
                    }
                    .dsCard()
                }

                if let newest = inbox.items.first, inbox.unreadCount > 0 {
                    ViewThatFits(in: .horizontal) {
                        HStack {
                            unreadLabel.fixedSize()
                            Spacer()
                            readAllButton(newest.id).fixedSize()
                        }
                        VStack(alignment: .leading, spacing: DS.Spacing.xs) {
                            unreadLabel
                            readAllButton(newest.id)
                        }
                    }
                }
                ForEach(inbox.items) { item in
                    Button { inbox.open(id: item.id) } label: {
                        InboxCard(item: item, showsAction: true)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("inbox.message.\(item.id)")
                }
                if inbox.isLoading {
                    ProgressView().frame(maxWidth: .infinity)
                } else if inbox.nextCursor != nil {
                    Button("inbox.more") { Task { await inbox.more() } }
                        .buttonStyle(.dsSecondary)
                }
            }
            .padding(DS.Spacing.m)
            .frame(maxWidth: DS.Layout.readableWidth)
            .frame(maxWidth: .infinity)
        }
        .overlay {
            if inbox.items.isEmpty && !inbox.isLoading && inbox.issue == nil {
                ContentUnavailableView("inbox.empty", systemImage: "bell",
                                       description: Text("inbox.emptyHint"))
            }
        }
        .navigationTitle("settings.notifications")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                NavigationLink(value: AppRoute.notificationSettings) {
                    Image(systemName: "gearshape")
                }
                .accessibilityLabel("common.settings")
            }
        }
        .background(Color.dsBackground)
        .refreshable { await inbox.refresh() }
        .task { if !inbox.isLoading { await inbox.refresh() } }
    }

    private var unreadLabel: some View {
        Text("inbox.unreadCount \(inbox.unreadCount)")
            .foregroundStyle(.secondary)
            .font(.subheadline)
    }

    private func readAllButton(_ id: String) -> some View {
        Button { inbox.readAll(through: id) } label: {
            Text("inbox.readAll")
                .frame(minHeight: DS.Layout.minimumTouchTarget)
                .contentShape(Rectangle())
        }
        .disabled(inbox.isSaving)
        .font(.subheadline.weight(.semibold))
        .accessibilityIdentifier("inbox.readAll")
    }
}

private extension NotificationInbox.Issue {
    var title: LocalizedStringKey {
        switch self {
        case .save: "inbox.saveFailed"
        case .update: "inbox.loadFailed"
        case .offline: "inbox.offline"
        case .unavailable: "inbox.legacy"
        }
    }
}

private struct InboxCard: View {
    let item: InboxItem
    let showsAction: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: DS.Spacing.s) {
            HStack(alignment: .firstTextBaseline, spacing: DS.Spacing.xs) {
                if item.readAt == nil && showsAction {
                    Circle().fill(Color.accentColor).frame(width: 9, height: 9)
                        .accessibilityLabel("inbox.unread")
                }
                if let date = item.date {
                    Text(date, format: .dateTime.day().month(.abbreviated).year().hour().minute())
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            Text(verbatim: item.title)
                .font(.headline).foregroundStyle(.primary)
            Text(verbatim: item.body)
                .font(.body).foregroundStyle(.primary)
            if showsAction {
                Label(action, systemImage: symbol)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Color.accentColor)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .fixedSize(horizontal: false, vertical: true)
        .dsCard()
        .accessibilityElement(children: .combine)
    }

    private var action: LocalizedStringKey {
        if let button = item.actionButton { return LocalizedStringKey(button.titleKey) }
        return switch item.destination {
        case .web: "inbox.website"
        case .screen: "inbox.open"
        default: "inbox.read"
        }
    }

    private var symbol: String {
        if case .web = item.destination { return "arrow.up.right.square" }
        return "arrow.right"
    }
}

struct NotificationMessageView: View {
    let item: InboxItem

    var body: some View {
        ScrollView {
            InboxCard(item: item, showsAction: false)
                .padding(DS.Spacing.m)
                .frame(maxWidth: DS.Layout.readableWidth)
                .frame(maxWidth: .infinity)
                .textSelection(.enabled)
        }
        .background(Color.dsBackground)
        .navigationTitle("inbox.message")
        .navigationBarTitleDisplayMode(.inline)
    }
}

struct NotificationUnavailableView: View {
    @Environment(AppRouter.self) private var router
    var body: some View {
        ContentUnavailableView {
            Label("inbox.unavailable", systemImage: "exclamationmark.triangle")
        } description: {
            Text("inbox.unavailableHint")
        } actions: {
            Button("inbox.show") { router.open(.screen(.inbox)) }
                .buttonStyle(.borderedProminent)
        }
    }
}
