import SwiftUI

// Real spending of a month (issue #20): the "Spending" section of the month,
// the entries of one line, and the sheet to add or edit an entry. Entries are
// saved at once, apart from the month draft: adding one never touches the
// unsaved changes of the month. The sums come from the server.

/// Only card lines track spending (same rule as the server).
extension BudgetLine {
    var tracksSpending: Bool { payment == .card }
}

/// Day strings ("2027-01-14") of the spending entries.
enum BudgetDay {
    private static var calendar: Calendar { Calendar.current }

    static func date(_ day: String) -> Date? {
        let parts = day.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3 else { return nil }
        return calendar.date(from: DateComponents(year: parts[0], month: parts[1], day: parts[2]))
    }

    static func string(_ date: Date) -> String {
        let parts = calendar.dateComponents([.year, .month, .day], from: date)
        return String(format: "%04d-%02d-%02d", parts.year ?? 0, parts.month ?? 0, parts.day ?? 0)
    }

    /// The days of a "YYYY-MM" month.
    static func range(of month: String) -> ClosedRange<Date> {
        let first = date("\(month)-01") ?? Date()
        let next = calendar.date(byAdding: .month, value: 1, to: first) ?? first
        let last = calendar.date(byAdding: .day, value: -1, to: next) ?? first
        return first...last
    }

    /// Today when it is in the month, else the first day of the month.
    static func defaultDate(in month: String) -> Date {
        let range = range(of: month)
        let today = calendar.startOfDay(for: Date())
        return range.contains(today) ? today : range.lowerBound
    }

    /// "Thu 14 Jan".
    static func short(_ day: String) -> String {
        guard let date = date(day) else { return day }
        return date.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated))
    }
}

/// How full a line is: accent under 90 %, orange from 90 %, red above 100 %.
enum SpendingLevel {
    case normal, warning, over

    init(spent: Int64, planned: Int64) {
        if planned <= 0 {
            self = spent > 0 ? .over : .normal
        } else if spent > planned {
            self = .over
        } else if spent * 10 >= planned * 9 {
            self = .warning
        } else {
            self = .normal
        }
    }

    var color: Color {
        switch self {
        case .normal: .accentColor
        case .warning: .orange
        case .over: .red
        }
    }
}

/// A thin progress bar of spent against planned.
struct SpentBar: View {
    let spent: Int64
    let planned: Int64

    var body: some View {
        let fraction = planned > 0 ? min(1, Double(spent) / Double(planned)) : (spent > 0 ? 1 : 0)
        GeometryReader { geometry in
            ZStack(alignment: .leading) {
                Capsule().fill(Color.secondary.opacity(0.15))
                Capsule()
                    .fill(SpendingLevel(spent: spent, planned: planned).color)
                    .frame(width: geometry.size.width * fraction)
            }
        }
        .frame(height: 6)
        .accessibilityHidden(true)
    }
}

/// "€410 of €600", the spent part in bold.
struct SpentOfPlanned: View {
    let spent: Int64
    let planned: Int64

    var body: some View {
        Text("\(Text(BudgetFormat.money(spent)).bold().foregroundStyle(.primary)) of \(BudgetFormat.money(planned))")
            .foregroundStyle(.secondary)
            .monospacedDigit()
    }
}

// MARK: - Month section

/// The "Spending" section at the top of a month: one row per card line,
/// "Other" when it has entries, and the total.
struct BudgetSpendingSection: View {
    let month: String
    /// The saved month: a line of the draft has no id on the server yet.
    let saved: BudgetMonth
    let spending: BudgetSpending
    let onChange: () async -> Void

    private var tracked: [BudgetLine] { saved.lines.filter(\.tracksSpending) }

    var body: some View {
        Section {
            ForEach(tracked) { line in
                NavigationLink {
                    lineView(filter: line.id, title: line.name, planned: saved.results.monthly[line.id] ?? 0)
                } label: {
                    lineRow(line)
                }
                .accessibilityIdentifier("budget.spending.\(line.name)")
            }
            if spending.other > 0 {
                NavigationLink {
                    lineView(filter: "other", title: String(localized: "Other"), planned: nil)
                } label: {
                    HStack {
                        Text("Other").foregroundStyle(.secondary)
                        Spacer()
                        Text(BudgetFormat.money(spending.other)).monospacedDigit()
                    }
                }
                .accessibilityIdentifier("budget.spending.other")
            }
            if tracked.isEmpty && spending.other == 0 {
                Text("No card expense yet. Set an expense's payment to Card to follow its spending.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            } else {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(alignment: .firstTextBaseline) {
                        Text("Total spent").font(.headline)
                        Spacer()
                        SpentOfPlanned(spent: spending.total, planned: spending.planned)
                            .accessibilityIdentifier("budget.spending.total")
                    }
                    SpentBar(spent: spending.total, planned: spending.planned)
                }
                .padding(.vertical, 2)
            }
        } header: {
            HStack {
                Text("Spending")
                Spacer()
                if spending.count > 0 {
                    Text("\(spending.count) entries")
                }
            }
        } footer: {
            Text("Card expenses only. Tap a line to see its entries.")
        }
    }

    private func lineRow(_ line: BudgetLine) -> some View {
        let spent = spending.lines[line.id] ?? 0
        let planned = saved.results.monthly[line.id] ?? 0
        let level = SpendingLevel(spent: spent, planned: planned)
        return VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline) {
                Text(line.name).font(.headline)
                Spacer()
                SpentOfPlanned(spent: spent, planned: planned)
            }
            SpentBar(spent: spent, planned: planned)
            switch level {
            case .over:
                Text("\(BudgetFormat.money(spent - planned)) over")
                    .font(.caption)
                    .foregroundStyle(.red)
            case .warning:
                Text("\(BudgetFormat.money(planned - spent)) left")
                    .font(.caption)
                    .foregroundStyle(.orange)
            case .normal:
                if line.every > 1 {
                    Text(BudgetFormat.money(line.amount) + " " + BudgetFormat.every(line.every))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
        }
        .padding(.vertical, 2)
    }

    private func lineView(filter: String, title: String, planned: Int64?) -> some View {
        BudgetLineSpendingView(
            month: month, lines: saved.lines, filter: filter, title: title, planned: planned,
            spentByLine: spending.lines, plannedByLine: saved.results.monthly, onChange: onChange)
    }
}

// MARK: - Entries of one line

/// The entries of one line (or of "Other"), newest first. Tap to edit,
/// swipe to delete, "+" to add one.
struct BudgetLineSpendingView: View {
    @Environment(AppSession.self) private var session
    let month: String
    let lines: [BudgetLine]
    /// A line id, or "other".
    let filter: String
    let title: String
    /// The monthly part of the line; nil for "Other".
    let planned: Int64?
    /// Sums of the month by line and monthly parts, for the editor's preview.
    let spentByLine: [String: Int64]
    let plannedByLine: [String: Int64]
    let onChange: () async -> Void

    @State private var expenses: [BudgetExpense] = []
    @State private var hasLoaded = false
    @State private var editing: BudgetExpenseEditor.Target?

    private var spent: Int64 { expenses.reduce(0) { $0 + $1.amount } }

    var body: some View {
        List {
            Section {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(alignment: .firstTextBaseline) {
                        Text("Spent").foregroundStyle(.secondary)
                        Spacer()
                        if let planned {
                            Text("\(Text(BudgetFormat.money(spent)).font(.title2.bold()).foregroundStyle(.primary)) of \(BudgetFormat.money(planned))")
                                .foregroundStyle(.secondary)
                                .monospacedDigit()
                        } else {
                            Text(BudgetFormat.money(spent)).font(.title2.bold()).monospacedDigit()
                        }
                    }
                    if let planned {
                        SpentBar(spent: spent, planned: planned)
                        if spent > planned {
                            Text("\(BudgetFormat.money(spent - planned)) over").font(.caption).foregroundStyle(.red)
                        } else {
                            Text("\(BudgetFormat.money(planned - spent)) left").font(.caption).foregroundStyle(.secondary)
                        }
                    }
                }
                .padding(.vertical, 4)
            }
            Section {
                ForEach(expenses) { expense in
                    Button {
                        editing = .edit(expense)
                    } label: {
                        BudgetExpenseRow(expense: expense, lineName: filter == "other" ? lineName(expense.lineId) : nil)
                    }
                    .foregroundStyle(.primary)
                    .accessibilityIdentifier("budget.expense")
                }
                .onDelete(perform: delete)
            } header: {
                Text("Entries")
            } footer: {
                if hasLoaded && expenses.isEmpty {
                    Text("No spending yet this month.")
                } else if !expenses.isEmpty {
                    Text("Tap to edit. Swipe to delete.")
                }
            }
        }
        .readableContentWidth()
        .navigationTitle(title)
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Add spending", systemImage: "plus") {
                    editing = .create(lineId: filter == "other" ? "" : filter)
                }
                .accessibilityIdentifier("budget.line.addSpending")
            }
        }
        .sheet(item: $editing) { target in
            BudgetExpenseEditor(month: month, lines: lines, spent: spentByLine, planned: plannedByLine, target: target) {
                await load()
                await onChange()
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .onFamilyDataChanged { await load() }
    }

    private func lineName(_ lineId: String) -> String {
        if lineId.isEmpty { return String(localized: "Other") }
        return lines.first { $0.id == lineId }?.name ?? String(localized: "Deleted line")
    }

    private func load() async {
        await session.run { api in
            expenses = try await api.get(
                "budget/months/\(month)/expenses", query: [URLQueryItem(name: "line", value: filter)])
            hasLoaded = true
        }
    }

    private func delete(at offsets: IndexSet) {
        let removed = offsets.map { expenses[$0] }
        expenses.remove(atOffsets: offsets)
        Task {
            for expense in removed {
                await session.run { api in try await api.delete("budget/months/\(month)/expenses/\(expense.id)") }
            }
            await load()
            await onChange()
        }
    }
}

/// One entry: label, date and author, amount.
private struct BudgetExpenseRow: View {
    let expense: BudgetExpense
    /// Shown in the "Other" list, where entries come from several lines.
    let lineName: String?

    var body: some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 2) {
                if expense.label.isEmpty {
                    Text("No label").foregroundStyle(.secondary)
                } else {
                    Text(expense.label)
                }
                Text(details)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            Spacer()
            Text(BudgetFormat.money(expense.amount)).monospacedDigit()
        }
    }

    private var details: String {
        let author = expense.createdByName.isEmpty ? String(localized: "Former member") : expense.createdByName
        var parts = [BudgetDay.short(expense.date), String(localized: "added by \(author)")]
        if let lineName { parts.insert(lineName, at: 1) }
        return parts.joined(separator: " · ")
    }
}

// MARK: - Add or edit an entry

/// The sheet to add or edit one spending entry. It saves at once.
struct BudgetExpenseEditor: View {
    enum Target: Identifiable {
        /// A new entry, on this line when set ("" = Other).
        case create(lineId: String?)
        case edit(BudgetExpense)

        var id: String {
            switch self {
            case .create: "new"
            case .edit(let expense): expense.id
            }
        }
    }

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    let month: String
    /// The lines of the saved month.
    let lines: [BudgetLine]
    /// What each line has spent this month, for the preview.
    let spent: [String: Int64]
    /// The monthly part of each line.
    let planned: [String: Int64]
    let target: Target
    let onSaved: () async -> Void

    /// The line of the last entry added: it comes first in the picker.
    @AppStorage("budget.lastSpendingLine") private var lastLine = ""
    @State private var amountText = ""
    @State private var lineId = ""
    @State private var date = Date()
    @State private var label = ""
    @State private var isSaving = false
    @FocusState private var amountFocused: Bool

    private var editing: BudgetExpense? {
        if case .edit(let expense) = target { return expense }
        return nil
    }

    private var amount: Int64 { BudgetFormat.cents(from: amountText) ?? 0 }

    /// Card lines, the last used first, plus the entry's own line when it is not
    /// tracked (so an edit does not move it).
    private var choices: [BudgetLine] {
        var tracked = lines.filter(\.tracksSpending)
        if let index = tracked.firstIndex(where: { $0.id == lastLine }), editing == nil {
            tracked.insert(tracked.remove(at: index), at: 0)
        }
        if let editing, let own = lines.first(where: { $0.id == editing.lineId }), !own.tracksSpending {
            tracked.append(own)
        }
        return tracked
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    HStack(alignment: .firstTextBaseline, spacing: 4) {
                        TextField(text: $amountText, prompt: Text(verbatim: "0")) { Text("Amount") }
                            .keyboardType(.decimalPad)
                            .multilineTextAlignment(.trailing)
                            .font(.system(size: 40, weight: .bold))
                            .monospacedDigit()
                            .fixedSize()
                            .focused($amountFocused)
                            .accessibilityIdentifier("spending.amount")
                        Text(verbatim: "€")
                            .font(.system(size: 34, weight: .semibold))
                            .foregroundStyle(.secondary)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 6)
                }
                Section("Line") {
                    FlowLayout(spacing: 8) {
                        ForEach(choices) { line in
                            chip(line.name, id: line.id)
                        }
                        chip(String(localized: "Other"), id: "")
                    }
                    .padding(.vertical, 4)
                    preview
                }
                Section {
                    DatePicker("Date", selection: $date, in: BudgetDay.range(of: month), displayedComponents: .date)
                    LabeledContent("Label") {
                        TextField("Optional", text: $label)
                            .multilineTextAlignment(.trailing)
                            .accessibilityIdentifier("spending.label")
                    }
                } footer: {
                    Text("Saved at once, for everyone who sees the budget. The month draft is kept.")
                }
            }
            .navigationTitle(editing == nil ? "Add spending" : "Edit spending")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(editing == nil ? "Add" : "Save", action: save)
                        .disabled(amount <= 0 || isSaving)
                        .accessibilityIdentifier("spending.save")
                }
            }
            .onAppear(perform: fill)
        }
    }

    private func chip(_ title: String, id: String) -> some View {
        let selected = lineId == id
        return Button {
            lineId = id
        } label: {
            Text(title)
                .font(.subheadline.weight(selected ? .semibold : .regular))
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .background(selected ? Color.accentColor : Color.secondary.opacity(0.15), in: Capsule())
                .foregroundStyle(selected ? Color.white : Color.primary)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
        .accessibilityIdentifier("spending.line.\(title)")
    }

    /// "Food this month  €410 → €451.50 of €600" with the bar after this entry.
    @ViewBuilder
    private var preview: some View {
        if let line = lines.first(where: { $0.id == lineId && $0.tracksSpending }), let lineSpent = spent[lineId],
           let linePlanned = planned[lineId] {
            let before = lineSpent - (editing?.lineId == lineId ? editing?.amount ?? 0 : 0)
            let after = before + amount
            VStack(alignment: .leading, spacing: 6) {
                HStack(alignment: .firstTextBaseline) {
                    Text("\(line.name) this month").foregroundStyle(.secondary)
                    Spacer()
                    Text("\(Text("\(BudgetFormat.money(before)) → \(BudgetFormat.money(after))").foregroundStyle(.primary)) of \(BudgetFormat.money(linePlanned))")
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                }
                .font(.subheadline)
                SpentBar(spent: after, planned: linePlanned)
            }
        }
    }

    private func fill() {
        switch target {
        case .create(let line):
            let start = line ?? (choices.first?.id ?? "")
            lineId = start
            date = BudgetDay.defaultDate(in: month)
            amountFocused = true
        case .edit(let expense):
            amountText = BudgetFormat.editText(expense.amount)
            lineId = expense.lineId
            date = BudgetDay.date(expense.date) ?? BudgetDay.defaultDate(in: month)
            label = expense.label
        }
    }

    private func save() {
        let body: JSONBody = [
            "amount": .int(Int(amount)),
            "lineId": .string(lineId),
            "date": .string(BudgetDay.string(date)),
            "label": .string(label.trimmingCharacters(in: .whitespacesAndNewlines)),
        ]
        isSaving = true
        Task {
            let done = await session.run { api in
                if let editing {
                    let _: BudgetExpense = try await api.patch("budget/months/\(month)/expenses/\(editing.id)", body)
                } else {
                    let _: BudgetExpense = try await api.post("budget/months/\(month)/expenses", body)
                }
            }
            isSaving = false
            if done {
                if editing == nil { lastLine = lineId }
                await onSaved()
                dismiss()
            }
        }
    }
}

/// Lays out its children left to right, going to a new row when full.
struct FlowLayout: Layout {
    var spacing: CGFloat = 8

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let rows = arrange(width: proposal.width ?? .infinity, subviews: subviews)
        let height = rows.last.map { $0.y + $0.height } ?? 0
        let width = rows.map(\.width).max() ?? 0
        return CGSize(width: proposal.width ?? width, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for row in arrange(width: bounds.width, subviews: subviews) {
            var x = bounds.minX
            for index in row.indices {
                let size = subviews[index].sizeThatFits(.unspecified)
                subviews[index].place(at: CGPoint(x: x, y: bounds.minY + row.y), proposal: ProposedViewSize(size))
                x += size.width + spacing
            }
        }
    }

    private struct Row {
        var indices: [Int] = []
        var y: CGFloat = 0
        var width: CGFloat = 0
        var height: CGFloat = 0
    }

    private func arrange(width: CGFloat, subviews: Subviews) -> [Row] {
        var rows: [Row] = []
        var row = Row()
        for index in subviews.indices {
            let size = subviews[index].sizeThatFits(.unspecified)
            let needed = row.indices.isEmpty ? size.width : row.width + spacing + size.width
            if needed > width, !row.indices.isEmpty {
                rows.append(row)
                row = Row(y: row.y + row.height + spacing)
            }
            row.width = row.indices.isEmpty ? size.width : row.width + spacing + size.width
            row.height = max(row.height, size.height)
            row.indices.append(index)
        }
        if !row.indices.isEmpty { rows.append(row) }
        return rows
    }
}
