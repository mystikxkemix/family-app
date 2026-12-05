import SwiftUI

/// Creates or edits one line of the budget. The change goes to the month's
/// draft; it is sent to the server when the month is saved.
struct BudgetLineEditor: View {
    enum Target: Identifiable {
        case create
        case edit(BudgetLine)

        var id: String {
            switch self {
            case .create: "new"
            case .edit(let line): line.id
            }
        }
    }

    let target: Target
    let onDone: (BudgetLine) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var amount: Int64 = 0
    @State private var every = 1
    @State private var split = BudgetSplit.ratio
    @State private var payment = BudgetPayment.transfer

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Name", text: $name)
                        .accessibilityIdentifier("budgetLine.name")
                    EuroField(title: "Amount", cents: $amount, identifier: "budgetLine.amount")
                    Stepper(value: $every, in: 1...24) {
                        LabeledContent("Paid", value: BudgetFormat.every(every))
                    }
                } footer: {
                    if every > 1 {
                        Text("Monthly part: \(BudgetFormat.money(monthlyPart))")
                    }
                }
                Section {
                    Picker("Split", selection: $split) {
                        ForEach(BudgetSplit.allCases) { split in
                            Text(split.title).tag(split)
                        }
                    }
                    Picker("Payment", selection: $payment) {
                        ForEach(BudgetPayment.allCases) { payment in
                            Label { Text(payment.title) } icon: { Image(systemName: payment.symbol) }.tag(payment)
                        }
                    }
                }
            }
            .navigationTitle(isNew ? "New expense" : "Edit expense")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(isNew ? "Add" : "Done", action: done)
                        .accessibilityIdentifier("budgetLine.done")
                        .disabled(trimmedName.isEmpty)
                }
            }
            .onAppear(perform: fill)
        }
    }

    private var isNew: Bool {
        if case .create = target { return true }
        return false
    }

    private var trimmedName: String {
        name.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// Same rounding as the server: amount ÷ every, to the nearest cent.
    private var monthlyPart: Int64 {
        let months = Int64(every)
        return (amount + months / 2) / months
    }

    private func fill() {
        guard case .edit(let line) = target else { return }
        name = line.name
        amount = line.amount
        every = line.every
        split = line.split
        payment = line.payment
    }

    private func done() {
        let id: String
        switch target {
        case .create: id = UUID().uuidString.lowercased()
        case .edit(let line): id = line.id
        }
        onDone(BudgetLine(
            id: id, name: String(trimmedName.prefix(80)), amount: amount, every: every, split: split, payment: payment))
        dismiss()
    }
}
