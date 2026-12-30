import SwiftUI

/// Creates or edits a chore. An edit sends only the changed fields.
struct ChoreEditor: View {
    enum Target: Identifiable {
        case create
        case edit(Chore)

        var id: String {
            switch self {
            case .create: "new"
            case .edit(let chore): chore.id
            }
        }
    }

    let target: Target
    /// The household's day, from the server.
    let today: String
    let onSave: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale
    @State private var name = ""
    @State private var emoji = ""
    @State private var unit = ChoreUnit.week
    @State private var count = "1"
    @State private var weekday = 1
    @State private var monthDay = 1
    @State private var dueDate = Date.now
    @State private var rotation: [String] = []
    @State private var isSaving = false

    private var chore: Chore? {
        if case .edit(let chore) = target { return chore }
        return nil
    }

    private var trimmedName: String { name.trimmingCharacters(in: .whitespaces) }

    private var validCount: Int? {
        guard let value = Int(count), (1...unit.maxCount).contains(value) else { return nil }
        return value
    }

    private var canSave: Bool {
        !trimmedName.isEmpty && validCount != nil && !rotation.isEmpty && !isSaving
    }

    private var others: [User] {
        (session.me?.members ?? []).filter { !rotation.contains($0.id) }
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Name", text: $name)
                        .accessibilityIdentifier("chore.name")
                    TextField("Emoji (optional)", text: $emoji)
                        .accessibilityIdentifier("chore.emoji")
                }
                scheduleSection
                rotationSection
            }
            // Always in edit mode, for the drag handles of the turn order.
            .environment(\.editMode, .constant(.active))
            .navigationTitle(chore == nil ? "New chore" : "Edit chore")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", action: save)
                        .accessibilityIdentifier("chore.save")
                        .disabled(!canSave)
                }
            }
            .onAppear(perform: fill)
        }
    }

    private var scheduleSection: some View {
        Section("Frequency") {
            // A new unit or day moves the next date with it.
            Picker("Frequency", selection: scheduleBinding($unit)) {
                Text("Days").tag(ChoreUnit.day)
                Text("Weeks").tag(ChoreUnit.week)
                Text("Months").tag(ChoreUnit.month)
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .accessibilityIdentifier("chore.unit")
            LabeledContent {
                TextField(String(1), text: $count)
                    .keyboardType(.numberPad)
                    .multilineTextAlignment(.trailing)
                    .accessibilityIdentifier("chore.count")
                    // A short number: the label keeps the room.
                    .frame(width: 56)
            } label: {
                switch unit {
                case .day: Text("Every how many days")
                case .week: Text("Every how many weeks")
                case .month: Text("Every how many months")
                }
            }
            if unit == .week {
                Picker("Day of the week", selection: scheduleBinding($weekday)) {
                    ForEach(1...7, id: \.self) { day in
                        Text(verbatim: weekdayName(day)).tag(day)
                    }
                }
            }
            if unit == .month {
                Picker("Day of the month", selection: scheduleBinding($monthDay)) {
                    ForEach(1...31, id: \.self) { day in
                        Text(verbatim: "\(day)").tag(day)
                    }
                }
            }
            DatePicker("Next date", selection: $dueDate, displayedComponents: .date)
                .accessibilityIdentifier("chore.dueDate")
        }
    }

    private var rotationSection: some View {
        Section {
            ForEach(rotation, id: \.self) { userId in
                Text(verbatim: session.memberNameOrFormer(id: userId))
            }
            .onMove { rotation.move(fromOffsets: $0, toOffset: $1) }
            .onDelete { rotation.remove(atOffsets: $0) }
            if !others.isEmpty {
                Menu("Add a person", systemImage: "person.badge.plus") {
                    ForEach(others) { member in
                        Button(member.displayName) { rotation.append(member.id) }
                    }
                }
            }
        } header: {
            Text("Turn order")
        } footer: {
            if rotation.isEmpty {
                Text("Add at least one person.")
            }
        }
    }

    /// "Monday"... in the language of the app (1 = Monday).
    private func weekdayName(_ day: Int) -> String {
        var calendar = MealWeek.calendar
        calendar.locale = locale
        return calendar.standaloneWeekdaySymbols[day % 7].capitalized(with: locale)
    }

    /// A picker of the schedule: a change also moves the next date to the
    /// first matching day.
    private func scheduleBinding<Value>(_ value: Binding<Value>) -> Binding<Value> {
        Binding(get: { value.wrappedValue }, set: { newValue in
            value.wrappedValue = newValue
            dueDate = ChoreDay.date(ChoreDay.firstDue(every, today: today))
        })
    }

    private var every: ChoreEvery {
        ChoreEvery(
            unit: unit,
            count: validCount ?? 1,
            weekday: unit == .week ? weekday : nil,
            monthDay: unit == .month ? monthDay : nil
        )
    }

    private func fill() {
        let day = chore?.dueDate ?? today
        name = chore?.name ?? ""
        emoji = chore?.emoji ?? ""
        unit = chore?.every.unit ?? .week
        count = String(chore?.every.count ?? 1)
        weekday = chore?.every.weekday ?? ChoreDay.isoWeekday(day)
        monthDay = chore?.every.monthDay ?? ChoreDay.dayOfMonth(day)
        dueDate = ChoreDay.date(day)
        rotation = chore?.rotation ?? (session.me?.members ?? []).map(\.id)
    }

    /// Everything for a new chore, else only the changed fields.
    private var changes: JSONBody {
        let trimmedEmoji = emoji.trimmingCharacters(in: .whitespaces)
        let day = ChoreDay.key(dueDate)
        var body: JSONBody = [:]
        if trimmedName != chore?.name {
            body["name"] = .string(trimmedName)
        }
        if trimmedEmoji != chore?.emoji {
            body["emoji"] = .string(trimmedEmoji)
        }
        if every != chore?.every {
            var value: JSONBody = ["unit": .string(every.unit.rawValue), "count": .int(every.count)]
            if let weekday = every.weekday { value["weekday"] = .int(weekday) }
            if let monthDay = every.monthDay { value["monthDay"] = .int(monthDay) }
            body["every"] = .object(value)
        }
        if day != chore?.dueDate {
            body["dueDate"] = .string(day)
        }
        if rotation != chore?.rotation {
            body["rotation"] = .array(rotation.map { .string($0) })
        }
        return body
    }

    private func save() {
        let body = changes
        guard !body.isEmpty else {
            dismiss()
            return
        }
        isSaving = true
        Task {
            let saved = await session.run { api in
                if let chore {
                    let _: Chore = try await api.patch("chores/\(chore.id)", body)
                } else {
                    let _: Chore = try await api.post("chores", body)
                }
            }
            isSaving = false
            if saved {
                await onSave()
                dismiss()
            }
        }
    }
}
