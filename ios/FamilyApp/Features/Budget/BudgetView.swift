import SwiftUI

/// The household budget: one month at a time (newest first), with the
/// transfer of each member, the ratio, the salaries and the expense lines.
/// Edits stay in a draft until Save; the server computes all the numbers.
struct BudgetView: View {
    @Environment(AppSession.self) private var session
    @State private var months: [BudgetMonthSummary] = []
    @State private var hasLoaded = false
    /// The month on screen ("2026-03").
    @State private var selected: String?
    /// The month as the server last sent it.
    @State private var saved: BudgetMonth?
    /// The month being edited.
    @State private var draft: BudgetMonth?
    @State private var isSaving = false
    @State private var editingLine: BudgetLineEditor.Target?
    @State private var confirmingDelete = false
    @State private var notice: String?
    /// Real spending of the month on screen. Kept apart from `saved`: it
    /// reloads after each entry, even while the draft has unsaved changes.
    @State private var spending: BudgetSpending?
    @State private var addingSpending: BudgetExpenseEditor.Target?

    private var hasChanges: Bool { draft != nil && draft != saved }

    private var percentsAreValid: Bool {
        guard let draft, !draft.members.isEmpty else { return true }
        return draft.members.reduce(0) { $0 + $1.percent } == 100
    }

    var body: some View {
        NavigationStack {
            Group {
                if let draftBinding = Binding($draft), let saved {
                    BudgetMonthForm(
                        draft: draftBinding, saved: saved, spending: spending, hasChanges: hasChanges,
                        editLine: { target in editingLine = target },
                        onSpendingChange: reloadSpending
                    )
                } else {
                    List {}
                }
            }
            .readableContentWidth()
            .navigationTitle(selected.map(BudgetFormat.monthTitle) ?? String(localized: "Budget"))
            .overlay {
                if hasLoaded && months.isEmpty {
                    ContentUnavailableView {
                        Label("No budget yet", systemImage: "eurosign.circle")
                    } description: {
                        Text("Start with this month: the members, their salaries and the shared expenses.")
                    } actions: {
                        Button("New month") { createMonth() }
                            .buttonStyle(.borderedProminent)
                    }
                }
            }
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    monthsMenu
                }
                ToolbarItem(placement: .primaryAction) {
                    Button("Add spending", systemImage: "plus") { addingSpending = .create(lineId: nil) }
                        .accessibilityIdentifier("budget.addSpending")
                        .disabled(saved == nil)
                }
                ToolbarItem(placement: .primaryAction) {
                    Button("Save", action: save)
                        .accessibilityIdentifier("budget.save")
                        .disabled(!hasChanges || !percentsAreValid || isSaving)
                }
                ToolbarItem(placement: .secondaryAction) {
                    WideRefreshButton { await load() }
                }
            }
            .sheet(item: $editingLine) { target in
                BudgetLineEditor(target: target) { line in
                    apply(line)
                }
            }
            .sheet(item: $addingSpending) { target in
                if let saved {
                    BudgetExpenseEditor(
                        month: saved.month, lines: saved.lines, spent: spending?.lines ?? [:],
                        planned: saved.results.monthly, target: target, onSaved: reloadSpending)
                }
            }
            .confirmationDialog(
                "Delete this month?", isPresented: $confirmingDelete, titleVisibility: .visible
            ) {
                Button("Delete month", role: .destructive, action: deleteMonth)
            } message: {
                Text("Its salaries, expenses and note are deleted for everyone.")
            }
            .alert(
                "Budget",
                isPresented: Binding(get: { notice != nil }, set: { if !$0 { notice = nil } }),
                actions: { Button("OK", role: .cancel) {} },
                message: { Text(notice ?? "") }
            )
            .refreshable { await load() }
            .task { await load() }
            .onFamilyDataChanged { await load() }
        }
    }

    // MARK: Months menu

    private var monthsMenu: some View {
        Menu("Months", systemImage: "calendar") {
            if !months.isEmpty {
                Picker("Month", selection: monthSelection) {
                    ForEach(months) { summary in
                        Text(BudgetFormat.monthTitle(summary.month)).tag(Optional(summary.month))
                    }
                }
                .pickerStyle(.inline)
                .disabled(hasChanges)
            }
            Button("New month", systemImage: "plus", action: createMonth)
                .disabled(hasChanges)
                .keyboardShortcut("n", modifiers: .command)
            if hasChanges {
                Button("Discard changes", systemImage: "arrow.uturn.backward") { draft = saved }
            }
            if selected != nil {
                Button("Delete month", systemImage: "trash", role: .destructive) { confirmingDelete = true }
            }
        }
        .accessibilityIdentifier("budget.months")
    }

    private var monthSelection: Binding<String?> {
        Binding(
            get: { selected },
            set: { month in
                selected = month
                Task { await loadMonth() }
            }
        )
    }

    // MARK: Loading

    /// Loads the months, then the one on screen (the newest by default).
    /// Unsaved edits are kept: the draft is not replaced while it has changes.
    private func load() async {
        await session.run { api in
            months = try await api.get("budget/months")
            hasLoaded = true
        }
        if selected == nil || !months.contains(where: { $0.month == selected }) {
            selected = months.first?.month
            draft = nil
            saved = nil
        }
        if !hasChanges {
            await loadMonth()
        } else {
            await reloadSpending()
        }
    }

    /// A spending entry changed: reload the month's sums and the months list.
    /// The draft and its unsaved changes stay as they are.
    private func reloadSpending() async {
        guard let month = selected else { return }
        await session.run { api in
            let loaded: BudgetMonth = try await api.get("budget/months/\(month)")
            guard loaded.month == selected else { return }
            if hasChanges {
                spending = loaded.results.spending
            } else {
                show(loaded)
            }
        }
        await refreshMonths()
    }

    private func loadMonth() async {
        guard let month = selected else {
            draft = nil
            saved = nil
            return
        }
        await session.run { api in
            let loaded: BudgetMonth = try await api.get("budget/months/\(month)")
            show(loaded)
        }
    }

    private func show(_ month: BudgetMonth) {
        selected = month.month
        saved = month
        draft = month
        spending = month.results.spending
    }

    // MARK: Changes

    /// Adds a new line or replaces the edited one in the draft.
    private func apply(_ line: BudgetLine) {
        guard draft != nil else { return }
        if let index = draft?.lines.firstIndex(where: { $0.id == line.id }) {
            draft?.lines[index] = line
        } else {
            draft?.lines.append(line)
        }
    }

    private func save() {
        guard let draft else { return }
        isSaving = true
        Task {
            var stale = false
            await session.run { api in
                do {
                    let updated: BudgetMonth = try await api.put(
                        "budget/months/\(draft.month)", encoding: BudgetMonthUpdate(draft))
                    show(updated)
                } catch APIError.server(409, _, _) {
                    stale = true
                }
            }
            if stale {
                notice = String(localized: "Someone else saved this month in the meantime. Their version is loaded: make your changes again.")
                await loadMonth()
            }
            isSaving = false
            await refreshMonths()
        }
    }

    /// Creates the month after the newest one (a copy of it, extras back to 0).
    private func createMonth() {
        Task {
            await session.run { api in
                do {
                    let created: BudgetMonth = try await api.post("budget/months", [:])
                    show(created)
                } catch APIError.server(409, _, _) {
                    notice = String(localized: "This month already exists.")
                }
            }
            await refreshMonths()
        }
    }

    private func deleteMonth() {
        guard let month = selected else { return }
        Task {
            let deleted = await session.run { api in try await api.delete("budget/months/\(month)") }
            if deleted {
                selected = nil
                await load()
            }
        }
    }

    /// Reloads only the months list (totals and history), not the draft.
    private func refreshMonths() async {
        await session.run { api in
            months = try await api.get("budget/months")
            hasLoaded = true
        }
    }
}

/// The sections of one month: summary, ratio, salaries, expenses and note.
private struct BudgetMonthForm: View {
    @Binding var draft: BudgetMonth
    /// The saved month: its results match it, not the draft.
    let saved: BudgetMonth
    let spending: BudgetSpending?
    let hasChanges: Bool
    let editLine: (BudgetLineEditor.Target) -> Void
    let onSpendingChange: () async -> Void

    var body: some View {
        List {
            // During the month, the spending is what the tab is opened for.
            if let spending {
                BudgetSpendingSection(month: saved.month, saved: saved, spending: spending, onChange: onSpendingChange)
            }
            summarySection
            ratioSection
            ForEach($draft.members) { $member in
                Section(member.displayName) {
                    if member.former == true {
                        Text("No longer in the household")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    EuroField(title: "Salary", cents: $member.salary)
                    EuroField(title: "Extra this month", cents: $member.extra)
                }
            }
            linesSection
            Section("Note") {
                TextField("Note", text: $draft.note, axis: .vertical)
                    .lineLimit(2...8)
            }
        }
    }

    // MARK: Summary

    private var summarySection: some View {
        Section {
            ForEach(saved.results.members, id: \.userId) { result in
                MemberSummary(name: name(of: result.userId), result: result, salary: salary(of: result.userId))
            }
            LabeledContent("Total", value: BudgetFormat.money(saved.results.total))
                .font(.headline)
            LabeledContent("Card spending", value: BudgetFormat.money(saved.results.card))
            LabeledContent("Transfers", value: BudgetFormat.money(saved.results.transfer))
            LabeledContent("Savings", value: BudgetFormat.money(saved.results.savings))
        } header: {
            Text("Summary")
        } footer: {
            if hasChanges {
                Text("Save to update the numbers.")
            }
        }
    }

    private func name(of userId: String) -> String {
        saved.members.first { $0.userId == userId }?.displayName ?? String(localized: "Someone")
    }

    private func salary(of userId: String) -> Int64 {
        saved.members.first { $0.userId == userId }?.salary ?? 0
    }

    // MARK: Ratio

    @ViewBuilder
    private var ratioSection: some View {
        if !draft.members.isEmpty {
            Section {
                if draft.members.count == 2 {
                    twoMembersRatio
                } else {
                    ForEach($draft.members) { $member in
                        Stepper(value: $member.percent, in: 0...100) {
                            LabeledContent(member.displayName, value: BudgetFormat.percent(member.percent))
                        }
                    }
                }
            } header: {
                Text("Ratio")
            } footer: {
                let sum = draft.members.reduce(0) { $0 + $1.percent }
                if sum != 100 {
                    Text("The percents must add up to 100 % (now \(sum) %).")
                        .foregroundStyle(.red)
                } else {
                    Text("Used for the expenses split by ratio.")
                }
            }
        }
    }

    /// One control for two members: the second gets what the first leaves.
    private var twoMembersRatio: some View {
        let first = Binding<Int>(
            get: { draft.members[0].percent },
            set: { value in
                let percent = min(100, max(0, value))
                draft.members[0].percent = percent
                draft.members[1].percent = 100 - percent
            }
        )
        return VStack(spacing: 8) {
            HStack {
                Text(draft.members[0].displayName)
                Text(BudgetFormat.percent(draft.members[0].percent)).monospacedDigit().bold()
                Spacer()
                Text(BudgetFormat.percent(draft.members[1].percent)).monospacedDigit().bold()
                Text(draft.members[1].displayName)
            }
            Stepper(value: first, in: 0...100) {
                Slider(
                    value: Binding(get: { Double(first.wrappedValue) }, set: { first.wrappedValue = Int($0.rounded()) }),
                    in: 0...100,
                    step: 1
                )
                .accessibilityIdentifier("budget.ratio")
            }
        }
    }

    // MARK: Lines

    private var linesSection: some View {
        Section {
            ForEach(draft.lines) { line in
                BudgetLineRow(
                    line: line,
                    monthly: monthlyPart(of: line),
                    parts: parts(of: line)
                )
                .contentShape(Rectangle())
                .onTapGesture { editLine(.edit(line)) }
                .contextMenu {
                    Button("Edit", systemImage: "pencil") { editLine(.edit(line)) }
                    Button("Delete", systemImage: "trash", role: .destructive) {
                        draft.lines.removeAll { $0.id == line.id }
                    }
                }
            }
            .onDelete { draft.lines.remove(atOffsets: $0) }
            .onMove { draft.lines.move(fromOffsets: $0, toOffset: $1) }

            Button("Add an expense", systemImage: "plus") { editLine(.create) }
                .accessibilityIdentifier("budget.addLine")
        } header: {
            HStack {
                Text("Expenses")
                Spacer()
                if draft.lines.count > 1 {
                    EditButton().font(.caption)
                }
            }
        }
    }

    /// The server's monthly part when the line is saved as is, else the
    /// same computation done here (amount ÷ every, to the nearest cent).
    private func monthlyPart(of line: BudgetLine) -> Int64 {
        if saved.lines.contains(line), let part = saved.results.monthly[line.id] {
            return part
        }
        let months = Int64(max(line.every, 1))
        return (line.amount + months / 2) / months
    }

    /// Each member's part of the line, only when the line is saved as is
    /// (the split depends on the ratio, the server computes it).
    private func parts(of line: BudgetLine) -> [(name: String, cents: Int64)] {
        let samePercents = saved.members.map(\.percent) == draft.members.map(\.percent)
        guard saved.lines.contains(line), samePercents else { return [] }
        return saved.results.members.compactMap { result in
            guard let cents = result.lines[line.id] else { return nil }
            return (name(of: result.userId), cents)
        }
    }
}

/// What one member pays and keeps this month.
private struct MemberSummary: View {
    let name: String
    let result: BudgetMemberResult
    let salary: Int64

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(name).font(.headline)
            VStack(alignment: .leading, spacing: 0) {
                Text("Monthly transfer")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Text(BudgetFormat.money(result.transfer))
                    .font(.title.bold())
                    .monospacedDigit()
            }
            LabeledContent("Share", value: BudgetFormat.money(result.share))
            LabeledContent("Salary", value: BudgetFormat.money(salary))
            LabeledContent("Left", value: BudgetFormat.money(result.left))
        }
        .font(.subheadline)
        .padding(.vertical, 4)
    }
}

/// One expense: name, amount and frequency, monthly part, split, payment
/// and each member's part.
private struct BudgetLineRow: View {
    let line: BudgetLine
    let monthly: Int64
    let parts: [(name: String, cents: Int64)]

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .firstTextBaseline) {
                Text(line.name).font(.headline)
                Spacer()
                Text(BudgetFormat.money(monthly) + String(localized: "/month"))
                    .monospacedDigit()
            }
            HStack(spacing: 8) {
                if line.every != 1 {
                    Text(BudgetFormat.money(line.amount) + " " + BudgetFormat.every(line.every))
                }
                Label { Text(line.payment.title) } icon: { Image(systemName: line.payment.symbol) }
                Text(line.split.title)
            }
            .font(.caption)
            .foregroundStyle(.secondary)
            if !parts.isEmpty {
                Text(parts.map { "\($0.name) \(BudgetFormat.money($0.cents))" }.joined(separator: " · "))
                    .font(.caption)
                    .foregroundStyle(.tertiary)
            }
        }
        .padding(.vertical, 2)
    }
}
