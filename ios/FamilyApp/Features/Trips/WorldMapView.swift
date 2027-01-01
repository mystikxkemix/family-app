import SwiftUI

extension TripWorld.Status {
    var color: Color {
        switch self {
        case .visited: .green
        case .planned: .accentColor
        case .dream: .orange
        case .unknown: .secondary
        }
    }
}

/// The countries visited, planned and dreamed of, on a map and as lists.
struct WorldMapView: View {
    let initialWorld: TripWorld?
    let trips: [Trip]
    let offlineDate: Date?

    @Environment(AppSession.self) private var session
    @State private var world: TripWorld?
    @State private var shapes: [String: WorldShape] = [:]
    @State private var selected: Selection?
    @State private var adds = false
    @State private var locating: Trip?
    /// The trip to open once the sheet is gone.
    @State private var toOpen: String?
    @State private var opened: TripRoute?

    private var canEdit: Bool { offlineDate == nil }

    private struct Selection: Identifiable {
        let code: String
        var id: String { code }
    }

    private static let lists: [(status: TripWorld.Status, title: LocalizedStringResource, word: LocalizedStringResource)] = [
        (.visited, "Visited", "visited"),
        (.planned, "Planned countries", "planned"),
        (.dream, "Dreamed of", "dreamed of"),
    ]

    var body: some View {
        List {
            if let offlineDate { TripOfflineSection(date: offlineDate) }
            Section {
                WorldMapCanvas(shapes: shapes, countries: world?.countries ?? []) { selected = Selection(code: $0) }
                    .listRowInsets(EdgeInsets())
                counters
            }
            ForEach(Self.lists, id: \.status) { list in
                let countries = countries(list.status)
                Section(String(localized: list.title)) {
                    ForEach(countries) { country in
                        row(country)
                    }
                    if countries.isEmpty {
                        Text("No country yet").foregroundStyle(.secondary)
                    }
                    if list.status == .visited && canEdit {
                        Button("Add a country", systemImage: "plus") { adds = true }
                            .accessibilityIdentifier("world.add")
                    }
                }
            }
            withoutCountry
        }
        .readableContentWidth()
        .navigationTitle("World map")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await load() }
        .task {
            if world == nil { world = initialWorld }
            shapes = await WorldShapes.byCode.value
            await load()
        }
        .sheet(item: $selected, onDismiss: openPending) { selection in
            CountrySheet(
                code: selection.code, country: world?.country(selection.code), trips: trips, canEdit: canEdit,
                setVisited: { await setVisited(selection.code, $0) },
                open: { tripId in
                    toOpen = tripId
                    selected = nil
                })
        }
        .sheet(isPresented: $adds) {
            NavigationStack {
                CountryPickerView(allowsNone: false) { code in
                    Task { await setVisited(code, true) }
                }
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Cancel") { adds = false }
                    }
                }
            }
        }
        .sheet(item: $locating) { trip in
            NavigationStack {
                CountryPickerView(allowsNone: false) { code in
                    Task { await setCountry(code, of: trip) }
                }
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Cancel") { locating = nil }
                    }
                }
            }
        }
        .navigationDestination(item: $opened) { route in
            TripDetailView(tripId: route.id, initialTitle: route.title)
                .onDisappear { Task { await load() } }
        }
    }

    // MARK: Lists

    private var counters: some View {
        HStack(spacing: 16) {
            ForEach(Self.lists, id: \.status) { list in
                let count = countries(list.status).count
                HStack(spacing: 5) {
                    RoundedRectangle(cornerRadius: 3).fill(list.status.color).frame(width: 10, height: 10)
                        .accessibilityHidden(true)
                    Text(count, format: .number).font(.title3.bold())
                    Text(list.word).font(.subheadline)
                }
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("world.count.\(list.status.rawValue)")
            }
        }
        .lineLimit(1)
        .minimumScaleFactor(0.7)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func countries(_ status: TripWorld.Status) -> [TripWorld.Country] {
        (world?.countries ?? []).filter { $0.status == status }
            .sorted { Countries.name($0.code).localizedStandardCompare(Countries.name($1.code)) == .orderedAscending }
    }

    private func row(_ country: TripWorld.Country) -> some View {
        let names = trips.filter { country.tripIds.contains($0.id) }.map(\.name)
        let detail = names.isEmpty ? (country.manual ? String(localized: "Added by hand") : "") : names.joined(separator: ", ")
        return Button {
            selected = Selection(code: country.code)
        } label: {
            HStack(spacing: 10) {
                RoundedRectangle(cornerRadius: 3).fill(country.status.color).frame(width: 10, height: 10)
                    .accessibilityHidden(true)
                Text(verbatim: Countries.name(country.code))
                Spacer()
                Text(verbatim: detail).font(.subheadline).foregroundStyle(.secondary).lineLimit(1)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("world.row.\(country.code)")
    }

    @ViewBuilder
    private var withoutCountry: some View {
        let list = trips.filter { world?.withoutCountry.contains($0.id) == true }
        if !list.isEmpty {
            Section("Trips without a country") {
                ForEach(list) { trip in
                    HStack {
                        Text(verbatim: "\(trip.displayEmoji) \(trip.name)")
                        Spacer()
                        if canEdit {
                            Button("Set the country") { locating = trip }
                                .buttonStyle(.borderless)
                                .accessibilityIdentifier("world.setCountry.\(trip.name)")
                        }
                    }
                }
            }
        }
    }

    // MARK: Changes

    private func openPending() {
        guard let tripId = toOpen else { return }
        toOpen = nil
        opened = TripRoute(id: tripId, title: trips.first { $0.id == tripId }.map(TripRoute.title) ?? "")
    }

    private func load() async {
        guard canEdit else { return }
        await session.run { api in
            world = try await TripWorld.load(api)
        }
    }

    private func setVisited(_ code: String, _ visited: Bool) async {
        await session.run { api in
            world = try await TripWorld.load(api, visited ? "PUT" : "DELETE", code: code)
        }
    }

    private func setCountry(_ code: String, of trip: Trip) async {
        if await TripDetailModel(tripId: trip.id, session: session).send("PATCH", "", ["countryCode": JSONValue.string(code)]) {
            await load()
        }
    }
}

/// The trips of one country, and the "already visited" tick.
private struct CountrySheet: View {
    let code: String
    let country: TripWorld.Country?
    let trips: [Trip]
    let canEdit: Bool
    let setVisited: (Bool) async -> Void
    let open: (String) -> Void

    @Environment(\.dismiss) private var dismiss

    /// Visited through a finished trip: the tick cannot undo that.
    private var fromTrip: Bool { country?.status == .visited && country?.manual == false }

    var body: some View {
        NavigationStack {
            List {
                let list = trips.filter { country?.tripIds.contains($0.id) == true }
                if !list.isEmpty {
                    Section("Trips") {
                        ForEach(list) { trip in
                            Button {
                                open(trip.id)
                            } label: {
                                Text(verbatim: "\(trip.displayEmoji) \(trip.name)").frame(maxWidth: .infinity, alignment: .leading)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                Section {
                    Toggle("Already visited", isOn: Binding(
                        get: { fromTrip || country?.manual == true },
                        set: { value in Task { await setVisited(value) } }
                    ))
                    .disabled(!canEdit || fromTrip)
                    .accessibilityIdentifier("world.visited")
                } footer: {
                    if fromTrip { Text("Visited during a trip.") }
                }
            }
            .navigationTitle(Text(verbatim: Countries.name(code)))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("OK") { dismiss() }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }
}
