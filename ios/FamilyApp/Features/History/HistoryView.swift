import SwiftUI

/// What the household watched in Jellyfin (history sync), last played first,
/// grouped by month. Opened from the More tab, which owns the NavigationStack.
struct HistoryView: View {
    @Environment(AppSession.self) private var session
    @State private var entries: [HistoryEntry] = []
    @State private var member = MemberFilter.all
    @State private var kind: MediaKind?
    @State private var hasLoaded = false

    /// Whose history: everyone, one person, or what was watched together.
    enum MemberFilter: Hashable {
        case all
        case together
        case member(String)

        /// The `member` query value (nil for everyone).
        var queryValue: String? {
            switch self {
            case .all: nil
            case .together: "together"
            case .member(let id): id
            }
        }
    }

    var body: some View {
        List {
            Section {
                filters
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets())
            }
            ForEach(months) { month in
                Section {
                    ForEach(month.entries) { entry in
                        HistoryRow(entry: entry)
                    }
                } header: {
                    Text(month.title)
                }
            }
        }
        .readableContentWidth()
        .navigationTitle("History")
        .overlay {
            if hasLoaded && entries.isEmpty {
                ContentUnavailableView {
                    Label("Nothing watched yet", systemImage: "clock.arrow.circlepath")
                } description: {
                    Text("An admin links each person to their Jellyfin account on the website.")
                }
            }
        }
        .toolbar {
            ToolbarItem(placement: .secondaryAction) {
                WideRefreshButton { await load() }
            }
        }
        .onChange(of: member) { Task { await load() } }
        .onChange(of: kind) { Task { await load() } }
        .refreshable { await load() }
        .task { await load() }
        .onFamilyDataChanged { await load() }
    }

    /// Who (menu: the members change) and what (segmented).
    private var filters: some View {
        VStack(spacing: 8) {
            Picker("Who", selection: $member) {
                Text("Everyone").tag(MemberFilter.all)
                ForEach(session.me?.members ?? []) { user in
                    Text(user.displayName).tag(MemberFilter.member(user.id))
                }
                Text("Together").tag(MemberFilter.together)
            }
            .pickerStyle(.menu)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityIdentifier("history.member")
            Picker("Type", selection: $kind) {
                Text("All").tag(MediaKind?.none)
                Text("Movies").tag(MediaKind?.some(.movie))
                Text("Shows").tag(MediaKind?.some(.show))
            }
            .pickerStyle(.segmented)
            .accessibilityIdentifier("history.kind")
        }
    }

    private func load() async {
        var query = [URLQueryItem(name: "tz", value: TimeZone.current.identifier)]
        if let value = member.queryValue {
            query.append(URLQueryItem(name: "member", value: value))
        }
        if let kind {
            query.append(URLQueryItem(name: "kind", value: kind.rawValue))
        }
        await session.run { api in
            entries = try await api.get("history", query: query)
            hasLoaded = true
        }
    }

    // MARK: Months

    /// The entries of one month (local time), or of no known date.
    struct Month: Identifiable {
        /// Year and month, nil for "Date unknown".
        let start: Date?
        var entries: [HistoryEntry]

        var id: Date { start ?? .distantPast }

        var title: String {
            guard let start else { return String(localized: "Date unknown") }
            return start.formatted(.dateTime.month(.wide).year())
        }
    }

    /// The entries grouped by month of their last play, in the server order
    /// (last played first). Entries without a date come in a last section.
    private var months: [Month] {
        let calendar = Calendar.current
        var result: [Month] = []
        var undated: [HistoryEntry] = []
        for entry in entries {
            guard let date = entry.lastPlayedAt, let start = calendar.dateInterval(of: .month, for: date)?.start else {
                undated.append(entry)
                continue
            }
            if let last = result.indices.last, result[last].start == start {
                result[last].entries.append(entry)
            } else if let index = result.firstIndex(where: { $0.start == start }) {
                result[index].entries.append(entry)
            } else {
                result.append(Month(start: start, entries: [entry]))
            }
        }
        if !undated.isEmpty {
            result.append(Month(start: nil, entries: undated))
        }
        return result
    }
}

/// One movie or show: poster, title, who watched it, when, how many times.
private struct HistoryRow: View {
    let entry: HistoryEntry
    @Environment(AppSession.self) private var session

    var body: some View {
        HStack(spacing: 12) {
            PosterView(url: entry.posterUrl, kind: entry.kind)
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline) {
                    Text(entry.title).font(.headline)
                    if let year = entry.year, year > 0 {
                        Text(String(year)).foregroundStyle(.secondary)
                    }
                }
                if !viewerNames.isEmpty {
                    Label(viewerNames, systemImage: "person.2")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                HStack(spacing: 6) {
                    if let when = whenText {
                        Text(when)
                    }
                    if entry.maxPlayCount > 1 {
                        Text(playCountText(entry.maxPlayCount))
                    }
                    if entry.together {
                        Text("Together")
                            .font(.caption2.weight(.semibold))
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(.tint.opacity(0.15), in: Capsule())
                            .foregroundStyle(.tint)
                    }
                }
                .font(.caption)
                .foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("history.entry")
    }

    /// The display names of the viewers (people who left are skipped).
    private var viewerNames: String {
        entry.viewers.compactMap { session.member(id: $0.userId)?.displayName }.joined(separator: ", ")
    }

    /// A movie: "Nov 12". A show: "9 episodes, Nov 3 – 17".
    private var whenText: String? {
        let date = entry.lastPlayedAt.map(dateText)
        guard entry.kind == .show, let episodes = entry.episodesSeen, episodes > 0 else { return date }
        let count = String(localized: "\(episodes) episodes")
        guard let date else { return count }
        return "\(count), \(date)"
    }

    /// One day, or the days from the first to the last episode.
    private func dateText(_ last: Date) -> String {
        guard entry.kind == .show, let first = entry.firstPlayedAt, first < last,
              !Calendar.current.isDate(first, inSameDayAs: last)
        else { return last.formatted(.dayMonth) }
        return (first..<last).formatted(.interval.day().month(.abbreviated))
    }
}
