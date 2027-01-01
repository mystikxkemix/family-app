import SwiftUI

/// One trip: its steps, things to see, programme, lists and budget. While the
/// trip runs, a "Today" tab comes first.
struct TripDetailView: View {
    enum Tab: String, CaseIterable, Identifiable {
        case today, steps, sights, programme, prepare, budget

        var id: String { rawValue }

        var title: LocalizedStringResource {
            switch self {
            case .today: "Today"
            case .steps: "Steps"
            case .sights: "To see"
            case .programme: "Programme"
            case .prepare: "Prepare"
            case .budget: "Budget"
            }
        }
    }

    let tripId: String
    var initialTitle = ""

    @Environment(AppSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var model: TripDetailModel?
    /// Nil until chosen: "Today" during the trip, else the steps.
    @State private var chosenTab: Tab?
    @State private var showsEditor = false
    @State private var planning = false

    var body: some View {
        Group {
            if let model, let detail = model.detail {
                content(model, detail)
            } else {
                ProgressView()
            }
        }
        .navigationTitle(Text(verbatim: title))
        .navigationBarTitleDisplayMode(.inline)
        .task {
            if model == nil { model = TripDetailModel(tripId: tripId, session: session) }
            await model?.load()
        }
        .onFamilyDataChanged { await model?.load() }
        .onChange(of: model?.isGone) { _, isGone in
            if isGone == true { dismiss() }
        }
    }

    private var title: String {
        model?.detail.map { TripRoute.title($0.trip) } ?? initialTitle
    }

    private func tabs(_ detail: TripDetail) -> [Tab] {
        Tab.allCases.filter { $0 != .today || isRunning(detail.trip) }
    }

    private func isRunning(_ trip: Trip) -> Bool {
        let today = TripDay.today
        return trip.status == .planned && !trip.startDate.isEmpty && trip.startDate <= today && today <= trip.endDate
    }

    private func content(_ model: TripDetailModel, _ detail: TripDetail) -> some View {
        let available = tabs(detail)
        let tab = chosenTab.flatMap { available.contains($0) ? $0 : nil } ?? (isRunning(detail.trip) ? .today : .steps)
        // A ZStack, not a Group: the chips must survive a tab change to keep
        // their scroll position.
        return ZStack {
            switch tab {
            case .today: TripTodayTab(model: model, detail: detail)
            case .steps: TripStepsTab(model: model, detail: detail, plan: { planning = true })
            case .sights: TripSightsTab(model: model, detail: detail)
            case .programme: TripProgrammeTab(model: model, detail: detail, plan: { planning = true })
            case .prepare: TripPrepareTab(model: model, detail: detail)
            case .budget: TripBudgetTab(model: model, detail: detail)
            }
        }
        .refreshable {
            await model.load()
            await model.loadWeather()
        }
        .task(id: model.weatherInputs) { await model.loadWeather() }
        .safeAreaInset(edge: .top, spacing: 0) {
            chips(available, selected: tab)
        }
        .toolbar {
            if model.canEdit {
                ToolbarItem(placement: .primaryAction) {
                    Button("Edit trip", systemImage: "pencil") { showsEditor = true }
                        .accessibilityIdentifier("trip.edit")
                }
            }
            ToolbarItem(placement: .secondaryAction) {
                WideRefreshButton { await model.load() }
            }
        }
        .sheet(isPresented: $showsEditor) {
            NavigationStack {
                TripEditor(model: model, cancel: { showsEditor = false }) { _ in showsEditor = false }
            }
        }
        .sheet(isPresented: $planning) {
            PlanTripSheet(model: model, trip: detail.trip) { planning = false }
        }
    }

    /// Scrolling chips: five labels do not fit a segmented control in French.
    private func chips(_ tabs: [Tab], selected: Tab) -> some View {
        ScrollViewReader { proxy in
            ScrollView(.horizontal) {
                HStack(spacing: 8) {
                    ForEach(tabs) { tab in
                        Button {
                            chosenTab = tab
                        } label: {
                            Text(tab.title)
                                .font(.subheadline.weight(.semibold))
                                .padding(.horizontal, 14)
                                .padding(.vertical, 8)
                                .background(tab == selected ? Color.accentColor : Color.secondary.opacity(0.15), in: Capsule())
                                .foregroundStyle(tab == selected ? Color.white : Color.primary)
                        }
                        .buttonStyle(.plain)
                        .accessibilityIdentifier("trip.tab.\(tab.rawValue)")
                        .accessibilityAddTraits(tab == selected ? .isSelected : [])
                        .id(tab)
                    }
                }
                .padding(.horizontal)
                .padding(.vertical, 8)
                .frame(maxWidth: .infinity)
            }
            .scrollIndicators(.hidden)
            .background(.bar)
            .onAppear { proxy.scrollTo(selected, anchor: .center) }
            .onChange(of: selected) { _, tab in
                withAnimation { proxy.scrollTo(tab, anchor: .center) }
            }
        }
    }
}
