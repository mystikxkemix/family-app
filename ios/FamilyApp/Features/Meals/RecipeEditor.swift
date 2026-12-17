import SwiftUI

/// Adds or edits a recipe: a name and its ingredients, one per line.
struct RecipeEditor: View {
    enum Target: Identifiable {
        case create
        case edit(Recipe)

        var id: String {
            switch self {
            case .create: "new"
            case .edit(let recipe): recipe.id
            }
        }
    }

    let target: Target
    let onSave: () async -> Void

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var ingredients = ""
    @State private var isSaving = false

    private var trimmedName: String { name.trimmingCharacters(in: .whitespaces) }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Name", text: $name)
                        .accessibilityIdentifier("editor.name")
                }
                Section("Ingredients") {
                    TextField("One ingredient per line", text: $ingredients, axis: .vertical)
                        .lineLimit(5...20)
                        .accessibilityIdentifier("recipe.ingredients")
                }
            }
            .navigationTitle(isNew ? "New recipe" : "Edit recipe")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save", action: save)
                        .accessibilityIdentifier("editor.save")
                        .disabled(trimmedName.isEmpty || isSaving)
                }
            }
            .onAppear {
                if case .edit(let recipe) = target {
                    name = recipe.name
                    ingredients = recipe.ingredients.joined(separator: "\n")
                }
            }
        }
    }

    private var isNew: Bool {
        if case .create = target { return true }
        return false
    }

    private func save() {
        isSaving = true
        let body = RecipeUpdate(name: trimmedName, ingredients: MealText.lines(ingredients))
        Task {
            let saved = await session.run { api in
                switch target {
                case .create:
                    let _: Recipe = try await api.post("recipes", encoding: body)
                case .edit(let recipe):
                    let _: Recipe = try await api.patch("recipes/\(recipe.id)", encoding: body)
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
