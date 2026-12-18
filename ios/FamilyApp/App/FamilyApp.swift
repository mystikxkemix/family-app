import SwiftUI

@main
struct FamilyApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var session = AppSession()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(session)
                .task {
                    if session.isLoggedIn {
                        await session.refreshMe()
                        await PushManager.shared.registerIfAllowed(session: session)
                    }
                }
                .onChange(of: scenePhase) { _, phase in
                    // Coming back to the app: the other person may have changed things.
                    if phase == .active && session.isLoggedIn {
                        NotificationCenter.default.post(name: .familyDataChanged, object: nil)
                    }
                }
        }
    }
}

/// Shows the login screen or the app, and the error alerts of both.
struct RootView: View {
    @Environment(AppSession.self) private var session

    var body: some View {
        @Bindable var session = session
        Group {
            if session.isLoggedIn && session.passwordChangeRequired {
                ChoosePasswordView()
            } else if session.isLoggedIn {
                MainTabView()
            } else {
                AuthView()
            }
        }
        .alert(
            "Something went wrong",
            isPresented: Binding(
                get: { session.errorMessage != nil },
                set: { if !$0 { session.errorMessage = nil } }
            ),
            actions: { Button("OK", role: .cancel) {} },
            message: { Text(session.errorMessage ?? "") }
        )
    }
}

/// The tabs, so a tapped push can select one.
enum AppTab: Hashable {
    case lists, watchlist, places, events, more
}

struct MainTabView: View {
    @State private var selection = AppTab.lists
    private let router = PushRouter.shared

    var body: some View {
        // A tab bar on iPhone; a sidebar (that can turn into a tab bar) on iPad.
        // In a narrow Split View, the iPad gets the iPhone tab bar.
        TabView(selection: $selection) {
            Tab("Lists", systemImage: "checklist", value: AppTab.lists) { ListsView() }
            Tab("Watchlist", systemImage: "popcorn", value: AppTab.watchlist) { WatchlistView() }
            Tab("Places", systemImage: "fork.knife", value: AppTab.places) { PlacesView() }
            Tab("Events", systemImage: "calendar", value: AppTab.events) { EventsView() }
            // Gifts, History, Budget and Settings: see MoreDestination. Keep 5
            // tabs at most: with a 6th, iPhone adds the system "More", whose
            // UIKit navigation bar doubles ours (issue #28). New screens go in More.
            Tab("More", systemImage: "ellipsis.circle", value: AppTab.more) { MoreView() }
        }
        .tabViewStyle(.sidebarAdaptable)
        // A tapped push opens projects, which live in the Lists tab.
        .onChange(of: router.pending) { _, route in
            if route != nil { selection = .lists }
        }
    }
}

extension View {
    /// Reloads when shared data may have changed (push, app reopened).
    func onFamilyDataChanged(_ action: @escaping @MainActor () async -> Void) -> some View {
        onReceive(NotificationCenter.default.publisher(for: .familyDataChanged)) { _ in
            Task { await action() }
        }
    }
}
