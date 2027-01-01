import SwiftUI

/// A screen of the More tab. To add a screen: add a case, its title, its
/// symbol and its view in `MoreView.screen(_:)`.
enum MoreDestination: String, Hashable, CaseIterable, Identifiable {
    case gifts, trips, history, meals, chores, budget, settings

    var id: String { rawValue }

    var title: LocalizedStringResource {
        switch self {
        case .gifts: "Gifts"
        case .trips: "Trips"
        case .history: "History"
        case .meals: "Meals"
        case .chores: "Chores"
        case .budget: "Budget"
        case .settings: "Settings"
        }
    }

    var systemImage: String {
        switch self {
        case .gifts: "gift"
        case .trips: "suitcase"
        case .history: "clock.arrow.circlepath"
        case .meals: "frying.pan"
        case .chores: "bubbles.and.sparkles"
        case .budget: "eurosign.circle"
        case .settings: "gearshape"
        }
    }

    /// Salaries are private: only the accounts allowed by an admin see the budget.
    func isVisible(for me: MeResponse?) -> Bool {
        switch self {
        case .budget: me?.user.canSeeBudget == true
        case .gifts, .trips, .history, .meals, .chores, .settings: true
        }
    }
}

/// The screens that do not have their own tab. This view owns the
/// NavigationStack: the screens it opens must not add their own (none, or
/// `TabNavigationStack`, which adds none here).
struct MoreView: View {
    @Environment(AppSession.self) private var session

    private var destinations: [MoreDestination] {
        MoreDestination.allCases.filter { $0.isVisible(for: session.me) }
    }

    var body: some View {
        NavigationStack {
            List(destinations) { destination in
                NavigationLink(value: destination) {
                    Label { Text(destination.title) } icon: { Image(systemName: destination.systemImage) }
                }
                .accessibilityIdentifier("more.\(destination.rawValue)")
            }
            .readableContentWidth()
            .navigationTitle("More")
            .navigationDestination(for: MoreDestination.self) { destination in
                screen(destination)
                    .environment(\.isInMoreTab, true)
            }
        }
    }

    @ViewBuilder
    private func screen(_ destination: MoreDestination) -> some View {
        switch destination {
        case .gifts: GiftsView()
        case .trips: TripsView()
        case .history: HistoryView()
        case .meals: MealsView()
        case .chores: ChoresView()
        case .budget: BudgetView()
        case .settings: SettingsView().readableContentWidth()
        }
    }
}
