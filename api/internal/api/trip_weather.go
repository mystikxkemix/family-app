package api

// GET /trips/{tripId}/weather: the Open-Meteo forecast for the next days, and
// for later days the usual weather (mean of the last years). Only coordinates
// rounded to 0.1 degree are sent, never names.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	weatherForecast = "forecast"
	weatherUsual    = "usual"

	forecastDays = 16
	usualYears   = 5
	// usualSpread is how many days around a day count for its usual weather.
	usualSpread = 3
	// rainyMillimetres makes a past day a rainy one.
	rainyMillimetres = 1.0

	forecastTTL = time.Hour
	usualTTL    = 30 * 24 * time.Hour

	weatherCalls     = 4
	weatherTimeout   = 10 * time.Second
	weatherBodyLimit = 2 << 20
	weatherCacheMax  = 500
	// weatherWait is how long a request waits: under the server write timeout.
	// A slower answer still fills the cache.
	weatherWait = 20 * time.Second
)

type weatherDay struct {
	Date string `json:"date"`
	Kind string `json:"kind"`
	// Code is the WMO weather code, null for the usual weather.
	Code        *int `json:"code"`
	MinC        *int `json:"minC"`
	MaxC        *int `json:"maxC"`
	RainPercent *int `json:"rainPercent"`
}

type weatherStop struct {
	StopID bson.ObjectID `json:"stopId"`
	Days   []weatherDay  `json:"days"`
}

type weatherAnswer struct {
	Stops []weatherStop `json:"stops"`
}

// weatherSeries is the daily part of an Open-Meteo answer. A missing value is
// nil, never 0.
type weatherSeries struct {
	Time []string   `json:"time"`
	Code []*float64 `json:"weather_code"`
	Max  []*float64 `json:"temperature_2m_max"`
	Min  []*float64 `json:"temperature_2m_min"`
	Rain []*float64 `json:"precipitation_probability_max"`
	Sum  []*float64 `json:"precipitation_sum"`
}

// at returns the value of day i, nil when the list is shorter.
func at(values []*float64, i int) *float64 {
	if i < len(values) {
		return values[i]
	}
	return nil
}

func roundedInt(value *float64) *int {
	if value == nil {
		return nil
	}
	rounded := int(math.Round(*value))
	return &rounded
}

// weatherEntry is a cached answer, or a call that is running (done open).
type weatherEntry struct {
	done    chan struct{}
	expires time.Time
	series  *weatherSeries
	err     error
}

// weatherClient is the client of the Open-Meteo servers.
type weatherClient struct {
	// forecastURL and archiveURL are "" when off.
	forecastURL string
	archiveURL  string
	client      http.Client
	slots       chan struct{}

	mu    sync.Mutex
	cache map[string]*weatherEntry
}

func newWeatherClient(forecastURL, archiveURL string) *weatherClient {
	clean := func(address string) string {
		if address == "off" {
			return ""
		}
		return strings.TrimRight(address, "/")
	}
	return &weatherClient{
		forecastURL: clean(forecastURL),
		archiveURL:  clean(archiveURL),
		client:      http.Client{Timeout: weatherTimeout},
		slots:       make(chan struct{}, weatherCalls),
		cache:       map[string]*weatherEntry{},
	}
}

// fetch returns a cached answer, waits for the running call of the same
// address, or starts one. Errors are not cached.
func (c *weatherClient) fetch(ctx context.Context, address string, ttl time.Duration) (*weatherSeries, error) {
	c.mu.Lock()
	entry := c.cache[address]
	if entry != nil && entry.finished() && time.Now().After(entry.expires) {
		entry = nil
	}
	if entry == nil {
		c.makeRoom()
		entry = &weatherEntry{done: make(chan struct{})}
		c.cache[address] = entry
		go c.run(address, ttl, entry)
	}
	c.mu.Unlock()
	select {
	case <-entry.done:
		return entry.series, entry.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (e *weatherEntry) finished() bool {
	select {
	case <-e.done:
		return true
	default:
		return false
	}
}

// makeRoom keeps the cache bounded: the expired answers go first, then all the
// finished ones. The caller holds mu.
func (c *weatherClient) makeRoom() {
	if len(c.cache) < weatherCacheMax {
		return
	}
	now := time.Now()
	for address, entry := range c.cache {
		if entry.finished() && now.After(entry.expires) {
			delete(c.cache, address)
		}
	}
	if len(c.cache) < weatherCacheMax {
		return
	}
	for address, entry := range c.cache {
		if entry.finished() {
			delete(c.cache, address)
		}
	}
}

// run calls the server for everyone waiting on the entry. It does not depend on
// the request that started it: others may be waiting.
func (c *weatherClient) run(address string, ttl time.Duration, entry *weatherEntry) {
	c.slots <- struct{}{}
	entry.series, entry.err = c.request(address)
	<-c.slots
	entry.expires = time.Now().Add(ttl)
	c.mu.Lock()
	defer c.mu.Unlock()
	close(entry.done)
	if entry.err != nil && c.cache[address] == entry {
		delete(c.cache, address)
	}
}

// request reads one answer. Its errors never hold the address (coordinates).
func (c *weatherClient) request(address string) (*weatherSeries, error) {
	request, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("invalid weather address")
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := c.client.Do(request)
	if err != nil {
		var urlError *url.Error
		if errors.As(err, &urlError) {
			err = urlError.Err
		}
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, weatherBodyLimit+1))
	if err != nil {
		return nil, err
	}
	if len(body) > weatherBodyLimit {
		return nil, errors.New("answer too large")
	}
	var answer struct {
		Daily *weatherSeries `json:"daily"`
	}
	if err := json.Unmarshal(body, &answer); err != nil || answer.Daily == nil {
		return nil, errors.New("unreadable answer")
	}
	return answer.Daily, nil
}

// coordinate rounds to 0.1 degree: what is sent, and the cache key.
func coordinate(value float64) string {
	// Adding 0 turns -0 into 0.
	return strconv.FormatFloat(math.Round(value*10)/10+0, 'f', 1, 64)
}

func (c *weatherClient) forecast(ctx context.Context, lat, lon float64) (*weatherSeries, error) {
	query := url.Values{
		"latitude": {coordinate(lat)}, "longitude": {coordinate(lon)},
		"daily":    {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max"},
		"timezone": {"auto"}, "forecast_days": {strconv.Itoa(forecastDays)},
	}
	return c.fetch(ctx, c.forecastURL+"/v1/forecast?"+query.Encode(), forecastTTL)
}

// archive reads the last full years, plus the days before them that the first
// days of January need.
func (c *weatherClient) archive(ctx context.Context, lat, lon float64, today time.Time) (*weatherSeries, error) {
	first := time.Date(today.Year()-usualYears, 1, 1-usualSpread, 0, 0, 0, 0, time.UTC)
	last := time.Date(today.Year()-1, 12, 31, 0, 0, 0, 0, time.UTC)
	query := url.Values{
		"latitude": {coordinate(lat)}, "longitude": {coordinate(lon)},
		"start_date": {first.Format(time.DateOnly)}, "end_date": {last.Format(time.DateOnly)},
		"daily":    {"temperature_2m_max,temperature_2m_min,precipitation_sum"},
		"timezone": {"auto"},
	}
	return c.fetch(ctx, c.archiveURL+"/v1/archive?"+query.Encode(), usualTTL)
}

// forecastByDate keeps the days that have both temperatures. Open-Meteo can end
// its forecast with a day that only has a rain value: that day is then after the
// last forecast day, so it gets the usual weather.
func forecastByDate(series *weatherSeries) map[string]weatherDay {
	days := map[string]weatherDay{}
	for i, date := range series.Time {
		day := weatherDay{
			Date: date, Kind: weatherForecast,
			Code: roundedInt(at(series.Code, i)),
			MinC: roundedInt(at(series.Min, i)), MaxC: roundedInt(at(series.Max, i)),
			RainPercent: roundedInt(at(series.Rain, i)),
		}
		if day.MinC != nil && day.MaxC != nil {
			days[date] = day
		}
	}
	return days
}

// mean adds up the values that exist.
type mean struct {
	sum   float64
	count int
}

func (m *mean) add(value *float64) {
	if value != nil {
		m.sum += *value
		m.count++
	}
}

func (m mean) value() *int {
	if m.count == 0 {
		return nil
	}
	average := m.sum / float64(m.count)
	return roundedInt(&average)
}

// usualDay is the mean of the same calendar day, a few days around it, over the
// last full years. Feb 29 is taken as Feb 28 in the other years.
func usualDay(date time.Time, today time.Time, indexes map[string]int, series *weatherSeries) weatherDay {
	var low, high, rainy mean
	for year := today.Year() - usualYears; year < today.Year(); year++ {
		center := time.Date(year, date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
		if center.Month() != date.Month() {
			center = center.AddDate(0, 0, -1)
		}
		for offset := -usualSpread; offset <= usualSpread; offset++ {
			i, ok := indexes[center.AddDate(0, 0, offset).Format(time.DateOnly)]
			if !ok {
				continue
			}
			low.add(at(series.Min, i))
			high.add(at(series.Max, i))
			if millimetres := at(series.Sum, i); millimetres != nil {
				share := 0.0
				if *millimetres >= rainyMillimetres {
					share = 100
				}
				rainy.add(&share)
			}
		}
	}
	return weatherDay{Date: date.Format(time.DateOnly), Kind: weatherUsual, MinC: low.value(), MaxC: high.value(), RainPercent: rainy.value()}
}

// stopDays are the days of a stop that are not over: arrival to departure.
func stopDays(stop store.TripStop, from time.Time) []time.Time {
	arrive, errArrive := time.Parse(time.DateOnly, stop.ArriveDate)
	leave, errLeave := time.Parse(time.DateOnly, stop.LeaveDate)
	if errArrive != nil || errLeave != nil {
		return nil
	}
	days := []time.Time{}
	for day := arrive; !day.After(leave); day = day.AddDate(0, 0, 1) {
		if !day.Before(from) {
			days = append(days, day)
		}
	}
	return days
}

// weather returns the days of one place. Days obtained are returned even when
// one of the two sources failed.
func (c *weatherClient) weather(ctx context.Context, lat, lon float64, dates []time.Time, today time.Time) ([]weatherDay, error) {
	var failure error
	forecast := map[string]weatherDay{}
	// The local date of a place can be one day ahead of UTC.
	horizon := today.AddDate(0, 0, forecastDays)
	// Days up to lastForecast are forecast days; later ones are usual days.
	lastForecast := today.AddDate(0, 0, forecastDays-1).Format(time.DateOnly)
	if !dates[0].After(horizon) {
		series, err := c.forecast(ctx, lat, lon)
		if err != nil {
			failure = err
		} else {
			forecast = forecastByDate(series)
			lastForecast = ""
			for date := range forecast {
				lastForecast = max(lastForecast, date)
			}
		}
	}
	days := []weatherDay{}
	var past *weatherSeries
	var indexes map[string]int
	for _, date := range dates {
		text := date.Format(time.DateOnly)
		if day, ok := forecast[text]; ok {
			days = append(days, day)
			continue
		}
		if text <= lastForecast || c.archiveURL == "" {
			continue
		}
		if past == nil {
			series, err := c.archive(ctx, lat, lon, today)
			if err != nil {
				return days, err
			}
			past, indexes = series, make(map[string]int, len(series.Time))
			for i, day := range series.Time {
				indexes[day] = i
			}
		}
		days = append(days, usualDay(date, today, indexes, past))
	}
	return days, failure
}

func (s *Server) tripWeather(w http.ResponseWriter, r *http.Request, caller principal) error {
	trip, err := s.requireTrip(r, caller)
	if err != nil {
		return err
	}
	answer := weatherAnswer{Stops: []weatherStop{}}
	if s.weather.forecastURL == "" || trip.Status != store.TripStatusPlanned || trip.StartDate == "" {
		writeJSON(w, http.StatusOK, answer)
		return nil
	}
	stops, err := s.store.TripStops().OfTrip(r.Context(), caller.HouseholdID, trip.ID)
	if err != nil {
		return err
	}
	computeDates(trip, stops)
	// One day before today in UTC: it can still be today where the caller is.
	today := s.now().UTC().Truncate(24 * time.Hour)
	from := today.AddDate(0, 0, -1)

	ctx, cancel := context.WithTimeout(r.Context(), weatherWait)
	defer cancel()
	results := make([][]weatherDay, len(stops))
	failures := make([]error, len(stops))
	var group sync.WaitGroup
	for i, stop := range stops {
		dates := stopDays(stop, from)
		if stop.Lat == nil || stop.Lon == nil || len(dates) == 0 {
			continue
		}
		group.Go(func() {
			results[i], failures[i] = s.weather.weather(ctx, *stop.Lat, *stop.Lon, dates, today)
		})
	}
	group.Wait()
	for i, days := range results {
		if failures[i] != nil {
			s.log.Warn("weather failed", "stop", stops[i].ID.Hex(), "error", failures[i])
		}
		if len(days) > 0 {
			answer.Stops = append(answer.Stops, weatherStop{StopID: stops[i].ID, Days: days})
		}
	}
	if len(answer.Stops) == 0 && slices.ContainsFunc(failures, func(err error) bool { return err != nil }) {
		return &apiError{Status: http.StatusBadGateway, Code: "weather_unavailable", Message: "the weather service does not answer"}
	}
	writeJSON(w, http.StatusOK, answer)
	return nil
}
