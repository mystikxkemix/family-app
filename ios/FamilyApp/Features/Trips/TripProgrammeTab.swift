import SwiftUI

/// One section per day, and the things still to place.
struct TripProgrammeTab: View {
    let model: TripDetailModel
    let detail: TripDetail
    let plan: () -> Void

    private var days: [String] {
        detail.trip.status == .idea ? [] : TripDay.days(from: detail.trip.startDate, to: detail.trip.endDate)
    }

    private var toPlace: [TripSight] { detail.sights.filter { $0.date.isEmpty } }

    var body: some View {
        List {
            if let date = model.offlineDate { TripOfflineSection(date: date) }
            if !days.isEmpty {
                TripWeatherCards(weather: model.weather, stops: detail.stops)
            }
            ForEach(days, id: \.self) { day in
                Section {
                    let entries = TripDayEntry.entries(of: day, in: detail)
                    if entries.isEmpty {
                        Text("Free day").foregroundStyle(.secondary)
                    }
                    ForEach(entries) { entry in
                        TripDayEntryRow(model: model, entry: entry)
                    }
                } header: {
                    let stop = TripDayEntry.stop(of: day, in: detail)
                    HStack {
                        Text(verbatim: TripDay.short(day))
                        Spacer()
                        Text(verbatim: stop?.name ?? "")
                        if let weather = model.weather.day(day, stopId: stop?.id) {
                            TripDayWeatherLabel(day: weather)
                        }
                    }
                }
            }
            if !days.isEmpty && !toPlace.isEmpty {
                Section("To place") {
                    ForEach(toPlace) { sight in
                        HStack {
                            Image(systemName: sight.category.symbol).foregroundStyle(.tint).frame(width: 24)
                            Text(sight.name)
                            Spacer()
                            TripDayMenu(model: model, sight: sight, days: days)
                        }
                    }
                }
            }
        }
        .readableContentWidth()
        .overlay {
            if days.isEmpty {
                ContentUnavailableView {
                    Label("No dates yet", systemImage: "calendar")
                } description: {
                    Text("Plan the trip to build its programme day by day.")
                } actions: {
                    if model.canEdit {
                        Button("Plan", action: plan).buttonStyle(.borderedProminent)
                    }
                }
            }
        }
    }
}
