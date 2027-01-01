import SwiftUI
import UIKit

/// The lists to do before leaving, and the bookings.
struct TripPrepareTab: View {
    let model: TripDetailModel
    let detail: TripDetail

    @State private var copying = false
    @State private var fileRequest = TripFileRequest()

    private var checked: Int { detail.tasks.filter(\.checked).count }

    private var bookedOptions: [TripOption] { detail.options.filter { $0.status == .booked } }
    private var bookedSights: [TripSight] { detail.sights.filter { $0.booked && !$0.reference.isEmpty } }

    var body: some View {
        List {
            if let date = model.offlineDate { TripOfflineSection(date: date) }
            if detail.supportsFiles {
                TripFilesSection(model: model, detail: detail, request: $fileRequest)
            }
            Section {
                VStack(alignment: .leading, spacing: 6) {
                    Text("\(checked) of \(detail.tasks.count) done").font(.headline)
                    ProgressView(value: Double(checked), total: Double(max(detail.tasks.count, 1)))
                        .tint(.green)
                        .accessibilityHidden(true)
                }
                if model.canEdit {
                    Button("Copy from another trip", systemImage: "doc.on.doc") { copying = true }
                }
            }
            ForEach(PrepSection.allCases) { section in
                TripTaskSection(model: model, section: section, tasks: detail.tasks.filter { $0.section == section })
            }
            if !bookedOptions.isEmpty || !bookedSights.isEmpty {
                Section("Bookings") {
                    ForEach(bookedOptions) { option in
                        TripBookingRow(
                            name: option.name, symbol: option.kind == .stay ? "bed.double" : option.mode.symbol,
                            reference: option.reference, address: option.address, phone: option.phone, cancelBy: option.cancelBy)
                    }
                    ForEach(bookedSights) { sight in
                        TripBookingRow(
                            name: sight.name, symbol: sight.category.symbol,
                            reference: sight.reference, address: sight.address, phone: "", cancelBy: "")
                    }
                }
            }
        }
        .readableContentWidth()
        .modifier(TripFileSheets(model: model, request: $fileRequest))
        .sheet(isPresented: $copying) {
            CopyTasksSheet(model: model)
        }
    }
}

private struct TripTaskSection: View {
    let model: TripDetailModel
    let section: PrepSection
    let tasks: [TripTask]

    @State private var text = ""
    @FocusState private var focused: Bool

    var body: some View {
        Section(String(localized: section.title)) {
            ForEach(tasks) { task in
                row(task)
            }
            if model.canEdit {
                HStack {
                    Image(systemName: "plus").foregroundStyle(.tint)
                    TextField("Add", text: $text)
                        .focused($focused)
                        .submitLabel(.done)
                        .onSubmit(add)
                        .accessibilityIdentifier("prepare.add.\(section.rawValue)")
                }
            }
        }
    }

    private func row(_ task: TripTask) -> some View {
        HStack(spacing: 12) {
            Button {
                patch(task, ["checked": .bool(!task.checked)])
            } label: {
                Image(systemName: task.checked ? "checkmark.circle.fill" : "circle")
                    .font(.title3)
                    .foregroundStyle(task.checked ? Color.green : Color.secondary)
            }
            .buttonStyle(.borderless)
            .accessibilityLabel(Text(task.text))
            .accessibilityAddTraits(task.checked ? .isSelected : [])
            .accessibilityIdentifier("prepare.check.\(task.text)")
            Text(task.text)
                .strikethrough(task.checked)
                .foregroundStyle(task.checked ? .secondary : .primary)
            Spacer()
            Menu {
                Picker("Who", selection: Binding(
                    get: { task.assigneeId },
                    set: { patch(task, ["assigneeId": .string($0)]) }
                )) {
                    Text("Nobody").tag("")
                    ForEach(model.members) { Text($0.displayName).tag($0.id) }
                }
            } label: {
                if task.assigneeId.isEmpty {
                    Image(systemName: "person.badge.plus").foregroundStyle(.secondary)
                } else {
                    Text(verbatim: model.memberName(task.assigneeId)).font(.caption.weight(.semibold))
                }
            }
            .accessibilityLabel(Text("Who"))
        }
        .disabled(!model.canEdit)
        .swipeActions {
            if model.canEdit {
                Button("Delete", systemImage: "trash", role: .destructive) {
                    Task { await model.send("DELETE", "tasks/\(task.id)") }
                }
            }
        }
    }

    private func patch(_ task: TripTask, _ body: JSONBody) {
        Task { await model.send("PATCH", "tasks/\(task.id)", body) }
    }

    private func add() {
        let value = text.trimmingCharacters(in: .whitespaces)
        guard !value.isEmpty else { return }
        text = ""
        focused = true
        Task {
            await model.send("POST", "tasks", ["section": JSONValue.string(section.rawValue), "text": .string(value)])
        }
    }
}

private struct TripBookingRow: View {
    let name: String
    let symbol: String
    let reference: String
    let address: String
    let phone: String
    let cancelBy: String

    /// A free cancellation ending within a week.
    private var isUrgent: Bool {
        !cancelBy.isEmpty && (0...7).contains(TripDay.distance(from: TripDay.today, to: cancelBy))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label(name, systemImage: symbol).font(.headline)
            if !reference.isEmpty {
                Button {
                    UIPasteboard.general.string = reference
                } label: {
                    Label(reference, systemImage: "doc.on.doc").font(.subheadline.monospaced())
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(Text("Copy the reference \(reference)"))
            }
            if !address.isEmpty, let url = TripLinks.maps([name, address]) {
                Link(destination: url) { Label(address, systemImage: "mappin.and.ellipse").font(.subheadline) }
                    .buttonStyle(.borderless)
            }
            if let url = TripLinks.phone(phone) {
                Link(destination: url) { Label(phone, systemImage: "phone").font(.subheadline) }
                    .buttonStyle(.borderless)
            }
            if !cancelBy.isEmpty {
                Text("Free cancellation until \(TripDay.short(cancelBy))")
                    .font(.subheadline)
                    .foregroundStyle(isUrgent ? Color.orange : Color.secondary)
            }
        }
        .padding(.vertical, 2)
    }
}

/// Takes the lists of a former trip (only texts not already here, unchecked).
private struct CopyTasksSheet: View {
    let model: TripDetailModel

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var trips: [Trip] = []
    @State private var tripId = ""
    @State private var sections = Set(PrepSection.allCases)
    @State private var hasLoaded = false

    private struct CopyBody: Encodable, Sendable {
        let fromTripId: String
        let sections: [String]
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    if hasLoaded && trips.isEmpty {
                        Text("No other trip yet").foregroundStyle(.secondary)
                    } else {
                        Picker("From", selection: $tripId) {
                            ForEach(trips) { Text(verbatim: "\($0.displayEmoji) \($0.name)").tag($0.id) }
                        }
                    }
                }
                Section {
                    ForEach(PrepSection.allCases) { section in
                        Toggle(String(localized: section.title), isOn: Binding(
                            get: { sections.contains(section) },
                            set: { if $0 { sections.insert(section) } else { sections.remove(section) } }
                        ))
                    }
                }
            }
            .tripForm(
                "Copy from another trip", button: "Copy", canSave: !tripId.isEmpty && !sections.isEmpty,
                cancel: { dismiss() }
            ) {
                Task {
                    let body = CopyBody(fromTripId: tripId, sections: sections.map(\.rawValue))
                    if await model.send("POST", "tasks/copy", body) { dismiss() }
                }
            }
            .task {
                await session.run { api in
                    let all: LossyList<Trip> = try await api.get("trips")
                    trips = all.elements.filter { $0.id != model.tripId }
                    tripId = trips.first?.id ?? ""
                    hasLoaded = true
                }
            }
        }
        .presentationDetents([.medium, .large])
    }
}
