import SwiftUI

/// "Seen by Alex, Sam · Nov 12 · ×2": who watched a title in Jellyfin (the
/// history sync), the last date and the most plays of one person.
struct SeenByLine: View {
    let seen: [SeenBy]?
    @Environment(AppSession.self) private var session

    var body: some View {
        if let text {
            Label(text, systemImage: "eye")
                .font(.caption)
                .foregroundStyle(.secondary)
                .accessibilityIdentifier("media.seenBy")
        }
    }

    private var text: String? {
        guard let seen, !seen.isEmpty else { return nil }
        // People who left the household are skipped.
        let names = seen.compactMap { session.member(id: $0.userId)?.displayName }
        guard !names.isEmpty else { return nil }
        var parts: [String] = [String(localized: "Seen by \(names.joined(separator: ", "))")]
        if let date = seen.first?.lastPlayedAt {
            parts.append(date.formatted(.dayMonth))
        }
        let plays = seen.map(\.playCount).max() ?? 0
        if plays > 1 {
            parts.append(playCountText(plays))
        }
        return parts.joined(separator: " · ")
    }
}

/// "From Jellyfin": the status was set by the history sync, not by a person.
struct FromJellyfinMark: View {
    var body: some View {
        Label("From Jellyfin", systemImage: "play.tv")
            .font(.caption2.weight(.semibold))
            .foregroundStyle(.purple)
            .accessibilityIdentifier("media.statusFromJellyfin")
    }
}

/// "×2": how many times a title was played (shown when more than once).
func playCountText(_ count: Int) -> String {
    "×\(count)"
}

extension FormatStyle where Self == Date.FormatStyle {
    /// A day and a short month: "Nov 12" in English, "12 nov." in French.
    static var dayMonth: Date.FormatStyle { .dateTime.day().month(.abbreviated) }
}
