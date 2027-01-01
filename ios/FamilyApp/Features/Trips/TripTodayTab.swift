import SwiftUI

/// What matters today, while travelling.
struct TripTodayTab: View {
    let model: TripDetailModel
    let detail: TripDetail

    private var today: String { TripDay.today }
    private var entries: [TripDayEntry] { TripDayEntry.entries(of: today, in: detail) }
    private var stop: TripStop? { TripDayEntry.stop(of: today, in: detail) }
    private var stay: TripOption? { stop.flatMap { detail.selectedStay(of: $0.id) } }
    private var ideas: [TripSight] { detail.sights.filter { $0.date.isEmpty && $0.stopId == stop?.id } }

    /// The first thing of the day not done and not past.
    private var next: TripDayEntry? {
        let now = TripDay.timeString(.now)
        return entries.first { entry in
            if case .sight(let sight) = entry.source, sight.done { return false }
            return entry.time.isEmpty || entry.time >= now
        }
    }

    var body: some View {
        List {
            if let date = model.offlineDate { TripOfflineSection(date: date) }
            Section {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Day \(TripDay.distance(from: detail.trip.startDate, to: today) + 1) of \(detail.trip.nights + 1)")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                    Text(verbatim: [TripDay.short(today), stop?.name ?? ""].filter { !$0.isEmpty }.joined(separator: ", "))
                        .font(.title2.bold())
                    if let weather = model.weather.day(today, stopId: stop?.id) {
                        TripDayWeatherLabel(day: weather, showsText: true)
                            .padding(.top, 4)
                        TripWeatherCredit()
                    }
                }
            }
            if let next {
                Section("Next") {
                    TripDayEntryRow(model: model, entry: next, checkable: true)
                        .font(.headline)
                }
            }
            Section("Today") {
                if entries.isEmpty {
                    Text("Free day").foregroundStyle(.secondary)
                }
                ForEach(entries.filter { $0.id != next?.id }) { entry in
                    TripDayEntryRow(model: model, entry: entry, checkable: true)
                }
            }
            if let stay {
                Section("Tonight") {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(stay.name).font(.headline)
                        if !stay.address.isEmpty { Text(stay.address).font(.subheadline).foregroundStyle(.secondary) }
                        if !stay.reference.isEmpty {
                            Text("Reference: \(stay.reference)").font(.subheadline).textSelection(.enabled)
                        }
                    }
                    TripTicketButton(model: model, files: detail.files(optionId: stay.id), identifier: "tonight")
                    if let url = TripLinks.phone(stay.phone) {
                        Link(destination: url) { Label("Call", systemImage: "phone") }
                    }
                    if let url = TripLinks.maps([stay.name, stay.address]) {
                        Link(destination: url) { Label("Open in Maps", systemImage: "map") }
                    }
                }
            }
            if !ideas.isEmpty {
                Section("Ideas nearby") {
                    ForEach(ideas) { sight in
                        HStack {
                            Image(systemName: sight.category.symbol).foregroundStyle(.tint).frame(width: 24)
                            Text(sight.name)
                            Spacer()
                            TripDayMenu(
                                model: model, sight: sight,
                                days: TripDay.days(from: detail.trip.startDate, to: detail.trip.endDate))
                        }
                    }
                }
            }
        }
        .readableContentWidth()
    }
}
