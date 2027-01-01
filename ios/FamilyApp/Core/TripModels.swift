import Foundation

// The JSON shapes of the trips API. Decoding is tolerant on purpose: a missing
// or null field takes a default, an unknown enum value takes a fallback, and a
// list element that cannot be read is skipped. A newer server must never empty
// the screens of an older app.

extension KeyedDecodingContainer {
    /// The value of a field, or `fallback` when it is missing, null or unreadable.
    func value<T: Decodable>(_ key: Key, _ fallback: T) -> T {
        ((try? decodeIfPresent(T.self, forKey: key)) ?? nil) ?? fallback
    }

    /// A nullable field.
    func optional<T: Decodable>(_ key: Key) -> T? {
        (try? decodeIfPresent(T.self, forKey: key)) ?? nil
    }

    /// A list without its unreadable elements.
    func list<T: Decodable>(_ key: Key) -> [T] {
        value(key, LossyList<T>()).elements
    }
}

/// A JSON array that skips the elements it cannot read.
struct LossyList<Element: Decodable>: Decodable {
    let elements: [Element]

    private struct Skipped: Decodable {}

    init() { elements = [] }

    init(from decoder: Decoder) throws {
        var container = try decoder.unkeyedContainer()
        var result: [Element] = []
        while !container.isAtEnd {
            if let element = try? container.decode(Element.self) {
                result.append(element)
            } else {
                // A failed decode does not move on: consume the element.
                _ = try? container.decode(Skipped.self)
            }
        }
        elements = result
    }
}

extension LossyList: Sendable where Element: Sendable {}

/// A string enum where a value from a newer server reads as `fallback`.
protocol TolerantEnum: RawRepresentable, Decodable, CaseIterable, Identifiable, Hashable, Sendable where RawValue == String {
    static var fallback: Self { get }
}

extension TolerantEnum {
    init(from decoder: Decoder) throws {
        let text = try decoder.singleValueContainer().decode(String.self)
        self = Self(rawValue: text) ?? Self.fallback
    }

    var id: String { rawValue }
}

enum TripStatus: String, TolerantEnum {
    case idea, planned, done
    static var fallback: TripStatus { .idea }

    var title: LocalizedStringResource {
        switch self {
        case .idea: "Idea"
        case .planned: "Planned"
        case .done: "Finished"
        }
    }
}

enum OptionKind: String, TolerantEnum {
    case stay, transport, unknown
    static var fallback: OptionKind { .unknown }
}

enum OptionStatus: String, TolerantEnum {
    case option, chosen, booked
    static var fallback: OptionStatus { .option }

    var isSelected: Bool { self != .option }
}

enum TransportMode: String, TolerantEnum {
    case plane, train, bus, car, boat, other
    static var fallback: TransportMode { .other }

    var title: LocalizedStringResource {
        switch self {
        case .plane: "Plane"
        case .train: "Train"
        case .bus: "Bus"
        case .car: "Car"
        case .boat: "Boat"
        case .other: "Other"
        }
    }

    var symbol: String {
        switch self {
        case .plane: "airplane"
        case .train: "tram"
        case .bus: "bus"
        case .car: "car"
        case .boat: "ferry"
        case .other: "arrow.right"
        }
    }
}

enum SightCategory: String, TolerantEnum {
    case sight, museum, nature, food, activity, shop, other
    static var fallback: SightCategory { .other }

    var title: LocalizedStringResource {
        switch self {
        case .sight: "Sight"
        case .museum: "Museum"
        case .nature: "Nature"
        case .food: "Food"
        case .activity: "Activity"
        case .shop: "Shop"
        case .other: "Other"
        }
    }

    var symbol: String {
        switch self {
        case .sight: "building.columns"
        case .museum: "photo.artframe"
        case .nature: "leaf"
        case .food: "fork.knife"
        case .activity: "figure.walk"
        case .shop: "bag"
        case .other: "mappin"
        }
    }
}

enum PrepSection: String, TolerantEnum {
    case papers, home, luggage
    static var fallback: PrepSection { .home }

    var title: LocalizedStringResource {
        switch self {
        case .papers: "Papers"
        case .home: "Before leaving"
        case .luggage: "Luggage"
        }
    }
}

enum ExpenseCategory: String, TolerantEnum {
    case stay, transport, food, activity, shopping, other
    static var fallback: ExpenseCategory { .other }

    var title: LocalizedStringResource {
        switch self {
        case .stay: "Stay"
        case .transport: "Transport"
        case .food: "Food"
        case .activity: "Activity"
        case .shopping: "Shopping"
        case .other: "Other"
        }
    }

    var symbol: String {
        switch self {
        case .stay: "bed.double"
        case .transport: "tram"
        case .food: "fork.knife"
        case .activity: "figure.walk"
        case .shopping: "bag"
        case .other: "eurosign.circle"
        }
    }
}

struct TripLink: Decodable, Hashable, Sendable {
    var label: String
    var url: String

    enum CodingKeys: String, CodingKey { case label, url }

    init(label: String, url: String) {
        self.label = label
        self.url = url
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        label = c.value(.label, "")
        url = c.value(.url, "")
    }
}

struct Trip: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var name: String
    var emoji: String
    var status: TripStatus
    var duration: String
    var budgetCents: Int64?
    var travellers: Int
    var months: [Int]
    var note: String
    var links: [TripLink]
    var imageUrl: String
    var homeCity: String
    var startDate: String
    var endDate: String
    var nights: Int
    var mealsPerDayCents: Int64?
    var currency: String
    var exchangeRate: Double
    var interestedUserIds: [String]
    /// Only in the trips list.
    var stopCount: Int
    var missingCount: Int
    var stopNames: [String]
    /// ISO 3166-1 alpha-2, empty when not set.
    var countryCode: String
    /// False with a server older than the countries: it refuses the field.
    let supportsCountry: Bool

    var displayEmoji: String { emoji.isEmpty ? "🧳" : emoji }

    enum CodingKeys: String, CodingKey {
        case id, name, emoji, status, duration, budgetCents, travellers, months, note, links, imageUrl
        case homeCity, startDate, endDate, nights, mealsPerDayCents, currency, exchangeRate, interestedUserIds
        case stopCount, missingCount, stopNames, countryCode
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = c.value(.name, "")
        emoji = c.value(.emoji, "")
        status = c.value(.status, TripStatus.idea)
        duration = c.value(.duration, "")
        budgetCents = c.optional(.budgetCents)
        travellers = c.value(.travellers, 2)
        months = c.value(.months, [])
        note = c.value(.note, "")
        links = c.list(.links)
        imageUrl = c.value(.imageUrl, "")
        homeCity = c.value(.homeCity, "")
        startDate = c.value(.startDate, "")
        endDate = c.value(.endDate, "")
        nights = c.value(.nights, 0)
        mealsPerDayCents = c.optional(.mealsPerDayCents)
        currency = c.value(.currency, "EUR")
        exchangeRate = c.value(.exchangeRate, 1)
        interestedUserIds = c.value(.interestedUserIds, [])
        stopCount = c.value(.stopCount, 0)
        missingCount = c.value(.missingCount, 0)
        stopNames = c.value(.stopNames, [])
        countryCode = c.value(.countryCode, "")
        supportsCountry = c.contains(.countryCode)
    }
}

struct TripStop: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var name: String
    var nights: Int
    var position: Int
    var note: String
    var lat: Double?
    var lon: Double?
    var arriveDate: String
    var leaveDate: String
    var countryCode: String

    enum CodingKeys: String, CodingKey { case id, name, nights, position, note, lat, lon, arriveDate, leaveDate, countryCode }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = c.value(.name, "")
        nights = c.value(.nights, 0)
        position = c.value(.position, 0)
        note = c.value(.note, "")
        lat = c.optional(.lat)
        lon = c.optional(.lon)
        arriveDate = c.value(.arriveDate, "")
        leaveDate = c.value(.leaveDate, "")
        countryCode = c.value(.countryCode, "")
    }
}

struct TripLeg: Decodable, Identifiable, Hashable, Sendable {
    let key: String
    var fromStopId: String
    var toStopId: String
    var fromName: String
    var toName: String
    var date: String
    var selectedOptionId: String
    var optionCount: Int

    var id: String { key }

    enum CodingKeys: String, CodingKey { case key, fromStopId, toStopId, fromName, toName, date, selectedOptionId, optionCount }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        key = try c.decode(String.self, forKey: .key)
        fromStopId = c.value(.fromStopId, "")
        toStopId = c.value(.toStopId, "")
        fromName = c.value(.fromName, "")
        toName = c.value(.toName, "")
        date = c.value(.date, "")
        selectedOptionId = c.value(.selectedOptionId, "")
        optionCount = c.value(.optionCount, 0)
    }
}

/// A stay of a stop, or a way to do one journey.
struct TripOption: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var kind: OptionKind
    var stopId: String
    var fromStopId: String
    var toStopId: String
    var name: String
    var mode: TransportMode
    var status: OptionStatus
    /// Total for everyone.
    var priceCents: Int64?
    var durationMinutes: Int?
    var departTime: String
    var arriveTime: String
    var area: String
    var breakfast: String
    var address: String
    var phone: String
    var url: String
    var imageUrl: String
    var note: String
    var cancelBy: String
    var reference: String
    var lat: Double?
    var lon: Double?
    var interestedUserIds: [String]

    enum CodingKeys: String, CodingKey {
        case id, kind, stopId, fromStopId, toStopId, name, mode, status, priceCents, durationMinutes, departTime
        case arriveTime, area, breakfast, address, phone, url, imageUrl, note, cancelBy, reference, lat, lon
        case interestedUserIds
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        kind = c.value(.kind, OptionKind.unknown)
        stopId = c.value(.stopId, "")
        fromStopId = c.value(.fromStopId, "")
        toStopId = c.value(.toStopId, "")
        name = c.value(.name, "")
        mode = c.value(.mode, TransportMode.other)
        status = c.value(.status, OptionStatus.option)
        priceCents = c.optional(.priceCents)
        durationMinutes = c.optional(.durationMinutes)
        departTime = c.value(.departTime, "")
        arriveTime = c.value(.arriveTime, "")
        area = c.value(.area, "")
        breakfast = c.value(.breakfast, "")
        address = c.value(.address, "")
        phone = c.value(.phone, "")
        url = c.value(.url, "")
        imageUrl = c.value(.imageUrl, "")
        note = c.value(.note, "")
        cancelBy = c.value(.cancelBy, "")
        reference = c.value(.reference, "")
        lat = c.optional(.lat)
        lon = c.optional(.lon)
        interestedUserIds = c.value(.interestedUserIds, [])
    }
}

struct TripSight: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var stopId: String
    var name: String
    var category: SightCategory
    var durationMinutes: Int?
    var priceCents: Int64?
    var url: String
    var imageUrl: String
    var address: String
    var note: String
    var needsBooking: Bool
    var booked: Bool
    var reference: String
    var lat: Double?
    var lon: Double?
    /// Empty while it is "to place".
    var date: String
    var time: String
    var done: Bool
    var interestedUserIds: [String]

    enum CodingKeys: String, CodingKey {
        case id, stopId, name, category, durationMinutes, priceCents, url, imageUrl, address, note
        case needsBooking, booked, reference, lat, lon, date, time, done, interestedUserIds
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        stopId = c.value(.stopId, "")
        name = c.value(.name, "")
        category = c.value(.category, SightCategory.other)
        durationMinutes = c.optional(.durationMinutes)
        priceCents = c.optional(.priceCents)
        url = c.value(.url, "")
        imageUrl = c.value(.imageUrl, "")
        address = c.value(.address, "")
        note = c.value(.note, "")
        needsBooking = c.value(.needsBooking, false)
        booked = c.value(.booked, false)
        reference = c.value(.reference, "")
        lat = c.optional(.lat)
        lon = c.optional(.lon)
        date = c.value(.date, "")
        time = c.value(.time, "")
        done = c.value(.done, false)
        interestedUserIds = c.value(.interestedUserIds, [])
    }
}

struct TripTask: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var section: PrepSection
    var text: String
    var assigneeId: String
    var checked: Bool
    var position: Int

    enum CodingKeys: String, CodingKey { case id, section, text, assigneeId, checked, position }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        section = c.value(.section, PrepSection.home)
        text = c.value(.text, "")
        assigneeId = c.value(.assigneeId, "")
        checked = c.value(.checked, false)
        position = c.value(.position, 0)
    }
}

struct TripExpense: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var label: String
    var category: ExpenseCategory
    var amountCents: Int64
    var currency: String
    var rate: Double
    var amountEurCents: Int64
    var date: String
    var paidBy: String

    enum CodingKeys: String, CodingKey { case id, label, category, amountCents, currency, rate, amountEurCents, date, paidBy }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        label = c.value(.label, "")
        category = c.value(.category, ExpenseCategory.other)
        amountCents = c.value(.amountCents, 0)
        currency = c.value(.currency, "EUR")
        rate = c.value(.rate, 1)
        amountEurCents = c.value(.amountEurCents, amountCents)
        date = c.value(.date, "")
        paidBy = c.value(.paidBy, "")
    }
}

/// Something still to do before leaving (computed by the server).
struct TripMissing: Decodable, Hashable, Sendable {
    enum Kind: String, TolerantEnum {
        case stay, transport, booking, sightDate, unknown
        static var fallback: Kind { .unknown }
    }

    var kind: Kind
    var stopId: String
    var legKey: String
    var sightId: String
    var name: String
    var optionCount: Int

    enum CodingKeys: String, CodingKey { case kind, stopId, legKey, sightId, name, optionCount }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        kind = c.value(.kind, Kind.unknown)
        stopId = c.value(.stopId, "")
        legKey = c.value(.legKey, "")
        sightId = c.value(.sightId, "")
        name = c.value(.name, "")
        optionCount = c.value(.optionCount, 0)
    }
}

struct TripBudget: Decodable, Hashable, Sendable {
    struct Line: Decodable, Hashable, Sendable {
        enum Kind: String, TolerantEnum {
            case transport, stay, sights, meals, other
            static var fallback: Kind { .other }
        }

        enum State: String, TolerantEnum {
            case booked, chosen, estimated
            static var fallback: State { .estimated }

            var title: LocalizedStringResource {
                switch self {
                case .booked: "Booked"
                case .chosen: "Chosen"
                case .estimated: "Estimated"
                }
            }
        }

        var kind: Kind
        var refId: String
        var name: String
        var state: State
        var amountCents: Int64

        enum CodingKeys: String, CodingKey { case kind, refId, name, state, amountCents }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            kind = c.value(.kind, Kind.other)
            refId = c.value(.refId, "")
            name = c.value(.name, "")
            state = c.value(.state, State.estimated)
            amountCents = c.value(.amountCents, 0)
        }
    }

    struct Spent: Decodable, Hashable, Sendable {
        let userId: String
        let cents: Int64
    }

    struct Transfer: Decodable, Hashable, Sendable {
        let fromUserId: String
        let toUserId: String
        let cents: Int64
    }

    var lines: [Line] = []
    var bookedCents: Int64 = 0
    var chosenCents: Int64 = 0
    var estimatedCents: Int64 = 0
    var totalCents: Int64 = 0
    var limitCents: Int64?
    var spentCents: Int64 = 0
    var spentByUser: [Spent] = []
    var settlement: [Transfer] = []

    enum CodingKeys: String, CodingKey {
        case lines, bookedCents, chosenCents, estimatedCents, totalCents, limitCents, spentCents, spentByUser, settlement
    }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        lines = c.list(.lines)
        bookedCents = c.value(.bookedCents, 0)
        chosenCents = c.value(.chosenCents, 0)
        estimatedCents = c.value(.estimatedCents, 0)
        totalCents = c.value(.totalCents, 0)
        limitCents = c.optional(.limitCents)
        spentCents = c.value(.spentCents, 0)
        spentByUser = c.list(.spentByUser)
        settlement = c.list(.settlement)
    }
}

/// What every trip route answers.
struct TripDetail: Decodable, Sendable {
    var trip: Trip
    var stops: [TripStop]
    var legs: [TripLeg]
    var options: [TripOption]
    var sights: [TripSight]
    var tasks: [TripTask]
    var expenses: [TripExpense]
    var missing: [TripMissing]
    var budget: TripBudget
    var files: [TripFile]
    /// False with a server older than the PDF files.
    let supportsFiles: Bool

    enum CodingKeys: String, CodingKey { case trip, stops, legs, options, sights, tasks, expenses, missing, budget, files }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        trip = try c.decode(Trip.self, forKey: .trip)
        stops = c.list(.stops)
        legs = c.list(.legs)
        options = c.list(.options)
        sights = c.list(.sights)
        tasks = c.list(.tasks)
        expenses = c.list(.expenses)
        missing = c.list(.missing)
        budget = c.value(.budget, TripBudget())
        files = c.list(.files)
        supportsFiles = c.contains(.files)
    }

    func stop(_ id: String) -> TripStop? { stops.first { $0.id == id } }
    func option(_ id: String) -> TripOption? { options.first { $0.id == id } }

    func stays(of stopId: String) -> [TripOption] {
        options.filter { $0.kind == .stay && $0.stopId == stopId }
    }

    func transports(from: String, to: String) -> [TripOption] {
        options.filter { $0.kind == .transport && $0.fromStopId == from && $0.toStopId == to }
    }

    /// The chosen or booked stay of a stop.
    func selectedStay(of stopId: String) -> TripOption? {
        stays(of: stopId).first { $0.status.isSelected }
    }

    /// Transports whose two ends are no longer one after the other.
    var otherJourneys: [TripOption] {
        options.filter { option in
            option.kind == .transport && !legs.contains { $0.fromStopId == option.fromStopId && $0.toStopId == option.toStopId }
        }
    }
}

/// A read-only entry of the Events screen.
struct TripCalendarEntry: Decodable, Hashable, Sendable {
    enum Kind: String, TolerantEnum {
        case trip, cancelBy, unknown
        static var fallback: Kind { .unknown }
    }

    var tripId: String
    var kind: Kind
    var title: String
    var startDate: String
    var endDate: String

    enum CodingKeys: String, CodingKey { case tripId, kind, title, startDate, endDate }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        tripId = try c.decode(String.self, forKey: .tripId)
        kind = c.value(.kind, Kind.unknown)
        title = c.value(.title, "")
        startDate = c.value(.startDate, "")
        endDate = c.value(.endDate, "")
    }
}

/// What the server could read on a web page.
struct TripLinkPreview: Decodable, Hashable, Sendable {
    var url: String
    var title: String
    var imageUrl: String
    var priceCents: Int64?

    enum CodingKeys: String, CodingKey { case url, title, imageUrl, priceCents }

    init(url: String, title: String = "") {
        self.url = url
        self.title = title
        imageUrl = ""
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        url = c.value(.url, "")
        title = c.value(.title, "")
        imageUrl = c.value(.imageUrl, "")
        priceCents = c.optional(.priceCents)
    }
}

struct TripPlaceMatch: Decodable, Hashable, Sendable {
    let lat: Double
    let lon: Double
    let countryCode: String

    enum CodingKeys: String, CodingKey { case lat, lon, countryCode }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        lat = try c.decode(Double.self, forKey: .lat)
        lon = try c.decode(Double.self, forKey: .lon)
        countryCode = c.value(.countryCode, "")
    }
}
