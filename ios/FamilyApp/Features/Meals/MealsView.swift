import SwiftUI

/// The meal planner: the meals of this week or next week, and the recipe
/// book. The planned recipes can fill a grocery list.
/// Shown from the More tab, which owns the NavigationStack.
struct MealsView: View {
    enum Part: String, CaseIterable, Identifiable {
        case week, recipes

        var id: String { rawValue }

        var title: LocalizedStringResource {
            switch self {
            case .week: "Week"
            case .recipes: "Recipes"
            }
        }
    }

    /// Only two weeks: the plan is about the coming days.
    enum WeekChoice: Int, CaseIterable, Identifiable {
        case thisWeek, nextWeek

        var id: Int { rawValue }

        var title: LocalizedStringResource {
            switch self {
            case .thisWeek: "This week"
            case .nextWeek: "Next week"
            }
        }
    }

    @Environment(AppSession.self) private var session
    @State private var part = Part.week
    @State private var weekChoice = WeekChoice.thisWeek
    @State private var meals: [Meal] = []
    @State private var recipes: [Recipe] = []
    @State private var hasLoaded = false
    /// Lunch rows are hidden when the week has no lunch, until this is set.
    @State private var showLunch = false
    @State private var editingSlot: MealSlotTarget?
    @State private var editingRecipe: RecipeEditor.Target?
    @State private var deletingRecipe: Recipe?
    @State private var addingToGroceries = false
    /// How many items the last "Add to groceries" added (shown for a moment).
    @State private var addedCount: Int?

    private var week: MealWeek { MealWeek(offset: weekChoice.rawValue) }

    /// The meals by "date/slot", like `Meal.id`.
    private var mealsByID: [String: Meal] {
        Dictionary(meals.map { ($0.id, $0) }, uniquingKeysWith: { _, last in last })
    }

    private var lunchVisible: Bool {
        let byID = mealsByID
        return showLunch || week.dayKeys.contains { byID["\($0)/\(MealSlot.lunch.rawValue)"] != nil }
    }

    /// The ingredient lines of the recipes planned this week, each line once
    /// (case, accents and spaces ignored), in the order of the week.
    private var groceryLines: [String] {
        let byID = mealsByID
        let recipesByID = Dictionary(recipes.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        var seen = Set<String>()
        var lines: [String] = []
        for day in week.dayKeys {
            for slot in MealSlot.planned {
                guard let recipeID = byID["\(day)/\(slot.rawValue)"]?.recipeId,
                      let recipe = recipesByID[recipeID] else { continue }
                for line in recipe.ingredients {
                    let key = MealText.fold(line)
                    if !key.isEmpty && seen.insert(key).inserted {
                        lines.append(line.trimmingCharacters(in: .whitespaces))
                    }
                }
            }
        }
        return lines
    }

    var body: some View {
        List {
            Section {
                Picker("Meals", selection: $part) {
                    ForEach(Part.allCases) { part in
                        Text(part.title).tag(part)
                    }
                }
                .pickerStyle(.segmented)
                .accessibilityIdentifier("meals.part")
                .listRowBackground(Color.clear)
                .listRowInsets(EdgeInsets())
            }

            switch part {
            case .week: weekSections
            case .recipes: recipeSection
            }
        }
        .readableContentWidth()
        .navigationTitle("Meals")
        .overlay {
            if hasLoaded && part == .recipes && recipes.isEmpty {
                ContentUnavailableView {
                    Label("No recipe yet", systemImage: "book")
                } actions: {
                    Button("New recipe") { editingRecipe = .create }
                        .buttonStyle(.borderedProminent)
                }
            }
        }
        .overlay(alignment: .bottom) {
            if let addedCount {
                Text("\(addedCount) items added")
                    .font(.subheadline.weight(.semibold))
                    .padding(.horizontal, 16)
                    .padding(.vertical, 10)
                    .background(.regularMaterial, in: Capsule())
                    .padding(.bottom, 16)
                    .transition(.move(edge: .bottom).combined(with: .opacity))
                    .accessibilityIdentifier("meals.added")
            }
        }
        .toolbar {
            if part == .recipes {
                ToolbarItem(placement: .primaryAction) {
                    Button("New recipe", systemImage: "plus") { editingRecipe = .create }
                        .accessibilityIdentifier("toolbar.add")
                        .keyboardShortcut("n", modifiers: .command)
                }
            }
            ToolbarItem(placement: .secondaryAction) {
                WideRefreshButton { await load() }
            }
        }
        .sheet(item: $editingSlot) { target in
            MealEditor(target: target, recipes: recipes) { await load() }
        }
        .sheet(item: $editingRecipe) { target in
            RecipeEditor(target: target) { await load() }
        }
        .sheet(isPresented: $addingToGroceries) {
            GroceriesSheet(lines: groceryLines) { count in
                withAnimation { addedCount = count }
            }
        }
        .confirmationDialog(
            Text(deletingRecipe?.name ?? ""),
            isPresented: Binding(get: { deletingRecipe != nil }, set: { if !$0 { deletingRecipe = nil } }),
            titleVisibility: .visible,
            presenting: deletingRecipe
        ) { recipe in
            Button("Delete", role: .destructive) { delete(recipe) }
        } message: { _ in
            Text("The meals already planned stay, as free text.")
        }
        .task(id: addedCount) {
            // Hide the confirmation after a few seconds.
            guard addedCount != nil else { return }
            try? await Task.sleep(for: .seconds(4))
            withAnimation { addedCount = nil }
        }
        .refreshable { await load() }
        .task(id: weekChoice) {
            showLunch = false
            await load()
        }
        .onFamilyDataChanged { await load() }
    }

    // MARK: Week

    @ViewBuilder
    private var weekSections: some View {
        Section {
            Picker("Week", selection: $weekChoice) {
                ForEach(WeekChoice.allCases) { choice in
                    Text(choice.title).tag(choice)
                }
            }
            .pickerStyle(.segmented)
            .accessibilityIdentifier("meals.week")
            Button("Add to groceries", systemImage: "cart.badge.plus") { addingToGroceries = true }
                .disabled(groceryLines.isEmpty)
                .accessibilityIdentifier("meals.addToGroceries")
            if !lunchVisible {
                Button("Show lunch", systemImage: "sun.max") {
                    withAnimation { showLunch = true }
                }
                .font(.subheadline)
                .accessibilityIdentifier("meals.showLunch")
            }
        }

        let byID = mealsByID
        let slots = lunchVisible ? MealSlot.planned : [.dinner]
        ForEach(Array(week.days.enumerated()), id: \.element) { index, day in
            Section {
                ForEach(slots) { slot in
                    let date = MealWeek.dayKey(day)
                    let meal = byID["\(date)/\(slot.rawValue)"]
                    Button {
                        editingSlot = MealSlotTarget(day: day, date: date, slot: slot, meal: meal)
                    } label: {
                        MealSlotRow(slot: slot, meal: meal)
                    }
                    // Rows read as text, not as tinted buttons.
                    .tint(.primary)
                    // The index of the day (0 = Monday): the UI test does not need dates.
                    .accessibilityIdentifier("meal.\(index).\(slot.rawValue)")
                }
            } header: {
                DayHeader(day: day)
            }
        }
    }

    // MARK: Recipes

    private var recipeSection: some View {
        Section {
            ForEach(recipes) { recipe in
                Button {
                    editingRecipe = .edit(recipe)
                } label: {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(recipe.name)
                            .font(.headline)
                            .foregroundStyle(.primary)
                        Text("\(recipe.ingredients.count) ingredients")
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                    .padding(.vertical, 2)
                }
                .tint(.primary)
                .swipeActions {
                    // Not a destructive role: the row must stay until the delete is confirmed.
                    Button("Delete", systemImage: "trash") { deletingRecipe = recipe }
                        .tint(.red)
                }
                .contextMenu {
                    Button("Delete", systemImage: "trash", role: .destructive) { deletingRecipe = recipe }
                }
            }
        }
    }

    // MARK: Data

    private func load() async {
        let week = week
        await session.run { api in
            async let loadedMeals: [Meal] = api.get("meals", query: [
                URLQueryItem(name: "from", value: week.from),
                URLQueryItem(name: "to", value: week.to),
            ])
            async let loadedRecipes: [Recipe] = api.get("recipes")
            (meals, recipes) = try await (loadedMeals, loadedRecipes)
            hasLoaded = true
        }
    }

    private func delete(_ recipe: Recipe) {
        recipes.removeAll { $0.id == recipe.id }
        Task {
            await session.run { api in try await api.delete("recipes/\(recipe.id)") }
            // Its meals now show their own title.
            await load()
        }
    }
}

/// The day and the slot of the meal editor.
struct MealSlotTarget: Identifiable {
    let day: Date
    /// "YYYY-MM-DD"
    let date: String
    let slot: MealSlot
    /// The meal already planned, if any.
    let meal: Meal?

    var id: String { "\(date)/\(slot.rawValue)" }
}

/// "Tuesday 3", with a mark on today.
private struct DayHeader: View {
    let day: Date

    var body: some View {
        HStack(spacing: 8) {
            Text(MealWeek.dayTitle(day))
            if MealWeek.calendar.isDateInToday(day) {
                Text("Today")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.white)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(.tint, in: Capsule())
            }
        }
    }
}

/// One slot of a day: the meal and its note, or "+" when empty.
private struct MealSlotRow: View {
    let slot: MealSlot
    let meal: Meal?

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            Text(slot.title)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .frame(width: 80, alignment: .leading)
            if let meal {
                VStack(alignment: .leading, spacing: 2) {
                    Text(meal.displayTitle)
                        .foregroundStyle(.primary)
                    if !meal.note.isEmpty {
                        Text(meal.note)
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                    }
                }
            } else {
                Image(systemName: "plus")
                    .foregroundStyle(Color.accentColor)
                    .accessibilityLabel("Add")
            }
            Spacer(minLength: 0)
        }
        .contentShape(Rectangle())
    }
}
