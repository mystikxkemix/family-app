import Foundation

/// A day without a time (YYYY-MM-DD from the server). It is read in the
/// phone's own calendar, at noon, so no time zone can move it to another day.
struct CalendarDay {
    let date: Date

    init?(_ text: String) {
        let parts = text.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3 else { return nil }
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = .current
        let components = DateComponents(year: parts[0], month: parts[1], day: parts[2], hour: 12)
        guard let date = calendar.date(from: components) else { return nil }
        self.date = date
    }

    /// "Today", "Tomorrow", a weekday within 6 days, else a short date.
    var relativeText: String {
        let calendar = Calendar.current
        let days = calendar.dateComponents(
            [.day], from: calendar.startOfDay(for: .now), to: calendar.startOfDay(for: date)
        ).day ?? 0
        switch days {
        case 0: return String(localized: "Today")
        case 1: return String(localized: "Tomorrow")
        case 2...6: return date.formatted(.dateTime.weekday(.wide))
        default: return shortText
        }
    }

    /// "Fri, Jan 9".
    var shortText: String {
        date.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated))
    }
}

/// "S2 E4", the same in every language.
func episodeCode(_ season: Int, _ episode: Int) -> String {
    "S\(season) E\(episode)"
}

/// "S2 E4 · Name".
func episodeLabel(_ season: Int, _ episode: Int, name: String?) -> String {
    guard let name, !name.isEmpty else { return episodeCode(season, episode) }
    return "\(episodeCode(season, episode)) · \(name)"
}
