package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestGeocoder(t *testing.T) {
	var mu sync.Mutex
	var times []time.Time
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		times = append(times, time.Now())
		mu.Unlock()
		if r.URL.Path != "/search" || r.Header.Get("User-Agent") != userAgent || r.URL.Query().Get("limit") != "5" || r.URL.Query().Get("addressdetails") != "1" {
			t.Errorf("request: %s %v", r.URL, r.Header)
		}
		if r.URL.Query().Get("q") == "broken" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, `[{"name":"","display_name":"Porto, Portugal %s","lat":"41.15","lon":"-8.61","address":{"country_code":"pt"}},{"lat":"x","lon":"1"}]`,
			r.Header.Get("Accept-Language"))
	}))
	defer fake.Close()

	server := newGeocoder(fake.URL + "/")
	server.interval = 50 * time.Millisecond
	results, err := server.search(t.Context(), "Porto", "fr-FR")
	if err != nil || len(results) != 1 || results[0].Name != "Porto" || results[0].Lat != 41.15 || results[0].Label != "Porto, Portugal fr-FR" || results[0].CountryCode != "PT" {
		t.Fatalf("%v %+v", err, results)
	}
	// Cached, whatever the case; another language asks again.
	if _, err := server.search(t.Context(), "porto", "fr-FR"); err != nil || len(times) != 1 {
		t.Fatalf("cache: %v %d", err, len(times))
	}
	var group sync.WaitGroup
	for _, query := range []string{"a", "b", "c"} {
		group.Go(func() {
			if _, err := server.search(t.Context(), query, "en-US"); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	for i := 1; i < len(times); i++ {
		if gap := times[i].Sub(times[i-1]); gap < server.interval {
			t.Fatalf("requests too close: %v", gap)
		}
	}
	if _, err := server.search(t.Context(), "broken", "en-US"); err == nil {
		t.Fatal("an error of the server is an error")
	}
	// A request that cannot wait for its turn gives up.
	server.interval = time.Hour
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := server.search(ctx, "later", "en-US"); err == nil {
		t.Fatal("the wait must end with the context")
	}
	for _, off := range []string{"", "off"} {
		if results, err := newGeocoder(off).search(t.Context(), "Porto", "en-US"); err != nil || results == nil || len(results) != 0 {
			t.Fatalf("off: %v %v", err, results)
		}
	}
}

func TestTripGeocodeRoute(t *testing.T) {
	tt := newTripTest(t)
	var results []geocodeResult
	tt.alex.call("GET", "/api/v1/trips/geocode?q=Porto", nil, 200, &results)
	if len(results) != 0 {
		t.Fatalf("off by default in tests: %v", results)
	}
	tt.refused("GET", "/geocode", nil, 400, "bad_request")
	fake := httptest.NewServer(http.NotFoundHandler())
	defer fake.Close()
	tt.server.geocoder = newGeocoder(fake.URL)
	tt.refused("GET", "/geocode?q=Porto&lang=fr", nil, 502, "geocoder_unavailable")
}
