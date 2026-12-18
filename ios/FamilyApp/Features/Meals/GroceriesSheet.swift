import SwiftUI

/// Sends the ingredients of the week's recipes to a list. The lines already
/// open in the list start unchecked; the user unchecks what is at home.
struct GroceriesSheet: View {
    /// The ingredient lines, each one once.
    let lines: [String]
    /// Called with the number of items the server added.
    let onAdded: (Int) -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var lists: [SharedList] = []
    @State private var hasLoaded = false
    @State private var listID: SharedList.ID?
    /// Folded texts of the items still open in the chosen list.
    @State private var openKeys: Set<String> = []
    /// Folded texts of the lines to add.
    @State private var checkedKeys: Set<String> = []
    @State private var isSaving = false

    private var checkedLines: [String] {
        lines.filter { checkedKeys.contains(MealText.fold($0)) }
    }

    var body: some View {
        NavigationStack {
            Form {
                if hasLoaded && lists.isEmpty {
                    Section {
                        Text("Create a list first")
                            .foregroundStyle(.secondary)
                    }
                } else if !lists.isEmpty {
                    Section {
                        Picker("List", selection: $listID) {
                            ForEach(lists) { list in
                                Text(list.displayEmoji + " " + list.name).tag(Optional(list.id))
                            }
                        }
                        .accessibilityIdentifier("groceries.list")
                    }
                }
                Section {
                    ForEach(lines, id: \.self) { line in
                        lineRow(line)
                    }
                }
            }
            .navigationTitle("Add to groceries")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Add \(checkedLines.count) items", action: add)
                        .accessibilityIdentifier("groceries.add")
                        .disabled(checkedLines.isEmpty || listID == nil || isSaving)
                }
            }
            .task { await loadLists() }
            .task(id: listID) { await loadItems() }
        }
    }

    private func lineRow(_ line: String) -> some View {
        let key = MealText.fold(line)
        let checked = checkedKeys.contains(key)
        return Button {
            if checked {
                checkedKeys.remove(key)
            } else {
                checkedKeys.insert(key)
            }
        } label: {
            HStack(spacing: 12) {
                Image(systemName: checked ? "checkmark.circle.fill" : "circle")
                    .font(.title3)
                    .foregroundStyle(checked ? AnyShapeStyle(Color.accentColor) : AnyShapeStyle(.secondary))
                VStack(alignment: .leading, spacing: 2) {
                    Text(line)
                        .foregroundStyle(.primary)
                    if openKeys.contains(key) {
                        Text("Already in the list")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                }
            }
        }
        .tint(.primary)
        .accessibilityAddTraits(checked ? .isSelected : [])
    }

    private func loadLists() async {
        await session.run { api in
            lists = try await api.get("lists")
            hasLoaded = true
            // The first grocery list, else the first list.
            listID = (lists.first { $0.kind == .grocery } ?? lists.first)?.id
        }
    }

    /// Reads the chosen list: what is already in it starts unchecked.
    private func loadItems() async {
        guard let listID else { return }
        await session.run { api in
            let items: [ListItem] = try await api.get("lists/\(listID)/items")
            openKeys = Set(items.filter { !$0.checked }.map { MealText.fold($0.text) })
            checkedKeys = Set(lines.map(MealText.fold).filter { !openKeys.contains($0) })
        }
    }

    private func add() {
        guard let listID else { return }
        isSaving = true
        let body = BulkItemsRequest(texts: checkedLines)
        Task {
            var added = 0
            let saved = await session.run { api in
                let result: BulkItemsResult = try await api.post("lists/\(listID)/items/bulk", encoding: body)
                added = result.added.count
            }
            isSaving = false
            if saved {
                // The lists screen shows new counts.
                NotificationCenter.default.post(name: .familyDataChanged, object: nil)
                onAdded(added)
                dismiss()
            }
        }
    }
}
