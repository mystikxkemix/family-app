import SwiftUI

/// Paste a link or type a name, say what it is and where it goes, then check
/// the prefilled form.
struct QuickAddSheet: View {
    enum Kind: String, CaseIterable, Identifiable {
        case idea, stay, sight, transport

        var id: String { rawValue }

        var title: LocalizedStringResource {
            switch self {
            case .idea: "Destination idea"
            case .stay: "Hotel"
            case .sight: "Thing to see"
            case .transport: "Transport"
            }
        }

        var symbol: String {
            switch self {
            case .idea: "lightbulb"
            case .stay: "bed.double"
            case .sight: "binoculars"
            case .transport: "tram"
            }
        }
    }

    let trips: [Trip]
    /// Called with the trip to open, if any.
    let onDone: (String?) async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var isReading = false
    @State private var path: [Step] = []
    @State private var draft = Draft()

    /// What the pushed steps show. A reference, not @State values: a
    /// navigation destination can keep the values of the moment it was built,
    /// and would lose the preview read just before the push.
    @Observable
    final class Draft {
        var preview: TripLinkPreview?
        var kind = Kind.idea
        var tripId = ""
        var model: TripDetailModel?
        var stopId = ""
        var legKey = ""
    }

    private enum Step: Hashable { case choose, form }

    var body: some View {
        NavigationStack(path: $path) {
            Form {
                Section {
                    TextField("Link or name", text: $text, axis: .vertical)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .accessibilityIdentifier("quickAdd.text")
                    PasteButton(payloadType: String.self) { strings in
                        Task { @MainActor in text = strings.first ?? text }
                    }
                } footer: {
                    Text("The app reads the title, the picture and the price when the page gives them. You correct the rest.")
                }
            }
            .navigationTitle("Quick add")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if isReading {
                        ProgressView()
                    } else {
                        Button("Next", action: read)
                            .accessibilityIdentifier("quickAdd.next")
                            .disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }
                }
            }
            .navigationDestination(for: Step.self) { step in
                switch step {
                case .choose: choose
                case .form: form
                }
            }
        }
    }

    // MARK: Choose

    private var choose: some View {
        @Bindable var draft = draft
        return Form {
            if let preview = draft.preview, !preview.title.isEmpty {
                Section {
                    Text(preview.title).font(.headline)
                    if let price = preview.priceCents {
                        Text(verbatim: TripMoney.text(price)).foregroundStyle(.secondary)
                    }
                }
            }
            Section("What is it?") {
                Picker("Type", selection: $draft.kind) {
                    ForEach(trips.isEmpty ? [Kind.idea] : Kind.allCases) { kind in
                        Label { Text(kind.title) } icon: { Image(systemName: kind.symbol) }
                            .tag(kind)
                    }
                }
                .pickerStyle(.inline)
                .labelsHidden()
            }
            if draft.kind != .idea {
                Section("Where?") {
                    Picker("Trip", selection: $draft.tripId) {
                        ForEach(trips.filter { $0.status != .done }) { trip in
                            Text(verbatim: "\(trip.displayEmoji) \(trip.name)").tag(trip.id)
                        }
                    }
                    if let detail = draft.model?.detail, detail.trip.id == draft.tripId {
                        if draft.kind == .transport {
                            Picker("Journey", selection: $draft.legKey) {
                                ForEach(detail.legs) { leg in
                                    Text(verbatim: draft.model?.journeyName(from: leg.fromStopId, to: leg.toStopId) ?? "").tag(leg.key)
                                }
                            }
                        } else {
                            Picker("Stop", selection: $draft.stopId) {
                                if draft.kind == .sight { Text("No stop").tag("") }
                                ForEach(detail.stops) { Text($0.name).tag($0.id) }
                            }
                        }
                        if draft.kind != .sight && detail.stops.isEmpty {
                            Text("Add a stop to this trip first.").foregroundStyle(.secondary)
                        }
                    }
                }
            }
        }
        .navigationTitle("Quick add")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button("Next") { path.append(.form) }
                    .accessibilityIdentifier("quickAdd.form")
                    .disabled(!canContinue)
            }
        }
        .onChange(of: draft.kind, initial: true) { _, newKind in
            if newKind != .idea && draft.tripId.isEmpty {
                draft.tripId = trips.first { $0.status == .planned }?.id ?? trips.first { $0.status == .idea }?.id ?? ""
            }
        }
        .task(id: draft.tripId) { await loadTrip() }
    }

    private var canContinue: Bool {
        switch draft.kind {
        case .idea: true
        case .sight: draft.model?.detail?.trip.id == draft.tripId
        case .stay: draft.model?.detail?.stop(draft.stopId) != nil
        case .transport: draft.model?.detail?.legs.contains { $0.key == draft.legKey } == true
        }
    }

    private func loadTrip() async {
        guard !draft.tripId.isEmpty else { return }
        let loading = TripDetailModel(tripId: draft.tripId, session: session)
        await loading.load()
        guard loading.tripId == draft.tripId else { return }
        draft.model = loading
        draft.stopId = draft.kind == .sight ? "" : loading.detail?.stops.first?.id ?? ""
        draft.legKey = loading.detail?.legs.first?.key ?? ""
    }

    // MARK: Form

    @ViewBuilder
    private var form: some View {
        switch draft.kind {
        case .idea:
            TripEditor(prefill: draft.preview, showsCancel: false, cancel: { dismiss() }) { id in await onDone(id) }
        case .stay:
            if let model = draft.model {
                OptionEditor(model: model, target: .newStay(stopId: draft.stopId), prefill: draft.preview, showsCancel: false, cancel: { dismiss() }) {
                    await onDone(model.tripId)
                }
            }
        case .transport:
            if let model = draft.model, let leg = model.detail?.legs.first(where: { $0.key == draft.legKey }) {
                OptionEditor(
                    model: model, target: .newTransport(from: leg.fromStopId, to: leg.toStopId), prefill: draft.preview,
                    showsCancel: false, cancel: { dismiss() }
                ) {
                    await onDone(model.tripId)
                }
            }
        case .sight:
            if let model = draft.model {
                SightEditor(model: model, sight: nil, stopId: draft.stopId, prefill: draft.preview, showsCancel: false, cancel: { dismiss() }) {
                    await onDone(model.tripId)
                }
            }
        }
    }

    /// Reads the page of a link (the server does it); a plain text is a name.
    private func read() {
        let input = text.trimmingCharacters(in: .whitespacesAndNewlines)
        let looksLikeLink = input.contains("://") || (input.contains(".") && !input.contains(" "))
        guard looksLikeLink else {
            draft.preview = TripLinkPreview(url: "", title: input)
            path = [.choose]
            return
        }
        isReading = true
        let link = TripLinks.normalized(input)
        Task {
            // A page that cannot be read still gives a form with the link.
            var result = TripLinkPreview(url: link)
            if let api = session.api,
               let read: TripLinkPreview = try? await api.post("trips/link-preview", ["url": .string(link)]) {
                result = read
                if result.url.isEmpty { result.url = link }
            }
            draft.preview = result
            isReading = false
            path = [.choose]
        }
    }
}
