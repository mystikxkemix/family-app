import SwiftUI

/// The rows of a title search: a tap picks the result, the info button opens
/// its full summary inline. Goes inside a `List` or `Form` section.
struct SearchResultRows: View {
    let results: [MediaSearchResult]
    /// The open result: one at a time. Clear it on a new search.
    @Binding var openID: MediaSearchResult.ID?
    /// False for a result that cannot be picked. Its details still open.
    var canPick: (MediaSearchResult) -> Bool = { _ in true }
    let onPick: (MediaSearchResult) -> Void

    var body: some View {
        ForEach(results) { result in
            SearchResultRow(
                result: result,
                isOpen: openID == result.id,
                canPick: canPick(result),
                onToggle: { withAnimation { openID = openID == result.id ? nil : result.id } },
                onPick: { onPick(result) }
            )
        }
    }
}

/// One search result, with enough facts to tell similar titles apart.
private struct SearchResultRow: View {
    let result: MediaSearchResult
    let isOpen: Bool
    let canPick: Bool
    let onToggle: () -> Void
    let onPick: () -> Void

    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .top, spacing: 4) {
                // Plain and borderless styles: else a tap anywhere in the row
                // triggers every button of it.
                Button(action: onPick) {
                    summary
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(!canPick)

                Button(action: onToggle) {
                    Image(systemName: isOpen ? "info.circle.fill" : "info.circle")
                        .font(.title3)
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(Text("More about \(spokenName)"))
                .accessibilityAddTraits(isOpen ? .isSelected : [])
                .accessibilityIdentifier("searchResultInfo")
            }
            if isOpen {
                details
            }
        }
    }

    /// Beside the poster, or under it with the very large text sizes.
    private var summary: some View {
        let layout = dynamicTypeSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(alignment: .leading, spacing: 8))
            : AnyLayout(HStackLayout(alignment: .top, spacing: 12))
        return layout {
            PosterImage(url: result.posterUrl, kind: result.kind)
                .frame(width: 60, height: 90)
                .clipShape(RoundedRectangle(cornerRadius: 6))
            VStack(alignment: .leading, spacing: 2) {
                Text(result.title)
                    .font(.body.weight(.semibold))
                    .foregroundStyle(.primary)
                if let original = result.originalTitle, !original.isEmpty, original != result.title {
                    secondaryLine(original)
                }
                if !facts.isEmpty {
                    secondaryLine(facts)
                }
                if let genres = result.genres, !genres.isEmpty {
                    secondaryLine(genres.formatted(.list(type: .and, width: .narrow)))
                }
                if !directors.isEmpty {
                    peopleLine(result.kind == .movie ? Text("Directed by \(directors)") : Text("Created by \(directors)"))
                }
                if !actors.isEmpty {
                    peopleLine(Text(actors))
                }
                if directors.isEmpty, actors.isEmpty, !isOpen, let overview = result.overview, !overview.isEmpty {
                    secondaryLine(overview)
                        .lineLimit(2)
                }
                if result.inLibrary {
                    Text("Already in the library")
                        .font(.caption)
                        .foregroundStyle(.green)
                }
            }
        }
    }

    @ViewBuilder
    private var details: some View {
        if let overview = result.overview, !overview.isEmpty {
            Text(overview)
                .font(.subheadline)
        }
        if let trailer = trailerURL {
            Link(destination: trailer) {
                Label("Watch the trailer", systemImage: "play.rectangle")
                    .frame(minHeight: 44)
            }
            .buttonStyle(.borderless)
        }
        Button(action: onPick) {
            Text("Choose this title")
                .frame(maxWidth: .infinity, minHeight: 30)
        }
        .buttonStyle(.borderedProminent)
        .disabled(!canPick)
    }

    private func secondaryLine(_ text: String) -> some View {
        Text(text)
            .font(.subheadline)
            .foregroundStyle(.secondary)
    }

    private func peopleLine(_ text: Text) -> some View {
        text
            .font(.subheadline)
            .foregroundStyle(.primary)
    }

    /// "2021 · 1 hr, 52 min · ★ 7.4", with the number of seasons for a show.
    private var facts: String {
        var parts: [String] = []
        if let year = result.year, year > 0 { parts.append(String(year)) }
        switch result.kind {
        case .movie:
            if let minutes = result.runtimeMinutes, minutes > 0 {
                parts.append(MediaFacts.runtime(minutes: minutes))
            }
        case .show:
            if let seasons = result.seasons, seasons > 0 {
                parts.append(MediaFacts.seasons(seasons))
            }
        }
        if let rating = result.rating, rating > 0 {
            parts.append("★\u{00A0}\(rating.formatted(.number.precision(.fractionLength(1))))")
        }
        return parts.joined(separator: " · ")
    }

    /// The directors of a movie, the creators of a show. Empty when unknown.
    private var directors: String {
        (result.directors ?? []).formatted(.list(type: .and, width: .narrow))
    }

    /// The first three actors. Empty when unknown.
    private var actors: String {
        Array((result.cast ?? []).prefix(3)).formatted(.list(type: .and, width: .narrow))
    }

    /// The title and year, to tell the info buttons apart with VoiceOver.
    private var spokenName: String {
        guard let year = result.year, year > 0 else { return result.title }
        return "\(result.title), \(year)"
    }

    /// Only an https link is opened.
    private var trailerURL: URL? {
        guard let trailer = result.trailerUrl, let url = URL(string: trailer),
              url.scheme?.lowercased() == "https" else { return nil }
        return url
    }
}
