import SwiftUI

/// The details page of a watchlist title: TMDB data (synopsis, rating, cast,
/// trailer) on top of our own data (status, who wants it, note, downloads).
struct MediaDetailView: View {
    /// Called after a change, so the watchlist reloads.
    let onChange: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.openURL) private var openURL
    @Environment(\.dismiss) private var dismiss
    @State private var media: Media
    @State private var state = DetailsState.loading
    @State private var showingEditor = false
    @State private var showingMatch = false
    @State private var downloadMessage: String?
    @State private var isSearchingAgain = false
    @State private var record = RecordState.loading
    /// Nil on an older server, or when the household has no Jellyfin.
    @State private var link: TitleLink?
    @State private var hasLoadedLink = false
    /// The link to fix, while the fix screen is open.
    @State private var fixing: TitleLink?
    /// Shows only.
    @State private var episodes = EpisodesModel()
    /// The missing episode to find a download for.
    @State private var finding: Episode?
    /// The remove sheet (admin, title in Radarr/Sonarr), else the simple question.
    @State private var showingRemove = false
    @State private var confirmingRemove = false
    /// What the remove sheet did, applied once it is closed.
    @State private var removal: Removal?
    /// Says what was deleted, once the sheet is closed and the title stays.
    @State private var deletedMessage: String?

    init(media: Media, onChange: @escaping () async -> Void) {
        _media = State(initialValue: media)
        self.onChange = onChange
    }

    private enum DetailsState {
        case loading
        case loaded(MediaDetails)
        /// The title has no TMDB id yet.
        case notMatched
        /// The server has no TMDB key.
        case notConfigured
        case failed(String)
    }

    private enum Removal {
        case fromList
        /// The files (of one season, or all) are gone, the title stays.
        case filesOnly(Media, season: Int?)
    }

    /// The files and past downloads of the title.
    private enum RecordState {
        case loading
        case loaded(MediaDownloadRecord)
        /// An older server: these sections are hidden.
        case unsupported
        case failed(String)
    }

    private var integrations: Integrations? { session.me?.integrations }

    var body: some View {
        List {
            linkNotice

            switch state {
            case .loading:
                Section {
                    HStack {
                        Spacer()
                        ProgressView()
                        Spacer()
                    }
                }
            case .loaded(let details):
                header(details)
                nextEpisodeSection
                aboutSection(details)
                if !details.cast.isEmpty {
                    castSection(details.cast)
                }
                linksSection(details)
            case .notMatched:
                notMatchedSection
            case .notConfigured:
                notConfiguredSection
            case .failed(let message):
                Section {
                    Label(message, systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.secondary)
                    Button("Retry") { Task { await loadDetails() } }
                }
            }

            if !hasDetails {
                nextEpisodeSection
            }
            if media.kind == .show {
                EpisodesSection(media: media, model: episodes, onFind: canFindDownload ? { finding = $0 } : nil)
            }

            ourListSection
            librarySection
            recordSections

            matchSection
            removeSection
        }
        .readableContentWidth()
        .navigationTitle(media.title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            Button("Edit") { showingEditor = true }
                .accessibilityIdentifier("details.edit")
        }
        .sheet(isPresented: $showingEditor) {
            MediaEditor(target: .edit(media)) { await reloadMedia() }
        }
        .sheet(isPresented: $showingMatch) {
            MatchSearchSheet(kind: media.kind, initialQuery: media.title, canPick: { $0.tmdb != nil }, onPick: match)
        }
        .sheet(isPresented: $showingRemove, onDismiss: applyRemoval) {
            RemoveTitleView(media: media) { kept, season in
                removal = kept.map { .filesOnly($0, season: season) } ?? .fromList
                showingRemove = false
            }
        }
        .alert(
            deletedMessage ?? "",
            isPresented: Binding(get: { deletedMessage != nil }, set: { if !$0 { deletedMessage = nil } })
        ) {
            Button("OK", role: .cancel) {}
        }
        .navigationDestination(isPresented: Binding(get: { finding != nil }, set: { if !$0 { finding = nil } })) {
            if let finding {
                TitleReleasesView(media: media, seasonCount: seasonCount, season: finding.season, episode: finding.episode) {
                    await loadRecord()
                    await refreshLibrary()
                    await loadEpisodes()
                }
            }
        }
        .navigationDestination(item: $fixing) { link in
            FixLinkView(link: link) { fixed in
                // The wrong title may be merged into the right one: show that one.
                await reloadMedia(id: fixed.mediaId)
                await loadDetails()
                await loadLink()
                await loadRecord()
                await loadEpisodes()
            }
        }
        .alert(
            "Download",
            isPresented: Binding(get: { downloadMessage != nil }, set: { if !$0 { downloadMessage = nil } }),
            actions: { Button("OK", role: .cancel) {} },
            message: { Text(downloadMessage ?? "") }
        )
        .refreshable {
            await reloadMedia()
            await refreshLibrary()
            await loadRecord()
            await loadDetails()
            await loadLink()
            await loadEpisodes()
        }
        .task {
            // The library state is refreshed live on open, so the download
            // progress is fresh without waiting for the background sync.
            async let library: Void = refreshLibrary()
            async let downloads: Void = loadRecord()
            async let jellyfinLink: Void = loadLink()
            async let showEpisodes: Void = loadEpisodes()
            await loadDetails()
            await library
            await downloads
            await jellyfinLink
            await showEpisodes
        }
    }

    // MARK: Removal

    private var removeSection: some View {
        Section {
            Button("Remove…", systemImage: "trash", role: .destructive) {
                if session.me?.user.isAdmin == true && media.library?.tool != nil {
                    showingRemove = true
                } else {
                    confirmingRemove = true
                }
            }
            .accessibilityIdentifier("remove-title")
            .confirmationDialog("Remove “\(media.title)”", isPresented: $confirmingRemove, titleVisibility: .visible) {
                Button("Remove from our list", role: .destructive, action: removeFromList)
                    .accessibilityIdentifier("remove-confirm")
            } message: {
                Text("Its status and notes are lost.")
            }
        }
    }

    private func removeFromList() {
        Task {
            let removed = await session.run { api in try await api.delete("watchlist/\(media.id)") }
            guard removed else { return }
            await onChange()
            dismiss()
        }
    }

    private func applyRemoval() {
        guard let removal else { return }
        self.removal = nil
        Task {
            switch removal {
            case .fromList:
                await onChange()
                dismiss()
            case .filesOnly(let updated, let season):
                media = updated
                deletedMessage = switch season {
                case nil: String(localized: "Files deleted")
                case 0: String(localized: "Specials deleted")
                case let number?: String(localized: "Season \(number) deleted")
                }
                await onChange()
                await loadRecord()
                await loadEpisodes()
                await loadLink()
            }
        }
    }

    // MARK: Episodes

    @ViewBuilder
    private var nextEpisodeSection: some View {
        if media.kind == .show {
            NextEpisodeSection(media: media, next: episodes.next)
        }
    }

    private var canFindDownload: Bool { hasLibraryTool || (integrations?.prowlarr ?? false) }

    private func loadEpisodes() async {
        guard media.kind == .show else { return }
        await episodes.load(mediaId: media.id, session: session)
    }

    // MARK: Jellyfin link

    /// The link of a title that is in Jellyfin: only then it can be fixed there.
    private var fixableLink: TitleLink? {
        guard let link, link.jellyfinItemId != nil, link.status != .notInJellyfin else { return nil }
        return link
    }

    /// Near the top, when Jellyfin is wrong.
    @ViewBuilder
    private var linkNotice: some View {
        if let link = fixableLink, link.isWrong {
            Section {
                Label {
                    linkProblemText(link)
                } icon: {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .foregroundStyle(.orange)
                }
                .accessibilityIdentifier("link.notice")
                Button("Fix the link", systemImage: "link") { fixing = link }
                    .accessibilityIdentifier("link.noticeFix")
            }
        }
    }

    /// One entry to correct a wrong title: the Jellyfin fix when the title is
    /// there, else the change of the app's own match.
    @ViewBuilder
    private var matchSection: some View {
        if let link = fixableLink {
            Section {
                Button(media.kind == .movie
                       ? LocalizedStringKey("Wrong film? Fix the link")
                       : LocalizedStringKey("Wrong show? Fix the link"),
                       systemImage: "link") { fixing = link }
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .accessibilityIdentifier("details.fixLink")
            }
        } else if hasDetails && hasLoadedLink {
            Section {
                Button("Change match", systemImage: "arrow.triangle.2.circlepath") { showingMatch = true }
                    .accessibilityIdentifier("details.changeMatch")
            }
        }
    }

    private func linkProblemText(_ link: TitleLink) -> Text {
        let isMovie = media.kind == .movie
        if link.status == .different, let name = link.jellyfin?.displayName {
            return isMovie ? Text("Jellyfin shows another film: \(name)") : Text("Jellyfin shows another show: \(name)")
        }
        return isMovie ? Text("Jellyfin does not recognise this film.") : Text("Jellyfin does not recognise this show.")
    }

    /// An older server answers 404: the feature stays hidden. Other failures
    /// are silent too and keep what we show.
    private func loadLink() async {
        guard let api = session.api else { return }
        do {
            link = try await api.get("watchlist/\(media.id)/link")
        } catch is CancellationError {
            return
        } catch APIError.server(404, _, _) {
            link = nil
        } catch APIError.unauthorized {
            // Let the session log out, as for any other call.
            await session.run { _ in throw APIError.unauthorized }
        } catch {
            // Keep what we have.
        }
        hasLoadedLink = true
    }

    // MARK: TMDB sections

    private func header(_ details: MediaDetails) -> some View {
        Section {
            if let backdrop = details.backdropUrl, let url = URL(string: backdrop) {
                AsyncImage(url: url) { image in
                    image.resizable().scaledToFill()
                } placeholder: {
                    Color.secondary.opacity(0.15)
                }
                .frame(height: 180)
                .clipped()
                .listRowInsets(EdgeInsets())
            }
            HStack(alignment: .top, spacing: 14) {
                LargePoster(url: details.posterUrl ?? media.posterUrl, kind: media.kind)
                VStack(alignment: .leading, spacing: 6) {
                    Text(details.title)
                        .font(.title3.bold())
                    if details.originalTitle != details.title && !details.originalTitle.isEmpty {
                        Text(details.originalTitle)
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                    Text(factsLine(details))
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                    if !details.genres.isEmpty {
                        Text(details.genres.formatted(.list(type: .and, width: .narrow)))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    if details.tmdbVotes > 0 {
                        Label {
                            Text("\(details.tmdbRating.formatted(.number.precision(.fractionLength(1))))/10 · \(details.tmdbVotes.formatted(.number.notation(.compactName))) votes")
                        } icon: {
                            Image(systemName: "star.fill").foregroundStyle(.yellow)
                        }
                        .font(.subheadline)
                        .accessibilityIdentifier("details.rating")
                    }
                }
            }
            .padding(.vertical, 4)
        }
    }

    /// "2016 · Movie · 1 hr, 56 min" or "2022 · TV show · 2 seasons · 19 episodes".
    private func factsLine(_ details: MediaDetails) -> String {
        var parts: [String] = []
        if let year = details.year, year > 0 { parts.append(String(year)) }
        parts.append(String(localized: media.kind.title))
        if let minutes = details.runtimeMinutes, minutes > 0 {
            parts.append(Duration.seconds(minutes * 60).formatted(.units(allowed: [.hours, .minutes], width: .abbreviated)))
        }
        if let seasons = details.seasons, seasons > 0 {
            parts.append(String(localized: "\(seasons) seasons"))
        }
        if let episodes = details.episodes, episodes > 0 {
            parts.append(String(localized: "\(episodes) episodes"))
        }
        return parts.joined(separator: " · ")
    }

    private func aboutSection(_ details: MediaDetails) -> some View {
        Section("Overview") {
            if !details.overview.isEmpty {
                Text(details.overview)
                    .accessibilityIdentifier("details.overview")
            }
            if !details.directors.isEmpty {
                let names = details.directors.formatted(.list(type: .and))
                Text(media.kind == .movie ? "Directed by \(names)" : "Created by \(names)")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
        }
    }

    private func castSection(_ cast: [CastMember]) -> some View {
        Section("Cast") {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(alignment: .top, spacing: 14) {
                    ForEach(Array(cast.enumerated()), id: \.offset) { _, member in
                        CastCard(member: member)
                    }
                }
                .padding(.vertical, 4)
            }
            .listRowInsets(EdgeInsets(top: 8, leading: 16, bottom: 8, trailing: 16))
        }
    }

    private func linksSection(_ details: MediaDetails) -> some View {
        Section {
            if let trailer = details.trailerUrl, let url = URL(string: trailer) {
                Link(destination: url) {
                    Label("Trailer", systemImage: "play.rectangle")
                }
            }
            if let url = URL(string: details.tmdbUrl) {
                Link(destination: url) {
                    Label("Open on TMDB", systemImage: "safari")
                }
            }
        }
    }

    private var notMatchedSection: some View {
        Section {
            Label("No details yet", systemImage: "film")
                .font(.headline)
            Text("This title is not linked to TMDB yet.")
                .foregroundStyle(.secondary)
            Button("Find the details", systemImage: "magnifyingglass") { showingMatch = true }
                .accessibilityIdentifier("details.findDetails")
        }
    }

    @ViewBuilder
    private var notConfiguredSection: some View {
        if session.me?.user.isAdmin == true {
            Section {
                Text("Add a TMDB key in the Admin page of the website to see details.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
        }
    }

    // MARK: Our data

    /// True when the TMDB header already shows the poster and title.
    private var hasDetails: Bool {
        if case .loaded = state { return true }
        return false
    }

    private var ourListSection: some View {
        Section("Our list") {
            if !hasDetails {
                HStack(spacing: 12) {
                    PosterView(url: media.posterUrl, kind: media.kind)
                    VStack(alignment: .leading) {
                        Text(media.title).font(.headline)
                        if let year = media.year, year > 0 {
                            Text(String(year)).foregroundStyle(.secondary)
                        }
                    }
                }
            }
            Picker(selection: Binding(get: { media.status }, set: { update(["status": .string($0.rawValue)]) })) {
                ForEach(MediaStatus.allCases) { status in
                    Text(status.title).tag(status)
                }
            } label: {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Status")
                    if media.watchedFromJellyfin {
                        FromJellyfinMark()
                    }
                }
            }
            interestButton
            InterestLine(userIds: media.interestedUserIds)
            SeenByLine(seen: media.seen)
            if !media.note.isEmpty {
                Text(media.note)
                    .foregroundStyle(.secondary)
            }
            jellyfinRows
        }
    }

    /// What the syncs know about this title: played in Jellyfin, added by a sync.
    @ViewBuilder
    private var jellyfinRows: some View {
        if let playedAt = media.jellyfin?.playedAt {
            Label("Watched in Jellyfin on \(playedAt.formatted(date: .long, time: .omitted))", systemImage: "checkmark.circle")
                .font(.subheadline)
                .foregroundStyle(.green)
                .accessibilityIdentifier("details.jellyfinWatched")
        }
        switch media.source {
        case "jellyfin":
            Label("Added from Jellyfin", systemImage: "square.and.arrow.down")
                .font(.subheadline)
                .foregroundStyle(.secondary)
        case "radarr", "sonarr":
            Label("Added from \(media.kind.libraryToolName)", systemImage: "square.and.arrow.down")
                .font(.subheadline)
                .foregroundStyle(.secondary)
        default:
            EmptyView()
        }
    }

    private var interestButton: some View {
        let interested = media.interestedUserIds.contains(session.me?.user.id ?? "")
        return Button(
            interested ? LocalizedStringKey("Not for me") : LocalizedStringKey("I want to watch it"),
            systemImage: interested ? "heart.slash" : "heart"
        ) {
            update(["interested": .bool(!interested)])
        }
        .tint(.pink)
    }

    // MARK: Library

    /// Radarr for a movie, Sonarr for a show, when the server has it.
    private var hasLibraryTool: Bool { integrations?.library(for: media.kind) ?? false }

    /// Where the title is (Jellyfin, Radarr/Sonarr) and the add and search actions.
    @ViewBuilder
    private var librarySection: some View {
        let showsJellyfin = (integrations?.jellyfin ?? false) || media.jellyfin != nil || media.jellyfinItemId != nil
        let prowlarr = integrations?.prowlarr ?? false
        if showsJellyfin || hasLibraryTool || prowlarr || media.library != nil {
            Section {
                if showsJellyfin {
                    jellyfinRow
                }
                if let itemId = media.jellyfinItemId, let url = integrations?.jellyfinURL(itemId: itemId) {
                    Button("Open in Jellyfin", systemImage: "play.tv") { openURL(url) }
                        .accessibilityIdentifier("details.openJellyfin")
                }
                if hasLibraryTool || media.library?.tool != nil {
                    toolRow
                }
                if hasLibraryTool && canDownload {
                    Button(media.kind == .movie ? LocalizedStringKey("Add to Radarr") : LocalizedStringKey("Add to Sonarr"),
                           systemImage: "plus.circle", action: download)
                }
                if hasLibraryTool && media.library?.state.canSearchAgain == true {
                    Button("Search again", systemImage: "arrow.clockwise", action: searchAgain)
                        .disabled(isSearchingAgain)
                        .accessibilityIdentifier("details.searchAgain")
                }
                releasesLink
            } header: {
                Text("Library")
            } footer: {
                libraryFooter
            }
        }
    }

    /// The release search of this title. An older server only has the free
    /// Prowlarr search.
    @ViewBuilder
    private var releasesLink: some View {
        let prowlarr = integrations?.prowlarr ?? false
        if case .unsupported = record {
            if prowlarr {
                NavigationLink {
                    ReleasesView(kind: media.kind, initialQuery: releaseQuery)
                } label: {
                    Label("Search releases (Prowlarr)", systemImage: "magnifyingglass")
                }
            }
        } else if hasLibraryTool || prowlarr {
            NavigationLink {
                TitleReleasesView(media: media, seasonCount: seasonCount) {
                    await loadRecord()
                    await refreshLibrary()
                }
            } label: {
                Label("Find a download", systemImage: "magnifyingglass")
            }
            .accessibilityIdentifier("details.findDownload")
        }
    }

    /// From TMDB, nil when unknown.
    private var seasonCount: Int? {
        guard case .loaded(let details) = state else { return nil }
        return details.seasons
    }

    @ViewBuilder
    private var recordSections: some View {
        switch record {
        case .loading, .unsupported:
            EmptyView()
        case .loaded(let record):
            MediaRecordSections(kind: media.kind, record: record)
        case .failed(let message):
            Section("Past downloads") {
                Label(message, systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.secondary)
                Button("Retry") { Task { await loadRecord() } }
            }
        }
    }

    /// "Add to Radarr/Sonarr" while the tool does not have the title.
    private var canDownload: Bool {
        guard let library = media.library else { return true }
        return library.tool == nil || library.state == .none
    }

    /// Jellyfin: in it, no longer in it, or not yet.
    @ViewBuilder
    private var jellyfinRow: some View {
        if media.jellyfin?.available == true || media.jellyfinItemId != nil {
            LabeledContent("Jellyfin") {
                JellyfinBadge()
            }
        } else if media.jellyfin != nil {
            LabeledContent("Jellyfin") {
                Label("No longer in Jellyfin", systemImage: "play.slash")
                    .font(.subheadline)
            }
        } else {
            LabeledContent("Jellyfin") {
                Text("Not in Jellyfin yet")
                    .font(.subheadline)
            }
        }
    }

    /// Radarr/Sonarr: the state in words, the download progress, the episodes.
    @ViewBuilder
    private var toolRow: some View {
        let library = media.library
        let tool = media.kind.libraryToolName
        VStack(alignment: .leading, spacing: 6) {
            LabeledContent(tool) {
                toolStateText(library)
                    .font(.subheadline)
                    .multilineTextAlignment(.trailing)
            }
            if let download = library?.download {
                if library?.state == .downloadIssue {
                    if let message = download.message, !message.isEmpty {
                        Text(message)
                            .font(.caption)
                            .foregroundStyle(.orange)
                            .accessibilityIdentifier("details.downloadIssue")
                    }
                } else {
                    ProgressView(value: min(max(download.progress, 0), 1))
                        .tint(.blue)
                    Text(downloadFacts(download))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .accessibilityIdentifier("details.downloadFacts")
                }
            }
            if media.kind == .show, let episodes = library?.episodes, episodes.total > 0 {
                Text("\(episodes.downloaded)/\(episodes.total) episodes")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .accessibilityIdentifier("details.episodes")
            }
        }
        .padding(.vertical, 2)
    }

    /// The tool's state in a few words.
    @ViewBuilder
    private func toolStateText(_ library: MediaLibrary?) -> some View {
        let tool = media.kind.libraryToolName
        let download = library?.download
        if let download, library?.state != .downloadIssue {
            // A show can be in Jellyfin and still download new episodes.
            Text("Downloading \(download.progress.formatted(.percent.precision(.fractionLength(0))))")
                .foregroundStyle(.blue)
                .accessibilityIdentifier("details.downloading")
        } else {
            switch library?.state {
            case .downloadIssue:
                Label("Download problem", systemImage: "exclamationmark.triangle.fill")
                    .foregroundStyle(.orange)
            case .downloaded:
                Text("Downloaded, waiting for Jellyfin")
                    .foregroundStyle(.green)
            case .inJellyfin where library?.tool != nil:
                Text("Downloaded")
                    .foregroundStyle(.green)
            case .wanted:
                Text("Wanted, not downloaded yet")
                    .foregroundStyle(.secondary)
            case .notMonitored:
                Text("Not monitored")
                    .foregroundStyle(.secondary)
            case .unknown:
                EmptyView()
            default:
                Text("Not in \(tool)")
                    .foregroundStyle(.secondary)
            }
        }
    }

    /// "12 min left · Bluray-1080p · 4.2 GB · 3 episodes".
    private func downloadFacts(_ download: LibraryDownload) -> String {
        var parts: [String] = []
        if let timeLeft = download.timeLeft, timeLeft > 0 {
            let left: String = Duration.seconds(max(timeLeft, 60))
                .formatted(.units(allowed: [.hours, .minutes], width: .abbreviated))
            parts.append(String(localized: "\(left) left"))
        }
        if let quality = download.quality, !quality.isEmpty {
            parts.append(quality)
        }
        if download.size > 0 {
            parts.append(download.size.formatted(.byteCount(style: .file)))
        }
        if media.kind == .show && download.items > 1 {
            parts.append(String(localized: "\(download.items) episodes"))
        }
        return parts.joined(separator: " · ")
    }

    /// "Added to Radarr/Sonarr on 2 Dec" and "Checked 3 min ago".
    @ViewBuilder
    private var libraryFooter: some View {
        let requestedAt = media.downloadRequestedAt
        let checkedAt = media.library?.checkedAt
        if requestedAt != nil || checkedAt != nil {
            VStack(alignment: .leading, spacing: 2) {
                if let requestedAt {
                    Text("Added to Radarr/Sonarr on \(requestedAt.formatted(date: .abbreviated, time: .omitted))")
                }
                if let checkedAt {
                    Text("Checked \(Text(checkedAt, style: .relative)) ago")
                        .accessibilityIdentifier("details.libraryCheckedAt")
                }
            }
        }
    }

    private var releaseQuery: String {
        if let year = media.year, year > 0, media.kind == .movie {
            return "\(media.title) \(year)"
        }
        return media.title
    }

    // MARK: Actions

    /// Loads the TMDB details. "Not linked" and "no TMDB key" are normal
    /// states of the page, not errors to show in an alert.
    private func loadDetails() async {
        guard let api = session.api else { return }
        do {
            let details: MediaDetails = try await api.get("watchlist/\(media.id)/details", query: [AppLanguage.queryItem])
            state = .loaded(details)
        } catch is CancellationError {
            return
        } catch APIError.server(_, "not_matched", _) {
            state = .notMatched
        } catch APIError.server(_, "not_configured", _) {
            state = .notConfigured
        } catch APIError.unauthorized {
            // Let the session log out, as for any other call.
            await session.run { _ in throw APIError.unauthorized }
        } catch APIError.server(_, "password_change_required", let message) {
            await session.run { _ in throw APIError.server(status: 403, code: "password_change_required", message: message) }
        } catch {
            state = .failed(error.localizedDescription)
        }
    }

    /// Loads the files and past downloads. An older server answers 404: the
    /// sections stay hidden.
    private func loadRecord() async {
        guard let api = session.api else { return }
        do {
            let loaded: MediaDownloadRecord = try await api.get("watchlist/\(media.id)/downloads")
            record = .loaded(loaded)
        } catch is CancellationError {
            return
        } catch APIError.server(404, _, _) {
            record = .unsupported
        } catch APIError.unauthorized {
            // Let the session log out, as for any other call.
            await session.run { _ in throw APIError.unauthorized }
        } catch {
            // A failed reload keeps what we already show.
            if case .loaded = record { return }
            record = .failed(error.localizedDescription)
        }
    }

    /// `id` is given when this title may have become another one.
    private func reloadMedia(id: String? = nil) async {
        let wanted = id ?? media.id
        await session.run { api in
            let all: [Media] = try await api.get("watchlist")
            if let fresh = all.first(where: { $0.id == wanted }) {
                media = fresh
            }
        }
        await onChange()
    }

    /// Changes the TMDB entry of the title, in the app only.
    private func match(_ ids: ExternalIDs) async -> Bool {
        guard let tmdbId = ids.tmdb else { return false }
        var matched: Media?
        await session.run { api in
            matched = try await api.post("watchlist/\(media.id)/match", ["tmdbId": .int(tmdbId)])
        }
        guard let matched else { return false }
        media = matched
        await onChange()
        await loadDetails()
        await loadLink()
        return true
    }

    private func update(_ body: JSONBody) {
        Task {
            let saved = await session.run { api in
                let updated: Media = try await api.patch("watchlist/\(media.id)", body)
                withAnimation { media = updated }
            }
            if saved { await onChange() }
        }
    }

    private func download() {
        Task {
            await session.run { api in
                let response: DownloadResponse = try await api.post("watchlist/\(media.id)/download")
                media = response.media
                downloadMessage = response.alreadyInLibrary
                    ? String(localized: "This title is already in the library.")
                    : String(localized: "Added, not monitored. Start the download yourself.")
            }
            await onChange()
        }
    }

    /// Reads the title's library state again (live calls to Radarr/Sonarr on
    /// the server). Failures are silent: the stored state is still shown.
    private func refreshLibrary() async {
        guard hasLibraryTool, let api = session.api else { return }
        do {
            let fresh: Media = try await api.post("watchlist/\(media.id)/library/refresh")
            let changed = fresh.library != media.library
            media = fresh
            if changed { await onChange() }
        } catch APIError.unauthorized {
            // Let the session log out, as for any other call.
            await session.run { _ in throw APIError.unauthorized }
        } catch {
            return
        }
    }

    /// Asks Radarr/Sonarr to look for a release now.
    private func searchAgain() {
        let tool = media.kind.libraryToolName
        isSearchingAgain = true
        Task {
            await session.run { api in
                do {
                    let _: SearchAgainResponse = try await api.post("watchlist/\(media.id)/search")
                    downloadMessage = String(localized: "\(tool) is searching for this title now.")
                } catch APIError.server(_, "not_in_library", _) {
                    downloadMessage = String(localized: "This title is not in \(tool).")
                } catch APIError.server(_, "not_configured", _) {
                    downloadMessage = String(localized: "\(tool) is not set up on the server.")
                } catch APIError.server(_, "upstream", _) {
                    downloadMessage = String(localized: "\(tool) did not answer. Try again later.")
                }
            }
            isSearchingAgain = false
        }
    }
}

/// A bigger poster for the details page.
private struct LargePoster: View {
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
                    .font(.largeTitle)
                    .foregroundStyle(.tint)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color.secondary.opacity(0.1))
            }
        }
        .frame(width: 100, height: 150)
        .clipShape(RoundedRectangle(cornerRadius: 8))
    }
}

/// One actor: photo, name and role.
private struct CastCard: View {
    let member: CastMember

    var body: some View {
        VStack(spacing: 4) {
            Group {
                if let photo = member.photoUrl, let url = URL(string: photo) {
                    AsyncImage(url: url) { image in
                        image.resizable().scaledToFill()
                    } placeholder: {
                        Color.secondary.opacity(0.15)
                    }
                } else {
                    Image(systemName: "person.fill")
                        .font(.title)
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                        .background(Color.secondary.opacity(0.1))
                }
            }
            .frame(width: 64, height: 64)
            .clipShape(Circle())
            Text(member.name)
                .font(.caption.bold())
                .lineLimit(2)
                .multilineTextAlignment(.center)
            Text(member.character)
                .font(.caption2)
                .foregroundStyle(.secondary)
                .lineLimit(2)
                .multilineTextAlignment(.center)
        }
        .frame(width: 84)
    }
}

/// Search sheet to pick the right title ("Find the details", "Change match"
/// and the Jellyfin fix screen).
struct MatchSearchSheet: View {
    let kind: MediaKind
    let initialQuery: String
    /// False for a result that lacks the id the caller needs.
    let canPick: (ExternalIDs) -> Bool
    /// The sheet closes when this returns true.
    let onPick: (ExternalIDs) async -> Bool

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var results: [MediaSearchResult] = []
    @State private var isSearching = false
    @State private var hasSearched = false
    @State private var isSaving = false

    var body: some View {
        NavigationStack {
            List {
                Section {
                    HStack {
                        TextField("Search a title", text: $query)
                            .submitLabel(.search)
                            .onSubmit { Task { await search() } }
                        if isSearching {
                            ProgressView()
                        } else {
                            Button("Search", systemImage: "magnifyingglass") { Task { await search() } }
                                .labelStyle(.iconOnly)
                                .disabled(query.trimmingCharacters(in: .whitespaces).isEmpty)
                        }
                    }
                }
                ForEach(results) { result in
                    Button {
                        Task { await choose(result) }
                    } label: {
                        SearchResultRow(result: result)
                    }
                    .disabled(!canPick(result.externalIds) || isSaving)
                }
            }
            .navigationTitle("Pick the right title")
            .navigationBarTitleDisplayMode(.inline)
            .overlay {
                if hasSearched && !isSearching && results.isEmpty {
                    ContentUnavailableView.search(text: query)
                }
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
            .task {
                if query.isEmpty {
                    query = initialQuery
                    await search()
                }
            }
        }
    }

    private func search() async {
        let term = query.trimmingCharacters(in: .whitespaces)
        guard !term.isEmpty else { return }
        isSearching = true
        await session.run { api in
            results = try await api.get("search/media", query: [
                URLQueryItem(name: "kind", value: kind.rawValue),
                URLQueryItem(name: "q", value: term),
                AppLanguage.queryItem,
            ])
        }
        isSearching = false
        hasSearched = true
    }

    private func choose(_ result: MediaSearchResult) async {
        isSaving = true
        let picked = await onPick(result.externalIds)
        isSaving = false
        if picked { dismiss() }
    }
}

/// One search result: poster, title, year, "already in the library".
struct SearchResultRow: View {
    let result: MediaSearchResult

    var body: some View {
        HStack(spacing: 12) {
            PosterView(url: result.posterUrl, kind: result.kind)
            VStack(alignment: .leading) {
                Text(result.title).foregroundStyle(.primary)
                if let year = result.year, year > 0 {
                    Text(String(year)).font(.caption).foregroundStyle(.secondary)
                }
                if result.inLibrary {
                    Text("Already in the library").font(.caption).foregroundStyle(.green)
                }
            }
        }
    }
}
