import SwiftUI

/// What the library shows. Kept by the parent, so it survives a tab change.
struct LibraryFilter {
    var status = MediaStatus.toWatch
    /// Nil for movies and TV shows.
    var kind: MediaKind?
    /// "Downloading" filter: the titles being downloaded, whatever their status.
    var downloadingOnly = false
    /// A search looks in every title, whatever the filters.
    var query = ""

    var searchTerm: String { query.trimmingCharacters(in: .whitespaces) }

    func visible(in items: [Media]) -> [Media] {
        // Ignores accents and case.
        if !searchTerm.isEmpty { return items.filter { $0.title.localizedStandardContains(searchTerm) } }
        return items.filter { media in
            (kind == nil || media.kind == kind)
                && (downloadingOnly ? media.isDownloading : media.status == status)
        }
    }
}

/// Every title of the household, with a search and filters.
struct MediaLibraryView: View {
    @Binding var items: [Media]
    @Binding var filter: LibraryFilter
    let hasLoaded: Bool
    let linkProblemCount: Int
    let onLinkProblems: () -> Void
    let onReload: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.horizontalSizeClass) private var sizeClass
    /// Nothing matched the search: the form to search this title and add it.
    @State private var adding: MediaEditor.Target?

    private var visibleItems: [Media] { filter.visible(in: items) }

    /// The filter shows up once something downloads, and stays while it is on.
    private var showsDownloadingFilter: Bool {
        filter.downloadingOnly || items.contains(where: \.isDownloading)
    }

    var body: some View {
        Group {
            if sizeClass == .regular {
                posterGrid
            } else {
                rowList
            }
        }
        // Inside the search, else the sheet does not open while it is active.
        .sheet(item: $adding) { target in
            MediaEditor(target: target) { await onReload() }
        }
        .overlay { emptyState }
        .searchable(text: $filter.query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Search a title")
        .refreshable { await onReload() }
    }

    @ViewBuilder
    private var emptyState: some View {
        if hasLoaded && visibleItems.isEmpty {
            if !filter.searchTerm.isEmpty {
                ContentUnavailableView {
                    Label("No title found", systemImage: "magnifyingglass")
                } description: {
                    Text("“\(filter.searchTerm)” is not in your library.")
                } actions: {
                    Button("Search and add it") { adding = .createNamed(filter.searchTerm) }
                        .buttonStyle(.borderedProminent)
                        .accessibilityIdentifier("library.searchToAdd")
                }
            } else if linkProblemCount == 0 {
                // Not over the "Links to fix" entry.
                ContentUnavailableView {
                    Label("Nothing here", systemImage: "popcorn")
                } description: {
                    Text("Add a movie or a show you want to watch together.")
                }
                // Lets the filters under it be tapped.
                .allowsHitTesting(false)
            }
        }
    }

    private var filters: some View {
        VStack(spacing: 8) {
            Picker("Type", selection: $filter.kind) {
                Text("All").tag(MediaKind?.none)
                Text("Movies").tag(MediaKind?.some(.movie))
                Text("TV shows").tag(MediaKind?.some(.show))
            }
            .pickerStyle(.segmented)
            .accessibilityIdentifier("library.kind")
            statusPicker
        }
    }

    /// The status picker, and the "Downloading" filter next to it.
    private var statusPicker: some View {
        HStack(spacing: 8) {
            Picker("Status", selection: $filter.status) {
                ForEach(MediaStatus.allCases) { status in
                    Text(status.title).tag(status)
                }
            }
            .pickerStyle(.segmented)
            .disabled(filter.downloadingOnly)
            .accessibilityIdentifier("status.picker")
            if showsDownloadingFilter {
                Toggle(isOn: $filter.downloadingOnly.animation()) {
                    Label("Downloading", systemImage: "arrow.down.circle")
                        .labelStyle(.iconOnly)
                }
                .toggleStyle(.button)
                .accessibilityLabel("Downloading")
                .accessibilityIdentifier("watchlist.downloadingFilter")
            }
        }
    }

    /// iPhone (compact width): one row per title, with swipe actions.
    private var rowList: some View {
        List {
            if linkProblemCount > 0 {
                Section {
                    linkProblemsButton
                        .foregroundStyle(.primary)
                }
            }

            // A search looks in every title: no filters then.
            if filter.searchTerm.isEmpty {
                Section {
                    filters
                        .listRowBackground(Color.clear)
                        .listRowInsets(EdgeInsets())
                }
            }

            ForEach(visibleItems) { media in
                NavigationLink(value: media) {
                    MediaRow(media: media)
                }
                .swipeActions(edge: .leading) { statusActions(media) }
                .swipeActions(edge: .trailing) {
                    Button("Delete", systemImage: "trash", role: .destructive) { delete(media) }
                    interestButton(media)
                }
            }
        }
    }

    /// iPad (regular width): a grid of posters. A grid has no swipe actions,
    /// so the same actions are in the long-press menu.
    private var posterGrid: some View {
        ScrollView {
            VStack(spacing: 20) {
                if linkProblemCount > 0 {
                    linkProblemsButton
                        .buttonStyle(.bordered)
                }
                if filter.searchTerm.isEmpty {
                    filters
                        .frame(maxWidth: 480)
                }
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 150, maximum: 210), spacing: 20, alignment: .top)], spacing: 24) {
                    ForEach(visibleItems) { media in
                        NavigationLink(value: media) {
                            MediaGridCell(media: media)
                        }
                        .buttonStyle(.plain)
                        .contextMenu {
                            statusActions(media)
                            interestButton(media)
                            Button("Delete", systemImage: "trash", role: .destructive) { delete(media) }
                        }
                    }
                }
            }
            .padding(20)
        }
    }

    @ViewBuilder
    private func statusActions(_ media: Media) -> some View {
        switch media.status {
        case .toWatch:
            Button("Watching", systemImage: "play") { setStatus(media, .watching) }.tint(.blue)
            Button("Watched", systemImage: "checkmark") { setStatus(media, .watched) }.tint(.green)
        case .watching:
            Button("Watched", systemImage: "checkmark") { setStatus(media, .watched) }.tint(.green)
        case .watched:
            Button("To watch", systemImage: "arrow.uturn.backward") { setStatus(media, .toWatch) }.tint(.orange)
        }
    }

    private func interestButton(_ media: Media) -> some View {
        let interested = media.interestedUserIds.contains(session.me?.user.id ?? "")
        return Button(
            interested ? LocalizedStringKey("Not for me") : LocalizedStringKey("I want to watch it"),
            systemImage: interested ? "heart.slash" : "heart"
        ) {
            update(media, ["interested": .bool(!interested)])
        }
        .tint(.pink)
    }

    private var linkProblemsButton: some View {
        Button(action: onLinkProblems) {
            HStack(spacing: 12) {
                Label("Links to fix", systemImage: "exclamationmark.triangle")
                Spacer()
                Text(linkProblemCount, format: .number)
                    .foregroundStyle(.secondary)
                Image(systemName: "chevron.forward")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.tertiary)
            }
            .frame(maxWidth: 480)
        }
        .accessibilityIdentifier("watchlist.linkProblems")
    }

    private func setStatus(_ media: Media, _ newStatus: MediaStatus) {
        update(media, ["status": .string(newStatus.rawValue)])
    }

    private func update(_ media: Media, _ body: JSONBody) {
        Task {
            await session.run { api in
                let updated: Media = try await api.patch("watchlist/\(media.id)", body)
                if let index = items.firstIndex(where: { $0.id == updated.id }) {
                    withAnimation { items[index] = updated }
                }
            }
        }
    }

    private func delete(_ media: Media) {
        items.removeAll { $0.id == media.id }
        Task { await session.run { api in try await api.delete("watchlist/\(media.id)") } }
    }
}

/// "Next: Fri, Jan 9" under a show with a dated next episode.
private struct NextEpisodeLine: View {
    let media: Media

    var body: some View {
        if let next = media.nextEpisode, let day = CalendarDay(next.date) {
            Text("Next: \(day.shortText)")
                .font(.caption)
                .foregroundStyle(.secondary)
        }
    }
}

/// A big poster with the title under it, for the iPad grid.
private struct MediaGridCell: View {
    let media: Media

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Group {
                if let url = media.posterUrl, let imageURL = URL(string: url) {
                    AsyncImage(url: imageURL) { image in
                        image.resizable().scaledToFill()
                    } placeholder: {
                        Color.secondary.opacity(0.15)
                    }
                } else {
                    ZStack {
                        Color.secondary.opacity(0.12)
                        Image(systemName: media.kind.symbol)
                            .font(.largeTitle)
                            .foregroundStyle(.tint)
                    }
                }
            }
            .aspectRatio(2 / 3, contentMode: .fit)
            .clipShape(RoundedRectangle(cornerRadius: 10))
            .shadow(color: .black.opacity(0.12), radius: 4, y: 2)

            Text(media.title)
                .font(.headline)
                .lineLimit(2)
            if let year = media.year, year > 0 {
                Text(String(year))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
            InterestLine(userIds: media.interestedUserIds)
            SeenByLine(seen: media.seen)
            LibraryBadge(media: media)
            NextEpisodeLine(media: media)
        }
        .contentShape(Rectangle())
    }
}

private struct MediaRow: View {
    let media: Media

    var body: some View {
        HStack(spacing: 12) {
            PosterView(url: media.posterUrl, kind: media.kind)
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline) {
                    Text(media.title).font(.headline)
                    if let year = media.year, year > 0 {
                        Text(String(year)).foregroundStyle(.secondary)
                    }
                }
                if !media.note.isEmpty {
                    Text(media.note)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
                InterestLine(userIds: media.interestedUserIds)
                SeenByLine(seen: media.seen)
                if media.watchedFromJellyfin {
                    FromJellyfinMark()
                }
                LibraryBadge(media: media)
                NextEpisodeLine(media: media)
            }
        }
        .padding(.vertical, 2)
    }
}

/// The library state of a title in the watchlist: "⬇︎ 42%" while it
/// downloads, "⚠︎" on a download problem, "✓" once it is downloaded or in
/// Jellyfin. Nothing when the title is in no tool.
struct LibraryBadge: View {
    let media: Media

    var body: some View {
        // The history sync also knows the titles of our Jellyfin
        // (jellyfinItemId): one badge either way.
        if media.library?.state == .inJellyfin || media.jellyfinItemId != nil {
            JellyfinBadge()
        } else {
            stateBadge
        }
    }

    @ViewBuilder
    private var stateBadge: some View {
        switch media.library?.state {
        case .inJellyfin:
            JellyfinBadge()
        case .downloading:
            let progress = media.library?.download?.progress ?? 0
            Label(progress.formatted(.percent.precision(.fractionLength(0))), systemImage: "arrow.down.circle.fill")
                .font(.caption.weight(.semibold).monospacedDigit())
                .foregroundStyle(.blue)
                .accessibilityIdentifier("media.downloading")
        case .downloadIssue:
            Label("Download problem", systemImage: "exclamationmark.triangle.fill")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.orange)
                .accessibilityIdentifier("media.downloadIssue")
        case .downloaded:
            Label("Downloaded", systemImage: "checkmark.circle.fill")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.green)
                .accessibilityIdentifier("media.downloaded")
        case .wanted where media.jellyfin?.available != true:
            Label("Wanted", systemImage: "clock")
                .font(.caption)
                .foregroundStyle(.secondary)
        case .notMonitored where media.jellyfin?.available != true,
             .some(LibraryState.none) where media.jellyfin?.available != true:
            Label("Not downloaded", systemImage: "circle.dashed")
                .font(.caption)
                .foregroundStyle(.secondary)
        default:
            // No library state (older server, no sync yet): what we knew before.
            if media.jellyfin?.available == true {
                JellyfinBadge()
            } else if media.downloadRequestedAt != nil && media.library == nil {
                Label("Added to Radarr/Sonarr", systemImage: "plus.circle")
                    .font(.caption)
                    .foregroundStyle(.green)
            }
        }
    }
}

/// "On Jellyfin": the title is in the Jellyfin library (the server syncs it).
struct JellyfinBadge: View {
    var body: some View {
        Label("On Jellyfin", systemImage: "checkmark.circle.fill")
            .font(.caption.weight(.semibold))
            .foregroundStyle(.purple)
            .accessibilityIdentifier("media.onJellyfin")
    }
}
