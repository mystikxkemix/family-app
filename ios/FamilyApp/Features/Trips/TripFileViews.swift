import CoreTransferable
import PDFKit
import SwiftUI
import UniformTypeIdentifiers

/// "Ticket" next to what the file is for. A menu when there are several.
struct TripTicketButton: View {
    let model: TripDetailModel
    let files: [TripFile]
    /// Tells the buttons apart in the UI tests.
    let identifier: String

    @State private var opened: TripFile?

    var body: some View {
        if !files.isEmpty {
            Group {
                // Text only: in a list row, a `Label` gets the list's label
                // style, which collapses to a tall icon-only shape when the
                // button takes its ideal size.
                if files.count == 1 {
                    Button("Ticket") { opened = files[0] }
                } else {
                    Menu("Ticket") {
                        ForEach(files) { file in
                            Button(file.name) { opened = file }
                        }
                    }
                }
            }
            .font(.subheadline)
            .buttonStyle(.bordered)
            .buttonBorderShape(.capsule)
            .fixedSize()
            .accessibilityIdentifier("ticket.\(identifier)")
            .sheet(item: $opened) { TripFileViewer(model: model, file: $0) }
        }
    }
}

/// A PDF inside the app, with the share button.
struct TripFileViewer: View {
    let model: TripDetailModel
    let file: TripFile

    @Environment(\.dismiss) private var dismiss
    @State private var document: PDFDocument?
    @State private var data: Data?
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            Group {
                if let document {
                    PDFKitView(document: document)
                        .ignoresSafeArea(edges: .bottom)
                        .accessibilityElement(children: .contain)
                        .accessibilityIdentifier("pdf.view")
                } else if let failure {
                    ContentUnavailableView("Cannot open this file", systemImage: "doc", description: Text(verbatim: failure))
                } else {
                    ProgressView()
                }
            }
            .navigationTitle(Text(verbatim: file.name))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("OK") { dismiss() }
                        .accessibilityIdentifier("pdf.done")
                }
                ToolbarItem(placement: .primaryAction) {
                    if let data {
                        ShareLink(item: SharedPDF(data: data, name: file.name), preview: SharePreview(file.name))
                    }
                }
            }
            .task { await load() }
        }
    }

    private func load() async {
        do {
            let bytes = try await model.fileData(file)
            guard let pdf = PDFDocument(data: bytes) else {
                failure = String(localized: "This file is not a PDF.")
                return
            }
            data = bytes
            document = pdf
        } catch is CancellationError {
        } catch APIError.network {
            failure = String(localized: "This file is not saved on this iPhone. Open it once with network.")
        } catch {
            failure = error.localizedDescription
        }
    }
}

private struct SharedPDF: Transferable {
    let data: Data
    let name: String

    static var transferRepresentation: some TransferRepresentation {
        DataRepresentation(exportedContentType: .pdf) { $0.data }
            .suggestedFileName { "\($0.name).pdf" }
    }
}

private struct PDFKitView: UIViewRepresentable {
    let document: PDFDocument

    func makeUIView(context: Context) -> PDFView {
        let view = PDFView()
        view.autoScales = true
        view.document = document
        return view
    }

    func updateUIView(_ view: PDFView, context: Context) {}
}

/// "Add a PDF": picks a file, then asks its name and what it is for.
struct TripAddPDFButton: View {
    let model: TripDetailModel
    var target = TripFileTarget.wholeTrip
    var identifier = "files.add"

    @Environment(AppSession.self) private var session
    @State private var picks = false
    @State private var picked: PickedPDF?

    private static let maxSize = 10 * 1024 * 1024

    var body: some View {
        Button("Add a PDF", systemImage: "doc.badge.plus") { picks = true }
            .accessibilityIdentifier(identifier)
            .fileImporter(isPresented: $picks, allowedContentTypes: [.pdf]) { result in
                if case .success(let url) = result { read(url) }
            }
            .sheet(item: $picked) { pdf in
                TripFileForm(model: model, mode: .add(pdf.data), name: pdf.name, target: target)
            }
    }

    private func read(_ url: URL) {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped { url.stopAccessingSecurityScopedResource() } }
        // Too large: say so before reading it all.
        if let size = (try? url.resourceValues(forKeys: [.fileSizeKey]))?.fileSize, size > Self.maxSize {
            session.errorMessage = String(localized: "This file is too large (10 MB at most).")
            return
        }
        do {
            let name = String(url.deletingPathExtension().lastPathComponent.prefix(120))
            picked = PickedPDF(data: try Data(contentsOf: url), name: name)
        } catch {
            session.errorMessage = error.localizedDescription
        }
    }

    private struct PickedPDF: Identifiable {
        let id = UUID()
        let data: Data
        let name: String
    }
}

/// The name of a file and what it is for: a new one, or a rename and move.
struct TripFileForm: View {
    enum Mode {
        case add(Data)
        case edit(TripFile)
    }

    let model: TripDetailModel
    let mode: Mode

    @Environment(\.dismiss) private var dismiss
    @State private var name: String
    @State private var target: TripFileTarget
    @State private var isSaving = false

    init(model: TripDetailModel, mode: Mode, name: String, target: TripFileTarget) {
        self.model = model
        self.mode = mode
        _name = State(initialValue: name)
        _target = State(initialValue: target)
    }

    private var isNew: Bool {
        if case .add = mode { return true }
        return false
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Name", text: $name)
                        .accessibilityIdentifier("file.name")
                    if let detail = model.detail {
                        picker(detail)
                    }
                }
            }
            .tripForm(
                isNew ? "Add a PDF" : "Rename or move", button: isNew ? "Add" : "Save",
                canSave: !name.trimmingCharacters(in: .whitespaces).isEmpty && !isSaving,
                cancel: { dismiss() }, save: save)
            .overlay {
                if isSaving { ProgressView() }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func picker(_ detail: TripDetail) -> some View {
        Picker("For", selection: $target) {
            Text("Whole trip").tag(TripFileTarget.wholeTrip)
            let stays = detail.options.filter { $0.kind == .stay }
            if !stays.isEmpty {
                Section("Stays") {
                    ForEach(stays) { option in
                        Text(verbatim: "\(detail.stop(option.stopId)?.name ?? "?"), \(option.name)")
                            .tag(TripFileTarget.option(option.id))
                    }
                }
            }
            let journeys = detail.options.filter { $0.kind == .transport }
            if !journeys.isEmpty {
                Section("Journeys") {
                    ForEach(journeys) { option in
                        Text(verbatim: "\(model.journeyName(from: option.fromStopId, to: option.toStopId)), \(option.name)")
                            .tag(TripFileTarget.option(option.id))
                    }
                }
            }
            if !detail.sights.isEmpty {
                Section("Things to see") {
                    ForEach(detail.sights) { sight in
                        Text(sight.name).tag(TripFileTarget.sight(sight.id))
                    }
                }
            }
        }
        .pickerStyle(.navigationLink)
        .accessibilityIdentifier("file.target")
    }

    private func save() {
        isSaving = true
        let title = name.trimmingCharacters(in: .whitespaces)
        Task {
            let saved: Bool
            switch mode {
            case .add(let data):
                saved = await model.addFile(data, name: title, target: target)
            case .edit(let file):
                saved = await model.send("PATCH", "files/\(file.id)", [
                    "name": JSONValue.string(title), "optionId": .string(target.optionId), "sightId": .string(target.sightId),
                ])
            }
            isSaving = false
            if saved { dismiss() }
        }
    }
}

/// What the files section asks its screen to show.
struct TripFileRequest {
    var opened: TripFile?
    var edited: TripFile?
    var deleted: TripFile?
}

/// The sheets and the confirmation of `TripFilesSection`. On the list: on the
/// section they would be set on each of its rows.
struct TripFileSheets: ViewModifier {
    let model: TripDetailModel
    @Binding var request: TripFileRequest

    func body(content: Content) -> some View {
        content
            .sheet(item: $request.opened) { TripFileViewer(model: model, file: $0) }
            .sheet(item: $request.edited) { file in
                TripFileForm(model: model, mode: .edit(file), name: file.name, target: TripFileTarget(file))
            }
            .confirmationDialog(
                "Delete this file?",
                isPresented: Binding(get: { request.deleted != nil }, set: { if !$0 { request.deleted = nil } }),
                titleVisibility: .visible, presenting: request.deleted
            ) { file in
                Button("Delete", role: .destructive) {
                    Task { await model.send("DELETE", "files/\(file.id)") }
                }
            }
    }
}

/// "Tickets and documents", on top of the Prepare tab.
struct TripFilesSection: View {
    let model: TripDetailModel
    let detail: TripDetail
    @Binding var request: TripFileRequest

    var body: some View {
        Section {
            if detail.files.isEmpty {
                Text("No file yet").foregroundStyle(.secondary)
            }
            ForEach(detail.files) { file in
                row(file)
            }
            if model.canEdit {
                TripAddPDFButton(model: model)
            }
        } header: {
            Text("Tickets and documents")
        } footer: {
            Text("The tickets of your next trips also open without network.")
        }
    }

    private func row(_ file: TripFile) -> some View {
        HStack(spacing: 10) {
            Image(systemName: "doc.richtext").foregroundStyle(.tint).accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 2) {
                Text(file.name).font(.subheadline.weight(.semibold))
                Text(verbatim: "\(purpose(file)) · \(Int64(file.size).formatted(.byteCount(style: .file)))")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
            Button("Open") { request.opened = file }
                .buttonStyle(.bordered)
                .accessibilityIdentifier("file.open.\(file.name)")
            if model.canEdit {
                Menu {
                    actions(file)
                } label: {
                    Image(systemName: "ellipsis").frame(minWidth: 24, minHeight: 32)
                }
                .buttonStyle(.borderless)
                .accessibilityLabel(Text("Actions"))
                .accessibilityIdentifier("file.menu.\(file.name)")
            }
        }
        .swipeActions {
            if model.canEdit {
                Button("Delete", systemImage: "trash") { request.deleted = file }.tint(.red)
                Button("Edit", systemImage: "pencil") { request.edited = file }.tint(.accentColor)
            }
        }
    }

    @ViewBuilder
    private func actions(_ file: TripFile) -> some View {
        Button("Rename or move", systemImage: "pencil") { request.edited = file }
        Button("Delete", systemImage: "trash", role: .destructive) { request.deleted = file }
    }

    private func purpose(_ file: TripFile) -> String {
        if let option = detail.option(file.optionId) {
            return option.kind == .stay
                ? String(localized: "Stay in \(detail.stop(option.stopId)?.name ?? "?")")
                : model.journeyName(from: option.fromStopId, to: option.toStopId)
        }
        if let sight = detail.sights.first(where: { $0.id == file.sightId }) { return sight.name }
        return String(localized: "Whole trip")
    }
}
