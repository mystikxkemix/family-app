import SwiftUI

/// Things to see and do, grouped by stop.
struct TripSightsTab: View {
    let model: TripDetailModel
    let detail: TripDetail

    private struct Editing: Identifiable {
        let sight: TripSight?
        let stopId: String
        var id: String { sight?.id ?? "new-\(stopId)" }
    }

    @State private var editing: Editing?

    private var groups: [(id: String, name: String, sights: [TripSight])] {
        var groups = detail.stops.map { stop in
            (id: stop.id, name: stop.name, sights: detail.sights.filter { $0.stopId == stop.id })
        }
        let loose = detail.sights.filter { sight in !detail.stops.contains { $0.id == sight.stopId } }
        if !loose.isEmpty {
            groups.append((id: "", name: String(localized: "Not tied to a stop"), sights: loose))
        }
        return groups.filter { !$0.sights.isEmpty }
    }

    var body: some View {
        List {
            if let date = model.offlineDate { TripOfflineSection(date: date) }
            ForEach(groups, id: \.id) { group in
                Section(group.name) {
                    ForEach(group.sights) { sight in
                        TripSightRow(model: model, detail: detail, sight: sight) {
                            editing = Editing(sight: sight, stopId: sight.stopId)
                        }
                    }
                }
            }
            if model.canEdit {
                Section {
                    Button("Add a thing to see", systemImage: "plus") {
                        editing = Editing(sight: nil, stopId: detail.stops.first?.id ?? "")
                    }
                    .accessibilityIdentifier("trip.addSight")
                }
            }
        }
        .readableContentWidth()
        .overlay {
            if detail.sights.isEmpty {
                ContentUnavailableView {
                    Label("Nothing to see yet", systemImage: "binoculars")
                } description: {
                    Text("Keep the museums, walks and restaurants you want to try there.")
                }
                .allowsHitTesting(false)
            }
        }
        .sheet(item: $editing) { target in
            NavigationStack {
                SightEditor(model: model, sight: target.sight, stopId: target.stopId, cancel: { editing = nil }) { editing = nil }
            }
        }
    }
}

private struct TripSightRow: View {
    let model: TripDetailModel
    let detail: TripDetail
    let sight: TripSight
    let edit: () -> Void

    private var days: [String] {
        detail.trip.status == .idea ? [] : TripDay.days(from: detail.trip.startDate, to: detail.trip.endDate)
    }

    private var facts: String {
        var facts: [String] = []
        if let minutes = sight.durationMinutes { facts.append(TripDuration.text(minutes)) }
        if let price = sight.priceCents {
            facts.append(price == 0 ? String(localized: "Free") : TripMoney.text(price))
        }
        return facts.joined(separator: " · ")
    }

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: sight.category.symbol)
                .font(.title3)
                .foregroundStyle(.tint)
                .frame(width: 28)
                .accessibilityLabel(Text(sight.category.title))
            VStack(alignment: .leading, spacing: 4) {
                Text(sight.name).font(.headline)
                if !facts.isEmpty {
                    Text(verbatim: facts).font(.subheadline).foregroundStyle(.secondary)
                }
                HStack(spacing: 6) {
                    if sight.needsBooking {
                        sight.booked ? TripTag(text: "Booked", color: .green) : TripTag(text: "To book", color: .orange)
                    }
                    if !days.isEmpty { dayMenu }
                }
                TripHeart(
                    userIds: sight.interestedUserIds, myId: model.myId,
                    names: sight.interestedUserIds.map(model.memberName).formatted(.list(type: .and)),
                    enabled: model.canEdit
                ) { interested in
                    Task { await model.send("PATCH", "sights/\(sight.id)", ["interested": JSONValue.bool(interested)]) }
                }
            }
            Spacer(minLength: 0)
        }
        .contentShape(Rectangle())
        .onTapGesture { if model.canEdit { edit() } }
        .swipeActions {
            if model.canEdit {
                Button("Delete", systemImage: "trash", role: .destructive) {
                    Task { await model.send("DELETE", "sights/\(sight.id)") }
                }
                Button("Edit", systemImage: "pencil", action: edit).tint(.accentColor)
            }
        }
        .contextMenu {
            if model.canEdit {
                Button("Edit", systemImage: "pencil", action: edit)
                Button("Delete", systemImage: "trash", role: .destructive) {
                    Task { await model.send("DELETE", "sights/\(sight.id)") }
                }
            }
            if let url = TripLinks.web(sight.url) {
                Link(destination: url) { Label("Open website", systemImage: "safari") }
            }
            if !sight.address.isEmpty, let url = TripLinks.maps([sight.name, sight.address]) {
                Link(destination: url) { Label("Open in Maps", systemImage: "map") }
            }
        }
    }

    private var dayMenu: some View {
        TripDayMenu(model: model, sight: sight, days: days)
    }
}

/// Places a sight on a day of the trip, or takes it off.
struct TripDayMenu: View {
    let model: TripDetailModel
    let sight: TripSight
    let days: [String]

    var body: some View {
        Menu {
            Picker("Day", selection: Binding(
                get: { sight.date },
                set: { day in Task { await model.send("PATCH", "sights/\(sight.id)", ["date": JSONValue.string(day)]) } }
            )) {
                Text("To place").tag("")
                ForEach(days, id: \.self) { Text(verbatim: TripDay.short($0)).tag($0) }
            }
        } label: {
            HStack(spacing: 4) {
                Image(systemName: "calendar")
                Text(verbatim: sight.date.isEmpty ? String(localized: "Place on a day") : TripDay.short(sight.date))
            }
            .font(.caption.weight(.semibold))
        }
        .buttonStyle(.bordered)
        .controlSize(.small)
        .disabled(!model.canEdit)
        .accessibilityIdentifier("sight.place.\(sight.name)")
    }
}
