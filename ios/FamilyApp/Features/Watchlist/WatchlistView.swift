import SwiftUI

/// The three parts of the movies and TV area.
enum WatchTab: Hashable {
    case tonight, library, downloads
}

/// Movies and TV shows to watch together: what to watch tonight, the whole
/// library, and the downloads. It loads the data the first two share.
struct WatchlistView: View {
    @Environment(AppSession.self) private var session
    @State private var items: [Media] = []
    @State private var hasLoaded = false
    /// Kept in memory only: the app always starts on Tonight.
    @State private var tab = WatchTab.tonight
    @State private var tonight = TonightState.loading
    @State private var filter = LibraryFilter()
    @State private var editing: MediaEditor.Target?
    /// A title opened from Tonight.
    @State private var opened: Media?
    @State private var showingLinkProblems = false
    /// Titles Jellyfin has wrong. The entry is hidden when there is none.
    @State private var linkProblemCount = 0
    /// "For you" (Jellyfin history). Empty when the call fails: no alert.
    @State private var suggestions: [Suggestion] = []

    /// An older server has no Tonight: only the library and the downloads.
    private var hasTonight: Bool {
        if case .unsupported = tonight { return false }
        return true
    }

    var body: some View {
        TabNavigationStack {
            content
                .safeAreaInset(edge: .top, spacing: 0) { tabPicker }
                .navigationTitle("Watchlist")
                .navigationBarTitleDisplayMode(.inline)
                .navigationDestination(for: Media.self) { media in
                    MediaDetailView(media: media) { await load() }
                }
                .navigationDestination(item: $opened) { media in
                    MediaDetailView(media: media) { await load() }
                }
                .navigationDestination(isPresented: $showingLinkProblems) {
                    LinkProblemsView()
                }
                .toolbar {
                    ToolbarItem(placement: .primaryAction) {
                        Button("Add", systemImage: "plus") { editing = .create }
                            .accessibilityIdentifier("toolbar.add")
                            .keyboardShortcut("n", modifiers: .command)
                    }
                    // The downloads have their own refresh button.
                    if tab != .downloads {
                        ToolbarItem(placement: .secondaryAction) {
                            WideRefreshButton { await load() }
                        }
                    }
                }
                .sheet(item: $editing) { target in
                    MediaEditor(target: target) { await load() }
                }
                .task { await load() }
                .onFamilyDataChanged { await load() }
                .onChange(of: tab) { _, newTab in
                    // A change in the library moves titles on Tonight.
                    if newTab == .tonight {
                        Task { await loadTonight() }
                    }
                }
        }
    }

    private var tabPicker: some View {
        Picker("Section", selection: $tab) {
            if hasTonight {
                Text("Tonight").tag(WatchTab.tonight)
            }
            Text("Library").tag(WatchTab.library)
            Text("Downloads").tag(WatchTab.downloads)
        }
        .pickerStyle(.segmented)
        .accessibilityIdentifier("watch.tabs")
        .frame(maxWidth: 480)
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity)
        .background(.bar)
    }

    @ViewBuilder
    private var content: some View {
        switch tab {
        case .tonight:
            TonightView(
                state: tonight,
                items: $items,
                suggestions: suggestions,
                onOpen: { opened = $0 },
                onShow: { tab = $0 },
                onAdd: add,
                onDismiss: dismiss,
                onReload: { await load() })
        case .library:
            MediaLibraryView(
                items: $items,
                filter: $filter,
                hasLoaded: hasLoaded,
                linkProblemCount: linkProblemCount,
                onLinkProblems: { showingLinkProblems = true },
                onReload: { await load() })
        case .downloads:
            DownloadsView()
        }
    }

    private func load() async {
        async let tonightLoad: Void = loadTonight()
        async let suggested: Void = loadSuggestions()
        async let problems: Void = loadLinkProblems()
        await session.run { api in
            items = try await api.get("watchlist")
            hasLoaded = true
        }
        await tonightLoad
        await suggested
        await problems
    }

    private func loadTonight() async {
        guard let api = session.api else { return }
        do {
            tonight = .loaded(try await api.get("tonight", query: [AppLanguage.queryItem]))
        } catch is CancellationError {
            return
        } catch APIError.server(404, _, _) {
            tonight = .unsupported
            if tab == .tonight { tab = .library }
        } catch APIError.unauthorized {
            // Let the session log out, as for any other call.
            await session.run { _ in throw APIError.unauthorized }
        } catch {
            // A failed reload keeps what we already show.
            if case .loaded = tonight { return }
            tonight = .failed(error.localizedDescription)
        }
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
}

/// A small poster, or the movie/show symbol when there is none.
struct PosterView: View {
    let url: String?
    let kind: MediaKind

    var body: some View {
        PosterImage(url: url, kind: kind)
            .frame(width: 44, height: 66)
            .clipShape(RoundedRectangle(cornerRadius: 6))
    }
}

/// A poster filling the frame it gets.
struct PosterImage: View {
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
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color.secondary.opacity(0.12))
            }
        }
    }
}

/// Adds or edits a movie or a show. When TMDB (or Radarr/Sonarr) is set up on
/// the server, a search fills the title, year, poster and ids. Downloads and
/// releases are on the details page.
struct MediaEditor: View {
    enum Target: Identifiable {
        case create
        /// A new title, with the search already filled.
        case createNamed(String)
        case edit(Media)

        var id: String {
            switch self {
            case .create: "new"
            case .createNamed(let name): "new.\(name)"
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
                    .onSubmit { search() }
                if isSearching {
                    ProgressView()
                } else {
                    Button("Search", systemImage: "magnifyingglass") { search() }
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
        if case .edit = target { return false }
        return true
    }

    private func fill() {
        if case .createNamed(let name) = target, searchText.isEmpty, title.isEmpty {
            searchText = name
            title = name
            if canSearch { search(silently: true) }
        }
        guard case .edit(let media) = target else { return }
        kind = media.kind
        title = media.title
        year = media.year.map(String.init) ?? ""
        note = media.note
        posterUrl = media.posterUrl
        overview = media.overview
        externalIds = media.externalIds
    }

    /// A silent search (run by itself when the form opens) shows no alert:
    /// an alert would close the form.
    private func search(silently: Bool = false) {
        let term = searchText.trimmingCharacters(in: .whitespaces)
        guard !term.isEmpty else { return }
        isSearching = true
        Task {
            let query = [URLQueryItem(name: "kind", value: kind.rawValue), URLQueryItem(name: "q", value: term), AppLanguage.queryItem]
            if silently {
                results = (try? await session.api?.get("search/media", query: query)) ?? []
            } else {
                await session.run { api in
                    results = try await api.get("search/media", query: query)
                }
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
                case .create, .createNamed:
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
