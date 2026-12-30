import Foundation

/// The calendar days of the chores ("YYYY-MM-DD"), with the same rules as the
/// API. "Today" is the household's day, sent by the server.
enum ChoreDay {
    /// The local date (at noon, away from clock changes) of a day.
    static func date(_ day: String) -> Date {
        let parts = day.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3 else { return .now }
        let components = DateComponents(year: parts[0], month: parts[1], day: parts[2], hour: 12)
        return MealWeek.calendar.date(from: components) ?? .now
    }

    static func key(_ date: Date) -> String { MealWeek.dayKey(date) }

    /// 1 = Monday ... 7 = Sunday.
    static func isoWeekday(_ day: String) -> Int {
        (MealWeek.calendar.component(.weekday, from: date(day)) + 5) % 7 + 1
    }

    static func dayOfMonth(_ day: String) -> Int {
        MealWeek.calendar.component(.day, from: date(day))
    }

    /// The first day matching the frequency, from `today`.
    static func firstDue(_ every: ChoreEvery, today: String) -> String {
        let calendar = MealWeek.calendar
        let start = date(today)
        switch every.unit {
        case .day:
            return today
        case .week:
            let ahead = ((every.weekday ?? 1) - isoWeekday(today) + 7) % 7
            return key(calendar.date(byAdding: .day, value: ahead, to: start) ?? start)
        case .month:
            func inMonth(_ offset: Int) -> String {
                var parts = calendar.dateComponents([.year, .month], from: start)
                parts.month = (parts.month ?? 1) + offset
                parts.day = 1
                parts.hour = 12
                let first = calendar.date(from: parts) ?? start
                let length = calendar.range(of: .day, in: .month, for: first)?.count ?? 28
                let wanted = min(every.monthDay ?? 1, length)
                return key(calendar.date(byAdding: .day, value: wanted - 1, to: first) ?? first)
            }
            let current = inMonth(0)
            return current >= today ? current : inMonth(1)
        }
    }

    /// "Today", "Tomorrow", "Yesterday", else a short date.
    static func label(_ day: String, today: String, locale: Locale) -> String {
        let calendar = MealWeek.calendar
        let offset = calendar.dateComponents([.day], from: date(today), to: date(day)).day
        switch offset {
        case 0: return String(localized: "Today")
        case 1: return String(localized: "Tomorrow")
        case -1: return String(localized: "Yesterday")
        default:
            return date(day).formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).locale(locale))
        }
    }
}
