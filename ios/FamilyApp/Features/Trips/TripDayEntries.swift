import SwiftUI

/// One line of a day: a journey, an arrival or a sight.
struct TripDayEntry: Identifiable {
    enum Source {
        case journey(TripOption?, TripLeg)
        case arrival(TripOption?, TripStop)
        case sight(TripSight)
    }

    let id: String
    /// "HH:MM", empty without time.
    let time: String
    let source: Source

    /// The entries of a day: journeys at their departure time, the arrival at
    /// the stay, then the sights, by time (those without time last).
    static func entries(of day: String, in detail: TripDetail) -> [TripDayEntry] {
        var entries: [TripDayEntry] = []
        for leg in detail.legs where leg.date == day {
            let option = detail.option(leg.selectedOptionId)
            entries.append(TripDayEntry(id: "leg-\(leg.key)", time: option?.departTime ?? "", source: .journey(option, leg)))
        }
        for stop in detail.stops where stop.arriveDate == day && stop.nights > 0 {
            let stay = detail.selectedStay(of: stop.id)
            let arrival = detail.legs.first { $0.toStopId == stop.id }.flatMap { detail.option($0.selectedOptionId) }
            entries.append(TripDayEntry(id: "stop-\(stop.id)", time: arrival?.arriveTime ?? "", source: .arrival(stay, stop)))
        }
        for sight in detail.sights where sight.date == day {
            entries.append(TripDayEntry(id: "sight-\(sight.id)", time: sight.time, source: .sight(sight)))
        }
        // A stable sort: without time, the order above is kept, at the end.
        return entries.enumerated()
            .sorted { a, b in
                let left = a.element.time.isEmpty ? "99" : a.element.time
                let right = b.element.time.isEmpty ? "99" : b.element.time
                return left == right ? a.offset < b.offset : left < right
            }
            .map(\.element)
    }

    /// The stop where that night is spent, or the last one of the trip.
    static func stop(of day: String, in detail: TripDetail) -> TripStop? {
        detail.stops.first { !$0.arriveDate.isEmpty && $0.arriveDate <= day && day < $0.leaveDate }
            ?? detail.stops.last { !$0.arriveDate.isEmpty && $0.leaveDate == day }
    }
}

struct TripDayEntryRow: View {
    let model: TripDetailModel
    let entry: TripDayEntry
    /// Shows the "done" check of sights (today view).
    var checkable = false

    private var title: String {
        switch entry.source {
        case .journey(let option, let leg):
            let name = model.journeyName(from: leg.fromStopId, to: leg.toStopId)
            return option.map { "\(name) · \($0.name)" } ?? String(localized: "\(name): journey to choose")
        case .arrival(let stay, let stop):
            return stay.map { String(localized: "Arrival: \($0.name)") } ?? String(localized: "Place to sleep in \(stop.name) to choose")
        case .sight(let sight):
            return sight.name
        }
    }

    private var symbol: String {
        switch entry.source {
        case .journey(let option, _): option?.mode.symbol ?? "arrow.right"
        case .arrival: "bed.double"
        case .sight(let sight): sight.category.symbol
        }
    }

    private var files: [TripFile] {
        guard let detail = model.detail else { return [] }
        switch entry.source {
        case .journey(let option, _): return option.map { detail.files(optionId: $0.id) } ?? []
        case .arrival(let stay, _): return stay.map { detail.files(optionId: $0.id) } ?? []
        case .sight(let sight): return detail.files(sightId: sight.id)
        }
    }

    private var isDone: Bool {
        if case .sight(let sight) = entry.source { return sight.done }
        return false
    }

    var body: some View {
        HStack(spacing: 10) {
            Text(verbatim: entry.time.isEmpty ? "—" : TripDay.time(entry.time))
                .font(.subheadline.monospacedDigit())
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .fixedSize()
                .frame(minWidth: 52, alignment: .leading)
            Image(systemName: symbol)
                .frame(width: 24)
                .foregroundStyle(.tint)
            Text(verbatim: title)
                .strikethrough(isDone)
                .foregroundStyle(isDone ? .secondary : .primary)
            Spacer(minLength: 0)
            TripTicketButton(model: model, files: files, identifier: title)
            if checkable, case .sight(let sight) = entry.source {
                Button {
                    Task { await model.send("PATCH", "sights/\(sight.id)", ["done": JSONValue.bool(!sight.done)]) }
                } label: {
                    Image(systemName: sight.done ? "checkmark.circle.fill" : "circle").font(.title3)
                }
                .buttonStyle(.borderless)
                .disabled(!model.canEdit)
                .accessibilityLabel(Text("Done"))
                .accessibilityValue(Text(verbatim: sight.name))
                .accessibilityAddTraits(sight.done ? .isSelected : [])
                .accessibilityIdentifier("sight.done.\(sight.name)")
            }
        }
    }
}
