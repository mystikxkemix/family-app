import SwiftUI

extension TripWeatherDay {
    /// The WMO code of a forecast. Usual weather has none: the share of rainy
    /// days gives the picture.
    var symbol: String {
        switch condition {
        case .sun: "sun.max"
        case .cloud: "cloud"
        case .fog: "cloud.fog"
        case .rain: "cloud.rain"
        case .snow: "cloud.snow"
        case .storm: "cloud.bolt.rain"
        }
    }

    var label: String {
        switch condition {
        case .sun: String(localized: "Sunny")
        case .cloud: String(localized: "Cloudy")
        case .fog: String(localized: "Fog")
        case .rain: String(localized: "Rain")
        case .snow: String(localized: "Snow")
        case .storm: String(localized: "Storm")
        }
    }

    private enum Condition { case sun, cloud, fog, rain, snow, storm }

    private var condition: Condition {
        guard kind == .forecast, let code else {
            let rain = rainPercent ?? 0
            return rain >= 50 ? .rain : rain >= 25 ? .cloud : .sun
        }
        return switch code {
        case 0, 1: .sun
        case 45, 48: .fog
        case 51...67, 80...82: .rain
        case 71...77, 85, 86: .snow
        case 95...99: .storm
        default: .cloud
        }
    }

    /// "14°", in the unit of the region of the phone.
    static func degrees(_ celsius: Int?) -> String {
        guard let celsius else { return "—" }
        return Measurement(value: Double(celsius), unit: UnitTemperature.celsius).formatted(
            .measurement(width: .narrow, usage: .weather, numberFormatStyle: .number.precision(.fractionLength(0))))
    }

    static func percent(_ value: Int) -> String {
        (Double(value) / 100).formatted(.percent.precision(.fractionLength(0)))
    }

    /// For screen readers.
    var spoken: String {
        var parts = [kind == .usual ? String(localized: "Usual weather") : "", label]
        if maxC != nil { parts.append(String(localized: "high \(Self.degrees(maxC))")) }
        if minC != nil { parts.append(String(localized: "low \(Self.degrees(minC))")) }
        if let rainPercent { parts.append(String(localized: "rain \(Self.percent(rainPercent))")) }
        return parts.filter { !$0.isEmpty }.joined(separator: ", ")
    }
}

/// Icon and temperatures of one day, and the rain when it is likely.
struct TripDayWeatherLabel: View {
    let day: TripWeatherDay
    /// Also says in words that it is not a forecast.
    var showsText = false

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: day.symbol)
            Text(verbatim: "\(TripWeatherDay.degrees(day.maxC)) / \(TripWeatherDay.degrees(day.minC))")
            if let rain = day.rainPercent, rain >= 30 {
                Image(systemName: "drop.fill").imageScale(.small)
                Text(verbatim: TripWeatherDay.percent(rain))
            }
            if showsText && day.kind == .usual {
                Text("Usual weather").foregroundStyle(.secondary)
            }
        }
        .font(.subheadline)
        .monospacedDigit()
        .lineLimit(1)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: day.spoken))
        .accessibilityIdentifier("weather.day.\(day.date)")
    }
}

struct TripWeatherCredit: View {
    var body: some View {
        if let url = URL(string: "https://open-meteo.com/") {
            Link("Weather: Open-Meteo.com", destination: url)
                .font(.caption)
                .buttonStyle(.borderless)
        }
    }
}

/// One card per stop, one column per day.
struct TripWeatherCards: View {
    let weather: TripWeather
    let stops: [TripStop]

    var body: some View {
        let shown = stops.compactMap { stop in
            weather.stops.first { $0.stopId == stop.id && !$0.days.isEmpty }.map { (stop: stop, days: $0.days) }
        }
        ForEach(shown, id: \.stop.id) { item in
            Section {
                card(item.stop, item.days)
            } footer: {
                if item.stop.id == shown.last?.stop.id { TripWeatherCredit() }
            }
        }
    }

    private func card(_ stop: TripStop, _ days: [TripWeatherDay]) -> some View {
        let hasForecast = days.contains { $0.kind == .forecast }
        let hasUsual = days.contains { $0.kind == .usual }
        return VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text(stop.name).font(.headline)
                Spacer()
                if hasForecast { TripTag(text: "Forecast", color: .accentColor) }
                if hasUsual { TripTag(text: "Usual weather", color: .secondary) }
            }
            // Columns share the width, and scroll when there are many days.
            ViewThatFits(in: .horizontal) {
                columns(days, mixed: hasForecast && hasUsual)
                ScrollView(.horizontal) {
                    columns(days, mixed: hasForecast && hasUsual)
                }
            }
            if hasUsual {
                Text("Too early for a forecast: average of the last 5 years.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("weather.card.\(stop.name)")
    }

    private func columns(_ days: [TripWeatherDay], mixed: Bool) -> some View {
        HStack(spacing: 6) {
            ForEach(days, id: \.date) { day in
                VStack(spacing: 4) {
                    Text(verbatim: weekday(day.date)).font(.caption)
                    Image(systemName: day.symbol).font(.title3).frame(height: 24)
                    Text(verbatim: TripWeatherDay.degrees(day.maxC)).font(.subheadline.bold())
                    Text(verbatim: TripWeatherDay.degrees(day.minC)).font(.caption).foregroundStyle(.secondary)
                    Text(verbatim: day.rainPercent.map(TripWeatherDay.percent) ?? "—")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    if mixed && day.kind == .usual {
                        Text("usual").font(.caption2).foregroundStyle(.secondary)
                    }
                }
                .monospacedDigit()
                .lineLimit(1)
                .frame(minWidth: 58, maxWidth: .infinity)
                .padding(.vertical, 8)
                .frame(maxHeight: .infinity, alignment: .top)
                .background(Color.secondary.opacity(0.12), in: RoundedRectangle(cornerRadius: 10))
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: "\(TripDay.short(day.date)): \(day.spoken)"))
            }
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    /// "Mon 1".
    private func weekday(_ day: String) -> String {
        TripDay.date(day)?.formatted(.dateTime.weekday(.abbreviated).day()) ?? day
    }
}
