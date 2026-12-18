import SwiftUI

/// The tasks of one project, in three sections: Blocked (on top, so nobody
/// misses them), To do, Done. Tap the icon to mark a task done, tap the row
/// to edit it, swipe to delete.
struct ProjectDetailView: View {
    let project: Project
    /// Called after the tasks changed (the iPad shows the counts next to it).
    var onChange: (() async -> Void)?

    /// Above this many done tasks, the Done section starts folded.
    private static let foldDoneAbove = 10

    @Environment(AppSession.self) private var session
    @State private var tasks: [ProjectTask] = []
    @State private var newTaskTitle = ""
    @State private var editingTask: ProjectTask?
    @State private var showsAllDone = false
    @FocusState private var isAddFieldFocused: Bool
    private let router = PushRouter.shared

    private var blockedTasks: [ProjectTask] { tasks.filter { $0.status == .blocked } }
    /// A status from a newer server shows here, with the tasks to do.
    private var todoTasks: [ProjectTask] { tasks.filter { $0.status == .todo || $0.status == .unknown } }
    /// Newest first.
    private var doneTasks: [ProjectTask] {
        tasks.filter { $0.status == .done }
            .sorted { ($0.statusChangedAt ?? .distantPast) > ($1.statusChangedAt ?? .distantPast) }
    }
    private var isDoneFoldable: Bool { doneTasks.count > Self.foldDoneAbove }

    var body: some View {
        List {
            if !blockedTasks.isEmpty {
                Section("Blocked") {
                    taskRows(blockedTasks)
                }
            }

            Section("To do") {
                taskRows(todoTasks)
                HStack {
                    Image(systemName: "plus")
                        .foregroundStyle(.tint)
                    TextField("Add a task", text: $newTaskTitle)
                        .accessibilityIdentifier("project.addTask")
                        .focused($isAddFieldFocused)
                        .submitLabel(.done)
                        .onSubmit(addTask)
                }
            }

            if !doneTasks.isEmpty {
                Section {
                    if !isDoneFoldable || showsAllDone {
                        taskRows(doneTasks)
                    }
                } header: {
                    doneHeader
                }
            }
        }
        .navigationTitle(project.displayEmoji + " " + project.name)
        .navigationBarTitleDisplayMode(.inline)
        .sheet(item: $editingTask) { task in
            TaskEditView(task: task) {
                await load()
                await onChange?()
            }
        }
        .refreshable { await load() }
        .task {
            await load()
            openPendingTask()
        }
        .onFamilyDataChanged { await load() }
        .onChange(of: router.pending) { _, _ in openPendingTask() }
    }

    /// Opens the edit sheet of the task of a tapped push (a task route for
    /// this project). A deleted task just leaves the tasks list open.
    private func openPendingTask() {
        guard case .task(let projectID, let taskID)? = router.pending, projectID == project.id else { return }
        router.pending = nil
        if let task = tasks.first(where: { $0.id == taskID }) {
            editingTask = task
        }
    }

    /// "Done", or a button that folds and unfolds a long Done section.
    @ViewBuilder
    private var doneHeader: some View {
        if isDoneFoldable {
            Button {
                withAnimation { showsAllDone.toggle() }
            } label: {
                HStack {
                    Text("Done (\(doneTasks.count))")
                    Spacer()
                    Image(systemName: showsAllDone ? "chevron.down" : "chevron.right")
                }
            }
            .accessibilityIdentifier("project.toggleDone")
        } else {
            Text("Done")
        }
    }

    private func taskRows(_ rows: [ProjectTask]) -> some View {
        ForEach(rows) { task in
            TaskRow(task: task, toggle: { toggle(task) }, edit: { editingTask = task })
                .swipeActions { deleteButton(task) }
        }
    }

    private func deleteButton(_ task: ProjectTask) -> some View {
        Button("Delete", systemImage: "trash", role: .destructive) {
            tasks.removeAll { $0.id == task.id }
            Task {
                await session.run { api in try await api.delete("projects/\(project.id)/tasks/\(task.id)") }
                await onChange?()
            }
        }
    }

    private func load() async {
        await session.run { api in
            tasks = try await api.get("projects/\(project.id)/tasks")
        }
    }

    /// Adds the task and keeps the keyboard open for the next one.
    private func addTask() {
        let title = newTaskTitle.trimmingCharacters(in: .whitespaces)
        guard !title.isEmpty else { return }
        newTaskTitle = ""
        isAddFieldFocused = true
        Task {
            await session.run { api in
                let task: ProjectTask = try await api.post("projects/\(project.id)/tasks", ["title": .string(title)])
                tasks.append(task)
            }
            await onChange?()
        }
    }

    /// To do <-> Done at once, then saves. A failure reloads the truth.
    /// A blocked task opens the edit sheet instead: one tap must not drop
    /// the reason without the user seeing it.
    private func toggle(_ task: ProjectTask) {
        if task.status == .blocked {
            editingTask = task
            return
        }
        guard let index = tasks.firstIndex(where: { $0.id == task.id }) else { return }
        let newStatus: TaskStatus = task.status == .done ? .todo : .done
        withAnimation {
            tasks[index].status = newStatus
            tasks[index].statusChangedAt = .now
            tasks[index].statusChangedBy = session.me?.user.id
        }
        Task {
            let saved = await session.run { api in
                let updated: ProjectTask = try await api.patch(
                    "projects/\(project.id)/tasks/\(task.id)", ["status": .string(newStatus.rawValue)])
                if let index = tasks.firstIndex(where: { $0.id == updated.id }) {
                    tasks[index] = updated
                }
            }
            if !saved { await load() }
            await onChange?()
        }
    }
}

private struct TaskRow: View {
    let task: ProjectTask
    let toggle: () -> Void
    let edit: () -> Void

    var body: some View {
        HStack(spacing: 12) {
            Button(action: toggle) {
                statusIcon
                    .font(.title3)
            }
            .buttonStyle(.borderless)
            .accessibilityIdentifier("task.status.\(task.title)")
            .accessibilityLabel(Text(task.status.title))

            // The rest of the row opens the edit sheet.
            Button(action: edit) {
                HStack(spacing: 8) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(task.title)
                            .strikethrough(task.status == .done)
                            .foregroundStyle(task.status == .done ? .secondary : .primary)
                        if task.status == .blocked {
                            Text("Blocked: \(task.blockedReason)")
                                .font(.caption)
                                .foregroundStyle(.orange)
                        } else if task.assigneeIds.isEmpty {
                            Text("Nobody assigned")
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                    Spacer(minLength: 0)
                    AvatarStack(userIds: task.assigneeIds)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
    }

    @ViewBuilder
    private var statusIcon: some View {
        switch task.status {
        case .blocked:
            Image(systemName: "exclamationmark.circle.fill")
                .foregroundStyle(.orange)
        case .done:
            Image(systemName: "checkmark.circle.fill")
                .foregroundStyle(.green)
        case .todo, .unknown:
            Image(systemName: "circle")
                .foregroundStyle(.secondary)
        }
    }
}

/// The assignees of a task, as overlapping initials.
private struct AvatarStack: View {
    let userIds: [String]

    var body: some View {
        HStack(spacing: -6) {
            ForEach(userIds, id: \.self) { userId in
                MemberAvatar(userId: userId)
                    .overlay(Circle().stroke(Color(.systemBackground), lineWidth: 1.5))
            }
        }
    }
}

/// A household member as a colored circle with initials. A member who left
/// shows as a gray "?".
struct MemberAvatar: View {
    let userId: String
    var size: CGFloat = 26

    @Environment(AppSession.self) private var session

    var body: some View {
        let member = session.member(id: userId)
        Text(member.map { Self.initials(of: $0.displayName) } ?? "?")
            .font(.system(size: size * 0.42, weight: .semibold))
            .foregroundStyle(.white)
            .frame(width: size, height: size)
            .background(member == nil ? Color.gray : Self.color(for: userId), in: Circle())
            .accessibilityLabel(Text(member?.displayName ?? String(localized: "Former member")))
    }

    /// The first two letters of a one-word name, else the first letter of
    /// the first two words: "Alex" -> "AL", "Anne Marie" -> "AM".
    static func initials(of name: String) -> String {
        let words = name.split(separator: " ")
        if words.count >= 2, let first = words[0].first, let second = words[1].first {
            return String([first, second]).uppercased()
        }
        return String(name.prefix(2)).uppercased()
    }

    /// The same color for the same member on every screen.
    static func color(for userId: String) -> Color {
        let palette: [Color] = [.blue, .purple, .teal, .pink, .indigo, .mint, .brown, .cyan]
        var sum = 0
        for scalar in userId.unicodeScalars {
            sum = (sum &+ Int(scalar.value)) % 1_000_003
        }
        return palette[sum % palette.count]
    }
}

extension AppSession {
    /// The name of a member, or "Former member" for someone who left the
    /// household (tasks may still point to them).
    func memberNameOrFormer(id: String) -> String {
        member(id: id)?.displayName ?? String(localized: "Former member")
    }
}
