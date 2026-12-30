import SwiftUI

/// "Links to fix": the files Jellyfin shows with a wrong title, or does not
/// recognise.
struct LinkProblemsView: View {
    @Environment(AppSession.self) private var session
    @State private var problems: [TitleLink] = []
    @State private var hasLoaded = false
    /// The link to fix, while the fix screen is open.
    @State private var fixing: TitleLink?

    var body: some View {
        List(problems) { link in
            Button {
                fixing = link
            } label: {
                LinkProblemRow(link: link)
            }
            .foregroundStyle(.primary)
        }
        .readableContentWidth()
        .navigationTitle("Links to fix")
        .navigationBarTitleDisplayMode(.inline)
        .overlay {
            if !hasLoaded {
                ProgressView()
            } else if problems.isEmpty {
                ContentUnavailableView("Nothing to fix", systemImage: "checkmark.circle")
            }
        }
        .toolbar {
            WideRefreshButton { await load() }
        }
        .navigationDestination(item: $fixing) { link in
            FixLinkView(link: link)
        }
        .refreshable { await load() }
        // Runs again when the fix screen closes.
        .task { await load() }
    }

    private func load() async {
        guard let api = session.api else { return }
        do {
            problems = try await api.get("links/problems")
        } catch is CancellationError {
            return
        } catch APIError.server(404, _, _) {
            // An older server: nothing to show.
            problems = []
        } catch APIError.unauthorized {
            // Let the session log out, as for any other call.
            await session.run { _ in throw APIError.unauthorized }
        } catch {
            session.errorMessage = error.localizedDescription
        }
        hasLoaded = true
    }
}

/// The file name, what the reference says and what Jellyfin says.
private struct LinkProblemRow: View {
    let link: TitleLink

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let fileName = link.fileName {
                Text(fileName)
                    .font(.caption.monospaced())
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
            }
            if let reference = link.reference {
                Text("\(link.kind.libraryToolName): \(reference.displayName)")
                    .font(.subheadline.weight(.semibold))
            }
            if link.status != .unrecognized, let jellyfin = link.jellyfin {
                Text("Jellyfin: \(jellyfin.displayName)")
                    .font(.subheadline)
                    .foregroundStyle(.orange)
            } else {
                Text("Jellyfin: Not recognised")
                    .font(.subheadline)
                    .foregroundStyle(.orange)
            }
        }
        .padding(.vertical, 2)
    }
}
