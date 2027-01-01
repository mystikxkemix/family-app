import MapKit
import SwiftUI

/// The stops (numbered, linked in order), the chosen stays and the sights.
struct TripMapView: View {
    let detail: TripDetail

    static func hasPlaces(_ detail: TripDetail) -> Bool {
        detail.stops.contains { coordinate($0.lat, $0.lon) != nil }
    }

    private static func coordinate(_ lat: Double?, _ lon: Double?) -> CLLocationCoordinate2D? {
        guard let lat, let lon, abs(lat) <= 90, abs(lon) <= 180 else { return nil }
        return CLLocationCoordinate2D(latitude: lat, longitude: lon)
    }

    private var line: [CLLocationCoordinate2D] {
        detail.stops.compactMap { Self.coordinate($0.lat, $0.lon) }
    }

    var body: some View {
        // The span leaves room around a single stop.
        Map(bounds: MapCameraBounds(minimumDistance: 20_000)) {
            if line.count > 1 {
                MapPolyline(coordinates: line)
                    .stroke(Color.accentColor, style: StrokeStyle(lineWidth: 3, dash: [6, 4]))
            }
            ForEach(Array(detail.stops.enumerated()), id: \.element.id) { index, stop in
                if let place = Self.coordinate(stop.lat, stop.lon) {
                    Marker(stop.name, monogram: Text(verbatim: "\(index + 1)"), coordinate: place)
                        .tint(Color.accentColor)
                }
            }
            ForEach(detail.options.filter { $0.kind == .stay && $0.status.isSelected }) { stay in
                if let place = Self.coordinate(stay.lat, stay.lon) {
                    Marker(stay.name, systemImage: "bed.double", coordinate: place).tint(.green)
                }
            }
            ForEach(detail.sights) { sight in
                if let place = Self.coordinate(sight.lat, sight.lon) {
                    Marker(sight.name, systemImage: sight.category.symbol, coordinate: place).tint(.orange)
                }
            }
        }
    }
}
