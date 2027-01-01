import Foundation

/// The PDF files kept on the phone: those of planned trips that were opened, or
/// fetched ahead for the next ones. Removed with the trips cache on logout.
@MainActor
enum TripFileStore {
    /// All saved files together.
    private static let limit = 100 * 1024 * 1024
    /// Trips starting within this many days are fetched ahead.
    private static let prefetchDays = 30
    private static var downloading: Set<String> = []

    private static func isSoon(_ trip: Trip) -> Bool {
        let today = TripDay.today
        return trip.status == .planned && !trip.startDate.isEmpty && trip.endDate >= today
            && TripDay.distance(from: today, to: trip.startDate) <= prefetchDays
    }

    /// Forgets what the trip no longer has, and fetches the files of a close one
    /// in the background.
    static func sync(_ detail: TripDetail, session: AppSession) {
        let trip = detail.trip
        guard trip.status == .planned else {
            TripsCache.removeFiles(trip.id)
            return
        }
        guard detail.supportsFiles else { return }
        TripsCache.pruneFiles(trip.id, keep: Set(detail.files.map(\.id)))
        guard isSoon(trip) else { return }
        let missing = detail.files.filter { !TripsCache.hasFile(trip.id, $0.id) && !downloading.contains($0.id) }
        guard !missing.isEmpty else { return }
        downloading.formUnion(missing.map(\.id))
        Task {
            for file in missing {
                if TripsCache.filesSize() + file.size <= limit {
                    _ = try? await data(of: file.id, tripId: trip.id, trip: trip, session: session)
                }
                downloading.remove(file.id)
            }
        }
    }

    /// The bytes of a file: the saved copy, else downloaded (and saved when the
    /// trip is planned). The name can change, the content of an id never does.
    static func data(of fileId: String, tripId: String, trip: Trip?, session: AppSession) async throws -> Data {
        if let saved = TripsCache.readFile(tripId, fileId) { return saved }
        guard let api = session.api else { throw APIError.invalidResponse }
        let data = try await api.raw("GET", "trips/\(tripId)/files/\(fileId)", timeout: 180)
        // Logged out meanwhile: nothing goes back on the phone.
        if trip?.status == .planned && session.token == api.token && TripsCache.filesSize() + data.count <= limit {
            TripsCache.writeFile(data, tripId: tripId, fileId: fileId)
        }
        return data
    }
}
