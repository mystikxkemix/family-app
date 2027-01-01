import Foundation
import Observation

/// One open trip, shared by its tabs and sheets. Every change answers the whole
/// trip, so the state always comes from the server. Without network it shows
/// the last saved answer, read only.
@MainActor
@Observable
final class TripDetailModel {
    let tripId: String
    private(set) var detail: TripDetail?
    /// Empty without forecast: old server, trip not planned, or an error.
    private(set) var weather = TripWeather()
    /// When the shown data was saved, while the server cannot be reached.
    private(set) var offlineDate: Date?
    /// The trip was deleted (here or on another device).
    private(set) var isGone = false
    private let session: AppSession

    var canEdit: Bool { offlineDate == nil }

    init(tripId: String, session: AppSession) {
        self.tripId = tripId
        self.session = session
    }

    func load() async {
        await session.run { api in
            do {
                try apply(try await api.raw("GET", "trips/\(tripId)"))
            } catch APIError.network(let message) {
                guard let cached = TripsCache.read(tripId),
                      let saved = try? APIClient.decoder.decode(TripDetail.self, from: cached.data)
                else { throw APIError.network(message) }
                detail = saved
                offlineDate = cached.date
            } catch APIError.server(status: 404, code: _, message: _) {
                TripsCache.removeTrip(tripId)
                isGone = true
            }
        }
    }

    private func apply(_ data: Data) throws {
        do {
            detail = try APIClient.decoder.decode(TripDetail.self, from: data)
        } catch {
            throw APIError.invalidResponse
        }
        offlineDate = nil
        TripsCache.write(data, key: tripId)
        if let detail { TripFileStore.sync(detail, session: session) }
    }

    /// Changes when the weather has to be read again.
    var weatherInputs: String {
        guard let detail else { return "" }
        let stops = detail.stops.map { "\($0.id) \($0.arriveDate) \($0.leaveDate) \($0.lat ?? 0) \($0.lon ?? 0)" }
        return "\(detail.trip.status.rawValue) \(detail.trip.startDate) \(stops)"
    }

    /// Silent: the screens simply show no weather when there is none.
    func loadWeather() async {
        guard let api = session.api, let trip = detail?.trip else { return }
        let key = TripsCache.weatherKey(tripId)
        guard trip.status == .planned, !trip.startDate.isEmpty else {
            weather = TripWeather()
            return
        }
        do {
            let data = try await api.raw("GET", "trips/\(tripId)/weather", timeout: 40)
            weather = try APIClient.decoder.decode(TripWeather.self, from: data)
            TripsCache.write(data, key: key)
        } catch APIError.server(status: 404, code: _, message: _) {
            weather = TripWeather()
            TripsCache.remove(key)
        } catch {
            guard let cached = TripsCache.read(key),
                  let saved = try? APIClient.decoder.decode(TripWeather.self, from: cached.data)
            else { return }
            weather = saved
        }
    }

    /// Sends a PDF. Returns false, with the error shown, when it failed.
    func addFile(_ data: Data, name: String, target: TripFileTarget) async -> Bool {
        await session.run { api in
            var query = [URLQueryItem(name: "name", value: name)]
            if !target.optionId.isEmpty { query.append(URLQueryItem(name: "optionId", value: target.optionId)) }
            if !target.sightId.isEmpty { query.append(URLQueryItem(name: "sightId", value: target.sightId)) }
            try apply(try await api.raw(
                "POST", "trips/\(tripId)/files", query: query, data: data,
                contentType: "application/pdf", timeout: 180))
        }
    }

    /// The bytes of a file, from the phone or the server.
    func fileData(_ file: TripFile) async throws -> Data {
        try await TripFileStore.data(of: file.id, tripId: tripId, trip: detail?.trip, session: session)
    }

    /// A change below the trip ("stops", "sights/<id>"; empty for the trip
    /// itself). Returns false, with the error shown, when it failed.
    @discardableResult
    func send(_ method: String, _ path: String = "", _ body: (any Encodable & Sendable)? = nil) async -> Bool {
        await session.run { api in
            let data: Data? = try body.map { try APIClient.encoder.encode($0) }
            let full = path.isEmpty ? "trips/\(tripId)" : "trips/\(tripId)/\(path)"
            try apply(try await api.raw(method, full, data: data))
        }
    }

    func delete() async -> Bool {
        let deleted = await session.run { api in try await api.delete("trips/\(tripId)") }
        if deleted { TripsCache.removeTrip(tripId) }
        return deleted
    }

    /// Finds the coordinates of a stop by its name, for the map. Silent: the
    /// stop works without them.
    func locate(stopNamed name: String) async {
        guard let api = session.api,
              let stop = detail?.stops.last(where: { $0.name == name && $0.lat == nil })
        else { return }
        let language = Locale.current.language.languageCode?.identifier ?? "en"
        let matches: LossyList<TripPlaceMatch>? = try? await api.get(
            "trips/geocode", query: [URLQueryItem(name: "q", value: name), URLQueryItem(name: "lang", value: language)])
        guard let match = matches?.elements.first else { return }
        var body: JSONBody = ["lat": .double(match.lat), "lon": .double(match.lon)]
        // Empty with an older server, which refuses the field.
        if !match.countryCode.isEmpty { body["countryCode"] = .string(match.countryCode) }
        if let data = try? APIClient.encoder.encode(body),
           let answer = try? await api.raw("PATCH", "trips/\(tripId)/stops/\(stop.id)", data: data) {
            try? apply(answer)
        }
    }

    /// The name of a household member, also when the profile could not be loaded.
    func memberName(_ id: String) -> String {
        session.member(id: id)?.displayName
            ?? TripsMembers.cached.first { $0.id == id }?.displayName
            ?? String(localized: "Someone")
    }

    var members: [User] { session.me?.members ?? TripsMembers.cached }
    var myId: String { session.me?.user.id ?? "" }

    /// The name of a journey end: a stop, or home.
    func endName(_ stopId: String) -> String {
        if stopId.isEmpty {
            let home = detail?.trip.homeCity ?? ""
            return home.isEmpty ? String(localized: "Home") : home
        }
        return detail?.stop(stopId)?.name ?? "?"
    }

    func journeyName(from: String, to: String) -> String {
        "\(endName(from)) → \(endName(to))"
    }
}

/// The members saved with the offline data, for names without network.
enum TripsMembers {
    static var cached: [User] {
        guard let saved = TripsCache.read(TripsCache.membersKey),
              let members = try? APIClient.decoder.decode([User].self, from: saved.data)
        else { return [] }
        return members
    }

    static func save(_ members: [User]) {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        if let data = try? encoder.encode(members) {
            TripsCache.write(data, key: TripsCache.membersKey)
        }
    }
}
