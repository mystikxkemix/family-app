package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeWeather is an Open-Meteo with a 16 day forecast from its first day, and
// an archive where each year is warmer.
type fakeWeather struct {
	*httptest.Server
	mu      sync.Mutex
	queries []string
	// broken answers 500 for a latitude or a path.
	broken string
	// partial are the forecast days (by index) that only have a rain value.
	partial map[int]bool
}

func newFakeWeather(t *testing.T, first time.Time) *fakeWeather {
	f := &fakeWeather{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		f.mu.Lock()
		f.queries = append(f.queries, r.URL.Path+" "+query.Get("latitude")+","+query.Get("longitude"))
		broken, partial := f.broken, f.partial
		f.mu.Unlock()
		if broken != "" && (query.Get("latitude") == broken || r.URL.Path == broken) {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		series := map[string][]any{}
		push := func(name string, value any) { series[name] = append(series[name], value) }
		switch r.URL.Path {
		case "/v1/forecast":
			if query.Get("forecast_days") != "16" || query.Get("timezone") != "auto" {
				t.Errorf("forecast query: %s", r.URL.RawQuery)
			}
			for i := range forecastDays {
				push("time", first.AddDate(0, 0, i).Format(time.DateOnly))
				if partial[i] {
					push("weather_code", nil)
					push("temperature_2m_max", nil)
					push("temperature_2m_min", nil)
				} else {
					push("weather_code", 61)
					push("temperature_2m_max", 21.6)
					push("temperature_2m_min", 12.4)
				}
				push("precipitation_probability_max", 40)
			}
		case "/v1/archive":
			from, _ := time.Parse(time.DateOnly, query.Get("start_date"))
			to, _ := time.Parse(time.DateOnly, query.Get("end_date"))
			for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
				push("time", day.Format(time.DateOnly))
				push("temperature_2m_max", float64(day.Year()-2000))
				push("temperature_2m_min", float64(day.Year()-2010))
				// Rain on even days of the month.
				push("precipitation_sum", float64(1-day.Day()%2))
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"daily": series})
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeWeather) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.queries)
}

func TestTripWeather(t *testing.T) {
	tt := newTripTest(t)
	now := time.Date(2030, 6, 10, 12, 0, 0, 0, time.UTC)
	tt.server.now = func() time.Time { return now }
	tt.server.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	fake := newFakeWeather(t, now)

	trip := tt.detail("POST", "", object{"name": "Portugal"}, 201).Trip
	path := "/" + trip.ID.Hex()
	porto := tt.detail("POST", path+"/stops", object{"name": "Porto", "nights": 3, "lat": 41.15, "lon": -8.61}, 201).Stops[0]
	tt.detail("POST", path+"/stops", object{"name": "No place", "nights": 2}, 201)
	lisbon := tt.detail("POST", path+"/stops", object{"name": "Lisbon", "nights": 2, "lat": 38.72, "lon": -0.04}, 201).Stops[2]
	weather := func() weatherAnswer {
		var result weatherAnswer
		tt.alex.call("GET", "/api/v1/trips"+path+"/weather", nil, 200, &result)
		return result
	}
	plan := func(start string) {
		tt.detail("PATCH", path, object{"status": "planned", "startDate": start}, 200)
	}

	// Off by default, and for a trip that is not planned.
	plan("2030-06-08")
	if result := weather(); result.Stops == nil || len(result.Stops) != 0 {
		t.Fatalf("off: %+v", result)
	}
	tt.server.weather = newWeatherClient(fake.URL, fake.URL+"/")
	tt.detail("PATCH", path, object{"status": "idea"}, 200)
	if result := weather(); len(result.Stops) != 0 || fake.calls() != 0 {
		t.Fatalf("idea: %+v", result)
	}

	// Porto from the 8th: yesterday (9th) is before the forecast, the 10th and
	// 11th are in it. Lisbon from the 13th too.
	plan("2030-06-08")
	result := weather()
	if len(result.Stops) != 2 || result.Stops[0].StopID != porto.ID || result.Stops[1].StopID != lisbon.ID {
		t.Fatalf("stops: %+v", result)
	}
	days := result.Stops[0].Days
	if len(days) != 2 || days[0].Date != "2030-06-10" || days[1].Date != "2030-06-11" || days[0].Kind != weatherForecast ||
		*days[0].Code != 61 || *days[0].MaxC != 22 || *days[0].MinC != 12 || *days[0].RainPercent != 40 {
		t.Fatalf("forecast: %+v", days)
	}
	if fake.calls() != 2 || fake.queries[0][:len("/v1/forecast")] != "/v1/forecast" {
		t.Fatalf("calls: %v", fake.queries)
	}
	for _, query := range fake.queries {
		if query != "/v1/forecast 41.2,-8.6" && query != "/v1/forecast 38.7,0.0" {
			t.Fatalf("coordinates must be rounded: %v", fake.queries)
		}
	}
	// Cached.
	weather()
	if fake.calls() != 2 {
		t.Fatalf("cache: %v", fake.queries)
	}

	// Across the end of the forecast (the 25th): a mix, and the raw JSON.
	plan("2030-06-24")
	result = weather()
	days = result.Stops[0].Days
	if len(days) != 4 || days[1].Kind != weatherForecast || days[2].Kind != weatherUsual || days[2].Date != "2030-06-26" {
		t.Fatalf("mix: %+v", days)
	}
	// Mean of 2025 to 2029, 7 days around the 26th: 23 to 29, 3 even days.
	if days[2].Code != nil || *days[2].MinC != 17 || *days[2].MaxC != 27 || *days[2].RainPercent != 43 {
		t.Fatalf("usual: %+v max %d rain %d", days[2], *days[2].MaxC, *days[2].RainPercent)
	}
	var raw struct {
		Stops []map[string]any `json:"stops"`
	}
	tt.alex.call("GET", "/api/v1/trips"+path+"/weather", nil, 200, &raw)
	first := raw.Stops[0]["days"].([]any)[2].(map[string]any)
	if _, there := first["code"]; !there || first["code"] != nil || raw.Stops[0]["kind"] != nil || first["kind"] != "usual" {
		t.Fatalf("json: %v", raw.Stops[0])
	}

	// The last forecast day is incomplete (the 25th): it gets the usual weather.
	// An incomplete day before the last complete one (the 23rd) is left out.
	fake.partial = map[int]bool{13: true, 15: true}
	tt.server.weather = newWeatherClient(fake.URL, fake.URL)
	plan("2030-06-23")
	days = weather().Stops[0].Days
	if len(days) != 3 || days[0].Date != "2030-06-24" || days[0].Kind != weatherForecast ||
		days[1].Date != "2030-06-25" || days[1].Kind != weatherUsual || days[1].MinC == nil || days[1].MaxC == nil ||
		days[2].Kind != weatherUsual {
		t.Fatalf("incomplete days: %+v", days)
	}
	fake.partial = nil

	// One stop fails: it is left out.
	tt.server.weather = newWeatherClient(fake.URL, fake.URL)
	fake.broken = "41.2"
	plan("2030-06-12")
	if result = weather(); len(result.Stops) != 1 || result.Stops[0].StopID != lisbon.ID {
		t.Fatalf("one failure: %+v", result)
	}
	// Only the archive fails: the forecast days stay.
	tt.server.weather = newWeatherClient(fake.URL, fake.URL)
	fake.broken = "/v1/archive"
	plan("2030-06-24")
	if result = weather(); len(result.Stops) != 1 || len(result.Stops[0].Days) != 2 {
		t.Fatalf("archive down: %+v", result)
	}
	// All fail; errors are not cached.
	tt.server.weather = newWeatherClient(fake.URL, fake.URL)
	fake.broken = "/v1/archive"
	plan("2031-01-01")
	tt.refused("GET", path+"/weather", nil, 502, "weather_unavailable")
	fake.broken = ""
	if result = weather(); len(result.Stops) != 2 || result.Stops[0].Days[0].Kind != weatherUsual {
		t.Fatalf("back: %+v", result)
	}

	// A past trip has nothing to show, and asks nothing.
	before := fake.calls()
	plan("2029-01-01")
	if result = weather(); len(result.Stops) != 0 || fake.calls() != before {
		t.Fatalf("past: %+v", result)
	}
	for _, off := range []string{"", "off"} {
		tt.server.weather = newWeatherClient(off, fake.URL)
		plan("2030-06-12")
		if result = weather(); len(result.Stops) != 0 {
			t.Fatalf("off: %+v", result)
		}
	}
	// No archive: only the forecast days.
	tt.server.weather = newWeatherClient(fake.URL, "off")
	plan("2030-06-24")
	if result = weather(); len(result.Stops) != 1 || len(result.Stops[0].Days) != 2 {
		t.Fatalf("no archive: %+v", result)
	}
}

func TestUsualDayOfFebruary29(t *testing.T) {
	// Only Feb 25 and Mar 3 of each year are rainy: the window of Feb 29 holds
	// Mar 3 in leap years (2024), and of Feb 28 (others) Feb 25 and Mar 3.
	series := &weatherSeries{}
	indexes := map[string]int{}
	for day := time.Date(2023, 12, 29, 0, 0, 0, 0, time.UTC); day.Year() < 2029; day = day.AddDate(0, 0, 1) {
		rain, high := 0.0, 10.0
		if day.Month() == time.March && day.Day() == 3 {
			rain = 5
		}
		indexes[day.Format(time.DateOnly)] = len(series.Time)
		series.Time = append(series.Time, day.Format(time.DateOnly))
		series.Sum = append(series.Sum, &rain)
		series.Max = append(series.Max, &high)
	}
	today := time.Date(2028, 1, 10, 0, 0, 0, 0, time.UTC)
	day := usualDay(time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC), today, indexes, series)
	// 2023 is not in the series; 2024 to 2027: 28 days, Mar 3 in each window.
	if day.Date != "2028-02-29" || *day.MaxC != 10 || day.MinC != nil || *day.RainPercent != 14 {
		t.Fatalf("%+v rain %d", day, *day.RainPercent)
	}
	empty := usualDay(today, today, map[string]int{}, series)
	if empty.MinC != nil || empty.MaxC != nil || empty.RainPercent != nil {
		t.Fatalf("no data: %+v", empty)
	}
}

func TestWeatherClient(t *testing.T) {
	var mu sync.Mutex
	calls, running, most := 0, 0, 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		running++
		most = max(most, running)
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		switch r.URL.Query().Get("latitude") {
		case "9.0":
			_, _ = io.WriteString(w, `{"daily":{"time":["`+strings.Repeat("a", weatherBodyLimit)+`"]}}`)
		case "8.0":
			_, _ = io.WriteString(w, `nonsense`)
		default:
			_, _ = io.WriteString(w, `{"daily":{"time":[]}}`)
		}
	}))
	defer fake.Close()
	client := newWeatherClient(fake.URL, fake.URL)
	var group sync.WaitGroup
	for i := range 20 {
		group.Go(func() {
			// 10 places, each asked twice at once.
			if _, err := client.forecast(t.Context(), float64(i%10)/10, 0); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if calls != 10 || most > weatherCalls {
		t.Fatalf("calls %d, at once %d", calls, most)
	}
	for _, lat := range []float64{8, 9} {
		if _, err := client.forecast(t.Context(), lat, 0); err == nil {
			t.Fatalf("latitude %v must fail", lat)
		}
	}
	// The cache stays bounded.
	for i := range weatherCacheMax + 10 {
		client.mu.Lock()
		client.makeRoom()
		entry := &weatherEntry{done: make(chan struct{}), expires: time.Now().Add(time.Hour)}
		close(entry.done)
		client.cache[strconv.Itoa(i)] = entry
		client.mu.Unlock()
	}
	if len(client.cache) > weatherCacheMax {
		t.Fatalf("cache: %d", len(client.cache))
	}
}
