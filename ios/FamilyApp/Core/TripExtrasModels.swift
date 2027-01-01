import Foundation

// Weather, PDF files and the world map of the trips. Same tolerant decoding as
// TripModels.

/// A PDF kept with a trip, tied to an option, a sight or the whole trip.
struct TripFile: Decodable, Identifiable, Hashable, Sendable {
    let id: String
    var name: String
    var size: Int
    var optionId: String
    var sightId: String

    enum CodingKeys: String, CodingKey { case id, name, size, optionId, sightId }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decode(String.self, forKey: .id)
        name = c.value(.name, "")
        size = c.value(.size, 0)
        optionId = c.value(.optionId, "")
        sightId = c.value(.sightId, "")
    }
}

/// What a file is for.
enum TripFileTarget: Hashable, Sendable {
    case wholeTrip
    case option(String)
    case sight(String)

    var optionId: String {
        if case .option(let id) = self { return id }
        return ""
    }

    var sightId: String {
        if case .sight(let id) = self { return id }
        return ""
    }

    init(_ file: TripFile) {
        if !file.optionId.isEmpty {
            self = .option(file.optionId)
        } else if !file.sightId.isEmpty {
            self = .sight(file.sightId)
        } else {
            self = .wholeTrip
        }
    }
}

extension TripDetail {
    func files(optionId: String) -> [TripFile] { files.filter { $0.optionId == optionId } }
    func files(sightId: String) -> [TripFile] { files.filter { $0.sightId == sightId } }
}

struct TripWeatherDay: Decodable, Hashable, Sendable {
    enum Kind: String, TolerantEnum {
        case forecast, usual
        /// Never shown as a forecast by mistake.
        static var fallback: Kind { .usual }
    }

    var date: String
    var kind: Kind
    var code: Int?
    var minC: Int?
    var maxC: Int?
    var rainPercent: Int?

    enum CodingKeys: String, CodingKey { case date, kind, code, minC, maxC, rainPercent }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        date = try c.decode(String.self, forKey: .date)
        kind = c.value(.kind, Kind.usual)
        code = c.optional(.code)
        minC = c.optional(.minC)
        maxC = c.optional(.maxC)
        rainPercent = c.optional(.rainPercent)
    }
}

struct TripWeather: Decodable, Sendable {
    struct Stop: Decodable, Identifiable, Sendable {
        let stopId: String
        var days: [TripWeatherDay]

        var id: String { stopId }

        enum CodingKeys: String, CodingKey { case stopId, days }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            stopId = try c.decode(String.self, forKey: .stopId)
            days = c.list(.days)
        }
    }

    var stops: [Stop] = []

    enum CodingKeys: String, CodingKey { case stops }

    init() {}

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        stops = c.list(.stops)
    }

    func day(_ date: String, stopId: String?) -> TripWeatherDay? {
        stops.first { $0.stopId == stopId }?.days.first { $0.date == date }
    }
}

/// The countries of the household's trips.
struct TripWorld: Decodable, Sendable {
    enum Status: String, TolerantEnum {
        case visited, planned, dream, unknown
        static var fallback: Status { .unknown }
    }

    struct Country: Decodable, Identifiable, Hashable, Sendable {
        let code: String
        var status: Status
        var manual: Bool
        var tripIds: [String]

        var id: String { code }

        enum CodingKeys: String, CodingKey { case code, status, manual, tripIds }

        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            code = try c.decode(String.self, forKey: .code)
            status = c.value(.status, Status.unknown)
            manual = c.value(.manual, false)
            tripIds = c.value(.tripIds, [])
        }
    }

    var countries: [Country]
    var withoutCountry: [String]

    enum CodingKeys: String, CodingKey { case countries, withoutCountry }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        // Required: an answer that is not a world map must not read as empty.
        countries = try c.decode(LossyList<Country>.self, forKey: .countries).elements
        withoutCountry = c.value(.withoutCountry, [])
    }

    func country(_ code: String) -> Country? { countries.first { $0.code == code } }

    static let cacheKey = "world"

    static var cached: TripWorld? {
        TripsCache.read(cacheKey).flatMap { try? APIClient.decoder.decode(TripWorld.self, from: $0.data) }
    }

    /// Reads the map, or changes a tick, and keeps the answer for offline.
    static func load(_ api: APIClient, _ method: String = "GET", code: String = "") async throws -> TripWorld {
        let data = try await api.raw(method, code.isEmpty ? "trips/world" : "trips/world/\(code)")
        guard let world = try? APIClient.decoder.decode(TripWorld.self, from: data) else { throw APIError.invalidResponse }
        TripsCache.write(data, key: cacheKey)
        return world
    }
}
