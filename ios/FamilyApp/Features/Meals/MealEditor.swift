import SwiftUI

/// Plans one slot: a recipe of the book or a free meal text, with an
/// optional note. Can also remove the planned meal.
struct MealEditor: View {
    let target: MealSlotTarget
    let recipes: [Recipe]
    let onSave: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var search = ""
    @State private var recipeID: String?
    @State private var title = ""
    @State private var note = ""
    @State private var isSaving = false

    /// "Tuesday 3 · Dinner" (a plain String: not a catalog key).
    private var screenTitle: String {
        MealWeek.dayTitle(target.day) + " · " + String(localized: target.slot.title)
    }

    private var trimmedTitle: String { title.trimmingCharacters(in: .whitespaces) }

    private var visibleRecipes: [Recipe] {
        let query = MealText.fold(search)
        guard !query.isEmpty else { return recipes }
        return recipes.filter { MealText.fold($0.name).contains(query) }
    }

    var body: some View {
        NavigationStack {
            Form {
                Section("Recipes") {
                    if recipes.isEmpty {
                        Text("No recipe yet")
                            .foregroundStyle(.secondary)
                    } else {
                        TextField("Search recipes", text: $search)
                            .accessibilityIdentifier("meal.search")
                            .autocorrectionDisabled()
                        ForEach(visibleRecipes) { recipe in
                            Button {
                                recipeID = recipe.id
                                title = ""
                            } label: {
                                HStack {
                                    Text(recipe.name)
                                        .foregroundStyle(.primary)
                                    Spacer()
                                    if recipeID == recipe.id {
                                        Image(systemName: "checkmark")
                                            .foregroundStyle(Color.accentColor)
                                    }
                                }
                            }
                            .tint(.primary)
                            .accessibilityAddTraits(recipeID == recipe.id ? .isSelected : [])
                        }
                    }
                }
                Section("Or a free meal") {
                    TextField("e.g. Leftovers", text: $title)
                        .accessibilityIdentifier("meal.title")
                        .onChange(of: title) { _, newTitle in
                            // A free meal replaces the picked recipe.
                            if !newTitle.trimmingCharacters(in: .whitespaces).isEmpty { recipeID = nil }
                        }
                }
                Section {
                    TextField("Note", text: $note, axis: .vertical)
                        .lineLimit(1...4)
                        .accessibilityIdentifier("meal.note")
                }
                if target.meal != nil {
                    Section {
                        Button("Remove", role: .destructive, action: remove)
                            .accessibilityIdentifier("meal.remove")
                            .disabled(isSaving)
                    }
                }
            }
            .navigationTitle(screenTitle)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", action: save)
                        .accessibilityIdentifier("editor.save")
                        .disabled((recipeID == nil && trimmedTitle.isEmpty) || isSaving)
                }
            }
            .onAppear {
                guard let meal = target.meal else { return }
                if let id = meal.recipeId, recipes.contains(where: { $0.id == id }) {
                    recipeID = id
                } else {
                    title = meal.title
                }
                note = meal.note
            }
        }
    }

    private var path: String { "meals/\(target.date)/\(target.slot.rawValue)" }

    private func save() {
        isSaving = true
        // Only the fields of the API: it refuses unknown ones.
        var body: JSONBody = ["note": .string(note.trimmingCharacters(in: .whitespacesAndNewlines))]
        if let recipeID {
            body["recipeId"] = .string(recipeID)
        } else {
            body["title"] = .string(trimmedTitle)
        }
        Task {
            let saved = await session.run { api in
                let _: Meal = try await api.put(path, body)
            }
            isSaving = false
            if saved {
                await onSave()
                dismiss()
            }
        }
    }

    private func remove() {
        isSaving = true
        Task {
            let removed = await session.run { api in try await api.delete(path) }
            isSaving = false
            if removed {
                await onSave()
                dismiss()
            }
        }
    }
}
