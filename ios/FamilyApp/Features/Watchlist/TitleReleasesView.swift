import SwiftUI

/// The releases of one title: search them through Radarr/Sonarr (or Prowlarr)
/// and send one to the download client.
struct TitleReleasesView: View {
    let media: Media
    /// Seasons of a show, nil when unknown.
    let seasonCount: Int?
    /// Called after a release was sent, so the title page reloads.
    let onGrabbed: () async -> Void
    /// The episode asked for: its search starts at once.
    private let searchesAtOnce: Bool

    @Environment(AppSession.self) private var session
    @State private var season: Int
    /// Empty for the whole season.
    @State private var episode: String
    /// The search to run. A new value starts it.
    @State private var request: SearchRequest?
    /// The search the list shows the results of.
    @State private var finished: SearchRequest?
    @State private var releases: [MediaRelease] = []
    @State private var failed = false
    /// The server was still searching when we stopped asking.
    @State private var timedOut = false
    @State private var selected: MediaRelease?
    @State private var grabbedMessage: String?
    @State private var isExpired = false
    @State private var isGrabbing = false

    init(media: Media, seasonCount: Int?, season: Int? = nil, episode: Int? = nil, onGrabbed: @escaping () async -> Void) {
        self.media = media
        self.seasonCount = seasonCount
        self.onGrabbed = onGrabbed
        searchesAtOnce = season != nil
        _season = State(initialValue: season ?? 1)
        _episode = State(initialValue: episode.map(String.init) ?? "")
    }

    private struct SearchRequest: Equatable {
        var season: Int?
        var episode: Int?
        /// Makes "Search again" a new request.
        let id = UUID()
    }

    /// Radarr/Sonarr ask every indexer: this can take more than a minute. The
    /// server answers "still searching" until it is done, up to this limit.
    private static let searchLimit = Duration.seconds(4 * 60)
    private static let pollDelay = Duration.seconds(2)

    private var isSearching: Bool { request != nil && request != finished }

    var body: some View {
        List {
            if media.kind == .show {
                seasonSection
            }
            if isSearching {
                Section {
                    HStack(spacing: 12) {
                        ProgressView()
                        Text("Searching… this can take more than a minute.")
                            .foregroundStyle(.secondary)
                    }
                }
            } else if failed || timedOut {
                Section {
                    if timedOut {
                        Label("The search takes too long. Try again later.", systemImage: "clock")
                            .foregroundStyle(.secondary)
                    }
                    Button("Search again", systemImage: "arrow.clockwise", action: search)
                }
            }
            ForEach(releases) { release in
                Button { selected = release } label: { MediaReleaseRow(release: release) }
                    .foregroundStyle(.primary)
                    .disabled(isGrabbing)
            }
        }
        .readableContentWidth()
        .navigationTitle("Releases")
        .navigationBarTitleDisplayMode(.inline)
        .overlay {
            if finished != nil && !isSearching && !failed && !timedOut && releases.isEmpty {
                ContentUnavailableView("No release found", systemImage: "magnifyingglass")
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
        .alert("Download", isPresented: $isExpired) {
            Button("Search again", action: search)
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("These search results are too old. Search again.")
        }
        .task(id: request) {
            if let request {
                await load(request)
            } else if media.kind == .movie || searchesAtOnce {
                search()
            }
        }
    }

    private var seasonSection: some View {
        Section {
            if let seasonCount, seasonCount >= season, season > 0 {
                Picker("Season", selection: $season) {
                    ForEach(1...seasonCount, id: \.self) { number in
                        Text(number, format: .number).tag(number)
                    }
                }
            } else {
                Stepper("Season \(season)", value: $season, in: 1...99)
            }
            TextField("Episode (empty for the whole season)", text: $episode)
                .keyboardType(.numberPad)
            // Also while searching: a new search stops the previous one.
            Button("Search", systemImage: "magnifyingglass", action: search)
        }
    }

    private func search() {
        let isShow = media.kind == .show
        request = SearchRequest(season: isShow ? season : nil, episode: isShow ? Int(episode) : nil)
    }

    private func load(_ current: SearchRequest) async {
        // The task runs again when the screen comes back: keep the results.
        guard current != finished else { return }
        releases = []
        failed = false
        timedOut = false
        var body: JSONBody = [:]
        if let season = current.season { body["season"] = .int(season) }
        if let episode = current.episode { body["episode"] = .int(episode) }
        let found = await session.run { api in
            guard let results = try await poll(api, body) else {
                timedOut = true
                return
            }
            // Approved first, then the most seeded.
            releases = results.sorted {
                $0.approved == $1.approved ? ($0.seeders ?? -1) > ($1.seeders ?? -1) : $0.approved
            }
        }
        // Cancelled (screen left, or a newer search): not finished.
        guard !Task.isCancelled else { return }
        failed = !found
        finished = current
    }

    /// Sends the same search until the server has the releases. Nil after the
    /// time limit. Throws when the task is cancelled (screen closed, new search).
    private func poll(_ api: APIClient, _ body: JSONBody) async throws -> [MediaRelease]? {
        let deadline = ContinuousClock.now + Self.searchLimit
        while ContinuousClock.now < deadline {
            let answer: ReleaseSearchAnswer = try await api.post("watchlist/\(media.id)/releases/search", body)
            if case .found(let results) = answer { return results }
            try await Task.sleep(for: Self.pollDelay)
        }
        return nil
    }

    private func grab(_ release: MediaRelease) {
        let body = ReleaseGrab(
            guid: release.guid,
            indexerId: release.indexerId,
            season: finished?.season,
            episode: finished?.episode,
            release: ReleaseGrab.Info(
                title: release.title,
                quality: release.quality,
                languages: release.languages,
                size: release.size,
                indexer: release.indexer))
        isGrabbing = true
        Task {
            var sent = false
            await session.run { api in
                do {
                    let _: MediaDownload = try await api.post("watchlist/\(media.id)/releases/grab", encoding: body)
                    sent = true
                } catch APIError.server(409, _, _) {
                    isExpired = true
                }
            }
            isGrabbing = false
            if sent {
                grabbedMessage = String(localized: "Sent. The download will start soon.")
                await onGrabbed()
            }
        }
    }
}

private struct MediaReleaseRow: View {
    let release: MediaRelease

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(release.title)
                .font(.subheadline)
                .lineLimit(3)
            let facts = torrentFacts(quality: release.quality, languages: release.languages, size: release.size)
            if !facts.isEmpty {
                Text(facts)
                    .font(.caption)
            }
            HStack(spacing: 12) {
                if let seeders = release.seeders {
                    Label { Text(seeders, format: .number) } icon: { Image(systemName: "arrow.up.circle") }
                }
                if let date = release.publishDate {
                    Text(date, format: .relative(presentation: .named))
                }
                if let indexer = release.indexer {
                    Text(indexer).lineLimit(1)
                }
            }
            .font(.caption)
            .foregroundStyle(.secondary)
            if !release.approved, let rejections = release.rejections, !rejections.isEmpty {
                Text(rejections.joined(separator: " · "))
                    .font(.caption2)
                    .foregroundStyle(.orange)
            }
        }
        .padding(.vertical, 2)
    }
}
