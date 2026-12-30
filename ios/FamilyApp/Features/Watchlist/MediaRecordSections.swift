import SwiftUI

/// The "File" and "Past downloads" sections of the title page: which torrent
/// is on the disk, and every torrent sent for this title.
struct MediaRecordSections: View {
    let kind: MediaKind
    let record: MediaDownloadRecord

    var body: some View {
        if !record.files.isEmpty {
            Section("File") {
                if kind == .show && record.files.count > 1 {
                    ForEach(seasons, id: \.self) { season in
                        DisclosureGroup {
                            ForEach(files(season: season), id: \.self) { file in
                                fileRow(file)
                            }
                        } label: {
                            if season > 0 {
                                Text("Season \(season)")
                            } else {
                                Text("Other files")
                            }
                        }
                    }
                } else {
                    ForEach(record.files, id: \.self) { file in
                        fileRow(file)
                    }
                }
            }
        }
        if !record.downloads.isEmpty {
            Section("Past downloads") {
                ForEach(record.downloads) { download in
                    DownloadSummary(download: download)
                }
            }
        }
    }

    /// The seasons with a file, in order. 0 holds the files without a season.
    private var seasons: [Int] {
        Set(record.files.map { $0.season ?? 0 }).sorted()
    }

    private func files(season: Int) -> [MediaFile] {
        record.files
            .filter { ($0.season ?? 0) == season }
            .sorted { ($0.episode ?? 0) < ($1.episode ?? 0) }
    }

    private func fileRow(_ file: MediaFile) -> some View {
        // The download that brought the file says who asked for it.
        let download = file.releaseTitle.flatMap { title in
            record.downloads.first { $0.releaseTitle == title }
        }
        return MediaFileRow(file: file, download: download)
    }
}

/// One file on the disk: torrent name, quality, languages, size, date and who.
private struct MediaFileRow: View {
    let file: MediaFile
    let download: MediaDownload?

    @Environment(AppSession.self) private var session

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let episode = file.episode {
                Text("Episode \(episode)")
                    .font(.subheadline.weight(.semibold))
            }
            TorrentName(name: file.releaseTitle ?? file.name)
            let facts = torrentFacts(quality: file.quality, languages: file.languages, size: file.size)
            if !facts.isEmpty {
                Text(facts)
                    .font(.subheadline)
            }
            let origin = originLine
            if !origin.isEmpty {
                Text(origin)
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
        .padding(.vertical, 2)
    }

    private var originLine: String {
        var parts: [String] = []
        if let date = file.addedAt ?? download?.grabbedAt {
            parts.append(date.formatted(date: .abbreviated, time: .omitted))
        }
        if let who = download.flatMap({ requesterName($0, session: session) }) {
            parts.append(who)
        }
        return parts.joined(separator: " · ")
    }
}

/// One torrent that was sent: name, facts, date, person and state.
struct DownloadSummary: View {
    let download: MediaDownload

    @Environment(AppSession.self) private var session

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            TorrentName(name: download.releaseTitle)
            let facts = factsLine
            if !facts.isEmpty {
                Text(facts)
                    .font(.caption)
            }
            Text(originLine)
                .font(.caption)
                .foregroundStyle(.secondary)
            stateView
        }
        .padding(.vertical, 2)
    }

    private var factsLine: String {
        var parts: [String] = []
        if let season = download.season {
            if let episode = download.episode {
                parts.append(String(localized: "S\(season) E\(episode)"))
            } else {
                parts.append(String(localized: "Season \(season)"))
            }
        }
        let facts = torrentFacts(quality: download.quality, languages: download.languages, size: download.size)
        if !facts.isEmpty {
            parts.append(facts)
        }
        return parts.joined(separator: " · ")
    }

    private var originLine: String {
        var parts: [String] = [download.grabbedAt.formatted(date: .abbreviated, time: .shortened)]
        if let who = requesterName(download, session: session) {
            parts.append(who)
        }
        return parts.joined(separator: " · ")
    }

    @ViewBuilder
    private var stateView: some View {
        switch download.state {
        case .downloading:
            if let progress = download.progress {
                ProgressView(value: min(max(progress, 0), 1))
                    .tint(.blue)
                Text(progressLine(progress))
                    .font(.caption)
                    .foregroundStyle(.blue)
            } else {
                Label("Downloading", systemImage: "arrow.down.circle")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.blue)
            }
        case .imported:
            Label("Ready", systemImage: "checkmark.circle.fill")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.green)
        case .failed:
            Label("Failed", systemImage: "exclamationmark.triangle.fill")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.red)
            if let message = download.message, !message.isEmpty {
                Text(message)
                    .font(.caption)
                    .foregroundStyle(.red)
            }
        case .unknown:
            Label("Sent, result not known", systemImage: "questionmark.circle")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.secondary)
        }
    }

    /// "42% · 12 min left".
    private func progressLine(_ progress: Double) -> String {
        var parts: [String] = [progress.formatted(.percent.precision(.fractionLength(0)))]
        if let timeLeft = download.timeLeft, timeLeft > 0 {
            let left: String = Duration.seconds(max(timeLeft, 60))
                .formatted(.units(allowed: [.hours, .minutes], width: .abbreviated))
            parts.append(String(localized: "\(left) left"))
        }
        return parts.joined(separator: " · ")
    }
}

/// A torrent or file name: monospaced, long press to copy it.
struct TorrentName: View {
    let name: String

    var body: some View {
        Text(name)
            .font(.caption.monospaced())
            .textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// "Bluray-1080p · French, English · 4.2 GB", with what is known.
func torrentFacts(quality: String?, languages: [String]?, size: Int64?) -> String {
    var parts: [String] = []
    if let quality, !quality.isEmpty {
        parts.append(quality)
    }
    if let languages, !languages.isEmpty {
        parts.append(languages.joined(separator: ", "))
    }
    if let size, size > 0 {
        parts.append(size.formatted(.byteCount(style: .file)))
    }
    return parts.joined(separator: " · ")
}

/// The person who sent it from the app, else the tool that started it.
@MainActor
private func requesterName(_ download: MediaDownload, session: AppSession) -> String? {
    if let userId = download.requestedBy {
        return session.memberName(id: userId)
    }
    // Product names, not translated.
    switch download.source {
    case "radarr": return "Radarr"
    case "sonarr": return "Sonarr"
    case "prowlarr": return "Prowlarr"
    default: return nil
    }
}
