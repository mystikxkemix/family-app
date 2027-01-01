import SwiftUI

/// Creates an idea, or edits every field of a trip.
struct TripEditor: View {
    /// Nil for a new idea.
    var model: TripDetailModel?
    var prefill: TripLinkPreview?
    var showsCancel = true
    let cancel: () -> Void
    /// Called with the id of a created trip.
    let onDone: (String?) async -> Void

    @Environment(AppSession.self) private var session
    @State private var name = ""
    @State private var emoji = ""
    @State private var status = TripStatus.idea
    @State private var startDate = ""
    @State private var duration = ""
    @State private var budget = ""
    @State private var travellers = 2
    @State private var months: Set<Int> = []
    @State private var note = ""
    @State private var links: [EditableLink] = []
    @State private var imageUrl = ""
    @State private var homeCity = ""
    @State private var meals = ""
    @State private var currency = "EUR"
    @State private var rate = ""
    @State private var isSaving = false
    @State private var confirmsDelete = false
    @State private var isFilled = false
    @State private var countryCode = ""
    /// The country was chosen by hand: the name no longer changes it.
    @State private var countryPicked = false
    @State private var countryCodes: [String] = []

    private struct EditableLink: Identifiable {
        let id = UUID()
        var label: String
        var url: String
    }

    private var isNew: Bool { model == nil }

    var body: some View {
        Form {
            Section {
                TextField("Destination", text: $name)
                    .accessibilityIdentifier("editor.name")
                TextField("Emoji", text: $emoji)
                    .accessibilityIdentifier("trip.emoji")
                if showsCountry {
                    NavigationLink {
                        CountryPickerView(selected: countryCode) { code in
                            countryCode = code
                            countryPicked = true
                        }
                    } label: {
                        LabeledContent("Country") {
                            Text(verbatim: countryCode.isEmpty ? String(localized: "None") : Countries.name(countryCode))
                        }
                    }
                    .accessibilityIdentifier("trip.country")
                }
            }
            if !isNew {
                Section {
                    Picker("Status", selection: $status) {
                        ForEach(TripStatus.allCases) { Text($0.title).tag($0) }
                    }
                    TripDayRow(title: "Start date", day: $startDate)
                }
            }
            Section {
                TextField("Duration (e.g. 10 days)", text: $duration)
                    .accessibilityIdentifier("trip.duration")
                TripAmountField(title: "Budget ceiling", text: $budget, identifier: "trip.budget")
                Stepper("Travellers: \(travellers)", value: $travellers, in: 1...20)
            }
            Section("Best months") {
                monthGrid
            }
            Section {
                TextField("Note", text: $note, axis: .vertical)
                    .lineLimit(2...8)
            }
            Section("Links") {
                ForEach($links) { $link in
                    VStack {
                        TextField("Label", text: $link.label)
                        TextField("Web address", text: $link.url)
                            .keyboardType(.URL)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    }
                }
                .onDelete { links.remove(atOffsets: $0) }
                if links.count < 30 {
                    Button("Add a link", systemImage: "plus") { links.append(EditableLink(label: "", url: "")) }
                }
            }
            if !isNew {
                Section("Details") {
                    TextField("Leaving from (city)", text: $homeCity)
                    TripAmountField(title: "Meals per day", text: $meals)
                    Picker("Local currency", selection: $currency) {
                        ForEach(currencies, id: \.self) { code in
                            Text(verbatim: "\(code) · \(Locale.current.localizedString(forCurrencyCode: code) ?? code)").tag(code)
                        }
                    }
                    .pickerStyle(.navigationLink)
                    if currency != "EUR" {
                        LabeledContent("1 \(currency) in euros") {
                            TextField(text: $rate, prompt: Text(verbatim: "1.0")) { Text("1 \(currency) in euros") }
                                .keyboardType(.decimalPad)
                                .multilineTextAlignment(.trailing)
                        }
                    }
                    TextField("Picture address (https)", text: $imageUrl)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                }
                Section {
                    Button("Delete trip", role: .destructive) { confirmsDelete = true }
                        .confirmationDialog("Delete this trip?", isPresented: $confirmsDelete, titleVisibility: .visible) {
                            Button("Delete trip", role: .destructive, action: delete)
                        } message: {
                            Text("Its stops, options, sights, lists and expenses are deleted too.")
                        }
                }
            }
        }
        .readableContentWidth()
        .tripForm(
            isNew ? "New idea" : "Edit trip",
            canSave: !name.trimmingCharacters(in: .whitespaces).isEmpty && !isSaving
                && !(status == .planned && startDate.isEmpty),
            showsCancel: showsCancel, cancel: cancel, save: save)
        .onAppear(perform: fill)
        .task {
            countryCodes = await WorldShapes.codes()
            matchCountry()
        }
        .onChange(of: name) { matchCountry() }
    }

    private var showsCountry: Bool {
        model?.detail?.trip.supportsCountry ?? true
    }

    /// An idea named after a country gets that country by itself.
    private func matchCountry() {
        let saved = model?.detail?.trip
        guard status == .idea, !countryPicked, saved?.countryCode.isEmpty ?? true, showsCountry else { return }
        countryCode = Countries.code(matching: name, in: countryCodes)
    }

    private var currencies: [String] {
        var codes = ["EUR", "USD", "GBP", "CHF", "JPY", "CAD", "AUD", "NZD", "SEK", "NOK", "DKK", "ISK", "PLN", "CZK", "HUF",
                     "MAD", "TND", "TRY", "THB", "VND", "IDR", "CNY", "HKD", "SGD", "INR", "MXN", "BRL", "ZAR", "AED", "EGP"]
        if !codes.contains(currency) { codes.append(currency) }
        return codes
    }

    private var monthGrid: some View {
        let symbols = Calendar.current.shortStandaloneMonthSymbols
        return LazyVGrid(columns: Array(repeating: GridItem(.flexible()), count: 4)) {
            ForEach(1...12, id: \.self) { month in
                let on = months.contains(month)
                Button {
                    if on { months.remove(month) } else { months.insert(month) }
                } label: {
                    Text(symbols.indices.contains(month - 1) ? symbols[month - 1] : "")
                        .font(.footnote)
                        .frame(maxWidth: .infinity, minHeight: 32)
                        .background(on ? Color.accentColor : Color.secondary.opacity(0.15), in: RoundedRectangle(cornerRadius: 8))
                        .foregroundStyle(on ? Color.white : Color.primary)
                }
                .buttonStyle(.borderless)
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
    }

    private func fill() {
        // Called again when coming back from a pushed screen: fill once.
        guard !isFilled else { return }
        isFilled = true
        if let trip = model?.detail?.trip {
            name = trip.name
            emoji = trip.emoji
            status = trip.status
            startDate = trip.startDate
            duration = trip.duration
            budget = trip.budgetCents.map(BudgetFormat.editText) ?? ""
            travellers = trip.travellers
            countryCode = trip.countryCode
            months = Set(trip.months)
            note = trip.note
            links = trip.links.map { EditableLink(label: $0.label, url: $0.url) }
            imageUrl = trip.imageUrl
            homeCity = trip.homeCity
            meals = trip.mealsPerDayCents.map(BudgetFormat.editText) ?? ""
            currency = trip.currency
            rate = trip.exchangeRate.formatted(.number.grouping(.never).precision(.fractionLength(0...6)))
        } else if let prefill {
            name = String(prefill.title.prefix(80))
            imageUrl = prefill.imageUrl
            if !prefill.url.isEmpty {
                links = [EditableLink(label: String(prefill.title.prefix(80)), url: prefill.url)]
            }
        }
    }

    private func requestBody() -> JSONBody {
        var body: JSONBody = [
            "name": .string(name.trimmingCharacters(in: .whitespaces)),
            "emoji": .string(String(emoji.trimmingCharacters(in: .whitespaces).prefix(8))),
            "duration": .string(duration),
            "travellers": .int(travellers),
            "months": .array(months.sorted().map { .int($0) }),
            "note": .string(note),
            "links": .array(links.compactMap { link in
                let url = TripLinks.normalized(link.url)
                guard !url.isEmpty else { return nil }
                return .object(["label": .string(link.label), "url": .string(url)])
            }),
            "imageUrl": .string(imageUrl.trimmingCharacters(in: .whitespaces)),
        ]
        // Only when it changes: an older server refuses the field.
        if countryCode != (model?.detail?.trip.countryCode ?? "") { body["countryCode"] = .string(countryCode) }
        var clear: [JSONValue] = []
        func amount(_ field: String, _ text: String) {
            if let cents = BudgetFormat.cents(from: text), !text.isEmpty {
                body[field] = .int(Int(cents))
            } else if text.isEmpty && !isNew {
                clear.append(.string(field))
            }
        }
        amount("budgetCents", budget)
        if !isNew {
            amount("mealsPerDayCents", meals)
            body["status"] = .string(status.rawValue)
            body["startDate"] = .string(startDate)
            body["homeCity"] = .string(homeCity)
            body["currency"] = .string(currency)
            let value = Double(rate.replacingOccurrences(of: ",", with: "."))
            if currency == "EUR" {
                body["exchangeRate"] = .double(1)
            } else if let value, value > 0 {
                body["exchangeRate"] = .double(value)
            }
        }
        if !clear.isEmpty { body["clear"] = .array(clear) }
        return body
    }

    private func save() {
        isSaving = true
        let body = requestBody()
        Task {
            var createdId: String?
            let saved: Bool
            if let model {
                saved = await model.send("PATCH", "", body)
            } else {
                saved = await session.run { api in
                    // The answer is the whole trip (201).
                    var sent = body
                    do {
                        let detail: TripDetail = try await api.post("trips", sent)
                        createdId = detail.trip.id
                    } catch APIError.server(status: 400, code: _, message: _) where sent["countryCode"] != nil {
                        // An older server does not know the countries.
                        sent["countryCode"] = nil
                        let detail: TripDetail = try await api.post("trips", sent)
                        createdId = detail.trip.id
                    }
                }
            }
            isSaving = false
            if saved { await onDone(createdId) }
        }
    }

    private func delete() {
        guard let model else { return }
        Task {
            if await model.delete() { await onDone(nil) }
        }
    }
}
