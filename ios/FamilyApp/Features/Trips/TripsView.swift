import SwiftUI

/// The trips of the household: the next one, the ideas, the others.
struct TripsView: View {
    @Environment(AppSession.self) private var session
    @State private var trips: [Trip] = []
    @State private var hasLoaded = false
    @State private var offlineDate: Date?
    @State private var opened: TripRoute?
    /// The trip to open once the sheet is gone: a push during the dismissal
    /// leaves the navigation bar without its title.
    @State private var toOpen: String?
    @State private var planning: Trip?
    @State private var showsAdd = false
    @State private var deleting: Trip?
    /// Nil with a server without the world map: no button then.
    @State private var world: TripWorld?
    @State private var showsWorld = false

    private var planned: [Trip] { trips.filter { $0.status == .planned } }
    /// The server sorts planned trips by start date: the first one not over.
    private var next: Trip? { planned.first { $0.endDate >= TripDay.today } ?? planned.first }
    private var ideas: [Trip] { trips.filter { $0.status == .idea } }
    private var done: [Trip] { trips.filter { $0.status == .done } }
    private var canEdit: Bool { offlineDate == nil }

    var body: some View {
        TabNavigationStack {
            List {
                if let offlineDate { TripOfflineSection(date: offlineDate) }
                if let next {
                    Section {
                        row(next) { TripHeroCard(trip: next) }
                            .listRowInsets(EdgeInsets())
                    }
                }
                let others = planned.filter { $0.id != next?.id }
                if !others.isEmpty {
                    Section("Also planned") {
                        ForEach(others) { trip in
                            row(trip) { TripLine(trip: trip) }
                        }
                    }
                }
                if !ideas.isEmpty {
                    ForEach(Array(ideas.enumerated()), id: \.element.id) { index, trip in
                        Section {
                            row(trip) {
                                TripIdeaCard(
                                    trip: trip, canEdit: canEdit,
                                    names: trip.interestedUserIds.map(name).formatted(.list(type: .and)),
                                    myId: session.me?.user.id ?? "",
                                    heart: { setInterested(trip, $0) },
                                    plan: { planning = trip })
                            }
                        } header: {
                            if index == 0 { Text("Ideas for later") }
                        }
                    }
                }
                if !done.isEmpty {
                    Section("Past trips") {
                        ForEach(done) { trip in
                            row(trip) { TripLine(trip: trip) }
                        }
                    }
                }
            }
            .listSectionSpacing(.compact)
            .readableContentWidth()
            .navigationTitle("Trips")
            .overlay {
                if hasLoaded && trips.isEmpty {
                    ContentUnavailableView {
                        Label("No trips yet", systemImage: "suitcase")
                    } description: {
                        Text("Keep the places you dream of, then turn one into a trip.")
                    } actions: {
                        if canEdit {
                            Button("New idea") { showsAdd = true }
                                .buttonStyle(.borderedProminent)
                        }
                    }
                }
            }
            .toolbar {
                if world != nil {
                    ToolbarItem(placement: .primaryAction) {
                        Button("World map", systemImage: "globe.europe.africa") { showsWorld = true }
                            .accessibilityIdentifier("trips.worldMap")
                    }
                }
                if canEdit {
                    ToolbarItem(placement: .primaryAction) {
                        Button("Add", systemImage: "plus") { showsAdd = true }
                            .accessibilityIdentifier("toolbar.add")
                            .keyboardShortcut("n", modifiers: .command)
                    }
                }
                ToolbarItem(placement: .secondaryAction) {
                    WideRefreshButton { await load() }
                }
            }
            .navigationDestination(item: $opened) { route in
                TripDetailView(tripId: route.id, initialTitle: route.title)
                    .onDisappear { Task { await load() } }
            }
            .navigationDestination(isPresented: $showsWorld) {
                WorldMapView(initialWorld: world, trips: trips, offlineDate: offlineDate)
                    .onDisappear { Task { await load() } }
            }
            .sheet(isPresented: $showsAdd, onDismiss: openPending) {
                QuickAddSheet(trips: trips) { tripId in
                    await load()
                    toOpen = tripId
                    showsAdd = false
                }
            }
            .sheet(item: $planning, onDismiss: openPending) { trip in
                PlanTripSheet(model: TripDetailModel(tripId: trip.id, session: session), trip: trip) {
                    await load()
                    toOpen = trip.id
                    planning = nil
                }
            }
            .confirmationDialog(
                "Delete this trip?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
                titleVisibility: .visible, presenting: deleting
            ) { trip in
                Button("Delete trip", role: .destructive) { delete(trip) }
            } message: { _ in
                Text("Its stops, options, sights, lists and expenses are deleted too.")
            }
            .refreshable { await load() }
            .task { await load() }
            .onFamilyDataChanged { await load() }
        }
    }

    private func open(_ tripId: String) {
        let title = trips.first { $0.id == tripId }.map(TripRoute.title) ?? ""
        opened = TripRoute(id: tripId, title: title)
    }

    private func openPending() {
        guard let tripId = toOpen else { return }
        toOpen = nil
        open(tripId)
    }

    private func row(_ trip: Trip, @ViewBuilder content: () -> some View) -> some View {
        content()
            .contentShape(Rectangle())
            .onTapGesture { open(trip.id) }
            .accessibilityElement(children: .contain)
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { open(trip.id) }
            .accessibilityIdentifier("trips.row.\(trip.name)")
            .swipeActions(edge: .trailing) {
                if canEdit {
                    Button("Delete", systemImage: "trash") { deleting = trip }
                        .tint(.red)
                }
            }
            .swipeActions(edge: .leading) {
                if canEdit && trip.status == .idea {
                    Button("Plan", systemImage: "calendar.badge.plus") { planning = trip }
                        .tint(.accentColor)
                }
            }
            .contextMenu {
                if canEdit {
                    if trip.status == .idea {
                        Button("Plan", systemImage: "calendar.badge.plus") { planning = trip }
                    }
                    let mine = trip.interestedUserIds.contains(session.me?.user.id ?? "")
                    Button(
                        mine ? LocalizedStringKey("Not for me") : LocalizedStringKey("I want to go"),
                        systemImage: mine ? "heart.slash" : "heart"
                    ) { setInterested(trip, !mine) }
                    Button("Delete", systemImage: "trash", role: .destructive) { deleting = trip }
                }
            }
    }

    private func name(_ id: String) -> String {
        session.member(id: id)?.displayName
            ?? TripsMembers.cached.first { $0.id == id }?.displayName
            ?? String(localized: "Someone")
    }

    private func load() async {
        await session.run { api in
            do {
                let data = try await api.raw("GET", "trips")
                trips = try APIClient.decoder.decode(LossyList<Trip>.self, from: data).elements
                offlineDate = nil
                hasLoaded = true
                TripsCache.write(data, key: TripsCache.listKey)
                if let members = session.me?.members { TripsMembers.save(members) }
                TripsCache.pruneFileTrips(keep: Set(trips.filter { $0.status == .planned }.map(\.id)))
                await loadWorld(api)
                // The planned trips are kept for the journey, even never opened.
                for trip in trips where trip.status == .planned {
                    if let data = try? await api.raw("GET", "trips/\(trip.id)") {
                        TripsCache.write(data, key: trip.id)
                        if let detail = try? APIClient.decoder.decode(TripDetail.self, from: data) {
                            TripFileStore.sync(detail, session: session)
                        }
                    }
                }
            } catch APIError.network(let message) {
                guard let cached = TripsCache.read(TripsCache.listKey),
                      let saved = try? APIClient.decoder.decode(LossyList<Trip>.self, from: cached.data)
                else { throw APIError.network(message) }
                trips = saved.elements
                world = TripWorld.cached
                offlineDate = cached.date
                hasLoaded = true
            }
        }
    }

    private func loadWorld(_ api: APIClient) async {
        do {
            world = try await TripWorld.load(api)
        } catch APIError.server(status: _, code: _, message: _) {
            // An older server: "world" is read as an unknown trip.
            world = nil
            TripsCache.remove(TripWorld.cacheKey)
        } catch {
            world = world ?? TripWorld.cached
        }
    }

    private func setInterested(_ trip: Trip, _ interested: Bool) {
        Task {
            if await TripDetailModel(tripId: trip.id, session: session).send("PATCH", "", ["interested": JSONValue.bool(interested)]) {
                await load()
            }
        }
    }

    private func delete(_ trip: Trip) {
        Task {
            if await TripDetailModel(tripId: trip.id, session: session).delete() {
                withAnimation { trips.removeAll { $0.id == trip.id } }
            }
        }
    }
}

struct TripRoute: Identifiable, Hashable {
    let id: String
    /// Shown until the trip is loaded.
    var title = ""

    static func title(_ trip: Trip) -> String { "\(trip.displayEmoji) \(trip.name)" }
}

/// The next trip, with its countdown.
private struct TripHeroCard: View {
    let trip: Trip

    private var countdown: String {
        let today = TripDay.today
        let days = TripDay.distance(from: today, to: trip.startDate)
        if days > 1 { return String(localized: "in \(days) days") }
        if days == 1 { return String(localized: "Tomorrow") }
        if today <= trip.endDate { return String(localized: "Now") }
        return ""
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            TripBanner(trip: trip, height: 130)
            VStack(alignment: .leading, spacing: 4) {
                Text(trip.name).font(.title2.bold())
                Text(verbatim: [TripDay.range(trip.startDate, trip.endDate), countdown].filter { !$0.isEmpty }.joined(separator: " · "))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                if trip.missingCount > 0 {
                    Label("\(trip.missingCount) things to find", systemImage: "exclamationmark.circle")
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(.orange)
                }
            }
            .padding()
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

/// A short row: another planned trip, or a done one.
private struct TripLine: View {
    let trip: Trip

    var body: some View {
        HStack(spacing: 12) {
            Text(trip.displayEmoji).font(.title2)
            VStack(alignment: .leading, spacing: 2) {
                Text(trip.name).font(.headline)
                if !trip.startDate.isEmpty {
                    Text(verbatim: TripDay.range(trip.startDate, trip.endDate))
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            }
            Spacer()
            Image(systemName: "chevron.right").font(.footnote.bold()).foregroundStyle(.tertiary)
        }
    }
}

private struct TripIdeaCard: View {
    let trip: Trip
    let canEdit: Bool
    let names: String
    let myId: String
    let heart: (Bool) -> Void
    let plan: () -> Void

    private var facts: String {
        var parts = [trip.duration]
        if let budget = trip.budgetCents { parts.append(TripMoney.text(budget)) }
        return parts.filter { !$0.isEmpty }.joined(separator: " · ")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 12) {
                Text(trip.displayEmoji).font(.largeTitle)
                VStack(alignment: .leading, spacing: 2) {
                    Text(trip.name).font(.headline)
                    if !facts.isEmpty {
                        Text(verbatim: facts).font(.subheadline).foregroundStyle(.secondary)
                    }
                }
                Spacer()
                Image(systemName: "chevron.right").font(.footnote.bold()).foregroundStyle(.tertiary)
            }
            if !trip.months.isEmpty { TripMonthStrip(months: trip.months) }
            if !trip.note.isEmpty {
                Text(trip.note).font(.subheadline).foregroundStyle(.secondary).lineLimit(2)
            }
            if !trip.links.isEmpty {
                Label("\(trip.links.count) links", systemImage: "link")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            HStack {
                TripHeart(userIds: trip.interestedUserIds, myId: myId, names: names, enabled: canEdit, toggle: heart)
                Spacer()
                if canEdit {
                    Button("Plan", action: plan)
                        .buttonStyle(.bordered)
                        .accessibilityIdentifier("trips.plan.\(trip.name)")
                }
            }
        }
        .padding(.vertical, 4)
    }
}
