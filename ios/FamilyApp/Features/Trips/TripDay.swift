import SwiftUI

/// Calendar days ("YYYY-MM-DD") and wall times ("HH:MM") of a trip. They stay
/// local strings: they are never converted through UTC.
enum TripDay {
    private static var calendar: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = .current
        return calendar
    }

    static func string(_ date: Date) -> String {
        let parts = calendar.dateComponents([.year, .month, .day], from: date)
        return String(format: "%04d-%02d-%02d", parts.year ?? 0, parts.month ?? 0, parts.day ?? 0)
    }

    /// The local date at noon of a day.
    static func date(_ day: String) -> Date? { CalendarDay(day)?.date }

    static var today: String { string(.now) }

    static func adding(_ days: Int, to day: String) -> String {
        guard let date = date(day), let result = calendar.date(byAdding: .day, value: days, to: date) else { return day }
        return string(result)
    }

    /// Whole days from one day to another (negative when `to` is earlier).
    static func distance(from: String, to: String) -> Int {
        guard let a = date(from), let b = date(to) else { return 0 }
        return calendar.dateComponents([.day], from: calendar.startOfDay(for: a), to: calendar.startOfDay(for: b)).day ?? 0
    }

    /// Both days included.
    static func days(from start: String, to end: String) -> [String] {
        guard !start.isEmpty, !end.isEmpty, distance(from: start, to: end) >= 0 else { return [] }
        return (0...min(distance(from: start, to: end), 400)).map { adding($0, to: start) }
    }

    /// "Sat, May 8".
    static func short(_ day: String) -> String {
        CalendarDay(day)?.shortText ?? day
    }

    /// "May 8".
    static func compact(_ day: String) -> String {
        date(day)?.formatted(.dateTime.day().month(.abbreviated)) ?? day
    }

    /// "May 8 – 17, 2027".
    static func range(_ start: String, _ end: String) -> String {
        guard let first = date(start), let last = date(end), first <= last else { return short(start) }
        return (first..<last).formatted(.interval.day().month(.abbreviated).year())
    }

    /// A wall time "HH:MM" in the user's clock format.
    static func time(_ text: String) -> String {
        guard let date = timeDate(text) else { return text }
        return date.formatted(.dateTime.hour().minute())
    }

    static func timeDate(_ text: String) -> Date? {
        let parts = text.split(separator: ":").compactMap { Int($0) }
        guard parts.count == 2 else { return nil }
        return calendar.date(from: DateComponents(year: 2000, month: 1, day: 1, hour: parts[0], minute: parts[1]))
    }

    static func timeString(_ date: Date) -> String {
        let parts = calendar.dateComponents([.hour, .minute], from: date)
        return String(format: "%02d:%02d", parts.hour ?? 0, parts.minute ?? 0)
    }
}

/// "1 h 35", "45 min".
enum TripDuration {
    static func text(_ minutes: Int) -> String {
        Duration.seconds(minutes * 60).formatted(.units(allowed: [.hours, .minutes], width: .narrow))
    }
}

/// Money in a given currency (the budget of a trip is in euros).
enum TripMoney {
    static func text(_ cents: Int64, currency: String = "EUR") -> String {
        let value = BudgetFormat.euros(cents)
        let style = Decimal.FormatStyle.Currency(code: currency)
        return cents % 100 == 0 ? value.formatted(style.precision(.fractionLength(0))) : value.formatted(style)
    }

    static func symbol(_ currency: String) -> String {
        currency == "EUR" ? "€" : currency
    }
}
