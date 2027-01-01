import SwiftUI

/// Turns an idea into a planned trip: a start date and where we leave from.
struct PlanTripSheet: View {
    let model: TripDetailModel
    let trip: Trip
    let onDone: () async -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var start = Calendar.current.date(byAdding: .month, value: 2, to: .now) ?? .now
    @State private var homeCity = ""
    @State private var isSaving = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    DatePicker("Start date", selection: $start, displayedComponents: .date)
                        .accessibilityIdentifier("trip.startDate")
                    TextField("Leaving from (city)", text: $homeCity)
                        .accessibilityIdentifier("trip.homeCity")
                } footer: {
                    Text("Notes and links are kept. The end date follows from the nights of the stops.")
                }
            }
            .tripForm("Plan this trip", button: "Plan", canSave: !isSaving, cancel: { dismiss() }, save: save)
            .onAppear { homeCity = trip.homeCity }
        }
        .presentationDetents([.medium, .large])
    }

    private func save() {
        isSaving = true
        let body: JSONBody = [
            "status": .string(TripStatus.planned.rawValue),
            "startDate": .string(TripDay.string(start)),
            "homeCity": .string(homeCity.trimmingCharacters(in: .whitespaces)),
        ]
        Task {
            let saved = await model.send("PATCH", "", body)
            isSaving = false
            if saved { await onDone() }
        }
    }
}
