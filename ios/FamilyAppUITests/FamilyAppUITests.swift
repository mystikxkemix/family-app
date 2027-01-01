import XCTest

/// Settings written by Scripts/ui-test.sh to build/ui-test/settings.json:
/// the test API address and its admin account (ADMIN_USERNAME / ADMIN_PASSWORD).
private struct UITestSettings: Decodable {
    let serverURL: String
    let adminUsername: String
    let adminPassword: String
    let screenshotsDir: String

    static func load() throws -> UITestSettings {
        // FamilyAppUITests/FamilyAppUITests.swift -> ios/build/ui-test/settings.json
        let iosDirectory = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        let file = iosDirectory.appending(path: "build/ui-test/settings.json")
        guard let data = try? Data(contentsOf: file) else {
            throw XCTSkip("No \(file.path). Run the UI tests with Scripts/ui-test.sh.")
        }
        return try JSONDecoder().decode(UITestSettings.self, from: data)
    }
}

/// Walks through every screen after login: first admin login with the forced
/// password change, lists, watchlist, places, events, gifts, meals and settings
/// (the last three in the More tab), in English,
/// then checks the tabs in French.
@MainActor
final class FamilyAppUITests: XCTestCase {
    private var app = XCUIApplication()
    private var settings: UITestSettings!
    /// Unchecked items in the Groceries list, tracked by the steps that add or
    /// check items, so later steps never hard-code the count.
    private var groceriesLeft = 0

    func testScreensAfterLogin() throws {
        continueAfterFailure = false
        settings = try UITestSettings.load()
        app.launchArguments = ["-uiTesting", "-uiTestReset", "-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()

        firstAdminLogin()
        checkLists()
        checkWatchlist()
        try checkJellyfin()
        try checkShow()
        checkPlaces()
        checkEvents()
        checkGifts()
        checkMeals()
        checkSettings()
        checkIPadLandscape()
        checkProjects()
        checkFrenchTabs()
        try checkOneBarUnderMore()
    }

    /// Sorts two lists and their items by drag and drop in edit mode, checks
    /// the orders survive a relaunch (they come from the server), then moves an
    /// item to the other list with the long-press menu.
    /// Runs after testScreensAfterLogin (alphabetical order): the admin
    /// password may already be changed, so the login handles both cases.
    func testSortAndMoveLists() throws {
        continueAfterFailure = false
        settings = try UITestSettings.load()
        app.launchArguments = ["-uiTesting", "-uiTestReset", "-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        loginAllowingChangedPassword()

        // Two lists, "Sort A" then "Sort B", with items.
        tab("Lists").tap()
        for name in ["Sort A", "Sort B"] {
            app.buttons["toolbar.add"].tap()
            type(name, into: app.textFields["editor.name"])
            app.buttons["editor.save"].tap()
            XCTAssertTrue(app.staticTexts[name].firstMatch.waitForExistence(timeout: 10), "\(name) not created")
        }
        addItems(["Apple", "Banana", "Cherry"], toList: "Sort A")
        addItems(["Zed"], toList: "Sort B")
        XCTAssertTrue(isAbove("Sort A", "Sort B"), "new lists must start as A, B")
        snapshot("50-sort-lists-before")

        // Lists: edit mode, drag B above A.
        editButton(inBar: "Lists").tap()
        dragHandle(ofRowNamed: "Sort B", to: app.staticTexts["Sort A"].firstMatch)
        editButton(inBar: "Lists").tap()
        snapshot("51-sort-lists-after-drag")
        XCTAssertTrue(isAbove("Sort B", "Sort A"), "list drag did not reorder")

        // Persisted: a new launch (still logged in) reads the order from the server.
        relaunchKeepingSession()
        tab("Lists").tap()
        XCTAssertTrue(app.staticTexts["Sort A"].firstMatch.waitForExistence(timeout: 10))
        XCTAssertTrue(isAbove("Sort B", "Sort A"), "list order not persisted")
        snapshot("52-sort-lists-persisted")

        // Items: edit mode in "Sort A", drag Cherry above Apple.
        app.staticTexts["Sort A"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["Cherry"].waitForExistence(timeout: 10))
        XCTAssertTrue(isAbove("Apple", "Banana") && isAbove("Banana", "Cherry"), "items must start as Apple, Banana, Cherry")
        editButton(inBar: "Sort A").tap()
        dragHandle(ofRowNamed: "Cherry", to: app.staticTexts["Apple"])
        editButton(inBar: "Sort A").tap()
        snapshot("53-sort-items-after-drag")
        XCTAssertTrue(isAbove("Cherry", "Apple") && isAbove("Apple", "Banana"), "item drag did not reorder")

        relaunchKeepingSession()
        tab("Lists").tap()
        app.staticTexts["Sort A"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["Cherry"].waitForExistence(timeout: 10))
        XCTAssertTrue(isAbove("Cherry", "Apple") && isAbove("Apple", "Banana"), "item order not persisted")
        snapshot("54-sort-items-persisted")

        // Move: long press Apple > Move to… > Sort B.
        app.staticTexts["Apple"].press(forDuration: 1.2)
        let moveTo = app.buttons["Move to…"]
        XCTAssertTrue(moveTo.waitForExistence(timeout: 5), "no Move to… in the long-press menu")
        snapshot("55-move-menu")
        moveTo.tap()
        let target = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Sort B")).firstMatch
        XCTAssertTrue(target.waitForExistence(timeout: 5), "Sort B not offered in Move to…")
        snapshot("56-move-submenu")
        target.tap()
        let gone = XCTNSPredicateExpectation(predicate: NSPredicate(format: "exists == false"), object: app.staticTexts["Apple"])
        XCTAssertEqual(XCTWaiter.wait(for: [gone], timeout: 10), .completed, "Apple still in Sort A")
        XCTAssertTrue(app.staticTexts["Banana"].exists && app.staticTexts["Cherry"].exists)
        snapshot("57-move-source-list")

        // The item is at the end of the other list.
        if !isPad {
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
        app.staticTexts["Sort B"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["Apple"].waitForExistence(timeout: 10), "Apple not in Sort B")
        XCTAssertTrue(isAbove("Zed", "Apple"), "moved item must be at the end of Sort B")
        snapshot("58-move-target-list")
    }

    /// A trip from idea to plan: two stops, two hotels and the chosen one, a
    /// sight placed on a day, then the same trip without the server (read-only
    /// cache; ui-test.sh stops and restarts the API) and in French.
    func testTrips() throws {
        continueAfterFailure = false
        settings = try UITestSettings.load()
        app.launchArguments = ["-uiTesting", "-uiTestReset", "-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        loginAllowingChangedPassword()

        openMore("more.trips")
        XCTAssertTrue(app.staticTexts["No trips yet"].waitForExistence(timeout: 10))
        snapshot("70-trips-empty")

        // An idea, from the quick add.
        app.buttons["toolbar.add"].tap()
        type("Japan", into: element(identifier: "quickAdd.text"))
        app.buttons["quickAdd.next"].tap()
        XCTAssertTrue(app.buttons["quickAdd.form"].waitForExistence(timeout: 5))
        snapshot("71-trips-quick-add")
        app.buttons["quickAdd.form"].tap()
        XCTAssertTrue(app.textFields["trip.duration"].waitForExistence(timeout: 5))
        type("10 days", into: app.textFields["trip.duration"])
        type("4000", into: app.textFields["trip.budget"])
        snapshot("72-trips-new-idea")
        app.buttons["editor.save"].tap()

        // The trip opens: plan it.
        XCTAssertTrue(app.buttons["trip.plan"].waitForExistence(timeout: 10), "the new idea did not open")
        XCTAssertTrue(
            app.navigationBars.matching(NSPredicate(format: "identifier CONTAINS %@", "Japan")).firstMatch.exists,
            "no title on the new trip")
        snapshot("73-trips-idea")
        app.buttons["trip.plan"].tap()
        type("Lyon", into: app.textFields["trip.homeCity"])
        snapshot("74-trips-plan-sheet")
        app.buttons["editor.save"].tap()

        for name in ["Tokyo", "Kyoto"] {
            let add = app.buttons["trip.addStop"]
            reveal(add)
            add.tap()
            type(name, into: app.textFields["editor.name"])
            app.buttons["editor.save"].tap()
            XCTAssertTrue(app.textFields["editor.name"].waitForNonExistence(timeout: 10), "\(name) not saved")
        }
        scrollToTop()
        snapshot("75-trips-steps")

        // Two hotels in Tokyo, one chosen.
        let stay = app.buttons["trip.stay.Tokyo"]
        reveal(stay)
        stay.tap()
        for (name, price) in [("Sakura Hotel", "420"), ("Bamboo Inn", "510")] {
            let add = app.buttons["options.add"]
            XCTAssertTrue(add.waitForExistence(timeout: 5))
            reveal(add)
            add.tap()
            type(name, into: app.textFields["editor.name"])
            type(price, into: app.textFields["option.price"])
            app.buttons["editor.save"].tap()
            XCTAssertTrue(app.textFields["editor.name"].waitForNonExistence(timeout: 10), "\(name) not saved")
        }
        scrollToTop()
        snapshot("76-trips-stays")
        let choose = app.buttons["option.choose.Sakura Hotel"]
        reveal(choose)
        choose.tap()
        XCTAssertTrue(app.buttons["option.undo.Sakura Hotel"].waitForExistence(timeout: 10), "hotel not chosen")
        scrollToTop()
        snapshot("77-trips-stay-chosen")
        app.navigationBars.buttons.element(boundBy: 0).tap()

        // A thing to see, placed on a day.
        let sights = app.buttons["trip.tab.sights"]
        XCTAssertTrue(sights.waitForExistence(timeout: 5))
        sights.tap()
        app.buttons["trip.addSight"].tap()
        type("Old temple", into: app.textFields["editor.name"])
        app.buttons["editor.save"].tap()
        let place = app.buttons["sight.place.Old temple"]
        XCTAssertTrue(place.waitForExistence(timeout: 10), "sight not added")
        place.tap()
        let day = app.buttons.matching(NSPredicate(format: "label MATCHES %@", "(Mon|Tue|Wed|Thu|Fri|Sat|Sun), .*")).firstMatch
        XCTAssertTrue(day.waitForExistence(timeout: 5), "no day in the menu")
        day.tap()
        wait(for: place, labelContaining: ",")
        snapshot("78-trips-sights")

        app.buttons["trip.tab.programme"].tap()
        XCTAssertTrue(app.staticTexts["Old temple"].firstMatch.waitForExistence(timeout: 5), "sight not in the programme")
        snapshot("79-trips-programme")
        app.buttons["trip.tab.prepare"].tap()
        snapshot("80-trips-prepare")
        app.buttons["trip.tab.budget"].tap()
        XCTAssertTrue(element(containing: "Sakura Hotel").waitForExistence(timeout: 5) || element(containing: "Stay").exists)
        snapshot("81-trips-budget")
        app.buttons["trip.tab.steps"].tap()
        // The coordinates are off in the tests (GEOCODER_URL=off): no map.
        snapshot("82-trips-steps-after")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        XCTAssertTrue(app.descendants(matching: .any)["trips.row.Japan"].firstMatch.waitForExistence(timeout: 10))
        // Back on the list, the planned trip is fetched for offline reading.
        Thread.sleep(forTimeInterval: 2)
        snapshot("83-trips-list")

        // The trip starts today, with places on the map and a way to travel
        // (set through the API: the tests have no geocoder).
        let token = try XCTUnwrap(
            try apiCall("POST", "auth/login", ["username": settings.adminUsername, "password": "password-1"])["token"] as? String)
        let trips = try XCTUnwrap(try apiJSON("GET", "trips", nil, token: token) as? [[String: Any]])
        let id = try XCTUnwrap(trips.first { $0["name"] as? String == "Japan" }?["id"] as? String)
        let format = DateFormatter()
        format.dateFormat = "yyyy-MM-dd"
        let detail = try apiCall("PATCH", "trips/\(id)", ["startDate": format.string(from: Date())], token: token)
        let stops = try XCTUnwrap(detail["stops"] as? [[String: Any]])
        var ids: [String] = []
        for (stop, place) in zip(stops, [(35.68, 139.69), (35.01, 135.77)]) {
            let stopID = try XCTUnwrap(stop["id"] as? String)
            ids.append(stopID)
            _ = try apiCall("PATCH", "trips/\(id)/stops/\(stopID)", ["lat": place.0, "lon": place.1], token: token)
        }
        for (name, mode, price) in [("Bullet train", "train", 18000), ("Night bus", "bus", 7000)] {
            _ = try apiCall(
                "POST", "trips/\(id)/options",
                ["kind": "transport", "fromStopId": ids[0], "toStopId": ids[1], "name": name, "mode": mode,
                 "priceCents": price, "durationMinutes": mode == "train" ? 135 : 480, "departTime": "09:30"],
                token: token)
        }

        // Leave More on its list, for openMore below.
        app.navigationBars.buttons.element(boundBy: 0).tap()
        tab("Events").tap()
        XCTAssertTrue(element(identifier: "events.trip.Japan").waitForExistence(timeout: 10)
            || app.staticTexts["Japan"].firstMatch.exists, "the trip is not in the calendar")
        snapshot("89-trips-events")

        openMore("more.trips")
        let japan = element(identifier: "trips.row.Japan")
        XCTAssertTrue(japan.waitForExistence(timeout: 10))
        japan.tap()
        XCTAssertTrue(app.buttons["trip.tab.today"].waitForExistence(timeout: 10), "no Today tab during the trip")
        snapshot("90-trips-today")
        app.buttons["trip.tab.steps"].tap()
        let map = element(identifier: "trip.map")
        XCTAssertTrue(map.waitForExistence(timeout: 10), "no map")
        Thread.sleep(forTimeInterval: 3)
        snapshot("91-trips-steps-map")
        map.tap()
        Thread.sleep(forTimeInterval: 3)
        snapshot("92-trips-map")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        let leg = app.buttons["trip.leg.Tokyo → Kyoto"]
        reveal(leg)
        leg.tap()
        XCTAssertTrue(app.staticTexts["Bullet train"].waitForExistence(timeout: 10))
        snapshot("93-trips-transports")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        app.navigationBars.buttons.element(boundBy: 0).tap()

        // Without the server: the cached trip, read only.
        try server("stop")
        relaunchKeepingSession()
        dismissErrorAlert()
        openMore("more.trips")
        dismissErrorAlert()
        let row = app.descendants(matching: .any)["trips.row.Japan"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 20), "no cached trip list")
        XCTAssertTrue(element(identifier: "trips.offline").waitForExistence(timeout: 5), "no offline line on the list")
        XCTAssertFalse(app.buttons["toolbar.add"].exists, "adding offered offline")
        snapshot("84-trips-offline-list")
        row.tap()
        // The trip runs: it opens on "Today".
        XCTAssertTrue(app.buttons["trip.tab.steps"].waitForExistence(timeout: 20), "no cached trip detail")
        app.buttons["trip.tab.steps"].tap()
        XCTAssertTrue(element(identifier: "trip.map").waitForExistence(timeout: 10), "no cached stops")
        XCTAssertTrue(element(identifier: "trips.offline").exists, "no offline line on the trip")
        XCTAssertFalse(app.buttons["trip.addStop"].exists, "editing offered offline")
        snapshot("85-trips-offline-trip")
        try server("start")

        // French: the chips must fit.
        app.terminate()
        app.launchArguments = ["-uiTesting", "-AppleLanguages", "(fr)", "-AppleLocale", "fr_FR"]
        app.launch()
        XCTAssertTrue(tab("Plus").waitForExistence(timeout: 15), "session lost after relaunch")
        tab("Plus").tap()
        element(identifier: "more.trips").tap()
        XCTAssertTrue(row.waitForExistence(timeout: 15))
        snapshot("86-trips-fr-list")
        row.tap()
        XCTAssertTrue(app.buttons["trip.tab.budget"].waitForExistence(timeout: 10))
        snapshot("87-trips-fr-trip")
        // The last chips are off screen: scroll the chips.
        app.buttons["trip.tab.programme"].swipeLeft()
        app.buttons["trip.tab.budget"].tap()
        snapshot("88-trips-fr-budget")
    }

    /// Weather, PDF tickets and the world map of the trips. Runs after
    /// testTrips (alphabetical order), which needs an app without any trip.
    func testTripsExtras() throws {
        continueAfterFailure = false
        settings = try UITestSettings.load()
        app.launchArguments = ["-uiTesting", "-uiTestReset", "-AppleLanguages", "(en)", "-AppleLocale", "en_GB"]
        app.launch()
        loginAllowingChangedPassword()

        // An idea named after a country gets it by itself.
        openMore("more.trips")
        app.buttons["toolbar.add"].tap()
        type("Iceland", into: element(identifier: "quickAdd.text"))
        app.buttons["quickAdd.next"].tap()
        XCTAssertTrue(app.buttons["quickAdd.form"].waitForExistence(timeout: 5))
        app.buttons["quickAdd.form"].tap()
        let country = element(identifier: "trip.country")
        XCTAssertTrue(country.waitForExistence(timeout: 5), "no country row")
        wait(for: country, labelContaining: "Iceland")
        snapshot("100-extras-country")
        app.buttons["editor.save"].tap()
        XCTAssertTrue(app.buttons["trip.plan"].waitForExistence(timeout: 10), "the idea was not created")

        // A trip running now, with places and tickets, through the API: the
        // tests have no geocoder, and the system file picker is hard to drive.
        let token = try XCTUnwrap(
            try apiCall("POST", "auth/login", ["username": settings.adminUsername, "password": "password-1"])["token"] as? String)
        let format = DateFormatter()
        format.locale = Locale(identifier: "en_US_POSIX")
        format.dateFormat = "yyyy-MM-dd"
        let created = try apiCall("POST", "trips", ["name": "Norway", "emoji": "🏔", "countryCode": "NO"], token: token)
        let id = try XCTUnwrap((created["trip"] as? [String: Any])?["id"] as? String)
        _ = try apiCall(
            "PATCH", "trips/\(id)", ["status": "planned", "startDate": format.string(from: Date()), "homeCity": "Lyon"],
            token: token)
        var stopIds: [String] = []
        for (name, lat, lon) in [("Oslo", 59.9, 10.7), ("Bergen", 60.4, 5.3)] {
            let detail = try apiCall(
                "POST", "trips/\(id)/stops", ["name": name, "nights": 2, "lat": lat, "lon": lon, "countryCode": "NO"],
                token: token)
            stopIds.append(try XCTUnwrap((detail["stops"] as? [[String: Any]])?.last?["id"] as? String))
        }
        func option(_ body: [String: Any]) throws -> String {
            let detail = try apiCall("POST", "trips/\(id)/options", body, token: token)
            let options = detail["options"] as? [[String: Any]]
            return try XCTUnwrap(options?.first { $0["name"] as? String == body["name"] as? String }?["id"] as? String)
        }
        let flight = try option([
            "kind": "transport", "fromStopId": "", "toStopId": stopIds[0], "name": "Morning flight", "mode": "plane",
            "status": "booked", "departTime": "09:30", "arriveTime": "12:00",
        ])
        let hotel = try option(["kind": "stay", "stopId": stopIds[0], "name": "Harbour Hotel", "status": "booked"])
        for (name, query) in [
            ("Boarding pass", "optionId=\(flight)"), ("Hotel voucher", "optionId=\(hotel)"), ("Insurance", ""), ("Old paper", ""),
        ] {
            try uploadPDF(name, trip: id, query: query, token: token)
        }

        relaunchKeepingSession()
        openMore("more.trips")
        let row = element(identifier: "trips.row.Norway")
        XCTAssertTrue(row.waitForExistence(timeout: 15))
        reveal(row)
        row.tap()
        // Today: the weather and the tickets.
        XCTAssertTrue(app.buttons["trip.tab.today"].waitForExistence(timeout: 10))
        let today = element(identifier: "weather.day.\(format.string(from: Date()))")
        XCTAssertTrue(today.waitForExistence(timeout: 15), "no weather today")
        XCTAssertTrue(today.label.contains("14°"), today.label)
        snapshot("101-extras-today")
        let arrival = app.buttons["ticket.Arrival: Harbour Hotel"]
        XCTAssertLessThan(arrival.frame.height, 50, "the ticket button is stretched")
        let tonight = app.buttons["ticket.tonight"]
        reveal(tonight)
        snapshot("101-extras-tonight")
        tonight.tap()
        XCTAssertTrue(element(identifier: "pdf.view").waitForExistence(timeout: 10), "the PDF did not open")
        Thread.sleep(forTimeInterval: 1)
        snapshot("102-extras-pdf")
        app.buttons["pdf.done"].tap()

        app.buttons["trip.tab.programme"].tap()
        XCTAssertTrue(element(identifier: "weather.card.Oslo").waitForExistence(timeout: 10), "no weather card")
        snapshot("103-extras-programme")
        XCTAssertTrue(element(containing: "Too early for a forecast").exists || app.staticTexts["Bergen"].exists)
        app.swipeUp()
        snapshot("104-extras-programme-days")
        XCTAssertTrue(
            app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@", "ticket.")).firstMatch.exists,
            "no ticket button in the programme")

        app.buttons["trip.tab.prepare"].tap()
        XCTAssertTrue(app.buttons["files.add"].waitForExistence(timeout: 10), "no import button")
        XCTAssertTrue(app.buttons["file.open.Boarding pass"].exists, "file not listed")
        snapshot("105-extras-files")
        app.buttons["file.menu.Old paper"].tap()
        app.buttons["Delete"].tap()
        let confirm = app.buttons["Delete"]
        XCTAssertTrue(confirm.waitForExistence(timeout: 5))
        confirm.tap()
        XCTAssertTrue(app.buttons["file.open.Old paper"].waitForNonExistence(timeout: 10), "file not deleted")
        app.buttons["file.menu.Insurance"].tap()
        app.buttons["Rename or move"].tap()
        type(" 2", into: app.textFields["file.name"])
        snapshot("106-extras-file-edit")
        app.buttons["editor.save"].tap()
        XCTAssertTrue(app.buttons.matching(NSPredicate(format: "identifier CONTAINS %@ AND identifier CONTAINS %@",
            "file.open.", "2")).firstMatch.waitForExistence(timeout: 10), "file not renamed")

        // The world map, with a country ticked by hand.
        app.navigationBars.buttons.element(boundBy: 0).tap()
        let globe = app.buttons["trips.worldMap"]
        XCTAssertTrue(globe.waitForExistence(timeout: 10), "no world map button")
        globe.tap()
        XCTAssertTrue(element(identifier: "world.map").waitForExistence(timeout: 10))
        let add = app.buttons["world.add"]
        reveal(add)
        add.tap()
        let search = app.searchFields.firstMatch
        type("Peru", into: search)
        app.buttons["country.PE"].tap()
        let peru = app.buttons["world.row.PE"]
        XCTAssertTrue(peru.waitForExistence(timeout: 10), "the country was not added")
        scrollToTop()
        Thread.sleep(forTimeInterval: 4)
        snapshot("107-extras-world")
        // The drawn map: a tap on Peru, then on Norway once zoomed and moved.
        let map = element(identifier: "world.map")
        func point(_ x: Double, _ y: Double) -> XCUICoordinate {
            map.coordinate(withNormalizedOffset: CGVector(dx: x, dy: y))
        }
        point(0.292, 0.756).tap()
        XCTAssertTrue(app.navigationBars["Peru"].waitForExistence(timeout: 5), "no country under the tap")
        let visited = app.switches["world.visited"]
        XCTAssertTrue(visited.waitForExistence(timeout: 5))
        XCTAssertEqual(visited.value as? String, "1")
        snapshot("108-extras-country-sheet")
        app.buttons["OK"].tap()
        XCTAssertTrue(visited.waitForNonExistence(timeout: 5))
        // Double tap zooms around the finger: Norway stays under it.
        point(0.525, 0.386).doubleTap()
        Thread.sleep(forTimeInterval: 1)
        snapshot("115-extras-world-zoomed")
        point(0.525, 0.386).tap()
        XCTAssertTrue(app.navigationBars["Norway"].waitForExistence(timeout: 5), "the zoom moved the point")
        app.buttons["OK"].tap()
        XCTAssertTrue(visited.waitForNonExistence(timeout: 5))
        // Zoomed, one finger moves the map, not the list.
        let top = map.frame.minY
        point(0.5, 0.4).press(forDuration: 0.05, thenDragTo: point(0.6, 0.7), withVelocity: .slow, thenHoldForDuration: 0.2)
        XCTAssertEqual(map.frame.minY, top, accuracy: 1, "the list scrolled instead of the map")
        point(0.625, 0.686).tap()
        XCTAssertTrue(app.navigationBars["Norway"].waitForExistence(timeout: 5), "the map did not move")
        app.buttons["OK"].tap()
        XCTAssertTrue(visited.waitForNonExistence(timeout: 5))
        // Double tap again: the whole world. Then a pinch.
        point(0.5, 0.5).doubleTap()
        Thread.sleep(forTimeInterval: 1)
        point(0.292, 0.756).tap()
        XCTAssertTrue(app.navigationBars["Peru"].waitForExistence(timeout: 5), "the zoom was not reset")
        app.buttons["OK"].tap()
        XCTAssertTrue(visited.waitForNonExistence(timeout: 5))
        map.pinch(withScale: 2.5, velocity: 2)
        Thread.sleep(forTimeInterval: 1)
        snapshot("116-extras-world-pinched")
        point(0.5, 0.5).doubleTap()
        Thread.sleep(forTimeInterval: 1)
        // At the normal size, one finger on the map scrolls the list.
        point(0.5, 0.8).press(forDuration: 0.05, thenDragTo: point(0.5, 0.2))
        XCTAssertLessThan(map.frame.minY, top - 20, "the list does not scroll from the map")
        app.swipeUp()
        snapshot("109-extras-world-lists")

        // Without the server: the saved tickets still open, also the ones never
        // opened, and the weather stays.
        try server("stop")
        relaunchKeepingSession()
        dismissErrorAlert()
        openMore("more.trips")
        dismissErrorAlert()
        XCTAssertTrue(row.waitForExistence(timeout: 20), "no cached trip list")
        reveal(row)
        row.tap()
        XCTAssertTrue(today.waitForExistence(timeout: 20), "no cached weather")
        app.buttons["trip.tab.prepare"].tap()
        XCTAssertFalse(app.buttons["files.add"].exists, "import offered offline")
        app.buttons["file.open.Boarding pass"].tap()
        XCTAssertTrue(element(identifier: "pdf.view").waitForExistence(timeout: 10), "the PDF did not open offline")
        Thread.sleep(forTimeInterval: 1)
        snapshot("110-extras-offline-pdf")
        app.buttons["pdf.done"].tap()
        try server("start")

        // French, in dark mode.
        XCUIDevice.shared.appearance = .dark
        defer { XCUIDevice.shared.appearance = .light }
        app.terminate()
        app.launchArguments = ["-uiTesting", "-AppleLanguages", "(fr)", "-AppleLocale", "fr_FR"]
        app.launch()
        XCTAssertTrue(tab("Plus").waitForExistence(timeout: 15), "session lost after relaunch")
        tab("Plus").tap()
        element(identifier: "more.trips").tap()
        XCTAssertTrue(row.waitForExistence(timeout: 15))
        reveal(row)
        row.tap()
        XCTAssertTrue(today.waitForExistence(timeout: 15))
        snapshot("111-extras-fr-today")
        reveal(app.buttons["ticket.tonight"])
        snapshot("111-extras-fr-tonight")
        app.swipeDown()
        app.buttons["trip.tab.programme"].tap()
        XCTAssertTrue(element(identifier: "weather.card.Oslo").waitForExistence(timeout: 10))
        snapshot("112-extras-fr-programme")
        app.buttons["trip.tab.prepare"].tap()
        XCTAssertTrue(app.buttons["files.add"].waitForExistence(timeout: 10))
        snapshot("113-extras-fr-files")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        XCTAssertTrue(globe.waitForExistence(timeout: 10))
        globe.tap()
        XCTAssertTrue(app.buttons["world.row.PE"].waitForExistence(timeout: 10))
        Thread.sleep(forTimeInterval: 4)
        snapshot("114-extras-fr-world")
        let frenchMap = element(identifier: "world.map")
        frenchMap.coordinate(withNormalizedOffset: CGVector(dx: 0.292, dy: 0.756)).tap()
        XCTAssertTrue(app.navigationBars["Pérou"].waitForExistence(timeout: 5))
        snapshot("117-extras-fr-country-sheet")
        app.buttons["OK"].tap()
        XCTAssertTrue(app.switches["world.visited"].waitForNonExistence(timeout: 5))
        frenchMap.coordinate(withNormalizedOffset: CGVector(dx: 0.525, dy: 0.386)).doubleTap()
        Thread.sleep(forTimeInterval: 1)
        snapshot("118-extras-fr-world-zoomed")
    }

    /// A small real PDF, sent as the website or the app would.
    private func uploadPDF(_ name: String, trip: String, query: String, token: String) throws {
        let bounds = CGRect(x: 0, y: 0, width: 595, height: 842)
        let data = UIGraphicsPDFRenderer(bounds: bounds).pdfData { context in
            context.beginPage()
            (name as NSString).draw(at: CGPoint(x: 60, y: 60), withAttributes: [.font: UIFont.boldSystemFont(ofSize: 36)])
        }
        let encoded = try XCTUnwrap(name.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed))
        let url = try XCTUnwrap(URL(string: "\(settings.serverURL)/api/v1/trips/\(trip)/files?name=\(encoded)&\(query)"))
        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        request.setValue("application/pdf", forHTTPHeaderField: "Content-Type")
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        request.httpBody = data
        let answer = APIAnswer()
        let done = DispatchSemaphore(value: 0)
        URLSession.shared.dataTask(with: request) { data, response, _ in
            answer.data = data
            answer.status = (response as? HTTPURLResponse)?.statusCode ?? 0
            done.signal()
        }.resume()
        done.wait()
        XCTAssertEqual(answer.status, 201, String(data: answer.data ?? Data(), encoding: .utf8) ?? "")
    }

    /// Asks ui-test.sh to stop or start the test API, and waits until done.
    private func server(_ action: String) throws {
        let work = URL(fileURLWithPath: settings.screenshotsDir).deletingLastPathComponent().deletingLastPathComponent()
        let done = work.appending(path: "api-\(action)-done")
        try? FileManager.default.removeItem(at: done)
        try Data().write(to: work.appending(path: "api-\(action)"))
        let deadline = Date().addingTimeInterval(60)
        while !FileManager.default.fileExists(atPath: done.path) {
            XCTAssertLessThan(Date(), deadline, "ui-test.sh did not \(action) the API")
            Thread.sleep(forTimeInterval: 0.5)
        }
    }

    private func dismissErrorAlert() {
        let ok = app.alerts.buttons["OK"]
        if ok.waitForExistence(timeout: 5) { ok.tap() }
    }

    private func element(identifier: String) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: identifier).firstMatch
    }

    /// Scrolls up until the element can be tapped.
    private func reveal(_ element: XCUIElement) {
        _ = element.waitForExistence(timeout: 5)
        for _ in 1...6 where !(element.exists && element.isHittable) {
            app.swipeUp()
        }
    }

    private func scrollToTop() {
        app.swipeDown()
        app.swipeDown()
        Thread.sleep(forTimeInterval: 0.5)
    }

    /// The Edit button of one screen: an iPad shows the lists and the open list
    /// side by side, each with its own.
    private func editButton(inBar title: String) -> XCUIElement {
        app.navigationBars.matching(NSPredicate(format: "identifier CONTAINS %@", title)).buttons["toolbar.edit"]
    }

    /// Creates a weekly chore for two people, presses Done, and checks the
    /// next turn and date. Named to run after the two tests above
    /// (alphabetical order).
    func testWeeklyChore() throws {
        continueAfterFailure = false
        settings = try UITestSettings.load()
        app.launchArguments = ["-uiTesting", "-uiTestReset", "-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()
        loginAllowingChangedPassword()

        // A second member, so that the turn can pass to someone else.
        let login = try apiCall("POST", "auth/login", ["username": settings.adminUsername, "password": "password-1"])
        let token = try XCTUnwrap(login["token"] as? String)
        let invite = try apiCall("POST", "household/invites", [:], token: token)
        _ = try apiCall(
            "POST", "auth/register",
            ["username": "chores", "password": "password-2", "displayName": "Robin", "inviteCode": try XCTUnwrap(invite["code"] as? String)],
            allowConflict: true
        )
        relaunchKeepingSession()

        // A weekly chore on today's weekday (the default): due at once.
        openMore("more.chores")
        app.buttons["toolbar.add"].tap()
        type("Water plants", into: app.textFields["chore.name"])
        app.buttons["chore.save"].tap()
        let done = app.buttons["chore.done.Water plants"]
        XCTAssertTrue(done.waitForExistence(timeout: 10), "the new chore is not due")
        let subtitle = app.staticTexts["chore.subtitle.Water plants"]
        wait(for: subtitle, labelContaining: "Today")
        snapshot("70-chore-due")

        done.tap()
        let gone = XCTNSPredicateExpectation(predicate: NSPredicate(format: "exists == false"), object: done)
        XCTAssertEqual(XCTWaiter.wait(for: [gone], timeout: 10), .completed, "the chore is still due")

        // The turn passed to the second person, one week later.
        let answer = try apiCall("GET", "chores", nil, token: token)
        let chores = try XCTUnwrap(answer["chores"] as? [[String: Any]])
        let chore = try XCTUnwrap(chores.first { $0["name"] as? String == "Water plants" })
        let rotation = try XCTUnwrap(chore["rotation"] as? [String])
        XCTAssertEqual(chore["assigneeId"] as? String, rotation[1], "the turn did not pass")
        let me = try apiCall("GET", "me", nil, token: token)
        let members = try XCTUnwrap(me["members"] as? [[String: Any]])
        let next = try XCTUnwrap(members.first { $0["id"] as? String == rotation[1] }?["displayName"] as? String)

        let days = DateFormatter()
        days.locale = Locale(identifier: "en_US_POSIX")
        days.dateFormat = "yyyy-MM-dd"
        let today = try XCTUnwrap(days.date(from: try XCTUnwrap(answer["today"] as? String)))
        let inOneWeek = try XCTUnwrap(Calendar(identifier: .gregorian).date(byAdding: .day, value: 7, to: today))
        XCTAssertEqual(chore["dueDate"] as? String, days.string(from: inOneWeek), "next date is not one week later")
        days.dateFormat = "MMM d"
        wait(for: subtitle, labelContaining: "\(next)’s turn")
        wait(for: subtitle, labelContaining: days.string(from: inOneWeek))
        snapshot("71-chore-done")
    }

    // MARK: Steps

    private func firstAdminLogin() {
        snapshot("00-login")
        type(settings.serverURL, into: app.textFields["auth.server"])
        type(settings.adminUsername, into: app.textFields["auth.username"])
        typeSecure(settings.adminPassword, into: app.secureTextFields["auth.password"])
        app.buttons["auth.submit"].tap()

        // The admin password comes from the server settings: it must be changed first.
        let newPassword = app.secureTextFields["password.new"]
        XCTAssertTrue(newPassword.waitForExistence(timeout: 15), "no forced password change after the first login")
        XCTAssertFalse(tab("Lists").exists, "the app must stay locked until the password changes")
        snapshot("00-choose-password")
        typeSecure("password-1", into: newPassword)
        typeSecure("password-1", into: app.secureTextFields["password.confirm"])
        app.buttons["password.save"].tap()
        XCTAssertTrue(tab("Lists").waitForExistence(timeout: 15), "the password change did not unlock the app")
    }

    private func checkLists() {
        tab("Lists").tap()
        app.buttons["toolbar.add"].tap()
        type("Groceries", into: app.textFields["editor.name"])
        app.buttons["editor.save"].tap()

        let list = app.staticTexts["Groceries"].firstMatch
        XCTAssertTrue(list.waitForExistence(timeout: 10))
        list.tap()

        let addField = app.textFields["list.addItem"]
        XCTAssertTrue(addField.waitForExistence(timeout: 5))
        for item in ["Milk", "Eggs", "Bread"] {
            addField.tap()
            addField.typeText(item + "\n")
            XCTAssertTrue(app.staticTexts[item].waitForExistence(timeout: 5), "\(item) not added")
        }
        groceriesLeft = 3
        app.staticTexts["Milk"].tap()
        groceriesLeft -= 1
        XCTAssertTrue(element(containing: "in the cart").waitForExistence(timeout: 5), "checked item not moved")
        snapshot("01-list-detail")

        // On iPad the lists stay visible next to the items: no back button.
        if !isPad {
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
        XCTAssertTrue(app.staticTexts["\(groceriesLeft) left"].waitForExistence(timeout: 5), "list count not updated")
        snapshot("02-lists")
    }

    /// Lists tab > Projects: a project with three tasks, one done, one
    /// blocked with a reason, then the counters in the projects list.
    private func checkProjects() {
        tab("Lists").tap()
        let modePicker = app.segmentedControls["lists.mode"]
        XCTAssertTrue(modePicker.waitForExistence(timeout: 5), "no Lists | Projects switch")
        modePicker.buttons["Projects"].tap()
        app.buttons["toolbar.add"].firstMatch.tap()
        type("Bathroom repair", into: app.textFields["editor.name"])
        app.buttons["editor.save"].tap()

        let project = app.staticTexts["Bathroom repair"].firstMatch
        XCTAssertTrue(project.waitForExistence(timeout: 10))
        // On iPad the first project opens next to the list by itself.
        if !isPad {
            project.tap()
        }

        let addField = app.textFields["project.addTask"]
        XCTAssertTrue(addField.waitForExistence(timeout: 5))
        for task in ["Buy new tiles", "Paint the ceiling", "Measure the walls"] {
            addField.tap()
            addField.typeText(task + "\n")
            XCTAssertTrue(app.staticTexts[task].waitForExistence(timeout: 5), "\(task) not added")
        }

        // Assign the only member to a task.
        app.staticTexts["Buy new tiles"].tap()
        let assignee = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@", "task.assignee.")).firstMatch
        XCTAssertTrue(assignee.waitForExistence(timeout: 5), "edit sheet not opened")
        assignee.tap()
        app.buttons["task.save"].tap()

        // One tap on the icon: To do -> Done.
        app.buttons["task.status.Measure the walls"].tap()
        XCTAssertTrue(app.staticTexts["Done"].waitForExistence(timeout: 5), "done task not moved")

        // Blocked needs a reason: Save stays disabled until there is one.
        app.staticTexts["Paint the ceiling"].tap()
        let statusPicker = app.segmentedControls["task.statusPicker"]
        XCTAssertTrue(statusPicker.waitForExistence(timeout: 5), "edit sheet not opened")
        statusPicker.buttons["Blocked"].tap()
        XCTAssertFalse(app.buttons["task.save"].isEnabled, "Save must be disabled without a reason")
        type("waiting for the quote", into: app.textFields["task.blockedReason"])
        XCTAssertTrue(app.buttons["task.save"].isEnabled)
        snapshot("31-task-edit")
        app.buttons["task.save"].tap()
        XCTAssertTrue(app.staticTexts["Blocked: waiting for the quote"].waitForExistence(timeout: 5), "blocked reason not shown")
        snapshot("32-project")

        if !isPad {
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
        for counter in ["1 to do", "1 blocked", "1 done"] {
            XCTAssertTrue(app.staticTexts[counter].waitForExistence(timeout: 5), "missing counter \(counter)")
        }
        snapshot("30-projects")

        // Back to the lists, for the next steps.
        modePicker.buttons["Lists"].tap()
    }

    private func checkWatchlist() {
        tab("Watchlist").tap()
        // Tonight opens first, empty at this point: it offers the library.
        XCTAssertTrue(watchTab("Tonight").waitForExistence(timeout: 10), "no Tonight tab")
        XCTAssertTrue(watchTab("Tonight").isSelected, "Tonight is not the first screen")
        let openLibrary = app.buttons["tonight.openLibrary"]
        XCTAssertTrue(openLibrary.waitForExistence(timeout: 10), "no friendly text on an empty Tonight")
        snapshot("02-tonight-empty")
        openLibrary.tap()
        XCTAssertTrue(watchTab("Library").isSelected, "the button did not open the library")
        app.buttons["toolbar.add"].tap()
        type("Arrival", into: app.textFields["editor.name"])
        app.buttons["editor.save"].tap()
        let movie = app.staticTexts["Arrival"]
        XCTAssertTrue(movie.waitForExistence(timeout: 10))

        // Nothing was sent to a download tool in the test API.
        watchTab("Downloads").tap()
        let noDownloads = app.descendants(matching: .any).matching(identifier: "downloads.empty").firstMatch
        XCTAssertTrue(noDownloads.waitForExistence(timeout: 10), "no empty state in Downloads")
        snapshot("05-downloads-empty")

        // "Choose a film for us" is on Tonight.
        watchTab("Tonight").tap()

        app.buttons["watchlist.pick"].tap()
        XCTAssertTrue(app.alerts.staticTexts["Arrival"].waitForExistence(timeout: 5), "pick for us did not pick")
        snapshot("03-watchlist-pick")
        app.alerts.buttons["Cancel"].tap()
        watchTab("Library").tap()

        // Rows have swipe actions; the iPad poster grid has the same actions
        // in its long-press menu.
        if isPad {
            movie.press(forDuration: 1.2)
            // The status filter also has a "Watched" button: tap the other one,
            // the menu item.
            let watched = app.buttons.matching(NSPredicate(format: "label == %@", "Watched"))
            XCTAssertTrue(watched.element(boundBy: 1).waitForExistence(timeout: 5), "long-press menu not shown")
            let filterButton = app.segmentedControls["status.picker"].buttons["Watched"]
            let menuItem = watched.allElementsBoundByIndex.first { $0.frame != filterButton.frame }
            XCTAssertNotNil(menuItem, "no Watched item in the long-press menu")
            menuItem?.tap()
        } else {
            movie.swipeRight()
            app.buttons["Watched"].firstMatch.tap()
        }
        app.segmentedControls["status.picker"].buttons.element(boundBy: 2).tap()
        XCTAssertTrue(app.staticTexts["Arrival"].waitForExistence(timeout: 5), "movie not in Watched")
        snapshot("04-watchlist-watched")

        // The details page (no TMDB key in the test API: our own data only).
        app.staticTexts["Arrival"].firstMatch.tap()
        XCTAssertTrue(app.buttons["details.edit"].waitForExistence(timeout: 5), "details page not opened")
        snapshot("08-details")
        app.navigationBars.buttons.element(boundBy: 0).tap()

        checkLibrarySearch()
    }

    /// The info button of a result (from the fake Radarr) opens its summary
    /// without picking it; "Choose this title" picks it.
    private func checkSearchResultInfo(_ name: XCUIElement) {
        let info = app.buttons["searchResultInfo"]
        XCTAssertTrue(info.waitForExistence(timeout: 10), "no search result in the add form")
        info.tap()
        let choose = app.buttons["Choose this title"]
        XCTAssertTrue(choose.waitForExistence(timeout: 5), "the info button did not open the result")
        XCTAssertEqual(name.value as? String, "ARRÍVzz", "the info button picked the result")
        snapshot("06-search-result-info")
        choose.tap()
        let picked = XCTNSPredicateExpectation(predicate: NSPredicate(format: "value == %@", "The Hollow Coast"), object: name)
        XCTAssertEqual(XCTWaiter.wait(for: [picked], timeout: 5), .completed, "the result was not picked")
    }

    /// The search ignores accents and case, and offers to add what it cannot
    /// find.
    private func checkLibrarySearch() {
        let search = app.searchFields.firstMatch
        XCTAssertTrue(search.waitForExistence(timeout: 5), "no search field in the library")
        search.tap()
        search.typeText("ARRÍV")
        XCTAssertTrue(app.staticTexts["Arrival"].waitForExistence(timeout: 5), "search did not ignore accents and case")
        snapshot("06-library-search")

        search.typeText("zz")
        let add = app.buttons["library.searchToAdd"]
        XCTAssertTrue(add.waitForExistence(timeout: 5), "no offer to add an unknown title")
        snapshot("06-library-no-match")
        add.tap()
        let name = app.textFields["editor.name"]
        XCTAssertTrue(name.waitForExistence(timeout: 5), "the add form did not open")
        XCTAssertEqual(name.value as? String, "ARRÍVzz", "the title is not filled with the search")
        checkSearchResultInfo(name)
        app.navigationBars.buttons["Cancel"].tap()

        search.tap()
        search.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 7))
        // Close the search, else it takes the keyboard back after another screen.
        // The iPad has no such button: its keyboard does not hide the tabs.
        let close = app.buttons.matching(NSPredicate(format: "label IN %@", ["Close", "Cancel"])).firstMatch
        if close.waitForExistence(timeout: 2) { close.tap() }
        XCTAssertTrue(app.staticTexts["Arrival"].waitForExistence(timeout: 5), "library not back after the search")
    }

    /// A show half watched in Jellyfin: Tonight offers to go on, and its page
    /// lists the episodes (from the fake Sonarr and Jellyfin).
    private func checkShow() throws {
        let token = try apiCall("POST", "auth/login", ["username": settings.adminUsername, "password": "password-1"])["token"] as? String
        _ = try apiCall(
            "POST", "watchlist",
            ["kind": "show", "title": "Severance", "year": 2022, "externalIds": ["tmdb": 95396]], token: token)
        _ = try apiCall("POST", "admin/jellyfin/sync", [:], token: token, allowConflict: true)
        _ = try apiCall("POST", "admin/library/sync", [:], token: token, allowConflict: true)
        // The server may be busy with its own sync: wait for the link.
        var linked = false
        for _ in 1...20 where !linked {
            let tonight = try apiCall("GET", "tonight", nil, token: token)
            linked = !((tonight["continue"] as? [Any])?.isEmpty ?? true)
            if !linked { Thread.sleep(forTimeInterval: 1) }
        }
        XCTAssertTrue(linked, "Severance is not in Continue watching")

        XCUIDevice.shared.press(.home)
        app.activate()
        tab("Watchlist").tap()
        watchTab("Tonight").tap()
        let watch = app.buttons["tonight.watch"]
        XCTAssertTrue(watch.waitForExistence(timeout: 15), "no Continue watching entry")
        XCTAssertTrue(element(labelContaining: "S1 E2 · Half Loop").exists, "no episode under Continue watching")
        XCTAssertTrue(app.buttons["tonight.ready"].firstMatch.exists, "nothing ready to watch")
        snapshot("10-tonight")

        app.staticTexts["Severance"].firstMatch.tap()
        let watchNext = app.buttons["details.watchNext"]
        XCTAssertTrue(watchNext.waitForExistence(timeout: 15), "no Watch button on the show page")
        XCTAssertEqual(watchNext.label, "Watch S1 E2")
        snapshot("10-show")
        let missing = app.descendants(matching: .any).matching(identifier: "episodes.row.1.3").firstMatch
        for _ in 1...4 where !missing.isHittable { app.swipeUp() }
        for number in 1...4 {
            let row = app.descendants(matching: .any).matching(identifier: "episodes.row.1.\(number)").firstMatch
            XCTAssertTrue(row.waitForExistence(timeout: 5), "episode \(number) not listed")
        }
        XCTAssertTrue(element(labelContaining: "Not downloaded").exists, "no missing episode")
        XCTAssertTrue(element(labelContaining: "Not out yet").exists, "no episode to come")
        snapshot("10-show-episodes")

        // A missing episode opens the download search.
        missing.tap()
        XCTAssertTrue(app.navigationBars["Releases"].waitForExistence(timeout: 10), "no download search for a missing episode")
        // The fake Sonarr has no release search: the app may say so.
        let alertButton = app.alerts.buttons["OK"]
        if alertButton.waitForExistence(timeout: 5) { alertButton.tap() }
        snapshot("10-show-releases")
        app.navigationBars.buttons.element(boundBy: 0).tap()
        checkRemoveTitle()
        watchTab("Library").tap()
    }

    /// From the show page: the remove sheet with the files of the fake Sonarr.
    /// The fake keeps them, so deleting fails; the title then leaves the list
    /// only.
    private func checkRemoveTitle() {
        let remove = app.buttons["remove-title"]
        for _ in 1...6 where !remove.isHittable { app.swipeUp() }
        XCTAssertTrue(remove.waitForExistence(timeout: 5), "no remove button on the title page")
        remove.tap()
        let files = app.switches["remove-files"]
        XCTAssertTrue(files.waitForExistence(timeout: 10), "no preview of the files")
        let confirm = app.buttons["remove-confirm"]
        XCTAssertEqual(confirm.label, "Remove from our list")
        snapshot("11-remove-preview")

        // The row is one element: the switch itself is inside.
        files.switches.firstMatch.tap()
        XCTAssertEqual(confirm.label, "Delete 3 files and remove")
        snapshotLightAndDark("11-remove-files")

        // One season: the title stays on the list.
        let wholeShow = app.buttons["remove-season-all"]
        XCTAssertTrue(wholeShow.isSelected, "the whole show is not selected by default")
        let season = app.buttons["remove-season-1"]
        season.tap()
        XCTAssertTrue(season.isSelected, "season 1 is not selected")
        XCTAssertFalse(app.switches["remove-list"].exists, "the list switch is still shown for one season")
        for _ in 1...3 where !confirm.isHittable { app.swipeUp() }
        XCTAssertEqual(confirm.label, "Delete season 1 (2 files)")
        snapshotLightAndDark("11-remove-season")
        // The fake Sonarr keeps the files: the error proves the server took the request.
        confirm.tap()
        XCTAssertTrue(element(containing: "were not deleted").waitForExistence(timeout: 30), "no error for season files left")
        snapshot("11-remove-season-failed")
        for _ in 1...3 where !wholeShow.isHittable { app.swipeDown() }
        wholeShow.tap()
        XCTAssertEqual(confirm.label, "Delete 3 files and remove")
        for _ in 1...3 where !confirm.isHittable { app.swipeUp() }

        confirm.tap()
        XCTAssertTrue(element(containing: "were not deleted").waitForExistence(timeout: 30), "no error for files left")
        snapshot("11-remove-failed")
        for _ in 1...3 where !files.isHittable { app.swipeDown() }
        files.switches.firstMatch.tap()
        confirm.tap()
        XCTAssertTrue(app.buttons["tonight.watch"].waitForNonExistence(timeout: 15), "the show is still on Tonight")
        snapshot("11-removed")
    }

    private func snapshotLightAndDark(_ name: String) {
        snapshot(name)
        XCUIDevice.shared.appearance = .dark
        // The new appearance takes a moment to be drawn.
        Thread.sleep(forTimeInterval: 1)
        snapshot("\(name)-dark")
        XCUIDevice.shared.appearance = .light
    }

    /// The test API reads a fake Jellyfin (Scripts/fake-jellyfin.conf) with
    /// "Arrival" (not played) and "Heat" (played). The household link and the
    /// sync are in the admin website: the test calls the API for them.
    private func checkJellyfin() throws {
        let login = try apiCall("POST", "auth/login", ["username": settings.adminUsername, "password": "password-1"])
        let token = login["token"] as? String
        XCTAssertNotNil(token, "API login failed")
        let adminID = try XCTUnwrap((login["user"] as? [String: Any])?["id"] as? String, "no user id in the login answer")
        _ = try apiCall("PUT", "admin/jellyfin/household", ["jellyfinUserId": "uitest-user"], token: token)
        // The admin's own Jellyfin account: its history gives "Seen by" and the History screen.
        _ = try apiCall("PUT", "admin/jellyfin/members", ["members": [adminID: "uitest-user"]], token: token)
        // Linking also starts the server's own sync: ours may find it running
        // (409) or find Heat already imported (matched instead of imported).
        var sync: [String: Any] = [:]
        for _ in 1...10 {
            sync = try apiCall("POST", "admin/jellyfin/sync", [:], token: token, allowConflict: true)
            if !sync.isEmpty { break }
            Thread.sleep(forTimeInterval: 1)
        }
        let linked = (sync["matched"] as? Int ?? 0) + (sync["imported"] as? Int ?? 0)
        XCTAssertEqual(linked, 3, "sync result: \(sync)")

        // Back from the background, the app reloads its data.
        XCUIDevice.shared.press(.home)
        app.activate()
        // Still on the Watched filter: Arrival (ours) and Heat (imported).
        XCTAssertTrue(app.staticTexts["Heat"].waitForExistence(timeout: 10), "the played Jellyfin movie was not imported")
        let badge = app.descendants(matching: .any).matching(identifier: "media.onJellyfin").firstMatch
        XCTAssertTrue(badge.waitForExistence(timeout: 5), "no On Jellyfin badge")
        // Only Heat was played: the only "Seen by" line is on its row.
        let seenBy = app.descendants(matching: .any).matching(identifier: "media.seenBy").firstMatch
        XCTAssertTrue(seenBy.waitForExistence(timeout: 5), "no Seen by line on Heat")
        snapshot("09-jellyfin-watchlist")

        app.staticTexts["Heat"].firstMatch.tap()
        let watched = app.descendants(matching: .any).matching(identifier: "details.jellyfinWatched").firstMatch
        XCTAssertTrue(watched.waitForExistence(timeout: 5), "no Watched in Jellyfin line")
        XCTAssertTrue(element(containing: "Added from Jellyfin").exists, "no Added from Jellyfin line")
        snapshot("09-jellyfin-details")
        app.navigationBars.buttons.element(boundBy: 0).tap()

        checkJellyfinFix()

        // The History screen (a row of the More tab).
        openMore("more.history")
        let heat = app.descendants(matching: .any)
            .matching(NSPredicate(format: "identifier == %@ AND label CONTAINS %@", "history.entry", "Heat")).firstMatch
        XCTAssertTrue(heat.waitForExistence(timeout: 10), "Heat is not in the history")
        snapshot("10-history")
        app.navigationBars.buttons.element(boundBy: 0).tap()
    }

    /// Jellyfin says "Solaris" (2002), Radarr says 1972 for the same file.
    private func checkJellyfinFix() {
        let problems = app.descendants(matching: .any).matching(identifier: "watchlist.linkProblems").firstMatch
        XCTAssertTrue(problems.waitForExistence(timeout: 10), "no Links to fix entry")
        problems.tap()
        XCTAssertTrue(element(containing: "Radarr: Solaris").waitForExistence(timeout: 10), "Solaris is not in the links to fix")
        snapshot("09-link-problems")
        app.navigationBars.buttons.element(boundBy: 0).tap()

        // The title Jellyfin gave us, on the Watched filter.
        app.staticTexts["Solaris"].firstMatch.tap()
        let notice = app.buttons["link.noticeFix"].firstMatch
        XCTAssertTrue(notice.waitForExistence(timeout: 10), "no notice about the wrong film")
        snapshot("09-link-notice")
        notice.tap()
        let useReference = app.buttons["link.useReference"].firstMatch
        for _ in 1...3 where !useReference.isHittable { app.swipeUp() }
        snapshot("09-link-fix")
        useReference.tap()
        for _ in 1...3 { app.swipeDown() }
        let fixed = app.descendants(matching: .any).matching(identifier: "link.fixed").firstMatch
        XCTAssertTrue(fixed.waitForExistence(timeout: 20), "the link was not fixed")
        snapshot("09-link-fixed")
        app.navigationBars.buttons.element(boundBy: 0).tap()

        // The wrong title was merged into the right one: the page shows that one.
        // (The fake Jellyfin keeps no state: it still lists the 2002 film, so
        // the notice stays.)
        XCTAssertTrue(app.staticTexts["1972"].firstMatch.waitForExistence(timeout: 10), "the page does not show the right film")
        snapshot("09-link-after")
        app.navigationBars.buttons.element(boundBy: 0).tap()
    }

    private func checkPlaces() {
        tab("Places").tap()
        app.buttons["toolbar.add"].tap()
        type("Chez Lulu", into: app.textFields["editor.name"])
        app.buttons["editor.save"].tap()
        let place = app.staticTexts["Chez Lulu"]
        XCTAssertTrue(place.waitForExistence(timeout: 10))
        snapshot("05-places")

        place.swipeRight()
        app.buttons["Tried"].firstMatch.tap()
        app.segmentedControls["status.picker"].buttons.element(boundBy: 1).tap()
        XCTAssertTrue(app.staticTexts["Chez Lulu"].waitForExistence(timeout: 5), "place not in Tried")
    }

    private func checkEvents() {
        tab("Events").tap()
        app.buttons["toolbar.add"].firstMatch.tap()
        type("Dinner with friends", into: app.textFields["editor.name"])
        app.buttons["editor.save"].tap()
        XCTAssertTrue(app.staticTexts["Dinner with friends"].waitForExistence(timeout: 10))
        snapshot("06-events")
    }

    /// A gift for someone outside the household, then marked bought.
    private func checkGifts() {
        openMore("more.gifts")
        app.buttons["toolbar.add"].tap()
        // The admin is alone in the household: "Someone else" is the only choice.
        type("Mum", into: app.textFields["gift.forName"])
        type("Lego set", into: app.textFields["editor.name"])
        type("25", into: app.textFields["gift.price"])
        app.buttons["editor.save"].tap()
        let gift = app.staticTexts["Lego set"]
        XCTAssertTrue(gift.waitForExistence(timeout: 10), "gift not added")
        XCTAssertTrue(element(containing: "For Mum").exists, "no For Mum section")
        snapshot("30-gifts")

        gift.swipeRight()
        app.buttons["gift.bought"].firstMatch.tap()
        app.segmentedControls["status.picker"].buttons.element(boundBy: 1).tap()
        XCTAssertTrue(app.staticTexts["Lego set"].waitForExistence(timeout: 5), "gift not in Bought")
        XCTAssertTrue(element(containing: "Bought by").waitForExistence(timeout: 5), "no Bought by line")
        snapshot("31-gifts-bought")
        // Back to the More list.
        app.navigationBars.buttons.element(boundBy: 0).tap()
    }

    /// A recipe with 3 ingredients, planned on Tuesday dinner of next week (never
    /// in the past), then its ingredients sent to the Groceries list of checkLists.
    private func checkMeals() {
        openMore("more.meals")
        let part = app.segmentedControls["meals.part"]
        XCTAssertTrue(part.waitForExistence(timeout: 10), "meals screen not opened")
        part.buttons["Recipes"].tap()
        app.buttons["toolbar.add"].tap()
        type("Pasta bake", into: app.textFields["editor.name"])
        type("Pasta\nTomatoes\nCheese", into: app.textFields["recipe.ingredients"])
        app.buttons["editor.save"].tap()
        XCTAssertTrue(element(labelContaining: "3 ingredients").waitForExistence(timeout: 10), "recipe not saved with 3 ingredients")
        snapshot("34-meals-recipes")

        part.buttons["Week"].tap()
        app.segmentedControls["meals.week"].buttons["Next week"].tap()
        let tuesdayDinner = app.buttons["meal.1.dinner"]
        XCTAssertTrue(tuesdayDinner.waitForExistence(timeout: 5), "no Tuesday dinner slot")
        tuesdayDinner.tap()
        let recipe = app.buttons["Pasta bake"]
        XCTAssertTrue(recipe.waitForExistence(timeout: 5), "recipe not in the meal editor")
        recipe.tap()
        app.buttons["editor.save"].tap()
        wait(for: tuesdayDinner, labelContaining: "Pasta bake")
        // No lunch planned: the lunch rows stay hidden behind "Show lunch".
        XCTAssertTrue(app.buttons["meals.showLunch"].exists, "lunch rows shown in a week without lunch")
        snapshot("35-meals-week")

        app.buttons["meals.addToGroceries"].tap()
        let add = app.buttons["groceries.add"]
        XCTAssertTrue(add.waitForExistence(timeout: 5), "groceries sheet not shown")
        // The list items are loaded: the 3 lines are new, so all checked.
        wait(for: add, labelContaining: "Add 3 items")
        snapshot("36-meals-groceries")
        add.tap()
        XCTAssertTrue(element(labelContaining: "3 items added").waitForExistence(timeout: 10), "no confirmation")
        groceriesLeft += 3

        // Back to the More list, so the next screen of More can be opened.
        app.navigationBars.buttons.element(boundBy: 0).tap()
        tab("Lists").tap()
        app.staticTexts["Groceries"].firstMatch.tap()
        for item in ["Pasta", "Tomatoes", "Cheese"] {
            XCTAssertTrue(app.staticTexts[item].waitForExistence(timeout: 10), "\(item) not in the Groceries list")
        }
        snapshot("37-meals-list")
        if !isPad {
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
    }

    private func checkSettings() {
        openMore("more.settings")
        let invite = app.buttons["settings.invite"]
        XCTAssertTrue(invite.waitForExistence(timeout: 5))
        invite.tap()
        XCTAssertTrue(app.staticTexts["settings.inviteCode"].waitForExistence(timeout: 5), "no invite code")
        snapshot("07-settings")
    }

    /// Relaunches in French (the login is kept) and checks the tab titles.
    private func checkFrenchTabs() {
        app.terminate()
        app.launchArguments = ["-uiTesting", "-AppleLanguages", "(fr)", "-AppleLocale", "fr_FR"]
        app.launch()
        for (index, title) in ["Listes", "À regarder", "Lieux", "Événements", "Plus"].enumerated() {
            let frenchTab = tab(title)
            XCTAssertTrue(frenchTab.waitForExistence(timeout: 10), "French tab \(title) missing")
            frenchTab.tap()
            snapshot("1\(index)-fr-\(title)")
        }
    }

    /// A screen opened from More must show one navigation bar, with one
    /// back button to the More list (issue #28). Checked for Gifts and for
    /// Budget (the admin gets the budget right first).
    private func checkOneBarUnderMore() throws {
        let token = try apiCall("POST", "auth/login", ["username": settings.adminUsername, "password": "password-1"])["token"] as? String
        let me = try apiCall("GET", "me", nil, token: token)
        let userId = try XCTUnwrap((me["user"] as? [String: Any])?["id"] as? String, "no user id in /me")
        _ = try apiCall("PATCH", "admin/users/\(userId)", ["canSeeBudget": true], token: token)
        _ = try apiCall("POST", "budget/months", [:], token: token)

        // Relaunch in English: the app reads the new right at start.
        app.terminate()
        app.launchArguments = ["-uiTesting", "-AppleLanguages", "(en)", "-AppleLocale", "en_US"]
        app.launch()

        openMore("more.gifts")
        XCTAssertTrue(app.navigationBars["Gifts"].waitForExistence(timeout: 10), "gifts screen not opened")
        snapshot("40-more-gifts")
        checkOneBarBackToMore()

        openMore("more.budget")
        // budget.months: on iPad, Save can sit in the toolbar overflow menu.
        XCTAssertTrue(app.buttons["budget.months"].waitForExistence(timeout: 10), "budget screen not opened")
        // Wait for the month to load: its title replaces "Budget".
        let monthLoaded = XCTNSPredicateExpectation(
            predicate: NSPredicate(format: "exists == false"), object: app.navigationBars["Budget"]
        )
        _ = XCTWaiter.wait(for: [monthLoaded], timeout: 10)
        snapshot("41-more-budget")
        checkOneBarBackToMore()
    }

    /// One navigation bar with one back button, to More; going back shows the
    /// More list. (On iPad the top tab bar and the toolbar overflow are
    /// buttons labeled "More" too: the back button is found by identifier.)
    private func checkOneBarBackToMore() {
        XCTAssertEqual(app.navigationBars.count, 1, "one navigation bar expected")
        let backButtons = app.navigationBars.buttons.matching(identifier: "BackButton")
        XCTAssertEqual(backButtons.count, 1, "one back button expected")
        XCTAssertEqual(backButtons.firstMatch.label, "More", "the back button must go to More")
        backButtons.firstMatch.tap()
        let row = app.descendants(matching: .any).matching(identifier: "more.settings").firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 5), "back did not show the More list")
    }

    /// iPad only: the main screens in landscape, for the screenshots.
    private func checkIPadLandscape() {
        guard isPad else { return }
        XCUIDevice.shared.orientation = .landscapeLeft
        defer { XCUIDevice.shared.orientation = .portrait }
        tab("Lists").tap()
        XCTAssertTrue(app.staticTexts["\(groceriesLeft) left"].waitForExistence(timeout: 5), "lists column missing in landscape")
        snapshot("20-ipad-landscape-lists")
        tab("Watchlist").tap()
        XCTAssertTrue(app.staticTexts["Arrival"].waitForExistence(timeout: 5))
        snapshot("21-ipad-landscape-watchlist")
        app.staticTexts["Arrival"].firstMatch.tap()
        XCTAssertTrue(app.buttons["details.edit"].waitForExistence(timeout: 5))
        snapshot("22-ipad-landscape-details")
        app.navigationBars.buttons.element(boundBy: 0).tap()
    }

    // MARK: Helpers

    /// True on iPad: the layout has a sidebar, two columns and a poster grid.
    private var isPad: Bool { UIDevice.current.userInterfaceIdiom == .pad }

    /// A main screen, by its title: a tab bar button on iPhone, a top bar
    /// button (portrait) or a sidebar cell (landscape) on iPad.
    /// A part of the movies area: Tonight, Library or Downloads.
    private func watchTab(_ title: String) -> XCUIElement {
        app.segmentedControls["watch.tabs"].buttons[title]
    }

    private func tab(_ title: String) -> XCUIElement {
        let types = [XCUIElement.ElementType.button.rawValue, XCUIElement.ElementType.cell.rawValue]
        let predicate = NSPredicate(format: "label == %@ AND elementType IN %@", title, types)
        return app.descendants(matching: .any).matching(predicate).firstMatch
    }

    /// Opens a screen of the More tab (Gifts, Budget, Settings) by its row
    /// identifier. The More tab must show its list (not a screen it opened).
    private func openMore(_ identifier: String) {
        tab("More").tap()
        let row = app.descendants(matching: .any).matching(identifier: identifier).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 5), "no \(identifier) row in More")
        row.tap()
    }

    /// Login that also works when an earlier test already changed the admin
    /// password: tries the initial password (forced change), then "password-1".
    private func loginAllowingChangedPassword() {
        type(settings.serverURL, into: app.textFields["auth.server"])
        type(settings.adminUsername, into: app.textFields["auth.username"])
        typeSecure(settings.adminPassword, into: app.secureTextFields["auth.password"])
        app.buttons["auth.submit"].tap()
        let newPassword = app.secureTextFields["password.new"]
        if newPassword.waitForExistence(timeout: 10) {
            Thread.sleep(forTimeInterval: 1.0)
            typeSecure("password-1", into: newPassword)
            typeSecure("password-1", into: app.secureTextFields["password.confirm"])
            app.buttons["password.save"].tap()
        } else if !tab("Lists").exists {
            typeSecure("password-1", into: app.secureTextFields["auth.password"])
            app.buttons["auth.submit"].tap()
        }
        XCTAssertTrue(tab("Lists").waitForExistence(timeout: 15), "login failed")
        dismissSavePasswordAlert()
    }

    /// iOS can still offer to save the password a moment after the login, even
    /// without AutoFill hints. The alert covers the app and swallows the next
    /// tap: close it, then wait until the app can be tapped again. The button is
    /// in the language of the simulator, not of the app.
    private func dismissSavePasswordAlert() {
        let springboard = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        let labels = NSPredicate(format: "label IN %@", ["Not Now", "Plus tard"])
        let deadline = Date().addingTimeInterval(6)
        while Date() < deadline {
            for owner in [springboard, app] {
                let button = owner.buttons.matching(labels).firstMatch
                if button.exists {
                    button.tap()
                    XCTAssertTrue(button.waitForNonExistence(timeout: 5), "the save password alert did not close")
                    break
                }
            }
            Thread.sleep(forTimeInterval: 0.5)
        }
        let hittable = XCTNSPredicateExpectation(
            predicate: NSPredicate(format: "isHittable == true"), object: tab("Lists"))
        XCTAssertEqual(XCTWaiter.wait(for: [hittable], timeout: 10), .completed, "something covers the app after the login")
    }

    /// Opens a list by name and adds items, then goes back to the lists.
    private func addItems(_ items: [String], toList name: String) {
        app.staticTexts[name].firstMatch.tap()
        let addField = app.textFields["list.addItem"]
        XCTAssertTrue(addField.waitForExistence(timeout: 5))
        for item in items {
            addField.tap()
            addField.typeText(item + "\n")
            XCTAssertTrue(app.staticTexts[item].waitForExistence(timeout: 5), "\(item) not added")
        }
        if !isPad {
            app.navigationBars.buttons.element(boundBy: 0).tap()
        }
    }

    /// True when the first text is shown higher on screen than the second.
    private func isAbove(_ first: String, _ second: String) -> Bool {
        let a = app.staticTexts[first].firstMatch
        let b = app.staticTexts[second].firstMatch
        return a.exists && b.exists && a.frame.minY < b.frame.minY
    }

    /// In edit mode: drags the reorder handle of the row to the target
    /// (the row ends up at the target's place).
    private func dragHandle(ofRowNamed name: String, to target: XCUIElement) {
        let row = app.cells.containing(.staticText, identifier: name).firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 5), "no row \(name)")
        let handle = row.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Reorder")).firstMatch
        XCTAssertTrue(handle.waitForExistence(timeout: 5), "no reorder handle on \(name)")
        let from = handle.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
        let to = target.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: -0.4))
        from.press(forDuration: 1.0, thenDragTo: to)
        Thread.sleep(forTimeInterval: 1.0)
    }

    /// Restarts the app without logging out (no -uiTestReset): what it shows
    /// then comes from the server.
    private func relaunchKeepingSession() {
        app.terminate()
        app.launchArguments = app.launchArguments.filter { $0 != "-uiTestReset" }
        app.launch()
        XCTAssertTrue(tab("Lists").waitForExistence(timeout: 15), "session lost after relaunch")
    }

    /// Waits until the label of an element contains the text.
    private func wait(for element: XCUIElement, labelContaining text: String) {
        let predicate = NSPredicate(format: "label CONTAINS %@", text)
        let found = XCTNSPredicateExpectation(predicate: predicate, object: element)
        XCTAssertEqual(XCTWaiter.wait(for: [found], timeout: 10), .completed, "\(element) label: \(element.label), expected \(text)")
    }

    private func type(_ text: String, into field: XCUIElement) {
        XCTAssertTrue(field.waitForExistence(timeout: 5), "missing field \(field)")
        field.tap()
        field.typeText(text)
    }

    /// Secure fields drop keys when the text comes in one burst, mostly on a
    /// fresh simulator: wait for the keyboard, type one character at a time,
    /// and start again (up to 3 times) when the length is wrong. The length is
    /// all a test can read from a secure field.
    private func typeSecure(_ text: String, into field: XCUIElement) {
        XCTAssertTrue(field.waitForExistence(timeout: 5), "missing field \(field)")
        var typed = 0
        for _ in 1...3 {
            field.tap()
            // Wait for the field to take the keys. Not for an on-screen
            // keyboard: an iPad simulator may use the Mac keyboard instead.
            let focused = XCTNSPredicateExpectation(predicate: NSPredicate(format: "hasKeyboardFocus == true"), object: field)
            _ = XCTWaiter.wait(for: [focused], timeout: 5)
            let existing = secureLength(field)
            if existing > 0 {
                field.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: existing))
            }
            for character in text {
                field.typeText(String(character))
                Thread.sleep(forTimeInterval: 0.15)
            }
            typed = secureLength(field)
            if typed == text.count { return }
        }
        XCTFail("secure field got \(typed) of \(text.count) characters")
    }

    /// Number of characters in a secure field (its value is one bullet each,
    /// or the placeholder when empty).
    private func secureLength(_ field: XCUIElement) -> Int {
        let value = field.value as? String ?? ""
        return value == field.placeholderValue ? 0 : value.count
    }

    /// An element whose label contains the text, ignoring case (section
    /// headers can be shown in upper case).
    private func element(containing text: String) -> XCUIElement {
        app.staticTexts.matching(NSPredicate(format: "label CONTAINS[c] %@", text)).firstMatch
    }

    /// Any element (a button too) whose label contains the text.
    private func element(labelContaining text: String) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", text)).firstMatch
    }

    /// Calls the test API directly (admin routes the app has no screen for)
    /// and returns the JSON object it answers. With allowConflict, a 409
    /// returns an empty object instead of failing.
    private func apiCall(
        _ method: String, _ path: String, _ body: [String: Any]?, token: String? = nil, allowConflict: Bool = false
    ) throws -> [String: Any] {
        try apiJSON(method, path, body, token: token, allowConflict: allowConflict) as? [String: Any] ?? [:]
    }

    /// Like apiCall, for the routes that answer a list.
    private func apiJSON(
        _ method: String, _ path: String, _ body: [String: Any]?, token: String? = nil, allowConflict: Bool = false
    ) throws -> Any {
        let url = try XCTUnwrap(URL(string: "\(settings.serverURL)/api/v1/\(path)"))
        var request = URLRequest(url: url)
        request.httpMethod = method
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if let token {
            request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        if let body {
            request.httpBody = try JSONSerialization.data(withJSONObject: body)
        }
        let answer = APIAnswer()
        let done = DispatchSemaphore(value: 0)
        URLSession.shared.dataTask(with: request) { data, response, _ in
            answer.data = data
            answer.status = (response as? HTTPURLResponse)?.statusCode ?? 0
            done.signal()
        }.resume()
        done.wait()
        let text = String(data: answer.data ?? Data(), encoding: .utf8) ?? ""
        if allowConflict && answer.status == 409 {
            return [String: Any]()
        }
        XCTAssertTrue((200..<300).contains(answer.status), "\(method) \(path): \(answer.status) \(text)")
        return (try? JSONSerialization.jsonObject(with: answer.data ?? Data())) ?? [String: Any]()
    }

    /// Keeps a screenshot in the test report and in build/ui-test/screenshots.
    private func snapshot(_ name: String) {
        let screenshot = XCUIScreen.main.screenshot()
        let attachment = XCTAttachment(screenshot: screenshot)
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
        let file = URL(fileURLWithPath: settings.screenshotsDir).appending(path: "\(name).png")
        try? screenshot.pngRepresentation.write(to: file)
    }
}

/// The answer of one API call (filled on URLSession's queue, read after the wait).
private final class APIAnswer: @unchecked Sendable {
    var data: Data?
    var status = 0
}
