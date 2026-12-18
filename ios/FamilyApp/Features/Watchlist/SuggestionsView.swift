import SwiftUI

/// "For you": a row of cards with titles to add to the watchlist, from the
/// Jellyfin history (GET suggestions). The watchlist shows it at the top and
/// hides it when there is nothing to suggest.
struct SuggestionsRow: View {
    let suggestions: [Suggestion]
    let onAdd: (Suggestion) -> Void
    let onDismiss: (Suggestion) -> Void

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            LazyHStack(alignment: .top, spacing: 12) {
                ForEach(suggestions) { suggestion in
                    SuggestionCard(
                        suggestion: suggestion,
                        onAdd: { onAdd(suggestion) },
                        onDismiss: { onDismiss(suggestion) }
                    )
                }
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 4)
        }
    }
}

private struct SuggestionCard: View {
    let suggestion: Suggestion
    let onAdd: () -> Void
    let onDismiss: () -> Void

    private static let width: CGFloat = 150

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            poster
            Text(suggestion.title)
                .font(.subheadline.weight(.semibold))
                .lineLimit(2)
            if let year = suggestion.year, year > 0 {
                Text(String(year))
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            if let reason = reasonText {
                Text(reason)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(3)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if suggestion.onJellyfin {
                JellyfinBadge()
            }
            Spacer(minLength: 0)
            Button(action: onAdd) {
                Label("Add to watchlist", systemImage: "plus")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.borderedProminent)
            .accessibilityIdentifier("suggestion.add")
            Button(action: onDismiss) {
                Label("Not interested", systemImage: "hand.thumbsdown")
                    .frame(maxWidth: .infinity)
            }
            .buttonStyle(.bordered)
            .accessibilityIdentifier("suggestion.dismiss")
        }
        .font(.caption)
        .controlSize(.small)
        .frame(width: Self.width)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("suggestion.card")
    }

    private var poster: some View {
        Group {
            if let url = suggestion.posterUrl, let imageURL = URL(string: url) {
                AsyncImage(url: imageURL) { image in
                    image.resizable().scaledToFill()
                } placeholder: {
                    Color.secondary.opacity(0.15)
                }
            } else {
                ZStack {
                    Color.secondary.opacity(0.12)
                    Image(systemName: suggestion.kind.symbol)
                        .font(.largeTitle)
                        .foregroundStyle(.tint)
                }
            }
        }
        .frame(width: Self.width, height: Self.width * 1.5)
        .clipShape(RoundedRectangle(cornerRadius: 10))
    }

    /// Why it is suggested. Nothing for a reason added by a newer server.
    private var reasonText: String? {
        switch suggestion.reason {
        case "because":
            guard let basedOn = suggestion.basedOn, !basedOn.isEmpty else { return nil }
            return String(localized: "Because you watched \(basedOn)")
        case "notSeen":
            return String(localized: "On Jellyfin, not seen yet")
        default:
            return nil
        }
    }
}
