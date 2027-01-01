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
                TripsCache.remove(tripId)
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
        if deleted { TripsCache.remove(tripId) }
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
        let body: JSONBody = ["lat": .double(match.lat), "lon": .double(match.lon)]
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
