import SwiftUI

/// The seasons and episodes of a show (GET watchlist/{id}/episodes).
@MainActor
@Observable
final class EpisodesModel {
    enum State {
        case loading
        case loaded(ShowEpisodes)
        /// An older server: the section is hidden.
        case unsupported
        case failed(String)
    }

    private(set) var state = State.loading
    private(set) var isChangingSeason = false
    /// Nil until the user picks one: the server then chooses.
    private var season: Int?

    var next: WatchNext? {
        if case .loaded(let show) = state { return show.next }
        return nil
    }

    func select(season: Int, mediaId: String, session: AppSession) {
        self.season = season
        isChangingSeason = true
        Task {
            await load(mediaId: mediaId, session: session)
            // Another season was picked meanwhile: that load ends the wait.
            if self.season == season { isChangingSeason = false }
        }
    }

    func load(mediaId: String, session: AppSession) async {
        guard let api = session.api else { return }
        let asked = season
        var query = [AppLanguage.queryItem]
        if let season { query.append(URLQueryItem(name: "season", value: String(season))) }
        do {
            let show: ShowEpisodes = try await api.get("watchlist/\(mediaId)/episodes", query: query)
            // A late answer for a season that is no longer the picked one.
            guard asked == season else { return }
            state = .loaded(show)
        } catch is CancellationError {
            return
        } catch APIError.server(404, _, _) {
            state = .unsupported
        } catch APIError.unauthorized {
            // Let the session log out, as for any other call.
            await session.run { _ in throw APIError.unauthorized }
        } catch {
            // A failed reload keeps what we already show.
            if case .loaded = state {
                session.errorMessage = error.localizedDescription
            } else {
                state = .failed(error.localizedDescription)
            }
        }
    }
}

/// "Next episode" and the "Watch S2 E4" button of a show.
struct NextEpisodeSection: View {
    let media: Media
    let next: WatchNext?

    @Environment(AppSession.self) private var session
    @Environment(\.openURL) private var openURL

    var body: some View {
        let url = next.flatMap { session.me?.integrations.jellyfinURL(itemId: $0.jellyfinItemId) }
        if media.nextEpisode != nil || media.showStatus != nil || url != nil {
            Section {
                if let next, let url, let season = next.season, let episode = next.episode {
                    Button {
                        openURL(url)
                    } label: {
                        // Not a Label: in a list its icon takes the tint.
                        HStack(spacing: 8) {
                            Image(systemName: "play.fill")
                            Text("Watch \(episodeCode(season, episode))")
                        }
                        .font(.headline)
                        .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.borderedProminent)
                    .accessibilityIdentifier("details.watchNext")
                }
                if let coming = media.nextEpisode, let day = CalendarDay(coming.date) {
                    LabeledContent("Next episode") {
                        VStack(alignment: .trailing, spacing: 2) {
                            Text(day.relativeText)
                            Text(episodeLabel(coming.season, coming.episode, name: coming.name))
                                .font(.caption)
                                .multilineTextAlignment(.trailing)
                        }
                    }
                } else if let status = media.showStatus {
                    LabeledContent("Next episode") {
                        Text(status == "ended" ? "Finished" : "No date yet")
                    }
                }
            }
        }
    }
}

/// The season picker and its episodes. A ready episode opens in Jellyfin, a
/// missing one opens the download search.
struct EpisodesSection: View {
    let media: Media
    let model: EpisodesModel
    /// Nil when the server cannot search downloads.
    let onFind: ((Episode) -> Void)?

    @Environment(AppSession.self) private var session
    @Environment(\.openURL) private var openURL

    var body: some View {
        switch model.state {
        case .unsupported:
            EmptyView()
        case .loading:
            Section("Episodes") {
                ProgressView()
                    .frame(maxWidth: .infinity)
            }
        case .failed(let message):
            Section("Episodes") {
                Label(message, systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.secondary)
                Button("Retry") { Task { await model.load(mediaId: media.id, session: session) } }
            }
        case .loaded(let show):
            if !show.seasons.isEmpty {
                Section("Episodes") {
                    seasonPicker(show)
                    if model.isChangingSeason {
                        ProgressView()
                            .frame(maxWidth: .infinity)
                    } else {
                        ForEach(show.episodes) { row($0) }
                    }
                }
            }
        }
    }

    private func seasonPicker(_ show: ShowEpisodes) -> some View {
        Picker(selection: Binding(
            get: { show.season },
            set: { model.select(season: $0, mediaId: media.id, session: session) }
        )) {
            ForEach(show.seasons) { summary in
                Group {
                    if summary.season == 0 {
                        Text("Specials")
                    } else {
                        Text("Season \(summary.season)")
                    }
                }
                .tag(summary.season)
            }
        } label: {
            VStack(alignment: .leading, spacing: 2) {
                Text("Season")
                if let summary = show.seasons.first(where: { $0.season == show.season }) {
                    Text("\(summary.ready) ready · \(summary.out) out")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .accessibilityIdentifier("episodes.counts")
                }
            }
        }
        .accessibilityIdentifier("episodes.season")
    }

    @ViewBuilder
    private func row(_ episode: Episode) -> some View {
        let url = episode.jellyfinItemId.flatMap { session.me?.integrations.jellyfinURL(itemId: $0) }
        let action: (() -> Void)? = if episode.state == .ready, let url {
            { openURL(url) }
        } else if episode.state == .missing, episode.season > 0, let onFind { // no search for specials
            { onFind(episode) }
        } else {
            nil
        }
        Group {
            if let action {
                Button(action: action) { EpisodeRow(episode: episode) }
                    .foregroundStyle(.primary)
            } else {
                EpisodeRow(episode: episode)
            }
        }
        .accessibilityIdentifier("episodes.row.\(episode.season).\(episode.episode)")
    }
}

private struct EpisodeRow: View {
    let episode: Episode

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text(episode.episode, format: .number)
                .font(.subheadline.monospacedDigit())
                .foregroundStyle(.secondary)
            VStack(alignment: .leading, spacing: 2) {
                if let name = episode.name, !name.isEmpty {
                    Text(name)
                } else {
                    Text("Episode \(episode.episode)")
                }
                if let date = episode.airDate.flatMap(CalendarDay.init) {
                    Text(date.date.formatted(date: .abbreviated, time: .omitted))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                stateLabel
                    .font(.caption.weight(.semibold))
            }
            Spacer(minLength: 0)
            if episode.watched == true {
                Image(systemName: "eye.fill")
                    .foregroundStyle(.secondary)
                    .accessibilityLabel("Watched")
            }
        }
        .contentShape(Rectangle())
    }

    @ViewBuilder
    private var stateLabel: some View {
        switch episode.state {
        case .ready:
            Label("Ready", systemImage: "play.circle.fill")
                .foregroundStyle(.green)
        case .downloading:
            let percent = (episode.progress ?? 0).formatted(.percent.precision(.fractionLength(0)))
            Label("Downloading \(percent)", systemImage: "arrow.down.circle.fill")
                .foregroundStyle(.blue)
        case .missing:
            Label("Not downloaded", systemImage: "circle.dashed")
                .foregroundStyle(.orange)
        case .notOut:
            Label("Not out yet", systemImage: "calendar")
                .foregroundStyle(.secondary)
        case .unknown:
            EmptyView()
        }
    }
}
