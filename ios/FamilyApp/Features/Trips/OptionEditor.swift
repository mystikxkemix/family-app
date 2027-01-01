import SwiftUI

/// Adds or edits a stay of a stop, or a transport of a journey.
struct OptionEditor: View {
    enum Target: Identifiable {
        case newStay(stopId: String)
        case newTransport(from: String, to: String)
        case edit(TripOption)

        var id: String {
            switch self {
            case .newStay(let stopId): "stay-\(stopId)"
            case .newTransport(let from, let to): "transport-\(from)-\(to)"
            case .edit(let option): option.id
            }
        }
    }

    let model: TripDetailModel
    let target: Target
    var prefill: TripLinkPreview?
    var showsCancel = true
    let cancel: () -> Void
    let onDone: () async -> Void

    @State private var name = ""
    @State private var mode = TransportMode.train
    @State private var price = ""
    @State private var hours = ""
    @State private var minutes = ""
    @State private var departTime = ""
    @State private var arriveTime = ""
    @State private var area = ""
    @State private var breakfast = ""
    @State private var address = ""
    @State private var phone = ""
    @State private var website = ""
    @State private var note = ""
    @State private var cancelBy = ""
    @State private var reference = ""
    @State private var imageUrl = ""
    @State private var isSaving = false
    @State private var isFilled = false

    private var isStay: Bool {
        switch target {
        case .newStay: true
        case .newTransport: false
        case .edit(let option): option.kind == .stay
        }
    }

    private var existing: TripOption? {
        if case .edit(let option) = target { return option }
        return nil
    }

    var body: some View {
        Form {
            Section {
                TextField(isStay ? "Name of the place" : "Name (company, train...)", text: $name)
                    .accessibilityIdentifier("editor.name")
                if !isStay {
                    Picker("Means", selection: $mode) {
                        ForEach(TransportMode.allCases) { mode in
                            Label { Text(mode.title) } icon: { Image(systemName: mode.symbol) }.tag(mode)
                        }
                    }
                }
                TripAmountField(title: "Total price", text: $price, identifier: "option.price")
            }
            Section {
                if isStay {
                    TextField("District", text: $area)
                    TextField("Breakfast", text: $breakfast)
                } else {
                    TripTimeRow(title: "Departure", time: $departTime)
                    TripTimeRow(title: "Arrival", time: $arriveTime)
                    LabeledContent("Duration") {
                        HStack(spacing: 4) {
                            TextField(text: $hours, prompt: Text(verbatim: "0")) { Text("Hours") }.keyboardType(.numberPad).multilineTextAlignment(.trailing)
                                .accessibilityLabel(Text("Hours"))
                            Text(verbatim: "h").foregroundStyle(.secondary)
                            TextField(text: $minutes, prompt: Text(verbatim: "0")) { Text("Minutes") }.keyboardType(.numberPad).multilineTextAlignment(.trailing)
                                .frame(width: 44)
                                .accessibilityLabel(Text("Minutes"))
                            Text(verbatim: "min").foregroundStyle(.secondary)
                        }
                    }
                    TextField("Stations or airports", text: $area)
                }
            }
            Section("Booking") {
                TripDayRow(title: "Free cancellation until", day: $cancelBy)
                TextField("Reference", text: $reference)
                    .autocorrectionDisabled()
                TextField("Address", text: $address)
                    .textContentType(.fullStreetAddress)
                TextField("Phone", text: $phone)
                    .keyboardType(.phonePad)
                TextField("Website", text: $website)
                    .keyboardType(.URL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
            }
            Section {
                TextField("Note", text: $note, axis: .vertical)
                    .lineLimit(2...6)
            }
        }
        .readableContentWidth()
        .tripForm(
            existing == nil ? (isStay ? "New stay" : "New journey option") : "Edit",
            canSave: !name.trimmingCharacters(in: .whitespaces).isEmpty && !isSaving,
            showsCancel: showsCancel, cancel: cancel, save: save)
        .onAppear(perform: fill)
    }

    private func fill() {
        guard !isFilled else { return }
        isFilled = true
        if let option = existing {
            name = option.name
            mode = option.mode
            price = option.priceCents.map(BudgetFormat.editText) ?? ""
            if let duration = option.durationMinutes {
                hours = String(duration / 60)
                minutes = String(duration % 60)
            }
            departTime = option.departTime
            arriveTime = option.arriveTime
            area = option.area
            breakfast = option.breakfast
            address = option.address
            phone = option.phone
            website = option.url
            note = option.note
            cancelBy = option.cancelBy
            reference = option.reference
        } else if let prefill {
            name = String(prefill.title.prefix(120))
            price = prefill.priceCents.map(BudgetFormat.editText) ?? ""
            website = prefill.url
            imageUrl = prefill.imageUrl
        }
    }

    private func save() {
        isSaving = true
        var body: JSONBody = [
            "name": .string(name.trimmingCharacters(in: .whitespaces)),
            "area": .string(area),
            "address": .string(address),
            "phone": .string(phone),
            "url": .string(TripLinks.normalized(website)),
            "note": .string(note),
            "cancelBy": .string(cancelBy),
            "reference": .string(reference),
        ]
        var clear: [JSONValue] = []
        if let cents = BudgetFormat.cents(from: price), !price.isEmpty {
            body["priceCents"] = .int(Int(cents))
        } else if existing != nil && price.isEmpty {
            clear.append("priceCents")
        }
        if isStay {
            body["breakfast"] = .string(breakfast)
        } else {
            body["mode"] = .string(mode.rawValue)
            body["departTime"] = .string(departTime)
            body["arriveTime"] = .string(arriveTime)
            let total = (Int(hours) ?? 0) * 60 + (Int(minutes) ?? 0)
            if total > 0 {
                body["durationMinutes"] = .int(total)
            } else if existing != nil {
                clear.append("durationMinutes")
            }
        }
        if !imageUrl.isEmpty { body["imageUrl"] = .string(imageUrl) }
        if !clear.isEmpty { body["clear"] = .array(clear) }
        switch target {
        case .newStay(let stopId):
            body["kind"] = .string(OptionKind.stay.rawValue)
            body["stopId"] = .string(stopId)
        case .newTransport(let from, let to):
            body["kind"] = .string(OptionKind.transport.rawValue)
            body["fromStopId"] = .string(from)
            body["toStopId"] = .string(to)
        case .edit:
            break
        }
        Task {
            let saved = if let existing {
                await model.send("PATCH", "options/\(existing.id)", body)
            } else {
                await model.send("POST", "options", body)
            }
            isSaving = false
            if saved { await onDone() }
        }
    }
}
