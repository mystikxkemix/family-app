import SwiftUI

/// "Remove “X”": takes a title off our list and, for an admin, deletes its
/// video files through Radarr or Sonarr (GET files/removal, POST files/delete).
/// For a show, the admin can delete one season only: the title then stays.
struct RemoveTitleView: View {
    let media: Media
    /// Called once the server did it: nil when the title left the list, else
    /// the updated title (its files were deleted, it stays on the list) and
    /// the season, when only one was deleted.
    let onRemoved: (_ kept: Media?, _ season: Int?) -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var preview = PreviewState.loading
    @State private var deleteFiles = false
    @State private var removeFromList = true
    /// The one season to delete, nil for the whole title.
    @State private var chosenSeason: RemovalSeason?
    @State private var isSending = false
    /// Why the last try failed, or why the preview was loaded again.
    @State private var notice: String?

    private enum PreviewState {
        case loading
        case loaded(RemovalPreview)
        case failed(String)
    }

    private var tool: String { media.kind.libraryToolName }

    /// The preview, only while its switch is on.
    private var filesToDelete: RemovalPreview? {
        guard deleteFiles, case .loaded(let preview) = preview else { return nil }
        return preview
    }

    /// A chosen season never removes the title; the switch keeps its value.
    private var removesFromList: Bool { chosenSeason == nil && removeFromList }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text("Remove “\(media.title)”")
                        .font(.title3.bold())
                }
                filesSection
                if chosenSeason == nil {
                    listSection
                }
                confirmSection
            }
            .readableContentWidth()
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                        .disabled(isSending)
                }
            }
            .task { await loadPreview() }
            .onChange(of: deleteFiles) { chosenSeason = nil }
        }
        .interactiveDismissDisabled(isSending)
    }

    // MARK: Files

    private var filesSection: some View {
        Section {
            switch preview {
            case .loading:
                HStack {
                    Spacer()
                    ProgressView()
                    Spacer()
                }
            case .failed(let message):
                Label(message, systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.secondary)
                    .accessibilityIdentifier("remove.previewError")
                Button("Retry") { Task { await loadPreview() } }
            case .loaded(let preview):
                filesRows(preview)
            }
        }
    }

    @ViewBuilder
    private func filesRows(_ preview: RemovalPreview) -> some View {
        Toggle(isOn: $deleteFiles) {
            VStack(alignment: .leading, spacing: 2) {
                if preview.files > 0 {
                    Text("Delete the files")
                    Group {
                        if chosenSeason == nil {
                            Text("\(preview.files) files · \(preview.size.formatted(.byteCount(style: .file))). Also leaves \(tool) and Jellyfin.")
                        } else {
                            Text("Only this season. \(tool) stops following it.")
                        }
                    }
                    .font(.caption)
                    .foregroundStyle(.secondary)
                } else {
                    Text("Remove from \(tool)")
                    Text("No file on the disk.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
        }
        .disabled(isSending)
        .accessibilityIdentifier("remove-files")

        if deleteFiles {
            ForEach(Array(preview.names.enumerated()), id: \.offset) { _, name in
                Text(name)
                    .font(.footnote)
            }
            seasonRows(preview)
            if chosenSeason.map({ $0.downloads ?? 0 }) ?? preview.downloads > 0 {
                Label("The running download is cancelled too.", systemImage: "arrow.down.circle")
                    .font(.footnote)
            }
            if preview.files > 0 {
                Group {
                    if preview.recycleBin {
                        Label("The files go to \(tool)'s recycle bin.", systemImage: "trash")
                    } else {
                        Label("You cannot undo this.", systemImage: "exclamationmark.triangle")
                            .foregroundStyle(.red)
                    }
                }
                .font(.footnote)
            }
        }
    }

    /// A single choice between the whole show and one of its seasons, when the
    /// server allows it and there is more than one. Else plain lines.
    @ViewBuilder
    private func seasonRows(_ preview: RemovalPreview) -> some View {
        let canChoose = preview.seasons.count > 1 && preview.seasons.contains { $0.token != nil }
        if canChoose {
            choiceRow(nil, id: "remove-season-all") {
                Text("Whole show — \(summary(files: preview.files, size: preview.size))")
            }
        }
        ForEach(Array(preview.seasons.enumerated()), id: \.offset) { _, season in
            if canChoose, season.token != nil, let number = season.season {
                choiceRow(season, id: "remove-season-\(number)") {
                    let summary = summary(files: season.files, size: season.size)
                    return number == 0 ? Text("Specials — \(summary)") : Text("Season \(number) — \(summary)")
                }
            } else {
                seasonLine(season)
                    .font(.footnote)
            }
        }
    }

    private func choiceRow(_ season: RemovalSeason?, id: String, title: () -> Text) -> some View {
        let isSelected = chosenSeason == season
        return Button {
            chosenSeason = season
        } label: {
            HStack {
                title()
                    .font(.footnote)
                    .foregroundStyle(Color.primary)
                Spacer()
                Image(systemName: "checkmark")
                    .fontWeight(.semibold)
                    .opacity(isSelected ? 1 : 0)
                    .accessibilityHidden(true)
            }
        }
        .disabled(isSending)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
        .accessibilityIdentifier(id)
    }

    private func summary(files: Int, size: Int64) -> String {
        String(localized: "\(files) files · \(size.formatted(.byteCount(style: .file)))")
    }

    private func seasonLine(_ season: RemovalSeason) -> Text {
        let files = String(localized: "\(season.files) files")
        return switch season.season {
        case nil: Text("Unknown season: \(files)")
        case 0: Text("Specials: \(files)")
        case let number?: Text("Season \(number): \(files)")
        }
    }

    // MARK: List and confirmation

    private var listSection: some View {
        Section {
            Toggle(isOn: $removeFromList) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Remove from our list")
                    Text("Its status and notes are lost.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .disabled(isSending)
            .accessibilityIdentifier("remove-list")
        }
    }

    private var confirmSection: some View {
        Section {
            Button(role: .destructive, action: confirm) {
                HStack(spacing: 8) {
                    if isSending { ProgressView() }
                    confirmTitle
                }
                .frame(maxWidth: .infinity)
            }
            .disabled(isSending || (filesToDelete == nil && !removesFromList))
            .accessibilityIdentifier("remove-confirm")
        } footer: {
            if let notice {
                Text(notice)
                    .foregroundStyle(.red)
                    .accessibilityIdentifier("remove.notice")
            }
        }
    }

    private var confirmTitle: Text {
        guard let preview = filesToDelete else {
            return removeFromList ? Text("Remove from our list") : Text("Nothing selected")
        }
        if let season = chosenSeason, let number = season.season {
            return number == 0
                ? Text("Delete the specials (\(season.files) files)")
                : Text("Delete season \(number) (\(season.files) files)")
        }
        if preview.files == 0 {
            return removeFromList ? Text("Remove from \(tool) and our list") : Text("Remove from \(tool)")
        }
        return removeFromList ? Text("Delete \(preview.files) files and remove") : Text("Delete \(preview.files) files")
    }

    // MARK: Calls

    // Errors stay in the sheet: an app error alert would close it.

    private func loadPreview() async {
        guard let api = session.api else { return }
        preview = .loading
        chosenSeason = nil
        do {
            preview = .loaded(try await api.get("watchlist/\(media.id)/files/removal"))
        } catch is CancellationError {
            return
        } catch APIError.unauthorized {
            // Let the session log out, as for any other call.
            await session.run { _ in throw APIError.unauthorized }
        } catch {
            preview = .failed(message(for: error))
        }
    }

    private func confirm() {
        // Set before the task starts, so a double tap sends once.
        guard !isSending, let api = session.api else { return }
        isSending = true
        notice = nil
        let season = chosenSeason
        let token = season?.token ?? filesToDelete?.token
        let removeFromList = removesFromList
        Task {
            defer { isSending = false }
            do {
                if let token {
                    var body: [String: JSONValue] = ["token": .string(token), "removeFromList": .bool(removeFromList)]
                    if let number = season?.season {
                        body["season"] = .int(number)
                    }
                    let result: RemovalResult = try await api.post(
                        "watchlist/\(media.id)/files/delete",
                        body,
                        // The server may wait for a library sync, then for the disk (5 min max).
                        timeout: 310)
                    onRemoved(result.removedFromList ? nil : result.media, season?.season)
                } else {
                    try await api.delete("watchlist/\(media.id)")
                    onRemoved(nil, nil)
                }
            } catch is CancellationError {
                return
            } catch APIError.unauthorized {
                await session.run { _ in throw APIError.unauthorized }
            } catch APIError.server(_, "files_changed", _) {
                deleteFiles = false
                notice = String(localized: "The files changed. Check again.")
                await loadPreview()
            } catch {
                notice = message(for: error)
            }
        }
    }

    private func message(for error: Error) -> String {
        guard case APIError.server(let status, let code, _) = error else { return error.localizedDescription }
        return switch code {
        case "not_in_library": String(localized: "This title is not in \(tool).")
        case "not_configured": String(localized: "\(tool) is not set up on the server.")
        case "upstream": String(localized: "\(tool) did not answer. Try again later.")
        case "shared_download": String(localized: "A download holds this season and others. Wait for it to end, or cancel it.")
        case "files_not_deleted": String(localized: "The files were not deleted. Try again.")
        // An older server has no such route.
        default: status == 404 ? String(localized: "This server cannot delete the files.") : error.localizedDescription
        }
    }
}
