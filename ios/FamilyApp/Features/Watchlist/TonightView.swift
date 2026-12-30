import SwiftUI

/// GET tonight, as the screen knows it.
enum TonightState {
    case loading
    case loaded(Tonight)
    /// An older server without this page.
    case unsupported
    case failed(String)
}

/// What to watch tonight: go on watching, the next episodes, what is ready,
/// and the "For you" suggestions.
struct TonightView: View {
    let state: TonightState
    @Binding var items: [Media]
    let suggestions: [Suggestion]
    let onOpen: (Media) -> Void
    let onShow: (WatchTab) -> Void
    let onAdd: (Suggestion) -> Void
    let onDismiss: (Suggestion) -> Void
    let onReload: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.openURL) private var openURL
    @State private var pick: Media?

    private var tonight: Tonight? {
        if case .loaded(let tonight) = state { return tonight }
        return nil
    }

    private var isEmpty: Bool {
        guard let tonight else { return false }
        return tonight.continue.isEmpty && tonight.nextEpisodes.isEmpty && tonight.ready.isEmpty
    }

    private var canPick: Bool { items.contains { $0.status == .toWatch } }

    var body: some View {
        List {
            downloadsLine

            switch state {
            case .loading, .unsupported:
                Section {
                    ProgressView()
                        .frame(maxWidth: .infinity)
                }
            case .failed(let message):
                Section {
                    Label(message, systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.secondary)
                    Button("Retry") { Task { await onReload() } }
                }
            case .loaded(let tonight):
                if isEmpty {
                    emptySection
                }
                if !tonight.continue.isEmpty {
                    Section("Continue watching") {
                        ForEach(tonight.continue) { continueRow($0) }
                    }
                }
                if !tonight.nextEpisodes.isEmpty {
                    Section("Next episodes") {
                        ForEach(tonight.nextEpisodes) { nextRow($0) }
                    }
                }
                readySection(tonight.ready)
            }

            if !suggestions.isEmpty {
                Section("For you") {
                    SuggestionsRow(suggestions: suggestions, onAdd: onAdd, onDismiss: onDismiss)
                        .listRowBackground(Color.clear)
                        .listRowInsets(EdgeInsets())
                }
            }
        }
        .readableContentWidth()
        .refreshable { await onReload() }
        .alert(
            "Tonight's pick",
            isPresented: Binding(get: { pick != nil }, set: { if !$0 { pick = nil } }),
            presenting: pick
        ) { media in
            Button("Let's watch it") { watch(media) }
            Button("Pick again", action: pickRandom)
            Button("Cancel", role: .cancel) {}
        } message: { media in
            Text(media.title)
        }
    }

    /// One line when something is downloading or stuck.
    @ViewBuilder
    private var downloadsLine: some View {
        let stuck = items.count { $0.library?.state == .downloadIssue }
        let running = items.count { $0.library?.state == .downloading }
        if stuck > 0 || running > 0 {
            Section {
                Button {
                    onShow(.downloads)
                } label: {
                    HStack {
                        if stuck > 0 {
                            Label("A download has a problem", systemImage: "exclamationmark.triangle.fill")
                                .foregroundStyle(.orange)
                        } else {
                            Label("Downloads in progress: \(running)", systemImage: "arrow.down.circle.fill")
                                .foregroundStyle(.blue)
                        }
                        Spacer()
                        Image(systemName: "chevron.forward")
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(.tertiary)
                    }
                }
                .accessibilityIdentifier("tonight.downloads")
            }
        }
    }

    private var emptySection: some View {
        Section {
            ContentUnavailableView {
                Label("Nothing for tonight yet", systemImage: "popcorn")
            } description: {
                if items.isEmpty {
                    Text("Add a film or a show to your library.")
                } else {
                    Text("Nothing is downloaded and ready. Your list is in the library.")
                }
            } actions: {
                Button("Open the library") { onShow(.library) }
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("tonight.openLibrary")
            }
            // Its own row: the empty view's actions are too narrow for it.
            if canPick { pickButton }
        }
    }

    private func continueRow(_ next: WatchNext) -> some View {
        HStack(alignment: .top, spacing: 12) {
            PosterView(url: next.media.posterUrl, kind: next.media.kind)
            VStack(alignment: .leading, spacing: 4) {
                Button {
                    onOpen(current(next.media))
                } label: {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(next.media.title).font(.headline)
                        if let season = next.season, let episode = next.episode {
                            Text(episodeLabel(season, episode, name: next.episodeName))
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                if let progress = next.progress {
                    ProgressView(value: min(max(progress, 0), 1))
                }
                Button { play(next) } label: {
                    // Not a Label: in a list its icon takes the tint, the button's own colour.
                    HStack(spacing: 6) {
                        Image(systemName: "play.fill")
                        Text("Watch")
                    }
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
                .accessibilityIdentifier("tonight.watch")
            }
        }
        .padding(.vertical, 2)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("tonight.continue")
    }

    private func nextRow(_ media: Media) -> some View {
        Button {
            onOpen(current(media))
        } label: {
            HStack(spacing: 12) {
                PosterView(url: media.posterUrl, kind: media.kind)
                VStack(alignment: .leading, spacing: 2) {
                    Text(media.title).font(.headline)
                    if let next = media.nextEpisode {
                        Text(episodeLabel(next.season, next.episode, name: next.name))
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                        if let day = CalendarDay(next.date) {
                            Text(day.relativeText)
                                .font(.subheadline.weight(.semibold))
                                .foregroundStyle(.tint)
                        }
                    }
                }
                Spacer(minLength: 0)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder
    private func readySection(_ ready: [Media]) -> some View {
        if !ready.isEmpty {
            Section("Ready to watch") {
                ScrollView(.horizontal, showsIndicators: false) {
                    LazyHStack(alignment: .top, spacing: 12) {
                        ForEach(ready) { readyCard($0) }
                    }
                    .padding(.horizontal, 16)
                    .padding(.vertical, 8)
                }
                .listRowInsets(EdgeInsets())
                if canPick { pickButton }
            }
        } else if canPick && !isEmpty {
            Section { pickButton }
        }
    }

    private func readyCard(_ media: Media) -> some View {
        Button {
            onOpen(current(media))
        } label: {
            VStack(alignment: .leading, spacing: 6) {
                PosterImage(url: media.posterUrl, kind: media.kind)
                    .frame(width: 110, height: 165)
                    .clipShape(RoundedRectangle(cornerRadius: 10))
                Text(media.title)
                    .font(.subheadline.weight(.semibold))
                    .lineLimit(2)
                    .multilineTextAlignment(.leading)
            }
            .frame(width: 110, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("tonight.ready")
    }

    private var pickButton: some View {
        Button("Choose a film for us", systemImage: "dice", action: pickRandom)
            .buttonStyle(.borderless)
            .accessibilityIdentifier("watchlist.pick")
    }

    /// The library has the newest copy of a title.
    private func current(_ media: Media) -> Media {
        items.first { $0.id == media.id } ?? media
    }

    /// Opens Jellyfin, else (no address) the title page.
    private func play(_ next: WatchNext) {
        if let url = session.me?.integrations.jellyfinURL(itemId: next.jellyfinItemId) {
            openURL(url)
        } else {
            onOpen(current(next.media))
        }
    }

    /// Picks a random title to watch, a film when there is one. Titles that
    /// everyone wants come first.
    private func pickRandom() {
        let toWatch = items.filter { $0.status == .toWatch }
        let films = toWatch.filter { $0.kind == .movie }
        let candidates = films.isEmpty ? toWatch : films
        let memberCount = max(session.me?.members.count ?? 1, 1)
        let everyoneWants = candidates.filter { $0.interestedUserIds.count >= memberCount }
        pick = (everyoneWants.isEmpty ? candidates : everyoneWants).randomElement()
    }

    private func watch(_ media: Media) {
        Task {
            await session.run { api in
                let updated: Media = try await api.patch(
                    "watchlist/\(media.id)", ["status": .string(MediaStatus.watching.rawValue)])
                if let index = items.firstIndex(where: { $0.id == updated.id }) {
                    items[index] = updated
                }
            }
            await onReload()
        }
    }
}
