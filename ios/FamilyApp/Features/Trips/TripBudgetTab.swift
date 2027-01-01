import SwiftUI

/// The planned cost against the ceiling, and who paid what.
struct TripBudgetTab: View {
    let model: TripDetailModel
    let detail: TripDetail

    private struct Editing: Identifiable {
        let expense: TripExpense?
        var id: String { expense?.id ?? "new" }
    }

    @State private var editing: Editing?

    private var budget: TripBudget { detail.budget }

    var body: some View {
        List {
            if let date = model.offlineDate { TripOfflineSection(date: date) }
            Section { summary }
            if !budget.lines.isEmpty {
                Section("Planned") {
                    ForEach(budget.lines, id: \.self) { line in
                        HStack {
                            VStack(alignment: .leading) {
                                Text(verbatim: name(line))
                                Text(line.state.title).font(.caption).foregroundStyle(color(line.state))
                            }
                            Spacer()
                            Text(verbatim: TripMoney.text(line.amountCents)).monospacedDigit()
                        }
                    }
                }
            }
            Section("Expenses") {
                ForEach(detail.expenses.sorted { $0.date > $1.date }) { expense in
                    expenseRow(expense)
                }
                if model.canEdit {
                    Button("Add an expense", systemImage: "plus") { editing = Editing(expense: nil) }
                        .accessibilityIdentifier("budget.addExpense")
                }
            }
            if budget.spentCents > 0 {
                Section("Spent") {
                    LabeledContent("Total", value: TripMoney.text(budget.spentCents))
                    ForEach(budget.spentByUser, id: \.userId) { spent in
                        LabeledContent(model.memberName(spent.userId), value: TripMoney.text(spent.cents))
                    }
                    ForEach(budget.settlement, id: \.self) { transfer in
                        Label {
                            Text("\(model.memberName(transfer.fromUserId)) gives \(TripMoney.text(transfer.cents)) to \(model.memberName(transfer.toUserId))")
                        } icon: {
                            Image(systemName: "arrow.left.arrow.right")
                        }
                    }
                }
            }
        }
        .readableContentWidth()
        .sheet(item: $editing) { target in
            ExpenseEditor(model: model, trip: detail.trip, expense: target.expense)
        }
    }

    private var summary: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(verbatim: TripMoney.text(budget.totalCents)).font(.largeTitle.bold()).monospacedDigit()
            if let limit = budget.limitCents {
                let left = limit - budget.totalCents
                if left >= 0 {
                    Text("planned, on a ceiling of \(TripMoney.text(limit)) · \(TripMoney.text(left)) left")
                        .font(.subheadline).foregroundStyle(.secondary)
                } else {
                    Text("planned, on a ceiling of \(TripMoney.text(limit)) · \(TripMoney.text(-left)) over")
                        .font(.subheadline).foregroundStyle(.red)
                }
            } else {
                Text("planned").font(.subheadline).foregroundStyle(.secondary)
            }
            bar
            HStack(spacing: 12) {
                legend(.booked, budget.bookedCents)
                legend(.chosen, budget.chosenCents)
                legend(.estimated, budget.estimatedCents)
            }
        }
        .padding(.vertical, 4)
    }

    private var bar: some View {
        let whole = Double(max(budget.totalCents, budget.limitCents ?? 0, 1))
        return GeometryReader { geometry in
            HStack(spacing: 0) {
                Rectangle().fill(color(.booked)).frame(width: geometry.size.width * Double(budget.bookedCents) / whole)
                Rectangle().fill(color(.chosen)).frame(width: geometry.size.width * Double(budget.chosenCents) / whole)
                Rectangle().fill(color(.estimated)).frame(width: geometry.size.width * Double(budget.estimatedCents) / whole)
                Spacer(minLength: 0)
            }
            .background(Color.secondary.opacity(0.15))
            .clipShape(Capsule())
        }
        .frame(height: 10)
        .accessibilityHidden(true)
    }

    private func legend(_ state: TripBudget.Line.State, _ cents: Int64) -> some View {
        VStack(alignment: .leading) {
            HStack(spacing: 4) {
                Circle().fill(color(state)).frame(width: 8, height: 8)
                Text(state.title)
            }
            .font(.caption)
            Text(verbatim: TripMoney.text(cents)).font(.footnote.weight(.semibold)).monospacedDigit()
        }
        .accessibilityElement(children: .combine)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func color(_ state: TripBudget.Line.State) -> Color {
        switch state {
        case .booked: .green
        case .chosen: .accentColor
        case .estimated: .gray
        }
    }

    private func name(_ line: TripBudget.Line) -> String {
        switch line.kind {
        case .meals: return String(localized: "Meals")
        case .sights: return line.state == .booked ? String(localized: "Visits booked") : String(localized: "Visits planned")
        case .stay:
            let stop = detail.stop(line.refId)?.name ?? ""
            return stop.isEmpty ? line.name : String(localized: "Stay in \(stop)")
        case .transport:
            if let leg = detail.legs.first(where: { $0.key == line.refId }) {
                return model.journeyName(from: leg.fromStopId, to: leg.toStopId)
            }
            return line.name
        case .other: return line.name
        }
    }

    private func expenseRow(_ expense: TripExpense) -> some View {
        HStack(spacing: 12) {
            Image(systemName: expense.category.symbol).foregroundStyle(.tint).frame(width: 24)
                .accessibilityLabel(Text(expense.category.title))
            VStack(alignment: .leading) {
                Text(verbatim: expense.label.isEmpty ? String(localized: expense.category.title) : expense.label)
                Text(verbatim: [TripDay.compact(expense.date), model.memberName(expense.paidBy)].filter { !$0.isEmpty }.joined(separator: " · "))
                    .font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            VStack(alignment: .trailing) {
                Text(verbatim: TripMoney.text(expense.amountCents, currency: expense.currency)).monospacedDigit()
                if expense.currency != "EUR" {
                    Text(verbatim: TripMoney.text(expense.amountEurCents)).font(.caption).foregroundStyle(.secondary).monospacedDigit()
                }
            }
        }
        .contentShape(Rectangle())
        .onTapGesture { if model.canEdit { editing = Editing(expense: expense) } }
        .swipeActions {
            if model.canEdit {
                Button("Delete", systemImage: "trash", role: .destructive) {
                    Task { await model.send("DELETE", "expenses/\(expense.id)") }
                }
            }
        }
    }
}

private struct ExpenseEditor: View {
    let model: TripDetailModel
    let trip: Trip
    let expense: TripExpense?

    @Environment(\.dismiss) private var dismiss
    @State private var label = ""
    @State private var amount = ""
    @State private var currency = "EUR"
    @State private var category = ExpenseCategory.food
    @State private var date = TripDay.today
    @State private var paidBy = ""
    @State private var isSaving = false

    private var currencies: [String] {
        var codes = ["EUR"]
        if trip.currency != "EUR" { codes.append(trip.currency) }
        if let old = expense?.currency, !codes.contains(old) { codes.append(old) }
        return codes
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TripAmountField(title: "Amount", text: $amount, currency: currency, identifier: "expense.amount")
                    if currencies.count > 1 {
                        Picker("Currency", selection: $currency) {
                            ForEach(currencies, id: \.self) { Text(verbatim: $0).tag($0) }
                        }
                        .pickerStyle(.segmented)
                    }
                    TextField("Label", text: $label)
                        .accessibilityIdentifier("editor.name")
                }
                Section {
                    Picker("Category", selection: $category) {
                        ForEach(ExpenseCategory.allCases) { category in
                            Label { Text(category.title) } icon: { Image(systemName: category.symbol) }.tag(category)
                        }
                    }
                    TripDayRow(title: "Date", day: $date)
                    Picker("Paid by", selection: $paidBy) {
                        ForEach(model.members) { Text($0.displayName).tag($0.id) }
                    }
                }
            }
            .tripForm(
                expense == nil ? "New expense" : "Edit expense",
                canSave: (BudgetFormat.cents(from: amount) ?? 0) > 0 && !isSaving,
                cancel: { dismiss() }, save: save)
            .onAppear(perform: fill)
        }
        .presentationDetents([.medium, .large])
    }

    private func fill() {
        paidBy = expense?.paidBy ?? model.myId
        guard let expense else {
            currency = trip.currency
            return
        }
        label = expense.label
        amount = BudgetFormat.editText(expense.amountCents)
        currency = expense.currency
        category = expense.category
        date = expense.date
    }

    private func save() {
        guard let cents = BudgetFormat.cents(from: amount) else { return }
        isSaving = true
        var body: JSONBody = [
            "label": .string(label.trimmingCharacters(in: .whitespaces)),
            "category": .string(category.rawValue),
            "amountCents": .int(Int(cents)),
            "date": .string(date),
            "paidBy": .string(paidBy),
        ]
        // Unchanged, the saved rate of an expense is kept.
        if currency != expense?.currency { body["currency"] = .string(currency) }
        Task {
            let saved = if let expense {
                await model.send("PATCH", "expenses/\(expense.id)", body)
            } else {
                await model.send("POST", "expenses", body)
            }
            isSaving = false
            if saved { dismiss() }
        }
    }
}
