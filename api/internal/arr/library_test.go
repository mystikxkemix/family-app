package arr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"familyapp/internal/config"
	"familyapp/internal/store"
)

func TestParseTimeLeft(t *testing.T) {
	want := map[string]time.Duration{
		"":            0,
		"00:12:30":    12*time.Minute + 30*time.Second,
		"01:00:00":    time.Hour,
		"2.03:04:05":  51*time.Hour + 4*time.Minute + 5*time.Second,
		"00:00:01.5":  1500 * time.Millisecond,
		"bad":         0,
		"1:2":         0,
		"x.00:00:01":  0,
		"00:-1:00":    0,
		"00:00:00.25": 250 * time.Millisecond,
	}
	for value, duration := range want {
		if got := parseTimeLeft(value); got != duration {
			t.Errorf("parseTimeLeft(%q) = %v, want %v", value, got, duration)
		}
	}
}

func TestLibraryTitlesQueueAndSearch(t *testing.T) {
	var command map[string]any
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, body string) { _, _ = w.Write([]byte(body)) }
	mux.HandleFunc("GET /api/v3/movie", func(w http.ResponseWriter, r *http.Request) {
		reply(w, `[{"id":7,"title":"Arrival","year":2016,"tmdbId":329865,"imdbId":"tt2543164","hasFile":true,"monitored":true,
			"images":[{"coverType":"poster","remoteUrl":"https://image.example.com/p.jpg"}],"added":"2025-01-02T03:04:05Z"}]`)
	})
	mux.HandleFunc("GET /api/v3/series", func(w http.ResponseWriter, r *http.Request) {
		reply(w, `[{"id":3,"title":"Severance","year":2022,"tvdbId":371980,"monitored":false,"remotePoster":"http://not-https/p.jpg",
			"statistics":{"episodeFileCount":5,"episodeCount":9}}]`)
	})
	mux.HandleFunc("GET /api/v3/queue", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("pageSize") != "500" {
			t.Errorf("queue page size: %s", r.URL.RawQuery)
		}
		long := strings.Repeat("é", 150)
		reply(w, `{"records":[
			{"movieId":7,"seriesId":3,"size":1000,"sizeleft":250,"timeleft":"00:10:00","status":"Downloading","trackedDownloadStatus":"Ok",
			 "trackedDownloadState":"downloading","quality":{"quality":{"name":"Bluray-1080p"}}},
			{"movieId":0,"seriesId":0,"size":1,"sizeleft":1,"status":"downloading"},
			{"movieId":7,"seriesId":3,"size":10,"sizeleft":10,"status":"warning","trackedDownloadStatus":"warning",
			 "statusMessages":[{"title":"file.mkv","messages":["`+long+`"]}]}]}`)
	})
	mux.HandleFunc("POST /api/v3/command", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&command)
		w.WriteHeader(http.StatusCreated)
		reply(w, `{"id":1}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	cfg := config.ArrConfig{URL: server.URL, APIKey: "key"}
	services := New(cfg, cfg, config.ArrConfig{})
	ctx := context.Background()

	movies, err := services.Radarr.Titles(ctx)
	if err != nil || len(movies) != 1 {
		t.Fatalf("movies: %v %+v", err, movies)
	}
	movie := movies[0]
	if movie.ID != 7 || movie.Kind != store.MediaKindMovie || !movie.HasFile || !movie.Monitored || movie.ExternalIDs.TMDB != 329865 ||
		movie.ExternalIDs.IMDB != "tt2543164" || movie.PosterURL != "https://image.example.com/p.jpg" || movie.AddedAt.Year() != 2025 {
		t.Fatalf("movie: %+v", movie)
	}
	shows, err := services.Sonarr.Titles(ctx)
	if err != nil || len(shows) != 1 {
		t.Fatalf("shows: %v %+v", err, shows)
	}
	if show := shows[0]; show.EpisodeFiles != 5 || show.Episodes != 9 || show.Monitored || show.PosterURL != "" || show.ExternalIDs.TVDB != 371980 {
		t.Fatalf("show: %+v", show)
	}

	queue, err := services.Radarr.Queue(ctx)
	if err != nil || len(queue) != 2 {
		t.Fatalf("queue (the unlinked download is skipped): %v %+v", err, queue)
	}
	first := queue[0]
	if first.TitleID != 7 || first.Size != 1000 || first.SizeLeft != 250 || first.TimeLeft != 10*time.Minute ||
		first.Status != "downloading" || first.TrackedStatus != "ok" || first.Quality != "Bluray-1080p" || first.Message != "" {
		t.Fatalf("first download: %+v", first)
	}
	if second := queue[1]; second.TrackedStatus != "warning" || len(second.Message) > maxMessage || !strings.HasPrefix(second.Message, "éé") {
		t.Fatalf("second download message: %+v", second)
	}
	// Sonarr links the queue by series id.
	if showQueue, err := services.Sonarr.Queue(ctx); err != nil || showQueue[0].TitleID != 3 {
		t.Fatalf("show queue: %v %+v", err, showQueue)
	}

	if err := services.Radarr.SearchAgain(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if command["name"] != "MoviesSearch" || command["movieIds"].([]any)[0] != float64(7) {
		t.Fatalf("movie command: %v", command)
	}
	if err := services.Sonarr.SearchAgain(ctx, 3); err != nil {
		t.Fatal(err)
	}
	if command["name"] != "SeriesSearch" || command["seriesId"] != float64(3) {
		t.Fatalf("show command: %v", command)
	}
	if services.Radarr.Name() != "Radarr" || services.Sonarr.Name() != "Sonarr" {
		t.Fatal("names")
	}
}
