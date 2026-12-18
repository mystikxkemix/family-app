import SwiftUI

extension EnvironmentValues {
    /// True for a screen opened from the More tab: More already owns the
    /// NavigationStack.
    @Entry var isInMoreTab = false
}

/// The NavigationStack of a main screen. Use it instead of `NavigationStack`
/// at the root of every screen that is a tab or a row of More. Opened from
/// More, the screen is pushed on More's own stack: it then adds no stack
/// (two stacks show two navigation bars and two back buttons, issue #28).
/// So a screen works the same in the tab bar and under More.
/// Sheets keep a plain `NavigationStack`.
struct TabNavigationStack<Content: View>: View {
    @Environment(\.isInMoreTab) private var isInMoreTab
    @ViewBuilder let content: Content

    var body: some View {
        if isInMoreTab {
            content
        } else {
            NavigationStack { content }
        }
    }
}
