import SwiftUI

/// The shape of one country, from `world.json` (Natural Earth), ready to draw.
struct WorldShape: Sendable {
    let code: String
    /// The outline in `WorldProjection` units. Empty for a country too small to
    /// draw. Holes need the even-odd rule.
    let path: Path
    /// Where the dot of a country without outline goes, in the same units.
    let center: CGPoint
}

/// Web Mercator, scaled so that the whole world is 1 wide, from 84° north
/// (y = 0) to 56° south (y = `height`). No Antarctica.
enum WorldProjection {
    static let height = mercator(84) - mercator(-56)

    static func point(lat: Double, lon: Double) -> CGPoint {
        CGPoint(x: (lon + 180) / 360, y: mercator(84) - mercator(lat))
    }

    /// In turns, not radians: the same unit as the x axis.
    private static func mercator(_ lat: Double) -> Double {
        let clamped = min(max(lat, -85), 85)
        return log(tan(.pi / 4 + clamped * .pi / 360)) / (2 * .pi)
    }
}

enum WorldShapes {
    /// One entry of `world.json`. Points are [lon, lat].
    private struct Source: Decodable {
        let code: String
        let lat: Double
        let lon: Double
        let polygons: [[[[Double]]]]
    }

    /// Read and projected once, off the main actor.
    static let byCode = Task.detached(priority: .userInitiated) { () -> [String: WorldShape] in
        guard let url = Bundle.main.url(forResource: "world", withExtension: "json"),
              let data = try? Data(contentsOf: url),
              let sources = try? JSONDecoder().decode([Source].self, from: data)
        else { return [:] }
        return Dictionary(sources.map { ($0.code, shape($0)) }) { first, _ in first }
    }

    static func codes() async -> [String] {
        Array(await byCode.value.keys)
    }

    private static func shape(_ source: Source) -> WorldShape {
        var path = Path()
        for polygon in source.polygons {
            for ring in polygon {
                let points = ring.compactMap { $0.count == 2 ? WorldProjection.point(lat: $0[1], lon: $0[0]) : nil }
                guard points.count > 2 else { continue }
                path.addLines(points)
                path.closeSubpath()
            }
        }
        return WorldShape(code: source.code, path: path, center: WorldProjection.point(lat: source.lat, lon: source.lon))
    }
}

enum Countries {
    /// The name in the language of the app.
    static func name(_ code: String, language: String = AppLanguage.code) -> String {
        Locale(identifier: language).localizedString(forRegionCode: code) ?? code
    }

    private static func folded(_ text: String) -> String {
        text.trimmingCharacters(in: .whitespaces)
            .folding(options: [.caseInsensitive, .diacriticInsensitive], locale: nil)
    }

    /// The country with this English or French name, or "".
    static func code(matching text: String, in codes: [String]) -> String {
        let wanted = folded(text)
        guard !wanted.isEmpty else { return "" }
        return codes.first { code in
            ["en", "fr"].contains { folded(name(code, language: $0)) == wanted }
        } ?? ""
    }

    static func sorted(_ codes: [String]) -> [(code: String, name: String)] {
        codes.map { (code: $0, name: name($0)) }
            .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }
}

/// A searchable list of countries.
struct CountryPickerView: View {
    var selected = ""
    /// The empty choice, to remove the country.
    var allowsNone = true
    let pick: (String) -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var all: [(code: String, name: String)] = []
    @State private var search = ""

    private var shown: [(code: String, name: String)] {
        search.isEmpty ? all : all.filter { $0.name.localizedStandardContains(search) }
    }

    var body: some View {
        List {
            if allowsNone && search.isEmpty {
                row("", String(localized: "None"))
            }
            ForEach(shown, id: \.code) { country in
                row(country.code, country.name)
            }
        }
        .searchable(text: $search, placement: .navigationBarDrawer(displayMode: .always), prompt: Text("Search"))
        .autocorrectionDisabled()
        .navigationTitle("Country")
        .navigationBarTitleDisplayMode(.inline)
        .task { all = Countries.sorted(await WorldShapes.codes()) }
    }

    private func row(_ code: String, _ name: String) -> some View {
        Button {
            pick(code)
            dismiss()
        } label: {
            HStack {
                Text(verbatim: name)
                Spacer()
                if code == selected && !code.isEmpty { Image(systemName: "checkmark").foregroundStyle(.tint) }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("country.\(code)")
    }
}
