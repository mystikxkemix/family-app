import SwiftUI

/// Adds or edits a thing to see or to do.
struct SightEditor: View {
    let model: TripDetailModel
    /// Nil for a new one.
    let sight: TripSight?
    var stopId = ""
    var prefill: TripLinkPreview?
    var showsCancel = true
    let cancel: () -> Void
    let onDone: () async -> Void

    @State private var name = ""
    @State private var selectedStop = ""
    @State private var category = SightCategory.sight
    @State private var duration = ""
    @State private var price = ""
    @State private var website = ""
    @State private var address = ""
    @State private var note = ""
    @State private var needsBooking = false
    @State private var booked = false
    @State private var reference = ""
    @State private var day = ""
    @State private var time = ""
    @State private var imageUrl = ""
    @State private var isSaving = false
    @State private var isFilled = false

    private var tripDays: [String] {
        guard let trip = model.detail?.trip, trip.status != .idea else { return [] }
        return TripDay.days(from: trip.startDate, to: trip.endDate)
    }

    var body: some View {
        Form {
            Section {
                TextField("Name", text: $name)
                    .accessibilityIdentifier("editor.name")
                Picker("Category", selection: $category) {
                    ForEach(SightCategory.allCases) { category in
                        Label { Text(category.title) } icon: { Image(systemName: category.symbol) }.tag(category)
                    }
                }
                Picker("Stop", selection: $selectedStop) {
                    Text("No stop").tag("")
                    ForEach(model.detail?.stops ?? []) { Text($0.name).tag($0.id) }
                }
            }
            Section {
                LabeledContent("Duration (minutes)") {
                    TextField(text: $duration, prompt: Text(verbatim: "90")) { Text("Duration (minutes)") }.keyboardType(.numberPad).multilineTextAlignment(.trailing)
                }
                TripAmountField(title: "Total price", text: $price)
            }
            if !tripDays.isEmpty {
                Section {
                    Picker("Day", selection: $day) {
                        Text("To place").tag("")
                        ForEach(tripDays, id: \.self) { Text(verbatim: TripDay.short($0)).tag($0) }
                    }
                    .accessibilityIdentifier("sight.day")
                    TripTimeRow(title: "Time", time: $time)
                }
            }
            Section("Booking") {
                Toggle("To book", isOn: $needsBooking)
                if needsBooking {
                    Toggle("Booked", isOn: $booked)
                }
                TextField("Reference", text: $reference)
                    .autocorrectionDisabled()
                TextField("Address", text: $address)
                    .textContentType(.fullStreetAddress)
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
            sight == nil ? "New thing to see" : "Edit",
            canSave: !name.trimmingCharacters(in: .whitespaces).isEmpty && !isSaving,
            showsCancel: showsCancel, cancel: cancel, save: save)
        .onAppear(perform: fill)
    }

    private func fill() {
        guard !isFilled else { return }
        isFilled = true
        selectedStop = stopId
        if let sight {
            name = sight.name
            selectedStop = sight.stopId
            category = sight.category
            duration = sight.durationMinutes.map { String($0) } ?? ""
            price = sight.priceCents.map(BudgetFormat.editText) ?? ""
            website = sight.url
            address = sight.address
            note = sight.note
            needsBooking = sight.needsBooking
            booked = sight.booked
            reference = sight.reference
            day = sight.date
            time = sight.time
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
            "stopId": .string(selectedStop),
            "category": .string(category.rawValue),
            "url": .string(TripLinks.normalized(website)),
            "address": .string(address),
            "note": .string(note),
            "needsBooking": .bool(needsBooking),
            "booked": .bool(needsBooking && booked),
            "reference": .string(reference),
        ]
        var clear: [JSONValue] = []
        if let minutes = Int(duration), minutes > 0 {
            body["durationMinutes"] = .int(minutes)
        } else if sight != nil {
            clear.append("durationMinutes")
        }
        if let cents = BudgetFormat.cents(from: price), !price.isEmpty {
            body["priceCents"] = .int(Int(cents))
        } else if sight != nil && price.isEmpty {
            clear.append("priceCents")
        }
        if !tripDays.isEmpty {
            body["date"] = .string(day)
            body["time"] = .string(time)
        }
        if !imageUrl.isEmpty { body["imageUrl"] = .string(imageUrl) }
        if !clear.isEmpty { body["clear"] = .array(clear) }
        Task {
            let saved = if let sight {
                await model.send("PATCH", "sights/\(sight.id)", body)
            } else {
                await model.send("POST", "sights", body)
            }
            isSaving = false
            if saved { await onDone() }
        }
    }
}
