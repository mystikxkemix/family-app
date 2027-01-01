import SwiftUI

/// The places to sleep at one stop, side by side.
struct StayComparisonView: View {
    let model: TripDetailModel
    let stopId: String

    private var stop: TripStop? { model.detail?.stop(stopId) }

    var body: some View {
        OptionListView(
            model: model,
            options: model.detail?.stays(of: stopId) ?? [],
            newTarget: .newStay(stopId: stopId),
            nights: stop?.nights ?? 0,
            emptyTitle: "No place to sleep yet"
        ) {
            if let stop {
                Section {
                    if !stop.arriveDate.isEmpty {
                        Text(verbatim: "\(TripDay.range(stop.arriveDate, stop.leaveDate))")
                    }
                    Text(verbatim: "\(String(localized: "\(stop.nights) nights")) · \(String(localized: "\(model.detail?.trip.travellers ?? 2) travellers"))")
                        .foregroundStyle(.secondary)
                }
            }
        }
        .navigationTitle(Text("Stays in \(stop?.name ?? "")"))
    }
}

/// The ways to do one journey, side by side.
struct TransportComparisonView: View {
    let model: TripDetailModel
    let from: String
    let to: String

    private var date: String {
        model.detail?.legs.first { $0.fromStopId == from && $0.toStopId == to }?.date ?? ""
    }

    var body: some View {
        OptionListView(
            model: model,
            options: model.detail?.transports(from: from, to: to) ?? [],
            newTarget: .newTransport(from: from, to: to),
            nights: 0,
            emptyTitle: "No way to travel yet"
        ) {
            Section {
                if !date.isEmpty {
                    Text(verbatim: TripDay.short(date))
                }
                let a = model.endName(from)
                let b = model.endName(to)
                if let url = TripLinks.googleRoutes(from: a, to: b) {
                    Link(destination: url) { Label("Search routes", systemImage: "map") }
                }
                if let url = TripLinks.rome2rio(from: a, to: b) {
                    Link(destination: url) { Label("Search on Rome2Rio", systemImage: "point.topleft.down.to.point.bottomright.curvepath") }
                }
            }
        }
        .navigationTitle(Text(verbatim: model.journeyName(from: from, to: to)))
    }
}

private struct OptionListView<Header: View>: View {
    let model: TripDetailModel
    let options: [TripOption]
    let newTarget: OptionEditor.Target
    let nights: Int
    let emptyTitle: LocalizedStringKey
    @ViewBuilder let header: Header

    @State private var editing: OptionEditor.Target?
    @State private var booking: TripOption?
    @State private var deleting: TripOption?

    private var cheapest: Int64? {
        let prices = options.compactMap(\.priceCents)
        return prices.count > 1 ? prices.min() : nil
    }

    private var longest: Int { options.compactMap(\.durationMinutes).max() ?? 0 }

    var body: some View {
        List {
            if let date = model.offlineDate { TripOfflineSection(date: date) }
            header
            if options.isEmpty {
                Section {
                    Text(emptyTitle).foregroundStyle(.secondary)
                }
            }
            ForEach(options) { option in
                Section {
                    card(option)
                        .swipeActions {
                            if model.canEdit {
                                Button("Delete", systemImage: "trash") { deleting = option }.tint(.red)
                                Button("Edit", systemImage: "pencil") { editing = .edit(option) }.tint(.accentColor)
                            }
                        }
                        .contextMenu {
                            if model.canEdit {
                                Button("Edit", systemImage: "pencil") { editing = .edit(option) }
                                Button("Delete", systemImage: "trash", role: .destructive) { deleting = option }
                            }
                        }
                }
            }
            if model.canEdit {
                Section {
                    Button("Add an option", systemImage: "plus") { editing = newTarget }
                        .accessibilityIdentifier("options.add")
                }
            }
        }
        .listSectionSpacing(.compact)
        .readableContentWidth()
        .navigationBarTitleDisplayMode(.inline)
        .sheet(item: $editing) { target in
            NavigationStack {
                OptionEditor(model: model, target: target, cancel: { editing = nil }) { editing = nil }
            }
        }
        .sheet(item: $booking) { option in
            BookedSheet(model: model, option: option)
        }
        .confirmationDialog(
            "Delete this option?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            titleVisibility: .visible, presenting: deleting
        ) { option in
            Button("Delete", role: .destructive) {
                Task { await model.send("DELETE", "options/\(option.id)") }
            }
        }
    }

    private func card(_ option: TripOption) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline) {
                if option.kind == .transport {
                    Image(systemName: option.mode.symbol).foregroundStyle(.secondary)
                }
                Text(option.name).font(.headline)
                Spacer()
                if option.status == .booked {
                    TripTag(text: "Booked", color: .green)
                } else if option.status == .chosen {
                    TripTag(text: "Chosen", color: .accentColor)
                }
            }
            HStack(alignment: .firstTextBaseline) {
                if let price = option.priceCents {
                    Text(verbatim: TripMoney.text(price)).font(.title2.bold()).monospacedDigit()
                    if nights > 0 {
                        Text("\(TripMoney.text((price + Int64(nights) / 2) / Int64(nights))) per night")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    if price == cheapest { TripTag(text: "Cheapest", color: .green) }
                } else {
                    Text("No price").foregroundStyle(.secondary)
                }
            }
            if let duration = option.durationMinutes {
                HStack(spacing: 8) {
                    GeometryReader { geometry in
                        Capsule().fill(Color.secondary.opacity(0.15))
                        Capsule().fill(Color.accentColor)
                            .frame(width: geometry.size.width * CGFloat(duration) / CGFloat(max(longest, 1)))
                    }
                    .frame(height: 6)
                    .accessibilityHidden(true)
                    Text(verbatim: TripDuration.text(duration)).font(.subheadline).monospacedDigit()
                }
            }
            ForEach(facts(option), id: \.self) { fact in
                Text(verbatim: fact).font(.subheadline).foregroundStyle(.secondary)
            }
            if let url = TripLinks.web(option.url) {
                Link(destination: url) { Label("Open website", systemImage: "safari") }
                    .font(.subheadline)
                    .buttonStyle(.borderless)
            }
            TripHeart(
                userIds: option.interestedUserIds, myId: model.myId,
                names: option.interestedUserIds.map(model.memberName).formatted(.list(type: .and)),
                enabled: model.canEdit
            ) { interested in
                patch(option, ["interested": .bool(interested)])
            }
            TripTicketButton(model: model, files: model.detail?.files(optionId: option.id) ?? [], identifier: option.name)
            if model.canEdit && option.status == .booked && model.detail?.supportsFiles == true {
                TripAddPDFButton(model: model, target: .option(option.id), identifier: "option.addPDF.\(option.name)")
                    .buttonStyle(.borderless)
                    .font(.subheadline)
            }
            if model.canEdit { actions(option) }
        }
        .padding(.vertical, 4)
    }

    private func facts(_ option: TripOption) -> [String] {
        var facts: [String] = []
        if !option.departTime.isEmpty || !option.arriveTime.isEmpty {
            // An arrow only between two known times.
            facts.append([option.departTime, option.arriveTime].filter { !$0.isEmpty }.map(TripDay.time).joined(separator: " → "))
        }
        facts.append(option.area)
        if !option.breakfast.isEmpty { facts.append(String(localized: "Breakfast: \(option.breakfast)")) }
        if !option.cancelBy.isEmpty { facts.append(String(localized: "Free cancellation until \(TripDay.short(option.cancelBy))")) }
        if !option.reference.isEmpty { facts.append(String(localized: "Reference: \(option.reference)")) }
        facts.append(option.note)
        return facts.filter { !$0.isEmpty }
    }

    private func actions(_ option: TripOption) -> some View {
        HStack {
            if option.status == .option {
                Button("Choose") { patch(option, ["status": .string(OptionStatus.chosen.rawValue)]) }
                    .buttonStyle(.borderedProminent)
                    .accessibilityIdentifier("option.choose.\(option.name)")
                Button("Mark booked") { booking = option }
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("option.book.\(option.name)")
            } else {
                Button("Undo") {
                    // A booked option goes back to chosen, a chosen one to the options.
                    let previous: OptionStatus = option.status == .booked ? .chosen : .option
                    patch(option, ["status": .string(previous.rawValue)])
                }
                .buttonStyle(.bordered)
                .accessibilityIdentifier("option.undo.\(option.name)")
                if option.status == .chosen {
                    Button("Mark booked") { booking = option }
                        .buttonStyle(.borderedProminent)
                        .accessibilityIdentifier("option.book.\(option.name)")
                }
            }
        }
        .padding(.top, 2)
    }

    private func patch(_ option: TripOption, _ body: JSONBody) {
        Task { await model.send("PATCH", "options/\(option.id)", body) }
    }
}

/// What to keep once booked.
private struct BookedSheet: View {
    let model: TripDetailModel
    let option: TripOption

    @Environment(\.dismiss) private var dismiss
    @State private var reference = ""
    @State private var cancelBy = ""
    @State private var address = ""
    @State private var phone = ""
    @State private var isSaving = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Reference", text: $reference)
                        .autocorrectionDisabled()
                        .accessibilityIdentifier("booked.reference")
                    TripDayRow(title: "Free cancellation until", day: $cancelBy)
                    TextField("Address", text: $address)
                    TextField("Phone", text: $phone)
                        .keyboardType(.phonePad)
                }
            }
            .tripForm("Mark booked", canSave: !isSaving, cancel: { dismiss() }, save: save)
            .onAppear {
                reference = option.reference
                cancelBy = option.cancelBy
                address = option.address
                phone = option.phone
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func save() {
        isSaving = true
        let body: JSONBody = [
            "status": .string(OptionStatus.booked.rawValue),
            "reference": .string(reference),
            "cancelBy": .string(cancelBy),
            "address": .string(address),
            "phone": .string(phone),
        ]
        Task {
            let saved = await model.send("PATCH", "options/\(option.id)", body)
            isSaving = false
            if saved { dismiss() }
        }
    }
}
