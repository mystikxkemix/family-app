import Foundation

/// One week of the meal plan: Monday to Sunday, in local calendar days.
struct MealWeek: Hashable {
    /// The seven days, Monday first (each at the start of the local day).
    let days: [Date]

    /// The week of today (offset 0), next week (offset 1), and so on.
    init(offset: Int, now: Date = .now) {
        let calendar = Self.calendar
        let today = calendar.startOfDay(for: now)
        let monday = calendar.dateInterval(of: .weekOfYear, for: today)?.start ?? today
        let first = calendar.date(byAdding: .day, value: 7 * offset, to: monday) ?? monday
        days = (0..<7).map { calendar.date(byAdding: .day, value: $0, to: first) ?? first }
    }

    /// The days as the API writes them ("2026-03-02").
    var dayKeys: [String] { days.map(Self.dayKey) }

    var from: String { Self.dayKey(days[0]) }
    var to: String { Self.dayKey(days[6]) }

    /// Gregorian weeks that start on Monday, in the local time zone.
    static let calendar: Calendar = {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = .current
        calendar.firstWeekday = 2
        calendar.minimumDaysInFirstWeek = 4
        return calendar
    }()

    /// "YYYY-MM-DD" from the local date (never through UTC, which can give
    /// the day before).
    static func dayKey(_ date: Date) -> String {
        let parts = calendar.dateComponents([.year, .month, .day], from: date)
        return String(format: "%04d-%02d-%02d", parts.year ?? 0, parts.month ?? 0, parts.day ?? 0)
    }

    /// "Tuesday 3" in the language of the app.
    static func dayTitle(_ date: Date) -> String {
        date.formatted(.dateTime.weekday(.wide).day())
    }
}

/// Text helpers of the meal planner.
enum MealText {
    /// The text used to compare ingredients and list items: lower case, no
    /// accents, trimmed, single spaces ("  Crème  Fraîche " -> "creme fraiche").
    /// Same rule as the website and the API.
    static func fold(_ text: String) -> String {
        let scalars = text.lowercased().decomposedStringWithCanonicalMapping.unicodeScalars
            .filter { $0.properties.generalCategory != .nonspacingMark }
        return String(String.UnicodeScalarView(scalars))
            .split(whereSeparator: \.isWhitespace)
            .joined(separator: " ")
    }

    /// The lines of a multi-line text, trimmed, without the empty ones.
    static func lines(_ text: String) -> [String] {
        text.split(whereSeparator: \.isNewline)
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
    }
}
