import SwiftUI

/// The journeys and stops in order, with what is still missing and a map.
struct TripStepsTab: View {
    let model: TripDetailModel
    let detail: TripDetail
    let plan: () -> Void

    @State private var editingStop: StopEditor.Target?
    @State private var reordering = false
    @State private var openedStay: TripStop?
    @State private var openedLeg: TripLeg?
    @State private var showsOthers: TripRoute?
    @State private var deleting: TripStop?

    private var trip: Trip { detail.trip }

    var body: some View {
        List {
            if let date = model.offlineDate { TripOfflineSection(date: date) }
            header
            if !detail.missing.isEmpty { missing }
            if TripMapView.hasPlaces(detail) {
                Section {
                    NavigationLink {
                        TripMapView(detail: detail)
                            .navigationTitle("Map")
                            .navigationBarTitleDisplayMode(.inline)
                    } label: {
                        TripMapView(detail: detail)
                            .allowsHitTesting(false)
                            .frame(height: 180)
                    }
                    .listRowInsets(EdgeInsets(top: 0, leading: 0, bottom: 0, trailing: 12))
                    .accessibilityLabel(Text("Map"))
                    .accessibilityIdentifier("trip.map")
                }
            }
            steps
            if !detail.otherJourneys.isEmpty {
                Section("Other journeys") {
                    ForEach(detail.otherJourneys) { option in
                        Button {
                            showsOthers = TripRoute(id: "\(option.fromStopId)_\(option.toStopId)")
                        } label: {
                            Label {
                                Text(verbatim: "\(option.name) · \(model.journeyName(from: option.fromStopId, to: option.toStopId))")
                            } icon: {
                                Image(systemName: option.mode.symbol)
                            }
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            if model.canEdit {
                Section {
                    Button("Add a stop", systemImage: "plus") { editingStop = .create }
                        .accessibilityIdentifier("trip.addStop")
                    if detail.stops.count > 1 {
                        Button("Reorder stops", systemImage: "arrow.up.arrow.down") { reordering = true }
                            .accessibilityIdentifier("trip.reorder")
                    }
                }
            }
        }
        .readableContentWidth()
        .sheet(item: $editingStop) { target in
            StopEditor(model: model, target: target)
        }
        .sheet(isPresented: $reordering) {
            StopOrderSheet(model: model)
        }
        .navigationDestination(item: $openedStay) { stop in
            StayComparisonView(model: model, stopId: stop.id)
        }
        .navigationDestination(item: $openedLeg) { leg in
            TransportComparisonView(model: model, from: leg.fromStopId, to: leg.toStopId)
        }
        .navigationDestination(item: $showsOthers) { route in
            let ends = route.id.split(separator: "_", omittingEmptySubsequences: false).map(String.init)
            TransportComparisonView(model: model, from: ends[0], to: ends.count > 1 ? ends[1] : "")
        }
        .confirmationDialog(
            "Delete this stop?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            titleVisibility: .visible, presenting: deleting
        ) { stop in
            Button("Delete stop", role: .destructive) {
                Task { await model.send("DELETE", "stops/\(stop.id)") }
            }
        } message: { _ in
            Text("Its stays and journeys are deleted. Things to see are kept.")
        }
    }

    private var header: some View {
        Section {
            if !trip.imageUrl.isEmpty {
                TripBanner(trip: trip, height: 150).listRowInsets(EdgeInsets())
            }
            if trip.status != .idea && !trip.startDate.isEmpty {
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: TripDay.range(trip.startDate, trip.endDate)).font(.headline)
                    Text(verbatim: "\(String(localized: "\(trip.nights) nights")) · \(String(localized: "\(trip.travellers) travellers"))")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
            } else {
                VStack(alignment: .leading, spacing: 6) {
                    let facts = [trip.duration, trip.budgetCents.map { TripMoney.text($0) } ?? ""].filter { !$0.isEmpty }
                    if !facts.isEmpty { Text(verbatim: facts.joined(separator: " · ")).font(.headline) }
                    if !trip.months.isEmpty { TripMonthStrip(months: trip.months) }
                }
                if model.canEdit && trip.status == .idea {
                    Button("Plan", systemImage: "calendar.badge.plus", action: plan)
                        .accessibilityIdentifier("trip.plan")
                }
            }
            if !trip.note.isEmpty {
                Text(trip.note).font(.subheadline)
            }
            ForEach(trip.links, id: \.self) { link in
                if let url = TripLinks.web(link.url) {
                    Link(destination: url) {
                        Label(link.label.isEmpty ? url.host() ?? link.url : link.label, systemImage: "link")
                            .lineLimit(1)
                    }
                }
            }
        }
    }

    // MARK: Missing

    private var missing: some View {
        Section("What is missing") {
            ForEach(detail.missing, id: \.self) { item in
                missingRow(item)
            }
        }
    }

    @ViewBuilder
    private func missingRow(_ item: TripMissing) -> some View {
        let text: String = switch item.kind {
        case .stay: String(localized: "Where to sleep in \(detail.stop(item.stopId)?.name ?? item.name)")
        case .transport:
            String(localized: "How to travel: \(detail.legs.first { $0.key == item.legKey }.map { model.journeyName(from: $0.fromStopId, to: $0.toStopId) } ?? item.name)")
        case .booking: String(localized: "To book: \(item.name)")
        case .sightDate: String(localized: "Move to another day: \(item.name)")
        case .unknown: item.name
        }
        let subtitle: String? = (item.kind == .stay || item.kind == .transport) && item.optionCount > 0
            ? String(localized: "\(item.optionCount) options") : nil
        Button {
            switch item.kind {
            case .stay: openedStay = detail.stop(item.stopId)
            case .transport: openedLeg = detail.legs.first { $0.key == item.legKey }
            default: break
            }
        } label: {
            HStack {
                Image(systemName: "exclamationmark.circle").foregroundStyle(.orange)
                VStack(alignment: .leading) {
                    Text(verbatim: text).foregroundStyle(.primary)
                    if let subtitle { Text(verbatim: subtitle).font(.caption).foregroundStyle(.secondary) }
                }
                Spacer()
                if item.kind == .stay || item.kind == .transport {
                    Image(systemName: "chevron.right").font(.footnote.bold()).foregroundStyle(.tertiary)
                }
            }
            .contentShape(Rectangle())
        }
        // Plain: a tinted list button would colour the whole line.
        .buttonStyle(.plain)
    }

    // MARK: Steps

    @ViewBuilder
    private var steps: some View {
        if detail.stops.isEmpty {
            Section {
                Text("Add the cities in the order you will visit them.")
                    .foregroundStyle(.secondary)
            }
        } else {
            Section("Steps") {
                ForEach(Array(detail.stops.enumerated()), id: \.element.id) { index, stop in
                    if let leg = detail.legs.first(where: { $0.toStopId == stop.id }) {
                        legRow(leg)
                    }
                    stopRow(stop, number: index + 1)
                }
                if let last = detail.legs.last, last.toStopId.isEmpty {
                    legRow(last)
                }
            }
        }
    }

    private func legRow(_ leg: TripLeg) -> some View {
        let selected = detail.option(leg.selectedOptionId)
        let name = model.journeyName(from: leg.fromStopId, to: leg.toStopId)
        var facts: [String] = []
        if !leg.date.isEmpty { facts.append(TripDay.short(leg.date)) }
        if let selected {
            facts.append(selected.name)
            if !selected.departTime.isEmpty { facts.append(TripDay.time(selected.departTime)) }
            if let price = selected.priceCents { facts.append(TripMoney.text(price)) }
        } else if leg.optionCount > 0 {
            facts.append(String(localized: "\(leg.optionCount) options"))
        }
        return Button {
            openedLeg = leg
        } label: {
            HStack(spacing: 12) {
                Image(systemName: selected?.mode.symbol ?? "arrow.down")
                    .frame(width: 28)
                    .foregroundStyle(.secondary)
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: name).font(.subheadline.weight(.semibold))
                    if !facts.isEmpty {
                        Text(verbatim: facts.joined(separator: " · ")).font(.caption).foregroundStyle(.secondary)
                    }
                }
                Spacer()
                TripTag.slot(selected, options: leg.optionCount)
                Image(systemName: "chevron.right").font(.footnote.bold()).foregroundStyle(.tertiary)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("trip.leg.\(name)")
    }

    private func stopRow(_ stop: TripStop, number: Int) -> some View {
        let stay = detail.selectedStay(of: stop.id)
        let options = detail.stays(of: stop.id).count
        var dates: [String] = []
        if !stop.arriveDate.isEmpty && trip.status != .idea {
            dates.append("\(TripDay.compact(stop.arriveDate)) – \(TripDay.compact(stop.leaveDate))")
        }
        dates.append(String(localized: "\(stop.nights) nights"))
        return VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Text(verbatim: "\(number)")
                    .font(.footnote.bold())
                    .foregroundStyle(.white)
                    .frame(width: 24, height: 24)
                    .background(Color.accentColor, in: Circle())
                VStack(alignment: .leading, spacing: 2) {
                    Text(stop.name).font(.title3.bold())
                    Text(verbatim: dates.joined(separator: " · ")).font(.subheadline).foregroundStyle(.secondary)
                    if !stop.note.isEmpty {
                        Text(stop.note).font(.caption).foregroundStyle(.secondary)
                    }
                }
                Spacer()
            }
            if stop.nights > 0 || options > 0 {
                Button {
                    openedStay = stop
                } label: {
                    HStack {
                        Image(systemName: "bed.double").foregroundStyle(.secondary)
                        Text(verbatim: stay?.name ?? (options > 0
                            ? String(localized: "\(options) options") : String(localized: "No place to sleep yet")))
                            .lineLimit(1)
                        Spacer()
                        TripTag.slot(stay, options: options)
                        Image(systemName: "chevron.right").font(.footnote.bold()).foregroundStyle(.tertiary)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("trip.stay.\(stop.name)")
            }
            if model.canEdit {
                Stepper(value: Binding(
                    get: { stop.nights },
                    set: { nights in Task { await model.send("PATCH", "stops/\(stop.id)", ["nights": JSONValue.int(nights)]) } }
                ), in: 0...60) {
                    Text("Nights: \(stop.nights)").font(.subheadline)
                }
                .padding(.top, 4)
                .accessibilityIdentifier("trip.nights.\(stop.name)")
            }
        }
        .padding(.vertical, 4)
        .swipeActions {
            if model.canEdit {
                Button("Delete", systemImage: "trash") { deleting = stop }.tint(.red)
                Button("Edit", systemImage: "pencil") { editingStop = .edit(stop) }.tint(.accentColor)
            }
        }
        .contextMenu {
            if model.canEdit {
                Button("Edit", systemImage: "pencil") { editingStop = .edit(stop) }
                if number > 1 {
                    Button("Move up", systemImage: "arrow.up") { move(stop, by: -1) }
                }
                if number < detail.stops.count {
                    Button("Move down", systemImage: "arrow.down") { move(stop, by: 1) }
                }
                Button("Delete", systemImage: "trash", role: .destructive) { deleting = stop }
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("trip.stop.\(stop.name)")
    }

    private func move(_ stop: TripStop, by offset: Int) {
        var ids = detail.stops.map(\.id)
        guard let index = ids.firstIndex(of: stop.id), ids.indices.contains(index + offset) else { return }
        ids.swapAt(index, index + offset)
        Task { await model.send("PUT", "stops/order", OrderBody(ids: ids)) }
    }
}
