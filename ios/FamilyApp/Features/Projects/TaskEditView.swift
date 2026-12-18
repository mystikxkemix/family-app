import SwiftUI

/// Edits one task: title, status (with the reason when blocked), assignees
/// and note. Save sends only the fields that changed, so two people editing
/// different fields of the same task do not overwrite each other.
struct TaskEditView: View {
    let task: ProjectTask
    let onSave: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var title = ""
    @State private var status = TaskStatus.todo
    @State private var blockedReason = ""
    @State private var assigneeIds: [String] = []
    @State private var note = ""
    @State private var isSaving = false
    @State private var isConfirmingDelete = false

    private var trimmedTitle: String { title.trimmingCharacters(in: .whitespaces) }
    private var trimmedReason: String { blockedReason.trimmingCharacters(in: .whitespaces) }
    private var canSave: Bool {
        !trimmedTitle.isEmpty && !(status == .blocked && trimmedReason.isEmpty) && !isSaving
    }

    /// The household members, then the assignees who left the household
    /// (so they can still be removed).
    private var assigneeChoices: [String] {
        var ids: [String] = (session.me?.members ?? []).map(\.id)
        for id in task.assigneeIds where !ids.contains(id) {
            ids.append(id)
        }
        return ids
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Title", text: $title)
                        .accessibilityIdentifier("task.title")
                }

                Section("Status") {
                    Picker("Status", selection: $status) {
                        ForEach(TaskStatus.choices, id: \.self) { choice in
                            Text(choice.title).tag(choice)
                        }
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .accessibilityIdentifier("task.statusPicker")
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.clear)
                }

                if status == .blocked {
                    Section {
                        TextField("Blocked by", text: $blockedReason)
                            .accessibilityIdentifier("task.blockedReason")
                    } footer: {
                        Text("Why is it blocked? Required.")
                    }
                }

                Section("Assigned to") {
                    ForEach(assigneeChoices, id: \.self) { userId in
                        assigneeRow(userId)
                    }
                }

                Section {
                    TextField("Optional note", text: $note, axis: .vertical)
                        .lineLimit(2...6)
                        .accessibilityIdentifier("task.note")
                } header: {
                    Text("Note")
                } footer: {
                    if let changedAt = task.statusChangedAt, let changedBy = task.statusChangedBy {
                        let name = session.memberNameOrFormer(id: changedBy)
                        let date = changedAt.formatted(date: .abbreviated, time: .shortened)
                        Text("Status changed by \(name), \(date)")
                    }
                }

                Section {
                    Button("Delete task", role: .destructive) { isConfirmingDelete = true }
                        .frame(maxWidth: .infinity)
                        .accessibilityIdentifier("task.delete")
                }
            }
            .navigationTitle("Edit task")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", action: save)
                        .accessibilityIdentifier("task.save")
                        .disabled(!canSave)
                }
            }
            .confirmationDialog("Delete this task?", isPresented: $isConfirmingDelete, titleVisibility: .visible) {
                Button("Delete task", role: .destructive, action: delete)
                    .accessibilityIdentifier("task.confirmDelete")
            }
            .onAppear {
                title = task.title
                // An unknown status stays as is (no segment selected) until
                // the user picks one.
                status = task.status
                blockedReason = task.blockedReason
                assigneeIds = task.assigneeIds
                note = task.note
            }
        }
    }

    /// A member with a check mark when assigned. Tap to assign or unassign.
    private func assigneeRow(_ userId: String) -> some View {
        Button {
            if let index = assigneeIds.firstIndex(of: userId) {
                assigneeIds.remove(at: index)
            } else {
                assigneeIds.append(userId)
            }
        } label: {
            HStack(spacing: 12) {
                MemberAvatar(userId: userId)
                Text(session.memberNameOrFormer(id: userId))
                    .foregroundStyle(.primary)
                Spacer()
                if assigneeIds.contains(userId) {
                    Image(systemName: "checkmark")
                        .foregroundStyle(.tint)
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("task.assignee.\(userId)")
        .accessibilityAddTraits(assigneeIds.contains(userId) ? .isSelected : [])
    }

    /// Only the fields that changed. The API clears the reason when the task
    /// leaves "blocked", and refuses a reason for a task that is not blocked.
    private var changes: JSONBody {
        var body: JSONBody = [:]
        if trimmedTitle != task.title {
            body["title"] = .string(trimmedTitle)
        }
        if note != task.note {
            body["note"] = .string(note)
        }
        if Set(assigneeIds) != Set(task.assigneeIds) {
            body["assigneeIds"] = .array(assigneeIds.map { .string($0) })
        }
        if status != task.status {
            body["status"] = .string(status.rawValue)
        }
        if status == .blocked && (status != task.status || trimmedReason != task.blockedReason) {
            body["blockedReason"] = .string(trimmedReason)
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
                let _: ProjectTask = try await api.patch("projects/\(task.projectId)/tasks/\(task.id)", body)
            }
            isSaving = false
            if saved {
                await onSave()
                dismiss()
            }
        }
    }

    private func delete() {
        isSaving = true
        Task {
            let deleted = await session.run { api in
                try await api.delete("projects/\(task.projectId)/tasks/\(task.id)")
            }
            isSaving = false
            if deleted {
                await onSave()
                dismiss()
            }
        }
    }
}
