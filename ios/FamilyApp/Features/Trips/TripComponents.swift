import SwiftUI

/// A small colored state label ("Booked", "To find").
struct TripTag: View {
    let text: LocalizedStringResource
    let color: Color

    var body: some View {
        Text(text)
            .font(.caption.weight(.semibold))
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(color.opacity(0.16), in: Capsule())
            .foregroundStyle(color)
            .lineLimit(1)
            .fixedSize()
    }

    /// The state of a slot: a stay or a journey.
    static func slot(_ selected: TripOption?, options: Int) -> TripTag {
        switch selected?.status {
        case .booked: TripTag(text: "Booked", color: .green)
        case .chosen: TripTag(text: "Chosen", color: .accentColor)
        default: TripTag(text: options > 0 ? "To choose" : "To find", color: .orange)
        }
    }
}

/// "Offline, data from ..." on top of a screen that shows saved data.
struct TripOfflineSection: View {
    let date: Date

    var body: some View {
        Section {
            Label {
                Text("Offline, data from \(date.formatted(.dateTime.day().month(.abbreviated).hour().minute()))")
            } icon: {
                Image(systemName: "wifi.slash")
            }
            .font(.subheadline)
            .foregroundStyle(.orange)
            .accessibilityIdentifier("trips.offline")
        }
    }
}

/// The header of a trip without picture: a gradient and its emoji. With a
/// picture, the picture on top of it.
struct TripBanner: View {
    let trip: Trip
    var height: CGFloat = 120

    private static let palettes: [[Color]] = [
        [.orange, .pink], [.teal, .blue], [.indigo, .purple], [.green, .teal], [.pink, .purple],
    ]

    private var colors: [Color] {
        // Stable from one launch to the next (`hashValue` is not).
        let sum = trip.id.unicodeScalars.reduce(0) { $0 + Int($1.value) }
        return Self.palettes[sum % Self.palettes.count]
    }

    var body: some View {
        ZStack {
            LinearGradient(colors: colors, startPoint: .topLeading, endPoint: .bottomTrailing)
            Text(trip.displayEmoji)
                .font(.system(size: height * 0.45))
            if let url = URL(string: trip.imageUrl), url.scheme == "https" {
                AsyncImage(url: url) { image in
                    image.resizable().scaledToFill()
                } placeholder: {
                    Color.clear
                }
            }
        }
        .frame(maxWidth: .infinity)
        .frame(height: height)
        .clipped()
        .accessibilityHidden(true)
    }
}

/// The twelve months, the good ones filled.
struct TripMonthStrip: View {
    let months: [Int]

    var body: some View {
        let symbols = Calendar.current.veryShortStandaloneMonthSymbols
        HStack(spacing: 3) {
            ForEach(1...12, id: \.self) { month in
                Text(symbols.indices.contains(month - 1) ? symbols[month - 1] : "")
                    .font(.caption2.weight(.semibold))
                    .frame(maxWidth: .infinity, minHeight: 20)
                    .background(months.contains(month) ? Color.accentColor : Color.secondary.opacity(0.15),
                                in: RoundedRectangle(cornerRadius: 5))
                    .foregroundStyle(months.contains(month) ? Color.white : Color.secondary)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Best months: \(Self.names(months))"))
    }

    static func names(_ months: [Int]) -> String {
        let symbols = Calendar.current.standaloneMonthSymbols
        return months.compactMap { symbols.indices.contains($0 - 1) ? symbols[$0 - 1] : nil }.formatted(.list(type: .and))
    }
}

/// The heart of the caller, with the names of those who want it.
struct TripHeart: View {
    let userIds: [String]
    let myId: String
    let names: String
    var enabled = true
    let toggle: (Bool) -> Void

    var body: some View {
        let mine = userIds.contains(myId)
        Button {
            toggle(!mine)
        } label: {
            HStack(spacing: 4) {
                Image(systemName: mine ? "heart.fill" : "heart")
                Text(verbatim: names.isEmpty ? String(localized: "Nobody yet") : names)
            }
            .font(.caption)
                .foregroundStyle(userIds.isEmpty ? Color.secondary : Color.pink)
        }
        .buttonStyle(.borderless)
        .disabled(!enabled)
        .accessibilityLabel(Text("I want to"))
        .accessibilityValue(Text(verbatim: names))
        .accessibilityAddTraits(mine ? .isSelected : [])
    }
}

/// An amount typed as text, with the currency after it.
struct TripAmountField: View {
    let title: LocalizedStringKey
    @Binding var text: String
    var currency = "EUR"
    var identifier = ""

    var body: some View {
        LabeledContent(title) {
            HStack(spacing: 4) {
                TextField(text: $text, prompt: Text(verbatim: "0")) { Text(title) }
                    .keyboardType(.decimalPad)
                    .multilineTextAlignment(.trailing)
                    .accessibilityIdentifier(identifier)
                Text(verbatim: TripMoney.symbol(currency)).foregroundStyle(.secondary)
            }
        }
    }
}

/// An optional wall time "HH:MM".
struct TripTimeRow: View {
    let title: LocalizedStringKey
    @Binding var time: String

    var body: some View {
        if time.isEmpty {
            LabeledContent(title) {
                Button("Add a time") { time = "12:00" }
            }
        } else {
            HStack {
                DatePicker(title, selection: Binding(
                    get: { TripDay.timeDate(time) ?? .now },
                    set: { time = TripDay.timeString($0) }
                ), displayedComponents: .hourAndMinute)
                Button("Remove", systemImage: "xmark.circle.fill") { time = "" }
                    .labelStyle(.iconOnly)
                    .buttonStyle(.borderless)
                    .foregroundStyle(.secondary)
            }
        }
    }
}

/// An optional day.
struct TripDayRow: View {
    let title: LocalizedStringKey
    @Binding var day: String
    var fallback = TripDay.today

    var body: some View {
        if day.isEmpty {
            LabeledContent(title) {
                Button("Add a date") { day = fallback }
            }
        } else {
            HStack {
                DatePicker(title, selection: Binding(
                    get: { TripDay.date(day) ?? .now },
                    set: { day = TripDay.string($0) }
                ), displayedComponents: .date)
                Button("Remove", systemImage: "xmark.circle.fill") { day = "" }
                    .labelStyle(.iconOnly)
                    .buttonStyle(.borderless)
                    .foregroundStyle(.secondary)
            }
        }
    }
}

/// Maps, phone and web links of a booking or a place.
enum TripLinks {
    static func maps(_ query: [String]) -> URL? {
        var components = URLComponents(string: "https://maps.apple.com/")
        components?.queryItems = [URLQueryItem(name: "q", value: query.filter { !$0.isEmpty }.joined(separator: ", "))]
        return components?.url
    }

    static func phone(_ number: String) -> URL? {
        let digits = number.filter { $0.isNumber || $0 == "+" }
        return digits.isEmpty ? nil : URL(string: "tel:\(digits)")
    }

    static func web(_ text: String) -> URL? {
        guard let url = URL(string: text), url.scheme == "http" || url.scheme == "https" else { return nil }
        return url
    }

    /// "example.com/x" gets https.
    static func normalized(_ text: String) -> String {
        let link = text.trimmingCharacters(in: .whitespaces)
        return link.isEmpty || link.contains("://") ? link : "https://" + link
    }

    static func googleRoutes(from: String, to: String) -> URL? {
        var components = URLComponents(string: "https://www.google.com/maps/dir/")
        components?.queryItems = [
            URLQueryItem(name: "api", value: "1"), URLQueryItem(name: "origin", value: from),
            URLQueryItem(name: "destination", value: to), URLQueryItem(name: "travelmode", value: "transit"),
        ]
        return components?.url
    }

    static func rome2rio(from: String, to: String) -> URL? {
        var allowed = CharacterSet.urlPathAllowed
        allowed.remove("/")
        guard let a = from.addingPercentEncoding(withAllowedCharacters: allowed),
              let b = to.addingPercentEncoding(withAllowedCharacters: allowed)
        else { return nil }
        return URL(string: "https://www.rome2rio.com/map/\(a)/\(b)")
    }
}

/// The Cancel / Save bar of a trip form.
struct TripFormBar: ViewModifier {
    let title: LocalizedStringKey
    let saveLabel: LocalizedStringKey
    let canSave: Bool
    let showsCancel: Bool
    let cancel: () -> Void
    let save: () -> Void

    func body(content: Content) -> some View {
        content
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if showsCancel {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Cancel", action: cancel)
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(saveLabel, action: save)
                        .accessibilityIdentifier("editor.save")
                        .disabled(!canSave)
                }
            }
    }
}

extension View {
    /// `showsCancel` is false for a form pushed in a sheet (it has a back button).
    func tripForm(
        _ title: LocalizedStringKey, button saveLabel: LocalizedStringKey = "Save", canSave: Bool,
        showsCancel: Bool = true, cancel: @escaping () -> Void, save: @escaping () -> Void
    ) -> some View {
        modifier(TripFormBar(title: title, saveLabel: saveLabel, canSave: canSave, showsCancel: showsCancel, cancel: cancel, save: save))
    }
}
