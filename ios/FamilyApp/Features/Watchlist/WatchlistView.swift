import SwiftUI

/// Movies and TV shows to watch together.
struct WatchlistView: View {
    @Environment(AppSession.self) private var session
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var items: [Media] = []
    @State private var status = MediaStatus.toWatch
    @State private var hasLoaded = false
    @State private var editing: MediaEditor.Target?
    @State private var pick: Media?
    /// "Downloading" filter: the titles being downloaded, whatever their status.
    @State private var downloadingOnly = false
    @State private var showingDownloads = false
    /// Titles Jellyfin has wrong. The entry is hidden when there is none.
    @State private var linkProblemCount = 0
    @State private var showingLinkProblems = false
    /// "For you" (Jellyfin history). Empty when the call fails: no alert.
    @State private var suggestions: [Suggestion] = []

    private var visibleItems: [Media] {
        downloadingOnly ? items.filter(\.isDownloading) : items.filter { $0.status == status }
    }

    /// The filter shows up once something downloads, and stays while it is on.
    private var showsDownloadingFilter: Bool {
        downloadingOnly || items.contains(where: \.isDownloading)
    }

    var body: some View {
        TabNavigationStack {
            Group {
                if sizeClass == .regular {
                    posterGrid
                } else {
                    rowList
                }
            }
            .navigationTitle("Watchlist")
            .navigationDestination(for: Media.self) { media in
                MediaDetailView(media: media) { await load() }
            }
            .navigationDestination(isPresented: $showingDownloads) {
                DownloadsView()
            }
            .navigationDestination(isPresented: $showingLinkProblems) {
                LinkProblemsView()
            }
            .overlay {
                // Not over the "Links to fix" entry.
                if hasLoaded && visibleItems.isEmpty && linkProblemCount == 0 {
                    ContentUnavailableView {
                        Label("Nothing here", systemImage: "popcorn")
                    } description: {
                        Text("Add a movie or a show you want to watch together.")
                    }
                }
            }
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button("Pick for us", systemImage: "dice", action: pickRandom)
                        .accessibilityIdentifier("watchlist.pick")
                        .disabled(items.allSatisfy { $0.status != .toWatch })
                }
                ToolbarItem(placement: .primaryAction) {
                    Button("Downloads", systemImage: "tray.and.arrow.down") { showingDownloads = true }
                        .accessibilityIdentifier("watchlist.downloads")
                }
                ToolbarItem(placement: .primaryAction) {
                    Button("Add", systemImage: "plus") { editing = .create }
                        .accessibilityIdentifier("toolbar.add")
                        .keyboardShortcut("n", modifiers: .command)
                }
                ToolbarItem(placement: .secondaryAction) {
                    WideRefreshButton { await load() }
                }
            }
            .sheet(item: $editing) { target in
                MediaEditor(target: target) { await load() }
            }
            .alert(
                "Tonight's pick",
                isPresented: Binding(get: { pick != nil }, set: { if !$0 { pick = nil } }),
                presenting: pick
            ) { media in
                Button("Let's watch it") { setStatus(media, .watching) }
                Button("Pick again", action: pickRandom)
                Button("Cancel", role: .cancel) {}
            } message: { media in
                Text(media.title)
            }
            .refreshable { await load() }
            .task { await load() }
            .onFamilyDataChanged { await load() }
        }
    }

    /// The status picker, and the "Downloading" filter next to it.
    private var statusPicker: some View {
        HStack(spacing: 8) {
            Picker("Status", selection: $status) {
                ForEach(MediaStatus.allCases) { status in
                    Text(status.title).tag(status)
                }
            }
            .pickerStyle(.segmented)
            .disabled(downloadingOnly)
            .accessibilityIdentifier("status.picker")
            if showsDownloadingFilter {
                Toggle(isOn: $downloadingOnly.animation()) {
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

            if !suggestions.isEmpty {
                Section("For you") {
                    suggestionsRow
                        .listRowBackground(Color.clear)
                        .listRowInsets(EdgeInsets())
                }
            }

            Section {
                statusPicker
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets())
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
                if !suggestions.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("For you")
                            .font(.title3.weight(.semibold))
                        // The cards scroll to the screen edges.
                        suggestionsRow
                            .padding(.horizontal, -20)
                    }
                }
                statusPicker
                    .frame(maxWidth: 480)
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 150, maximum: 210), spacing: 20)], spacing: 24) {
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
        Button {
            showingLinkProblems = true
        } label: {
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

    private var suggestionsRow: some View {
        SuggestionsRow(suggestions: suggestions, onAdd: add, onDismiss: dismiss)
    }

    private func load() async {
        async let suggested: Void = loadSuggestions()
        async let problems: Void = loadLinkProblems()
        await session.run { api in
            items = try await api.get("watchlist")
            hasLoaded = true
        }
        await suggested
        await problems
    }

    /// Hidden on any failure (an older server answers 404), without an alert.
    private func loadLinkProblems() async {
        guard let api = session.api else { return }
        do {
            let problems: [TitleLink] = try await api.get("links/problems")
            linkProblemCount = problems.count
        } catch is CancellationError {
            // Pull to refresh released: keep what we have.
        } catch {
            linkProblemCount = 0
        }
    }

    /// The suggestions are a bonus: an error hides them, without an alert.
    private func loadSuggestions() async {
        guard let api = session.api else { return }
        do {
            suggestions = try await api.get("suggestions")
        } catch is CancellationError {
            // Pull to refresh released: keep what we have.
        } catch {
            suggestions = []
        }
    }

    /// Adds a suggestion to the watchlist, like a search result in the editor.
    private func add(_ suggestion: Suggestion) {
        let body: JSONBody = [
            "kind": .string(suggestion.kind.rawValue),
            "title": .string(suggestion.title),
            "year": .int(suggestion.year ?? 0),
            "posterUrl": .string(suggestion.posterUrl ?? ""),
            "externalIds": ExternalIDs(tmdb: suggestion.tmdbId).jsonValue,
        ]
        Task {
            let added = await session.run { api in
                let _: Media = try await api.post("watchlist", body)
            }
            if added {
                withAnimation { suggestions.removeAll { $0.id == suggestion.id } }
                await load()
            }
        }
    }

    /// "Not interested": the server never suggests it again to this person.
    private func dismiss(_ suggestion: Suggestion) {
        Task {
            let dismissed = await session.run { api in
                let _: NoContent = try await api.post("suggestions/\(suggestion.kind.rawValue)/\(suggestion.tmdbId)/dismiss")
            }
            if dismissed {
                withAnimation { suggestions.removeAll { $0.id == suggestion.id } }
            }
        }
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

    /// Picks a random title to watch. Titles that everyone wants come first.
    private func pickRandom() {
        let candidates = items.filter { $0.status == .toWatch }
        let memberCount = max(session.me?.members.count ?? 1, 1)
        let everyoneWants = candidates.filter { $0.interestedUserIds.count >= memberCount }
        pick = (everyoneWants.isEmpty ? candidates : everyoneWants).randomElement()
    }
}

/// A small poster, or the movie/show symbol when there is none.
struct PosterView: View {
    let url: String?
    let kind: MediaKind

    var body: some View {
        Group {
            if let url, let imageURL = URL(string: url) {
                AsyncImage(url: imageURL) { image in
                    image.resizable().scaledToFill()
                } placeholder: {
                    Color.secondary.opacity(0.15)
                }
            } else {
                Image(systemName: kind.symbol)
                    .font(.title2)
                    .foregroundStyle(.tint)
            }
        }
        .frame(width: 44, height: 66)
        .clipShape(RoundedRectangle(cornerRadius: 6))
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

/// Adds or edits a movie or a show. When TMDB (or Radarr/Sonarr) is set up on
/// the server, a search fills the title, year, poster and ids. Downloads and
/// releases are on the details page.
struct MediaEditor: View {
    enum Target: Identifiable {
        case create
        case edit(Media)

        var id: String {
            switch self {
            case .create: "new"
            case .edit(let media): media.id
            }
        }
    }

    let target: Target
    let onSave: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var kind = MediaKind.movie
    @State private var title = ""
    @State private var year = ""
    @State private var note = ""
    @State private var posterUrl: String?
    @State private var overview: String?
    @State private var externalIds = ExternalIDs()
    @State private var searchText = ""
    @State private var results: [MediaSearchResult] = []
    @State private var isSearching = false
    @State private var isSaving = false

    private var canSearch: Bool { session.me?.integrations.canSearch(kind) ?? false }

    var body: some View {
        NavigationStack {
            Form {
                Picker("Type", selection: $kind) {
                    ForEach(MediaKind.allCases) { kind in
                        Label { Text(kind.title) } icon: { Image(systemName: kind.symbol) }.tag(kind)
                    }
                }
                .pickerStyle(.segmented)
                .disabled(!isNew)

                if isNew && canSearch {
                    searchSection
                }

                Section {
                    HStack(alignment: .top) {
                        if posterUrl != nil {
                            PosterView(url: posterUrl, kind: kind)
                        }
                        VStack {
                            TextField("Title", text: $title)
                                .accessibilityIdentifier("editor.name")
                            TextField("Year (optional)", text: $year)
                                .keyboardType(.numberPad)
                        }
                    }
                    TextField("Note (who recommended it, where to watch...)", text: $note, axis: .vertical)
                }
            }
            .navigationTitle(isNew ? "Add to watchlist" : "Edit")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", action: save)
                        .accessibilityIdentifier("editor.save")
                        .disabled(title.trimmingCharacters(in: .whitespaces).isEmpty || isSaving)
                }
            }
            .onAppear(perform: fill)
        }
        .presentationDetents([.large])
    }

    private var searchSection: some View {
        Section {
            HStack {
                TextField("Search a title", text: $searchText)
                    .submitLabel(.search)
                    .onSubmit(search)
                if isSearching {
                    ProgressView()
                } else {
                    Button("Search", systemImage: "magnifyingglass", action: search)
                        .labelStyle(.iconOnly)
                        .disabled(searchText.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
            ForEach(results) { result in
                Button {
                    choose(result)
                } label: {
                    SearchResultRow(result: result)
                }
            }
        } footer: {
            Text("Pick a result to fill the title and the poster, or type them yourself below.")
        }
    }

    private var isNew: Bool {
        if case .create = target { return true }
        return false
    }

    private func fill() {
        guard case .edit(let media) = target else { return }
        kind = media.kind
        title = media.title
        year = media.year.map(String.init) ?? ""
        note = media.note
        posterUrl = media.posterUrl
        overview = media.overview
        externalIds = media.externalIds
    }

    private func search() {
        let term = searchText.trimmingCharacters(in: .whitespaces)
        guard !term.isEmpty else { return }
        isSearching = true
        Task {
            await session.run { api in
                results = try await api.get(
                    "search/media",
                    query: [URLQueryItem(name: "kind", value: kind.rawValue), URLQueryItem(name: "q", value: term), AppLanguage.queryItem])
            }
            isSearching = false
        }
    }

    private func choose(_ result: MediaSearchResult) {
        title = result.title
        year = result.year.map(String.init) ?? ""
        posterUrl = result.posterUrl
        overview = result.overview
        externalIds = result.externalIds
        results = []
    }

    private func save() {
        isSaving = true
        var body: JSONBody = [
            "title": .string(title),
            "year": .int(Int(year) ?? 0),
            "note": .string(note),
            "posterUrl": .string(posterUrl ?? ""),
            "overview": .string(overview ?? ""),
            "externalIds": externalIds.jsonValue,
        ]
        if isNew { body["kind"] = .string(kind.rawValue) }
        Task {
            let saved = await session.run { api in
                switch target {
                case .create:
                    let _: Media = try await api.post("watchlist", body)
                case .edit(let media):
                    let _: Media = try await api.patch("watchlist/\(media.id)", body)
                }
            }
            isSaving = false
            if saved {
                await onSave()
                dismiss()
            }
        }
    }
}

/// Prowlarr interactive search: pick a release and send it to the download client.
struct ReleasesView: View {
    let kind: MediaKind
    let initialQuery: String

    @Environment(AppSession.self) private var session
    @State private var query = ""
    @State private var releases: [Release] = []
    @State private var isSearching = false
    @State private var hasSearched = false
    @State private var selected: Release?
    @State private var grabbedMessage: String?

    var body: some View {
        List {
            Section {
                HStack {
                    TextField("Search", text: $query)
                        .submitLabel(.search)
                        .onSubmit { Task { await search() } }
                    if isSearching { ProgressView() }
                }
            }
            ForEach(releases) { release in
                Button { selected = release } label: { ReleaseRow(release: release) }
                    .foregroundStyle(.primary)
            }
        }
        .navigationTitle("Releases")
        .overlay {
            if hasSearched && !isSearching && releases.isEmpty {
                ContentUnavailableView.search(text: query)
            }
        }
        .confirmationDialog(
            "Download this release?",
            isPresented: Binding(get: { selected != nil }, set: { if !$0 { selected = nil } }),
            titleVisibility: .visible,
            presenting: selected
        ) { release in
            Button("Download") { grab(release) }
        } message: { release in
            Text(release.title)
        }
        .alert(
            "Download",
            isPresented: Binding(get: { grabbedMessage != nil }, set: { if !$0 { grabbedMessage = nil } }),
            actions: { Button("OK", role: .cancel) {} },
            message: { Text(grabbedMessage ?? "") }
        )
        .task {
            if query.isEmpty {
                query = initialQuery
                await search()
            }
        }
    }

    private func search() async {
        let term = query.trimmingCharacters(in: .whitespaces)
        guard !term.isEmpty else { return }
        isSearching = true
        await session.run { api in
            let found: [Release] = try await api.get(
                "releases",
                query: [URLQueryItem(name: "kind", value: kind.rawValue), URLQueryItem(name: "q", value: term)])
            // Most seeded first; usenet releases (no seeders) after.
            releases = found.sorted { ($0.seeders ?? -1) > ($1.seeders ?? -1) }
        }
        isSearching = false
        hasSearched = true
    }

    private func grab(_ release: Release) {
        Task {
            let sent = await session.run { api in
                let _: NoContent = try await api.post(
                    "releases/grab", ["guid": .string(release.guid), "indexerId": .int(release.indexerId)])
            }
            if sent {
                grabbedMessage = String(localized: "Sent. The download will start soon.")
            }
        }
    }
}

private struct ReleaseRow: View {
    let release: Release

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(release.title)
                .font(.subheadline)
                .lineLimit(3)
            HStack(spacing: 12) {
                Text(release.size.formatted(.byteCount(style: .file)))
                if let seeders = release.seeders {
                    Label { Text(seeders, format: .number) } icon: { Image(systemName: "arrow.up.circle") }
                }
                Text(release.publishDate, format: .relative(presentation: .named))
                if let indexer = release.indexer {
                    Text(indexer).lineLimit(1)
                }
            }
            .font(.caption)
            .foregroundStyle(.secondary)
        }
        .padding(.vertical, 2)
    }
}
