import SwiftUI

/// The part of the world shown by the map, in `WorldProjection` units. Free of
/// the size on screen, so a rotation keeps the same place.
private struct WorldViewport {
    static let maxZoom = 8.0

    var zoom = 1.0
    /// The top left corner.
    var origin = CGPoint.zero

    /// Points on screen for one unit.
    func scale(width: CGFloat) -> CGFloat { width * zoom }

    func unit(at point: CGPoint, width: CGFloat) -> CGPoint {
        CGPoint(x: origin.x + point.x / scale(width: width), y: origin.y + point.y / scale(width: width))
    }

    func screen(_ unit: CGPoint, width: CGFloat) -> CGPoint {
        CGPoint(x: (unit.x - origin.x) * scale(width: width), y: (unit.y - origin.y) * scale(width: width))
    }

    /// Another zoom, the point under the finger staying where it is.
    func zoomed(to newZoom: Double, around point: CGPoint, width: CGFloat) -> WorldViewport {
        let anchor = unit(at: point, width: width)
        var result = self
        result.zoom = min(max(newZoom, 1), Self.maxZoom)
        result.origin = CGPoint(
            x: anchor.x - point.x / result.scale(width: width), y: anchor.y - point.y / result.scale(width: width))
        return result.clamped()
    }

    func moved(by translation: CGSize, width: CGFloat) -> WorldViewport {
        var result = self
        result.origin.x -= translation.width / scale(width: width)
        result.origin.y -= translation.height / scale(width: width)
        return result.clamped()
    }

    private func clamped() -> WorldViewport {
        var result = self
        result.origin.x = min(max(origin.x, 0), 1 - 1 / zoom)
        result.origin.y = min(max(origin.y, 0), WorldProjection.height * (1 - 1 / zoom))
        return result
    }
}

/// The world drawn from `world.json`, countries colored by status. MapKit cannot
/// show the whole world on a phone. Pinch or double tap zooms; one finger moves
/// the map only when zoomed, so the list around it still scrolls.
struct WorldMapCanvas: View {
    let shapes: [String: WorldShape]
    let countries: [TripWorld.Country]
    let select: (String) -> Void

    @Environment(\.colorScheme) private var colorScheme
    @State private var viewport = WorldViewport()
    /// The viewport when the running pinch or drag began.
    @State private var pinchStart: WorldViewport?
    @State private var dragStart: WorldViewport?

    var body: some View {
        GeometryReader { geometry in
            let width = geometry.size.width
            canvas
                .contentShape(Rectangle())
                .gesture(taps(width: width))
                .simultaneousGesture(pinch(width: width))
                .highPriorityGesture(drag(width: width), including: viewport.zoom > 1 ? .all : .subviews)
        }
        // The height follows the width: no empty band above or below.
        .aspectRatio(1 / WorldProjection.height, contentMode: .fit)
        .clipped()
        // Keyboard and screen reader users have the lists below.
        .accessibilityElement()
        .accessibilityLabel(Text("World map"))
        .accessibilityIdentifier("world.map")
    }

    /// The countries with a status but no outline.
    private var dots: [(country: TripWorld.Country, shape: WorldShape)] {
        countries.compactMap { country in
            guard let shape = shapes[country.code], shape.path.isEmpty else { return nil }
            return (country, shape)
        }
    }

    private var canvas: some View {
        let dark = colorScheme == .dark
        let sea = dark ? Color(red: 0.11, green: 0.16, blue: 0.20) : Color(red: 0.81, green: 0.89, blue: 0.93)
        let land = dark ? Color(red: 0.24, green: 0.22, blue: 0.20) : Color(red: 0.95, green: 0.94, blue: 0.91)
        let border = dark ? Color(red: 0.43, green: 0.40, blue: 0.38) : Color(red: 0.60, green: 0.58, blue: 0.55)
        let statuses = Dictionary(countries.map { ($0.code, $0.status) }) { first, _ in first }
        let dots = dots
        let viewport = viewport

        return Canvas { context, size in
            context.fill(Path(CGRect(origin: .zero, size: size)), with: .color(sea))
            let scale = viewport.scale(width: size.width)
            var map = context
            map.scaleBy(x: scale, y: scale)
            map.translateBy(x: -viewport.origin.x, y: -viewport.origin.y)
            for shape in shapes.values {
                map.fill(shape.path, with: .color(statuses[shape.code]?.color ?? land), style: FillStyle(eoFill: true))
                // The line keeps the same width on screen at every zoom.
                map.stroke(shape.path, with: .color(border), lineWidth: 0.5 / scale)
            }
            for dot in dots {
                let center = viewport.screen(dot.shape.center, width: size.width)
                let circle = Path(ellipseIn: CGRect(x: center.x - 4, y: center.y - 4, width: 8, height: 8))
                context.fill(circle, with: .color(dot.country.status.color))
                context.stroke(circle, with: .color(.white), lineWidth: 1)
            }
        }
    }

    // MARK: Gestures

    private func taps(width: CGFloat) -> some Gesture {
        SpatialTapGesture(count: 2)
            .exclusively(before: SpatialTapGesture())
            .onEnded { value in
                switch value {
                case .first(let double):
                    withAnimation {
                        viewport = viewport.zoom > 1
                            ? WorldViewport() : viewport.zoomed(to: 3, around: double.location, width: width)
                    }
                case .second(let single):
                    if let code = code(at: single.location, width: width) { select(code) }
                }
            }
    }

    private func pinch(width: CGFloat) -> some Gesture {
        MagnifyGesture()
            .onChanged { value in
                let start = pinchStart ?? viewport
                pinchStart = start
                viewport = start.zoomed(to: start.zoom * value.magnification, around: value.startLocation, width: width)
            }
            .onEnded { _ in pinchStart = nil }
    }

    private func drag(width: CGFloat) -> some Gesture {
        DragGesture(minimumDistance: 4)
            .onChanged { value in
                let start = dragStart ?? viewport
                dragStart = start
                viewport = start.moved(by: value.translation, width: width)
            }
            .onEnded { _ in dragStart = nil }
    }

    /// The country under a tap. A dot very close wins over the country around
    /// it (San Marino in Italy), then the outline, then a dot nearby.
    private func code(at point: CGPoint, width: CGFloat) -> String? {
        let nearest = dots
            .map { dot -> (code: String, distance: CGFloat) in
                let center = viewport.screen(dot.shape.center, width: width)
                return (dot.country.code, hypot(center.x - point.x, center.y - point.y))
            }
            .min { $0.distance < $1.distance }
        if let nearest, nearest.distance <= 10 { return nearest.code }
        let unit = viewport.unit(at: point, width: width)
        if let shape = shapes.values.first(where: { $0.path.contains(unit, eoFill: true) }) { return shape.code }
        if let nearest, nearest.distance <= 20 { return nearest.code }
        return nil
    }
}
