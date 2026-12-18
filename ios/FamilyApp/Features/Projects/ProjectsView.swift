import SwiftUI

/// The family projects, shown in the Lists tab under "Projects". On wide
/// screens (iPad), the projects and the tasks of the selected project are
/// side by side, like the lists.
struct ProjectsView: View {
    @Binding var mode: ListsMode

    @Environment(AppSession.self) private var session
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var projects: [Project] = []
    @State private var hasLoaded = false
    @State private var editing: ProjectEditor.Target?
    /// The project to delete, once the user confirms.
    @State private var deleting: Project?
    /// The project shown in the second column on wide screens.
    @State private var selectedProjectID: Project.ID?
    /// The pushed screens on iPhone, so a tapped push can open a project.
    @State private var path: [Project] = []
    private let router = PushRouter.shared

    var body: some View {
        if sizeClass == .regular {
            NavigationSplitView {
                decorated(
                    List(selection: $selectedProjectID) {
                        rows(linked: false)
                    }
                )
            } detail: {
                if let project = projects.first(where: { $0.id == selectedProjectID }) {
                    NavigationStack {
                        // The counts in the first column follow the changes.
                        ProjectDetailView(project: project) { await load() }
                    }
                    .id(project.id)
                } else {
                    ContentUnavailableView("Select a project", systemImage: "hammer")
                }
            }
            .onChange(of: projects) { _, newProjects in
                // Show the first project rather than an empty column.
                if selectedProjectID == nil || !newProjects.contains(where: { $0.id == selectedProjectID }) {
                    selectedProjectID = newProjects.first?.id
                }
            }
        } else {
            NavigationStack(path: $path) {
                decorated(
                    List {
                        rows(linked: true)
                    }
                )
                .navigationDestination(for: Project.self) { project in
                    ProjectDetailView(project: project)
                }
            }
        }
    }

    /// One row per project: a link on iPhone, a selectable row on iPad.
    @ViewBuilder
    private func rows(linked: Bool) -> some View {
        Section {
            ForEach(projects) { project in
                Group {
                    if linked {
                        NavigationLink(value: project) { ProjectRow(project: project) }
                    } else {
                        ProjectRow(project: project).tag(project.id)
                    }
                }
                .swipeActions {
                    Button("Delete", systemImage: "trash", role: .destructive) { deleting = project }
                    Button("Rename", systemImage: "pencil") { editing = .edit(project) }
                        .tint(.orange)
                }
            }
        } footer: {
            if !projects.isEmpty {
                Text("Swipe left on a project to rename or delete it.")
            }
        }
    }

    /// Title, toolbar, sheets and loading, shared by both layouts.
    private func decorated(_ content: some View) -> some View {
        content
            .navigationTitle("Lists")
            .overlay {
                if hasLoaded && projects.isEmpty {
                    ContentUnavailableView {
                        Label("No projects yet", systemImage: "hammer")
                    } description: {
                        Text("Plan a repair, a trip or a party as a set of tasks.")
                    } actions: {
                        Button("New project") { editing = .create }
                            .buttonStyle(.borderedProminent)
                    }
                }
            }
            // After the overlay, so the empty state never covers the picker.
            .safeAreaInset(edge: .top) { ListsModePicker(mode: $mode) }
            .toolbar {
                ToolbarItem(placement: .primaryAction) {
                    Button("New project", systemImage: "plus") { editing = .create }
                        .accessibilityIdentifier("toolbar.add")
                        .keyboardShortcut("n", modifiers: .command)
                }
                ToolbarItem(placement: .secondaryAction) {
                    WideRefreshButton { await load() }
                }
            }
            .sheet(item: $editing) { target in
                ProjectEditor(target: target) { await load() }
            }
            .confirmationDialog(
                "Delete this project?",
                isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
                titleVisibility: .visible,
                presenting: deleting
            ) { project in
                Button("Delete the project and its tasks", role: .destructive) { delete(project) }
                    .accessibilityIdentifier("project.confirmDelete")
            }
            .refreshable { await load() }
            .task {
                await load()
                await openPendingRoute()
            }
            .onFamilyDataChanged { await load() }
            .onChange(of: router.pending) { _, _ in
                Task { await openPendingRoute() }
            }
    }

    /// Opens the project of a tapped push. A task route keeps `pending` set:
    /// the project screen opens the task sheet, then clears it. A project that
    /// is gone leaves the user on this list.
    private func openPendingRoute() async {
        guard let route = router.pending else { return }
        if !projects.contains(where: { $0.id == route.projectID }) {
            // The project may be newer than the list on screen.
            await load()
        }
        guard let project = projects.first(where: { $0.id == route.projectID }) else {
            router.pending = nil
            return
        }
        if sizeClass == .regular {
            selectedProjectID = project.id
        } else {
            path = [project]
        }
        if case .project = route {
            router.pending = nil
        }
    }

    private func load() async {
        await session.run { api in
            projects = try await api.get("projects")
            hasLoaded = true
        }
    }

    private func delete(_ project: Project) {
        projects.removeAll { $0.id == project.id }
        Task {
            await session.run { api in try await api.delete("projects/\(project.id)") }
            await load()
        }
    }
}

private struct ProjectRow: View {
    let project: Project

    var body: some View {
        HStack(spacing: 12) {
            Text(project.displayEmoji)
                .font(.title2)
            VStack(alignment: .leading, spacing: 4) {
                Text(project.name)
                    .font(.headline)
                HStack(spacing: 6) {
                    if project.todoCount + project.blockedCount + project.doneCount == 0 {
                        Text("No tasks yet")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                    if project.todoCount > 0 {
                        CountBadge(text: Text("\(project.todoCount) to do"), color: .secondary)
                    }
                    if project.blockedCount > 0 {
                        CountBadge(text: Text("\(project.blockedCount) blocked"), color: .orange)
                    }
                    if project.doneCount > 0 {
                        CountBadge(text: Text("\(project.doneCount) done"), color: .green)
                    }
                }
            }
        }
        .padding(.vertical, 4)
    }
}

/// A small colored capsule with a count ("2 done").
private struct CountBadge: View {
    let text: Text
    let color: Color

    var body: some View {
        text
            .font(.caption.weight(.medium))
            .foregroundStyle(color)
            .padding(.horizontal, 8)
            .padding(.vertical, 2)
            .background(color.opacity(0.15), in: Capsule())
    }
}

/// Creates or renames a project.
struct ProjectEditor: View {
    enum Target: Identifiable {
        case create
        case edit(Project)

        var id: String {
            switch self {
            case .create: "new"
            case .edit(let project): project.id
            }
        }
    }

    let target: Target
    let onSave: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var emoji = ""
    @State private var isSaving = false

    var body: some View {
        NavigationStack {
            Form {
                TextField("Name", text: $name)
                    .accessibilityIdentifier("editor.name")
                TextField("Emoji (optional)", text: $emoji)
                    .accessibilityIdentifier("editor.emoji")
            }
            .navigationTitle(isNew ? "New project" : "Rename project")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", action: save)
                        .accessibilityIdentifier("editor.save")
                        .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || isSaving)
                }
            }
            .onAppear {
                if case .edit(let project) = target {
                    name = project.name
                    emoji = project.emoji
                }
            }
        }
        .presentationDetents([.medium])
    }

    private var isNew: Bool {
        if case .create = target { return true }
        return false
    }

    private func save() {
        isSaving = true
        let body: JSONBody = [
            "name": .string(name.trimmingCharacters(in: .whitespaces)),
            "emoji": .string(emoji.trimmingCharacters(in: .whitespaces)),
        ]
        Task {
            let saved = await session.run { api in
                switch target {
                case .create:
                    let _: Project = try await api.post("projects", body)
                case .edit(let project):
                    let _: Project = try await api.patch("projects/\(project.id)", body)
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
