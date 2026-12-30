import SwiftUI

/// The household chores: what is due (late and today), then what comes next.
/// Shown from the More tab, which owns the NavigationStack.
struct ChoresView: View {
    @Environment(AppSession.self) private var session
    @Environment(\.locale) private var locale
    @State private var chores: [Chore] = []
    /// The household's day, from the server.
    @State private var today = ChoreDay.key(.now)
    @State private var hasLoaded = false
    @State private var editing: ChoreEditor.Target?
    @State private var deleting: Chore?
    /// Chores with a call in flight: a second tap does nothing.
    @State private var busy: Set<String> = []

    // The API sorts by date: late ones come first, then today.
    private var due: [Chore] { chores.filter { $0.dueDate <= today } }
    private var upcoming: [Chore] { chores.filter { $0.dueDate > today } }

    var body: some View {
        List {
            if !due.isEmpty {
                Section("Due") {
                    ForEach(due) { row($0, showsDone: true) }
                }
            }
            if !upcoming.isEmpty {
                Section("Upcoming") {
                    ForEach(upcoming) { row($0, showsDone: false) }
                }
            }
        }
        .readableContentWidth()
        .navigationTitle("Chores")
        .overlay {
            if hasLoaded && chores.isEmpty {
                ContentUnavailableView {
                    Label("No chores yet", systemImage: "bubbles.and.sparkles")
                } description: {
                    Text("Add a chore: each person takes a turn.")
                } actions: {
                    Button("New chore") { editing = .create }
                        .buttonStyle(.borderedProminent)
                }
            }
        }
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("New chore", systemImage: "plus") { editing = .create }
                    .accessibilityIdentifier("toolbar.add")
                    .keyboardShortcut("n", modifiers: .command)
            }
            ToolbarItem(placement: .secondaryAction) {
                WideRefreshButton { await load() }
            }
        }
        .sheet(item: $editing) { target in
            ChoreEditor(target: target, today: today) { await load() }
        }
        .confirmationDialog(
            Text(deleting?.name ?? ""),
            isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            titleVisibility: .visible,
            presenting: deleting
        ) { chore in
            Button("Delete", role: .destructive) {
                act(chore) { api in try await api.delete("chores/\(chore.id)") }
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .onFamilyDataChanged { await load() }
    }

    private func row(_ chore: Chore, showsDone: Bool) -> some View {
        HStack(spacing: 12) {
            Button {
                editing = .edit(chore)
            } label: {
                HStack(spacing: 12) {
                    Text(verbatim: chore.emoji.isEmpty ? "🧹" : chore.emoji)
                        .font(.title2)
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(verbatim: chore.name)
                        Text(verbatim: subtitle(chore))
                            .font(.subheadline)
                            .foregroundStyle(chore.dueDate < today ? AnyShapeStyle(.red) : AnyShapeStyle(.secondary))
                            .accessibilityIdentifier("chore.subtitle.\(chore.name)")
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if showsDone {
                Button("Done") { done(chore) }
                    .buttonStyle(.bordered)
                    .disabled(busy.contains(chore.id))
                    .accessibilityIdentifier("chore.done.\(chore.name)")
            }
            Menu {
                actions(chore)
            } label: {
                Image(systemName: "ellipsis.circle")
                    .frame(minWidth: 32, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.borderless)
            .accessibilityLabel(Text("Actions for \(chore.name)"))
            .accessibilityIdentifier("chore.menu.\(chore.name)")
        }
        .contextMenu { actions(chore) }
    }

    @ViewBuilder
    private func actions(_ chore: Chore) -> some View {
        Button("Done", systemImage: "checkmark") { done(chore) }
        if chore.rotation.count > 1 {
            Button("Skip this turn", systemImage: "forward") {
                act(chore) { api in
                    let _: Chore = try await api.post("chores/\(chore.id)/skip", ["version": .int(chore.version)])
                }
            }
        }
        ForEach(chore.rotation.filter { $0 != chore.assigneeId }, id: \.self) { userId in
            Button("Give this turn to \(session.memberNameOrFormer(id: userId))", systemImage: "person") {
                act(chore) { api in
                    let _: Chore = try await api.post("chores/\(chore.id)/assign", ["userId": .string(userId)])
                }
            }
        }
        Divider()
        Button("Edit", systemImage: "pencil") { editing = .edit(chore) }
        Button("Delete", systemImage: "trash", role: .destructive) { deleting = chore }
    }

    private func subtitle(_ chore: Chore) -> String {
        let day = ChoreDay.label(chore.dueDate, today: today, locale: locale)
        guard let assigneeId = chore.assigneeId else { return String(localized: "Nobody’s turn · \(day)") }
        return String(localized: "\(session.memberNameOrFormer(id: assigneeId))’s turn · \(day)")
    }

    private func done(_ chore: Chore) {
        act(chore) { api in
            let _: Chore = try await api.post("chores/\(chore.id)/done", ["version": .int(chore.version)])
        }
    }

    /// Runs a turn action, then reloads, also after a refusal (stale screen).
    private func act(_ chore: Chore, _ work: @escaping (APIClient) async throws -> Void) {
        guard busy.insert(chore.id).inserted else { return }
        Task {
            await session.run(work)
            await load()
            busy.remove(chore.id)
        }
    }

    private func load() async {
        await session.run { api in
            let response: ChoresResponse = try await api.get("chores")
            today = response.today
            chores = response.chores
            hasLoaded = true
        }
    }
}
