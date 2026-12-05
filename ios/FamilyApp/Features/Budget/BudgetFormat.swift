import SwiftUI

/// Money and month formatting for the budget. The API sends integer cents;
/// the app shows and reads euros in the user's locale.
enum BudgetFormat {
    /// 123456 cents -> 1234.56
    static func euros(_ cents: Int64) -> Decimal {
        Decimal(cents) / 100
    }

    /// "1 234,56 €" (French) or "€1,234.56" (English).
    static func money(_ cents: Int64) -> String {
        euros(cents).formatted(.currency(code: "EUR"))
    }

    /// The text of an amount field: "1234,5" in French, no grouping, no symbol.
    static func editText(_ cents: Int64) -> String {
        if cents == 0 { return "" }
        return euros(cents).formatted(.number.precision(.fractionLength(0...2)).grouping(.never))
    }

    /// Reads what the user typed ("12,50", "12.5", "1 200", "1,200.50") as
    /// cents. Nil when it is not a number. An empty text is 0.
    static func cents(from text: String) -> Int64? {
        var cleaned = text.filter { !$0.isWhitespace && $0 != "€" }
        if cleaned.isEmpty { return 0 }
        // With both separators, the first one groups thousands.
        if let comma = cleaned.firstIndex(of: ","), let dot = cleaned.firstIndex(of: ".") {
            cleaned.removeAll { $0 == (comma < dot ? "," : ".") }
        }
        cleaned = cleaned.replacingOccurrences(of: ",", with: ".")
        guard let value = Decimal(string: cleaned, locale: Locale(identifier: "en_US_POSIX")), value >= 0 else {
            return nil
        }
        var hundredths = value * 100
        var rounded = Decimal()
        NSDecimalRound(&rounded, &hundredths, 0, .plain)
        return NSDecimalNumber(decimal: rounded).int64Value
    }

    /// "2026-03" -> "March 2026" in the user's language.
    static func monthTitle(_ month: String) -> String {
        let parts = month.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 2,
              let date = Calendar.current.date(from: DateComponents(year: parts[0], month: parts[1], day: 1))
        else { return month }
        return date.formatted(.dateTime.month(.wide).year())
    }

    /// How often a line is paid: "/month", "/3 months", "/year", "every 2 months".
    static func every(_ months: Int) -> String {
        switch months {
        case 1: String(localized: "/month")
        case 3: String(localized: "/3 months")
        case 12: String(localized: "/year")
        default: String(localized: "every \(months) months")
        }
    }

    /// A percent stored as a whole number (40 -> "40 %").
    static func percent(_ value: Int) -> String {
        (Double(value) / 100).formatted(.percent)
    }
}

/// A form row to type an amount in euros, bound to cents.
struct EuroField: View {
    let title: LocalizedStringKey
    @Binding var cents: Int64
    var identifier: String?

    @State private var text = ""
    @FocusState private var focused: Bool

    var body: some View {
        LabeledContent(title) {
            HStack(spacing: 4) {
                TextField(text: $text, prompt: Text(verbatim: "0")) { Text(title) }
                    .keyboardType(.decimalPad)
                    .multilineTextAlignment(.trailing)
                    .focused($focused)
                    .accessibilityIdentifier(identifier ?? "")
                Text(verbatim: "€").foregroundStyle(.secondary)
            }
        }
        .onAppear { text = BudgetFormat.editText(cents) }
        .onChange(of: text) { _, newText in
            if let value = BudgetFormat.cents(from: newText), value != cents {
                cents = value
            }
        }
        .onChange(of: cents) { _, newCents in
            // Changed from outside (reload): show the new value.
            if !focused || BudgetFormat.cents(from: text) != newCents {
                text = BudgetFormat.editText(newCents)
            }
        }
    }
}
