import SwiftUI

/// Makes Jellyfin say the same as Radarr (movies) or Sonarr (shows). Only the
/// info in Jellyfin changes, never a video file.
struct FixLinkView: View {
    /// Called with the new link after Jellyfin was changed, so the caller reloads.
    let onFixed: (TitleLink) async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.openURL) private var openURL
    @State private var link: TitleLink
    /// The change to send. A new value starts it.
    @State private var request: FixRequest?
    @State private var failure: String?
    @State private var hasChanged = false
    @State private var showingSearch = false

    init(link: TitleLink, onFixed: @escaping (TitleLink) async -> Void = { _ in }) {
        _link = State(initialValue: link)
        self.onFixed = onFixed
    }

    private struct FixRequest: Equatable {
        /// The title the user chose. Nil to use the reference.
        var externalIds: ExternalIDs?
        /// Makes the same choice a new request.
        let id = UUID()
    }

    /// Jellyfin can be slow: the server answers "still working" until it is
    /// done, up to this limit.
    private static let fixLimit = Duration.seconds(3 * 60)
    private static let pollDelay = Duration.seconds(2)

    private var isWorking: Bool { request != nil }
    private var isMovie: Bool { link.kind == .movie }
    /// Radarr or Sonarr (product names, not translated).
    private var tool: String { link.kind.libraryToolName }

    /// Jellyfin or the app differs from the reference.
    private var canUseReference: Bool {
        guard let reference = link.reference else { return false }
        if link.status != .same { return true }
        return link.app.map { !$0.isSameTitle(as: reference) } ?? false
    }

    var body: some View {
        List {
            resultSection
            if let fileName = link.fileName {
                Section("File on the disk") {
                    TorrentName(name: fileName)
                }
            }
            referenceSection
            jellyfinSection
            appSection
            actionSection
        }
        .readableContentWidth()
        .navigationTitle("Fix the link")
        .navigationBarTitleDisplayMode(.inline)
        .sheet(isPresented: $showingSearch) {
            MatchSearchSheet(
                kind: link.kind,
                initialQuery: link.reference?.title ?? link.app?.title ?? link.jellyfin?.title ?? "",
                canPick: { $0.tmdb != nil || $0.tvdb != nil }
            ) { ids in
                start(ExternalIDs(tmdb: ids.tmdb, tvdb: ids.tvdb))
                return true
            }
        }
        // Cancelled when the screen closes.
        .task(id: request) {
            if let request {
                await fix(request)
            }
        }
    }

    @ViewBuilder
    private var resultSection: some View {
        if isWorking {
            Section {
                HStack(spacing: 12) {
                    ProgressView()
                    Text("Jellyfin is updating…")
                        .foregroundStyle(.secondary)
                }
            }
        } else if let failure {
            Section {
                Label(failure, systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.red)
                    .accessibilityIdentifier("link.failure")
            }
        } else if hasChanged {
            Section {
                if link.status == .same {
                    Label("Link fixed", systemImage: "checkmark.circle.fill")
                        .font(.headline)
                        .foregroundStyle(.green)
                        .accessibilityIdentifier("link.fixed")
                }
                if link.status == .different, let reference = link.reference {
                    Text("\(tool) still says \(reference.displayName). Correct it in \(tool).")
                        .accessibilityIdentifier("link.stillDifferent")
                }
                Text("Jellyfin is loading the new poster and text. This can take a minute.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                if let itemId = link.jellyfinItemId, let url = session.me?.integrations.jellyfinURL(itemId: itemId) {
                    Button("Open in Jellyfin", systemImage: "play.tv") { openURL(url) }
                }
            }
        }
    }

    private var referenceSection: some View {
        Section("\(tool) says") {
            if let reference = link.reference {
                LinkTitleRow(title: reference, kind: link.kind, badge: .reference)
            } else {
                Text("\(tool) does not have this title.")
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var jellyfinSection: some View {
        Section("Jellyfin says") {
            if let jellyfin = link.jellyfin {
                LinkTitleRow(title: jellyfin, kind: link.kind, badge: jellyfinBadge)
            } else {
                Text("Not recognised")
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var appSection: some View {
        Section("The app says") {
            if let app = link.app {
                let badge: LinkBadge? = link.reference.map { app.isSameTitle(as: $0) ? .same : .different }
                LinkTitleRow(title: app, kind: link.kind, badge: badge)
            } else {
                Text("Not on the watchlist")
                    .foregroundStyle(.secondary)
            }
        }
    }

    private var jellyfinBadge: LinkBadge? {
        switch link.status {
        case .same: .same
        case .different: .different
        case .unrecognized: .unrecognized
        case .noReference, .notInJellyfin, .unknown: nil
        }
    }

    private var actionSection: some View {
        Section {
            if canUseReference {
                Button {
                    start(nil)
                } label: {
                    Text(isMovie ? "Give Jellyfin the \(tool) film" : "Give Jellyfin the \(tool) show")
                        .fontWeight(.semibold)
                        .frame(maxWidth: .infinity)
                }
                .accessibilityIdentifier("link.useReference")
            }
            Button {
                showingSearch = true
            } label: {
                Group {
                    if link.reference != nil {
                        Text("\(tool) is wrong too")
                    } else {
                        Text(isMovie ? "Choose the right film" : "Choose the right show")
                    }
                }
                .frame(maxWidth: .infinity)
            }
            .accessibilityIdentifier("link.chooseOther")
        } footer: {
            Text("Your video files are not changed.")
        }
        .disabled(isWorking || link.jellyfinItemId == nil)
    }

    private func start(_ externalIds: ExternalIDs?) {
        failure = nil
        hasChanged = false
        request = FixRequest(externalIds: externalIds)
    }

    private func fix(_ current: FixRequest) async {
        guard let api = session.api, let itemId = link.jellyfinItemId else { return }
        var body: JSONBody = [:]
        if let ids = current.externalIds { body["externalIds"] = ids.jsonValue }
        do {
            if let fixed = try await poll(api, itemId: itemId, body: body) {
                withAnimation {
                    link = fixed
                    hasChanged = true
                }
                // Not tied to this task: leaving the screen must not stop the reload.
                Task { await onFixed(fixed) }
            } else {
                failure = String(localized: "Jellyfin takes too long. Try again later.")
            }
        } catch is CancellationError {
            return
        } catch APIError.unauthorized {
            // Let the session log out, as for any other call.
            await session.run { _ in throw APIError.unauthorized }
        } catch APIError.server(_, "no_reference", _) {
            failure = String(localized: "\(tool) does not have this title.")
        } catch APIError.server(_, "not_kept", _) {
            failure = String(localized: "Jellyfin kept the old title. An old info file (NFO) or the folder name forces it.")
        } catch APIError.server(_, "already_listed", _) {
            failure = String(localized: "This title is already on your list. Remove one of the two entries first.")
        } catch APIError.server(502, _, let message) {
            failure = String(localized: "Jellyfin refused the change: \(message)")
        } catch {
            failure = error.localizedDescription
        }
        request = nil
    }

    /// Sends the same request until Jellyfin is done. Nil after the time limit.
    /// Throws when the task is cancelled.
    private func poll(_ api: APIClient, itemId: String, body: JSONBody) async throws -> TitleLink? {
        let deadline = ContinuousClock.now + Self.fixLimit
        while ContinuousClock.now < deadline {
            let answer: LinkFixAnswer = try await api.post("links/\(itemId)/fix", body)
            if case .done(let link) = answer { return link }
            try await Task.sleep(for: Self.pollDelay)
        }
        return nil
    }
}

/// How a source compares with the reference.
private enum LinkBadge {
    case reference, same, different, unrecognized

    var text: LocalizedStringKey {
        switch self {
        case .reference: "Reference"
        case .same: "Same"
        case .different: "Different"
        case .unrecognized: "Not recognised"
        }
    }

    var color: Color {
        switch self {
        case .reference: .blue
        case .same: .green
        case .different: .red
        case .unrecognized: .orange
        }
    }
}

/// Poster, title, year and badge of what one source says.
private struct LinkTitleRow: View {
    let title: LinkTitle
    let kind: MediaKind
    let badge: LinkBadge?

    var body: some View {
        HStack(spacing: 12) {
            PosterView(url: title.posterUrl, kind: kind)
            VStack(alignment: .leading, spacing: 2) {
                Text(title.title).font(.headline)
                if let year = title.year, year > 0 {
                    Text(String(year))
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            }
            Spacer()
            if let badge {
                Text(badge.text)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(badge.color)
            }
        }
        .accessibilityElement(children: .combine)
    }
}
