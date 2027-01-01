import SwiftUI

/// Upcoming shared events, grouped by day.
struct EventsView: View {
    @Environment(AppSession.self) private var session
    @State private var events: [FamilyEvent] = []
    @State private var hasLoaded = false
    @State private var editing: EventEditor.Target?
    @State private var calendarEvent: FamilyEvent?
    /// Planned trips and free cancellation dates, read only.
    @State private var tripEntries: [TripCalendarEntry] = []
    @State private var openedTrip: TripRoute?

    private struct Day {
        let day: Date
        var events: [FamilyEvent] = []
        var trips: [TripCalendarEntry] = []
    }

    /// Events grouped by the day they start, soonest first, with the trip
    /// entries of the same days. A trip already started shows today.
    private var days: [Day] {
        let calendar = Calendar.current
        var days: [Date: Day] = [:]
        for event in events {
            let day = calendar.startOfDay(for: event.startsAt)
            days[day, default: Day(day: day)].events.append(event)
        }
        let today = TripDay.today
        for entry in tripEntries {
            let last = entry.kind == .trip ? entry.endDate : entry.startDate
            guard entry.kind != .unknown, last >= today, let date = TripDay.date(max(entry.startDate, today)) else { continue }
            let day = calendar.startOfDay(for: date)
            days[day, default: Day(day: day)].trips.append(entry)
        }
        return days.keys.sorted().compactMap { key in
            var day = days[key]
            day?.events.sort { $0.startsAt < $1.startsAt }
            return day
        }
    }

    var body: some View {
        TabNavigationStack {
            List {
                ForEach(days, id: \.day) { day in
                    Section {
                        ForEach(day.trips, id: \.self) { entry in
                            TripEventRow(entry: entry)
                                .contentShape(Rectangle())
                                .onTapGesture { openedTrip = TripRoute(id: entry.tripId) }
                                .accessibilityElement(children: .combine)
                                .accessibilityAddTraits(.isButton)
                                .accessibilityIdentifier("events.trip.\(entry.title)")
                        }
                        ForEach(day.events) { event in
                            EventRow(event: event)
                                .contentShape(Rectangle())
                                .onTapGesture { editing = .edit(event) }
                                .swipeActions {
                                    Button("Delete", systemImage: "trash", role: .destructive) { delete(event) }
                                }
                                .swipeActions(edge: .leading) {
                                    Button("Add to my calendar", systemImage: "calendar.badge.plus") { calendarEvent = event }
                                        .tint(.blue)
                                }
                                .contextMenu {
                                    Button("Add to my calendar", systemImage: "calendar.badge.plus") { calendarEvent = event }
                                }
                        }
                    } header: {
                        Text(day.day, format: .dateTime.weekday(.wide).day().month(.wide))
                    }
                }
            }
            .readableContentWidth()
            .navigationTitle("Events")
            .overlay {
                if hasLoaded && days.isEmpty {
                    ContentUnavailableView {
                        Label("No upcoming events", systemImage: "calendar")
                    } description: {
                        Text("Add a dinner, a trip, a birthday...")
                    } actions: {
                        Button("New event") { editing = .create }
                            .buttonStyle(.borderedProminent)
                    }
                }
            }
            .toolbar {
                ToolbarItem(placement: .primaryAction) {
                    Button("New event", systemImage: "plus") { editing = .create }
                        .accessibilityIdentifier("toolbar.add")
                        .keyboardShortcut("n", modifiers: .command)
                }
                ToolbarItem(placement: .secondaryAction) {
                    WideRefreshButton { await load() }
                }
            }
            .navigationDestination(item: $openedTrip) { route in
                TripDetailView(tripId: route.id)
            }
            .sheet(item: $editing) { target in
                EventEditor(target: target) { await load() }
            }
            .sheet(item: $calendarEvent) { event in
                AddToCalendarView(event: event)
                    .ignoresSafeArea()
            }
            .refreshable { await load() }
            .task { await load() }
            .onFamilyDataChanged { await load() }
        }
    }

    private func load() async {
        await session.run { api in
            // From the start of today, so today's past events stay visible.
            let from = Calendar.current.startOfDay(for: .now)
            events = try await api.get("events", query: [URLQueryItem(name: "from", value: from.formatted(.iso8601))])
            hasLoaded = true
        }
        await loadTrips()
    }

    /// Silent: without this route (older server, no network) the events show as before.
    private func loadTrips() async {
        guard let api = session.api,
              let entries: LossyList<TripCalendarEntry> = try? await api.get("trips/calendar")
        else { return }
        tripEntries = entries.elements
    }

    private func delete(_ event: FamilyEvent) {
        events.removeAll { $0.id == event.id }
        Task { await session.run { api in try await api.delete("events/\(event.id)") } }
    }
}

private struct TripEventRow: View {
    let entry: TripCalendarEntry

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: entry.kind == .cancelBy ? "exclamationmark.circle" : "suitcase")
                .foregroundStyle(entry.kind == .cancelBy ? Color.orange : Color.accentColor)
                .frame(minWidth: 64, alignment: .leading)
            VStack(alignment: .leading, spacing: 2) {
                if entry.kind == .cancelBy {
                    Text("Free cancellation ends: \(entry.title)").font(.headline)
                } else {
                    Text(entry.title).font(.headline)
                    Text(verbatim: TripDay.range(entry.startDate, entry.endDate))
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            }
            Spacer()
            Image(systemName: "chevron.right").font(.footnote.bold()).foregroundStyle(.tertiary)
        }
        .padding(.vertical, 2)
    }
}

private struct EventRow: View {
    let event: FamilyEvent
    @Environment(AppSession.self) private var session

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Group {
                if event.allDay {
                    Text("All day")
                } else {
                    Text(event.startsAt, format: .dateTime.hour().minute())
                }
            }
            .font(.subheadline.monospacedDigit())
            .foregroundStyle(.secondary)
            // "10:00 PM" must stay on one line; the column grows if needed.
            .lineLimit(1)
            .fixedSize()
            .frame(minWidth: 64, alignment: .leading)

            VStack(alignment: .leading, spacing: 2) {
                Text(event.title).font(.headline)
                if !event.location.isEmpty {
                    Label(event.location, systemImage: "mappin.and.ellipse")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
                Text("Added by \(session.memberName(id: event.createdBy))")
                    .font(.caption)
                    .foregroundStyle(.tertiary)
            }
        }
        .padding(.vertical, 2)
    }
}

/// Creates or edits an event.
struct EventEditor: View {
    enum Target: Identifiable {
        case create
        case edit(FamilyEvent)

        var id: String {
            switch self {
            case .create: "new"
            case .edit(let event): event.id
            }
        }
    }

    let target: Target
    let onSave: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var title = ""
    @State private var allDay = false
    @State private var startsAt = Self.nextHour()
    @State private var hasEnd = false
    @State private var endsAt = Self.nextHour().addingTimeInterval(3600)
    @State private var location = ""
    @State private var notes = ""
    @State private var isSaving = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Title", text: $title)
                        .accessibilityIdentifier("editor.name")
                    TextField("Location", text: $location)
                }
                Section {
                    Toggle("All day", isOn: $allDay)
                    DatePicker("Starts", selection: $startsAt, displayedComponents: allDay ? .date : [.date, .hourAndMinute])
                    Toggle("End time", isOn: $hasEnd)
                    if hasEnd {
                        DatePicker("Ends", selection: $endsAt, in: startsAt..., displayedComponents: allDay ? .date : [.date, .hourAndMinute])
                    }
                }
                Section {
                    TextField("Notes", text: $notes, axis: .vertical)
                        .lineLimit(3...8)
                }
            }
            .navigationTitle(isNew ? "New event" : "Edit event")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", action: save)
                        .accessibilityIdentifier("editor.save")
                        .disabled(title.trimmingCharacters(in: .whitespaces).isEmpty || isSaving)
                }
            }
            .onChange(of: startsAt) { _, newStart in
                if endsAt < newStart { endsAt = newStart.addingTimeInterval(3600) }
            }
            .onAppear(perform: fill)
        }
    }

    private var isNew: Bool {
        if case .create = target { return true }
        return false
    }

    private func fill() {
        guard case .edit(let event) = target else { return }
        title = event.title
        allDay = event.allDay
        startsAt = event.startsAt
        hasEnd = event.endsAt != nil
        endsAt = event.endsAt ?? event.startsAt.addingTimeInterval(3600)
        location = event.location
        notes = event.notes
    }

    private func save() {
        isSaving = true
        let calendar = Calendar.current
        // An all-day event is stored at the start of its day (local time).
        let start = allDay ? calendar.startOfDay(for: startsAt) : startsAt
        var body: JSONBody = [
            "title": .string(title),
            "startsAt": .date(start),
            "allDay": .bool(allDay),
            "location": .string(location),
            "notes": .string(notes),
        ]
        if hasEnd {
            body["endsAt"] = .date(allDay ? calendar.startOfDay(for: endsAt) : endsAt)
        } else if !isNew {
            body["clearEnd"] = .bool(true)
        }
        Task {
            let saved = await session.run { api in
                switch target {
                case .create:
                    let _: FamilyEvent = try await api.post("events", body)
                case .edit(let event):
                    let _: FamilyEvent = try await api.patch("events/\(event.id)", body)
                }
            }
            isSaving = false
            if saved {
                await onSave()
                dismiss()
            }
        }
    }

    private static func nextHour() -> Date {
        let calendar = Calendar.current
        let hour = calendar.dateInterval(of: .hour, for: .now)?.end ?? .now
        return hour
    }
}
