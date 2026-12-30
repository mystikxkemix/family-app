import SwiftUI

/// Every torrent of the household. The ones not linked to a title come first,
/// to link them by hand.
struct DownloadsView: View {
    @Environment(AppSession.self) private var session
    @State private var state = LoadState.loading
    /// The download to link, while the title picker is open.
    @State private var linking: MediaDownload?

    private enum LoadState {
        case loading
        case loaded([MediaDownload])
        /// An older server without this list.
        case unsupported
        case failed(String)
    }

    private var downloads: [MediaDownload] {
        if case .loaded(let downloads) = state { return downloads }
        return []
    }

    var body: some View {
        List {
            let unlinked = downloads.filter { $0.mediaId == nil }
            let linked = downloads.filter { $0.mediaId != nil }
            if !unlinked.isEmpty {
                Section("Which title is it?") {
                    ForEach(unlinked) { download in
                        VStack(alignment: .leading, spacing: 8) {
                            DownloadSummary(download: download)
                            Button("Choose the title", systemImage: "link") { linking = download }
                                .buttonStyle(.bordered)
                        }
                    }
                }
            }
            if !linked.isEmpty {
                Section {
                    ForEach(linked) { download in
                        linkedRow(download)
                    }
                }
            }
        }
        .readableContentWidth()
        .navigationTitle("Downloads")
        .navigationBarTitleDisplayMode(.inline)
        .overlay { stateOverlay }
        .toolbar {
            WideRefreshButton { await load() }
        }
        .sheet(item: $linking) { download in
            TitlePickerSheet { media in
                await link(download, to: media.id)
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .onFamilyDataChanged { await load() }
    }

    private func linkedRow(_ download: MediaDownload) -> some View {
        HStack(alignment: .top, spacing: 12) {
            PosterView(url: download.mediaPosterUrl, kind: download.kind ?? .movie)
            VStack(alignment: .leading, spacing: 4) {
                if let title = download.mediaTitle {
                    Text(title).font(.headline)
                }
                DownloadSummary(download: download)
            }
        }
        .swipeActions {
            unlinkButton(download)
        }
        .contextMenu {
            unlinkButton(download)
        }
    }

    private func unlinkButton(_ download: MediaDownload) -> some View {
        Button("Unlink", systemImage: "personalhotspot.slash") {
            Task { await link(download, to: nil) }
        }
        .tint(.orange)
    }

    @ViewBuilder
    private var stateOverlay: some View {
        switch state {
        case .loading:
            ProgressView()
        case .loaded(let downloads):
            if downloads.isEmpty {
                ContentUnavailableView {
                    Label("No downloads yet", systemImage: "tray")
                } description: {
                    Text("The torrents you send will show up here.")
                }
                .accessibilityIdentifier("downloads.empty")
            }
        case .unsupported:
            ContentUnavailableView("Update the server to see the downloads.", systemImage: "arrow.up.circle")
        case .failed(let message):
            ContentUnavailableView {
                Label(message, systemImage: "exclamationmark.triangle")
            } actions: {
                Button("Retry") { Task { await load() } }
            }
        }
    }

    private func load() async {
        guard let api = session.api else { return }
        do {
            state = .loaded(try await api.get("downloads"))
        } catch is CancellationError {
            return
        } catch APIError.server(404, _, _) {
            state = .unsupported
        } catch APIError.unauthorized {
            // Let the session log out, as for any other call.
            await session.run { _ in throw APIError.unauthorized }
        } catch {
            // A failed reload keeps the list we already show.
            if downloads.isEmpty {
                state = .failed(error.localizedDescription)
            } else {
                session.errorMessage = error.localizedDescription
            }
        }
    }

    /// Links a download to a title, or unlinks it with nil.
    private func link(_ download: MediaDownload, to mediaId: String?) async {
        await session.run { api in
            let updated: MediaDownload = try await api.put(
                "downloads/\(download.id)/link", ["mediaId": mediaId.map { JSONValue.string($0) } ?? .null])
            var list = downloads
            if let index = list.firstIndex(where: { $0.id == updated.id }) {
                list[index] = updated
                withAnimation { state = .loaded(list) }
            }
        }
    }
}

/// Picks one of the household's titles, with a search field.
private struct TitlePickerSheet: View {
    let onPick: (Media) async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var titles: [Media] = []
    @State private var query = ""
    @State private var hasLoaded = false

    private var visibleTitles: [Media] {
        let term = query.trimmingCharacters(in: .whitespaces)
        return term.isEmpty ? titles : titles.filter { $0.title.localizedStandardContains(term) }
    }

    var body: some View {
        NavigationStack {
            List(visibleTitles) { media in
                Button {
                    Task {
                        await onPick(media)
                        dismiss()
                    }
                } label: {
                    HStack(spacing: 12) {
                        PosterView(url: media.posterUrl, kind: media.kind)
                        VStack(alignment: .leading) {
                            Text(media.title).foregroundStyle(.primary)
                            if let year = media.year, year > 0 {
                                Text(String(year)).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    }
                }
            }
            .overlay {
                if !hasLoaded {
                    ProgressView()
                } else if visibleTitles.isEmpty {
                    ContentUnavailableView.search(text: query)
                }
            }
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Search a title")
            .navigationTitle("Pick the right title")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
            }
            .task {
                await session.run { api in
                    let all: [Media] = try await api.get("watchlist")
                    titles = all.sorted { $0.title.localizedStandardCompare($1.title) == .orderedAscending }
                }
                hasLoaded = true
            }
        }
    }
}
