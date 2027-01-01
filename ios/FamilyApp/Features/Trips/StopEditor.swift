import SwiftUI

/// Adds or edits a stop.
struct StopEditor: View {
    enum Target: Identifiable {
        case create
        case edit(TripStop)

        var id: String {
            switch self {
            case .create: "new"
            case .edit(let stop): stop.id
            }
        }
    }

    let model: TripDetailModel
    let target: Target

    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var nights = 2
    @State private var note = ""
    @State private var isSaving = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("City or place", text: $name)
                        .accessibilityIdentifier("editor.name")
                    Stepper("Nights: \(nights)", value: $nights, in: 0...60)
                }
                Section {
                    TextField("Note", text: $note, axis: .vertical)
                        .lineLimit(2...6)
                }
            }
            .tripForm(
                isNew ? "New stop" : "Edit stop",
                canSave: !name.trimmingCharacters(in: .whitespaces).isEmpty && !isSaving,
                cancel: { dismiss() }, save: save)
            .onAppear {
                if case .edit(let stop) = target {
                    name = stop.name
                    nights = stop.nights
                    note = stop.note
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private var isNew: Bool {
        if case .create = target { return true }
        return false
    }

    private func save() {
        isSaving = true
        let title = name.trimmingCharacters(in: .whitespaces)
        var body: JSONBody = ["name": .string(title), "nights": .int(nights), "note": .string(note)]
        Task {
            var saved = false
            var needsPlace = false
            switch target {
            case .create:
                saved = await model.send("POST", "stops", body)
                needsPlace = saved
            case .edit(let stop):
                // Renamed: the old coordinates are wrong.
                if stop.name != title && stop.lat != nil {
                    body["clear"] = .array(["lat", "lon"])
                }
                if stop.name != title && !stop.countryCode.isEmpty { body["countryCode"] = "" }
                saved = await model.send("PATCH", "stops/\(stop.id)", body)
                needsPlace = saved && stop.name != title
            }
            isSaving = false
            guard saved else { return }
            dismiss()
            if needsPlace { await model.locate(stopNamed: title) }
        }
    }
}

/// Drag the stops in the order of the journey.
struct StopOrderSheet: View {
    let model: TripDetailModel

    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                ForEach(model.detail?.stops ?? []) { stop in
                    VStack(alignment: .leading) {
                        Text(stop.name)
                        Text("\(stop.nights) nights").font(.caption).foregroundStyle(.secondary)
                    }
                }
                .onMove(perform: move)
            }
            .environment(\.editMode, .constant(.active))
            .navigationTitle("Reorder stops")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func move(from: IndexSet, to: Int) {
        var ids = (model.detail?.stops ?? []).map(\.id)
        ids.move(fromOffsets: from, toOffset: to)
        Task { await model.send("PUT", "stops/order", OrderBody(ids: ids)) }
    }
}
