package api

// GET /trips/geocode asks OpenStreetMap's Nominatim where a name is. Its usage
// policy asks for one request per second at most, a User-Agent and a cache:
// call it only for a user action.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// userAgent names this app to the other sites.
const userAgent = "family-app (self-hosted)"

const (
	geocodeInterval   = time.Second
	geocodeTimeout    = 15 * time.Second
	geocodeCacheLimit = 500
	geocodeCacheTTL   = 24 * time.Hour
)

type geocodeResult struct {
	Name  string  `json:"name"`
	Label string  `json:"label"`
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	// CountryCode is "" when Nominatim does not know it.
	CountryCode string `json:"countryCode"`
}

type geocodeCached struct {
	at      time.Time
	results []geocodeResult
}

// geocoder is the client of one Nominatim server.
type geocoder struct {
	// baseURL is "" when the search is off.
	baseURL  string
	interval time.Duration
	client   http.Client
	// turn holds one token: whoever has it may call the server. It guards last.
	turn chan struct{}
	last time.Time

	mu    sync.Mutex
	cache map[string]geocodeCached
}

// newGeocoder builds the client; "" or "off" turns the search off.
func newGeocoder(baseURL string) *geocoder {
	if baseURL == "off" {
		baseURL = ""
	}
	return &geocoder{
		baseURL:  strings.TrimRight(baseURL, "/"),
		interval: geocodeInterval,
		client:   http.Client{Timeout: 10 * time.Second},
		turn:     make(chan struct{}, 1),
		cache:    map[string]geocodeCached{},
	}
}

func (g *geocoder) cached(key string) ([]geocodeResult, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.cache[key]
	return entry.results, ok && time.Since(entry.at) < geocodeCacheTTL
}

func (g *geocoder) store(key string, results []geocodeResult) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.cache) >= geocodeCacheLimit {
		clear(g.cache)
	}
	g.cache[key] = geocodeCached{time.Now(), results}
}

// search returns at most 5 places. Requests wait for their turn.
func (g *geocoder) search(ctx context.Context, query, language string) ([]geocodeResult, error) {
	if g.baseURL == "" {
		return []geocodeResult{}, nil
	}
	key := language + "\x00" + strings.ToLower(query)
	if results, ok := g.cached(key); ok {
		return results, nil
	}
	select {
	case g.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-g.turn }()
	// Someone may have asked the same while we waited.
	if results, ok := g.cached(key); ok {
		return results, nil
	}
	select {
	case <-time.After(time.Until(g.last.Add(g.interval))):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	results, err := g.request(ctx, query, language)
	g.last = time.Now()
	if err != nil {
		return nil, err
	}
	g.store(key, results)
	return results, nil
}

func (g *geocoder) request(ctx context.Context, query, language string) ([]geocodeResult, error) {
	address := g.baseURL + "/search?" + url.Values{"q": {query}, "format": {"jsonv2"}, "limit": {"5"}, "addressdetails": {"1"}}.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept-Language", language)
	response, err := g.client.Do(request)
	if err != nil {
		// The URL in the error holds the search: keep only the cause.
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
	var places []struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Lat         string `json:"lat"`
		Lon         string `json:"lon"`
		Address     struct {
			CountryCode string `json:"country_code"`
		} `json:"address"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&places); err != nil {
		return nil, err
	}
	results := []geocodeResult{}
	for _, place := range places {
		lat, errLat := strconv.ParseFloat(place.Lat, 64)
		lon, errLon := strconv.ParseFloat(place.Lon, 64)
		if errLat != nil || errLon != nil || len(results) == 5 {
			continue
		}
		name := place.Name
		if name == "" {
			name, _, _ = strings.Cut(place.DisplayName, ",")
		}
		country, err := cleanCountryCode("country_code", place.Address.CountryCode)
		if err != nil {
			country = ""
		}
		results = append(results, geocodeResult{Name: name, Label: place.DisplayName, Lat: lat, Lon: lon, CountryCode: country})
	}
	return results, nil
}

func (s *Server) tripGeocode(w http.ResponseWriter, r *http.Request, caller principal) error {
	query, err := cleanText("q", r.URL.Query().Get("q"), true, 200)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), geocodeTimeout)
	defer cancel()
	results, err := s.geocoder.search(ctx, query, requestLanguage(r))
	if err != nil {
		s.log.Warn("geocoder failed", "error", err)
		return &apiError{Status: http.StatusBadGateway, Code: "geocoder_unavailable", Message: "the place search does not answer"}
	}
	writeJSON(w, http.StatusOK, results)
	return nil
}
