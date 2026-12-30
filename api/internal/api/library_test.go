package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"familyapp/internal/arr"
	"familyapp/internal/config"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// fakeArrTool is a Radarr or Sonarr whose library and queue a test can change.
type fakeArrTool struct {
	mu       sync.Mutex
	titles   string // JSON array of GET /movie or /series
	queue    string // JSON array of queue records
	fail     bool
	queueHit int
	commands []map[string]any
}

func (f *fakeArrTool) set(change func(*fakeArrTool)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func newFakeArrTool(t *testing.T, resource, titles, queue string) (*fakeArrTool, config.ArrConfig) {
	t.Helper()
	fake := &fakeArrTool{titles: titles, queue: queue}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if r.Header.Get("X-Api-Key") != "arr-key" || fake.fail {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"broken"}`))
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/"+resource:
			_, _ = w.Write([]byte(fake.titles))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/queue":
			fake.queueHit++
			_, _ = w.Write([]byte(`{"records":` + fake.queue + `}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/history":
			_, _ = w.Write([]byte(`{"records":[]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v3/history/since":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v3/command":
			var command map[string]any
			_ = json.NewDecoder(r.Body).Decode(&command)
			fake.commands = append(fake.commands, command)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":1}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return fake, config.ArrConfig{URL: server.URL, APIKey: "arr-key"}
}

const (
	radarrMovies = `[
		{"id":1,"title":"Arrival","year":2016,"tmdbId":329865,"hasFile":true,"monitored":true},
		{"id":2,"title":"Tenet","year":2020,"tmdbId":577922,"hasFile":false,"monitored":true},
		{"id":3,"title":"Oldboy","year":2003,"tmdbId":670,"hasFile":false,"monitored":false,"remotePoster":"https://image.example.com/o.jpg"},
		{"id":4,"title":"Stuck","year":2024,"tmdbId":4000,"hasFile":false,"monitored":true},
		{"id":5,"title":"Wanted","year":2025,"tmdbId":5000,"hasFile":false,"monitored":true}]`
	radarrQueue = `[
		{"movieId":2,"size":1000,"sizeleft":400,"timeleft":"00:05:00","status":"downloading","trackedDownloadStatus":"ok","quality":{"quality":{"name":"WEBDL-1080p"}}},
		{"movieId":4,"size":500,"sizeleft":500,"status":"downloading","trackedDownloadStatus":"warning","statusMessages":[{"title":"x","messages":["No files found are eligible for import"]}]}]`
	sonarrSeries = `[
		{"id":10,"title":"Severance","year":2022,"tvdbId":371980,"monitored":true,"statistics":{"episodeFileCount":5,"episodeCount":9}},
		{"id":11,"title":"Pending Show","year":2025,"tvdbId":999,"monitored":true,"statistics":{"episodeFileCount":0,"episodeCount":8}}]`
	sonarrQueue = `[
		{"seriesId":11,"size":100,"sizeleft":50,"timeleft":"00:01:00","status":"downloading","trackedDownloadStatus":"ok"},
		{"seriesId":11,"size":100,"sizeleft":100,"timeleft":"00:03:00","status":"queued","trackedDownloadStatus":"ok"}]`
)

func TestLibrarySync(t *testing.T) {
	fakeJellyfin, jellyfinServer := newFakeJellyfin(t)
	radarr, radarrConfig := newFakeArrTool(t, "movie", radarrMovies, radarrQueue)
	sonarr, sonarrConfig := newFakeArrTool(t, "series", sonarrSeries, sonarrQueue)
	settings := config.Settings{
		Jellyfin: config.JellyfinConfig{URL: jellyfinServer.URL, APIKey: "jf-key"},
		Radarr:   radarrConfig,
		Sonarr:   sonarrConfig,
	}
	server, httpServer := newTestServerWith(t, Options{SessionTTL: time.Hour, Admin: testAdmin, Settings: settings})
	alex := signUp(t, server, httpServer.URL)
	ctx := context.Background()

	var arrival, tenet, severance, nowhere store.Media
	alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": "movie", "title": "Arrival", "externalIds": map[string]int{"tmdb": 329865}}, 201, &arrival)
	alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": "movie", "title": "Tenet", "externalIds": map[string]int{"tmdb": 577922}}, 201, &tenet)
	alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": "show", "title": "Severance", "externalIds": map[string]int{"tvdb": 371980}}, 201, &severance)
	alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": "movie", "title": "Nowhere"}, 201, &nowhere)
	alex.call("PUT", "/api/v1/admin/jellyfin/household", map[string]string{"jellyfinUserId": "u1"}, 200, nil)
	// Tenet was sent to Radarr from the app.
	householdID := mediaByID(t, server, tenet.ID).HouseholdID
	if _, err := server.store.UpdateMedia(ctx, householdID, tenet.ID, bson.M{"$set": bson.M{"downloadRequestedAt": store.Now()}}); err != nil {
		t.Fatal(err)
	}

	var state adminLibraryState
	alex.call("POST", "/api/v1/admin/library/sync", nil, 200, &state)
	last := state.LastSync
	if last == nil || !last.OK || last.Radarr == nil || last.Radarr.Titles != 5 || last.Radarr.Downloads != 2 ||
		last.Sonarr == nil || last.Sonarr.Titles != 2 || last.Sonarr.Downloads != 2 || last.Jellyfin == nil || !last.Jellyfin.OK {
		t.Fatalf("first sync: %+v", last)
	}
	// Oldboy, Stuck, Wanted and Pending Show were not in the watchlist.
	if last.Imported != 4 || last.Downloading != 2 || len(state.Tools) != 2 || state.Tools[0].TitlesAt == nil {
		t.Fatalf("first sync counts: %+v tools %+v", last, state.Tools)
	}

	titles := watchlistByTitle(t, alex)
	expect := map[string]string{
		"Arrival":      store.LibraryInJellyfin,
		"Tenet":        store.LibraryDownloading,
		"Oldboy":       store.LibraryNotMonitored,
		"Stuck":        store.LibraryDownloadIssue,
		"Wanted":       store.LibraryWanted,
		"Pending Show": store.LibraryDownloading,
		"Severance":    store.LibraryInJellyfin,
		"Nowhere":      store.LibraryNone,
		"Heat":         store.LibraryInJellyfin, // imported from Jellyfin, not in Radarr
	}
	for title, want := range expect {
		media, found := titles[title]
		if !found || media.Library == nil || media.Library.State != want {
			t.Errorf("%s: want %s, got %+v", title, want, media.Library)
		}
	}
	if library := titles["Arrival"].Library; library.Tool != "radarr" || !library.Monitored {
		t.Errorf("Arrival: %+v", library)
	}
	if download := titles["Tenet"].Library.Download; download == nil || download.Progress != 0.6 || download.TimeLeft != 300 || download.Quality != "WEBDL-1080p" || download.Items != 1 {
		t.Errorf("Tenet download: %+v", download)
	}
	if download := titles["Pending Show"].Library.Download; download == nil || download.Progress != 0.25 || download.TimeLeft != 180 || download.Items != 2 {
		t.Errorf("Pending Show download: %+v", download)
	}
	if download := titles["Stuck"].Library.Download; download == nil || download.Message != "No files found are eligible for import" {
		t.Errorf("Stuck download: %+v", download)
	}
	if episodes := titles["Severance"].Library.Episodes; episodes == nil || episodes.Downloaded != 5 || episodes.Total != 9 || titles["Severance"].Library.Tool != "sonarr" {
		t.Errorf("Severance: %+v", titles["Severance"].Library)
	}
	if oldboy := titles["Oldboy"]; oldboy.Source != store.SourceRadarr || oldboy.Status != store.MediaStatusToWatch || oldboy.PosterURL == "" {
		t.Errorf("Oldboy import: %+v", oldboy)
	}
	if titles["Pending Show"].Source != store.SourceSonarr {
		t.Errorf("Pending Show source: %q", titles["Pending Show"].Source)
	}

	// Tenet's download ends: the live refresh sees the file at once.
	radarr.set(func(f *fakeArrTool) {
		f.queue = `[{"movieId":4,"size":500,"sizeleft":500,"status":"downloading","trackedDownloadStatus":"warning",
			"statusMessages":[{"title":"x","messages":["No files found are eligible for import"]}]}]`
		f.titles = `[
			{"id":1,"title":"Arrival","year":2016,"tmdbId":329865,"hasFile":true,"monitored":true},
			{"id":2,"title":"Tenet","year":2020,"tmdbId":577922,"hasFile":true,"monitored":true},
			{"id":3,"title":"Oldboy","year":2003,"tmdbId":670,"hasFile":false,"monitored":false},
			{"id":4,"title":"Stuck","year":2024,"tmdbId":4000,"hasFile":false,"monitored":true},
			{"id":5,"title":"Wanted","year":2025,"tmdbId":5000,"hasFile":false,"monitored":true}]`
	})
	var refreshed store.Media
	alex.call("POST", "/api/v1/watchlist/"+tenet.ID.Hex()+"/library/refresh", nil, 200, &refreshed)
	if refreshed.Library == nil || refreshed.Library.State != store.LibraryDownloaded || refreshed.Library.Download != nil {
		t.Fatalf("after the download: %+v", refreshed.Library)
	}
	// A second refresh right away does not call Radarr again.
	hits := radarr.queueHit
	alex.call("POST", "/api/v1/watchlist/"+tenet.ID.Hex()+"/library/refresh", nil, 200, &refreshed)
	if radarr.queueHit != hits || refreshed.Library.State != store.LibraryDownloaded {
		t.Fatalf("rate limited refresh: hits %d → %d, %+v", hits, radarr.queueHit, refreshed.Library)
	}

	// Jellyfin sees Tenet: the household gets the "ready" push, once.
	fakeJellyfin.set("m9", `{"Id":"m9","Name":"Tenet","Type":"Movie","ProductionYear":2020,"ProviderIds":{"Tmdb":"577922"},"UserData":{"Played":false}}`)
	alex.call("POST", "/api/v1/admin/library/sync", nil, 200, &state)
	stored := mediaByID(t, server, tenet.ID)
	if stored.Library == nil || stored.Library.State != store.LibraryInJellyfin || stored.Library.ReadyNotifiedAt == nil {
		t.Fatalf("Tenet in Jellyfin: %+v", stored.Library)
	}
	notifiedAt := *stored.Library.ReadyNotifiedAt
	alex.call("POST", "/api/v1/admin/library/sync", nil, 200, &state)
	if again := mediaByID(t, server, tenet.ID); !again.Library.ReadyNotifiedAt.Equal(notifiedAt) {
		t.Fatal("the ready push must be sent once")
	}
	// Titles that were never downloaded from the app get no push.
	if mediaByID(t, server, arrival.ID).Library.ReadyNotifiedAt != nil {
		t.Fatal("Arrival was not requested from the app")
	}

	// Search again: only for titles that are in Radarr/Sonarr.
	wanted := watchlistByTitle(t, alex)["Wanted"]
	alex.call("POST", "/api/v1/watchlist/"+wanted.ID.Hex()+"/search", nil, 202, nil)
	if len(radarr.commands) != 1 || radarr.commands[0]["name"] != "MoviesSearch" || radarr.commands[0]["movieIds"].([]any)[0] != float64(5) {
		t.Fatalf("search command: %+v", radarr.commands)
	}
	alex.call("POST", "/api/v1/watchlist/"+nowhere.ID.Hex()+"/search", nil, 409, nil)
	alex.call("POST", "/api/v1/watchlist/"+severance.ID.Hex()+"/search", nil, 202, nil)
	if len(sonarr.commands) != 1 || sonarr.commands[0]["name"] != "SeriesSearch" || sonarr.commands[0]["seriesId"] != float64(10) {
		t.Fatalf("show search command: %+v", sonarr.commands)
	}

	// A deleted import is not imported again.
	alex.call("DELETE", "/api/v1/watchlist/"+watchlistByTitle(t, alex)["Oldboy"].ID.Hex(), nil, 204, nil)
	alex.call("POST", "/api/v1/admin/library/sync", nil, 200, &state)
	if _, back := watchlistByTitle(t, alex)["Oldboy"]; back || state.LastSync.Imported != 0 {
		t.Fatalf("Oldboy came back (imported %d)", state.LastSync.Imported)
	}

	// Radarr fails: the sync says so and the movies keep their last state.
	radarr.set(func(f *fakeArrTool) { f.fail = true })
	alex.call("POST", "/api/v1/admin/library/sync", nil, 200, &state)
	if state.LastSync.OK || state.LastSync.Radarr.OK || state.LastSync.Radarr.Message == "" || state.Tools[0].Error == "" {
		t.Fatalf("Radarr failure: %+v %+v", state.LastSync, state.Tools)
	}
	if stuck := watchlistByTitle(t, alex)["Stuck"]; stuck.Library.State != store.LibraryDownloadIssue {
		t.Fatalf("Stuck lost its state: %+v", stuck.Library)
	}
	alex.call("GET", "/api/v1/admin/library", nil, 200, &state)

	stranger := strangerClient(t, server, httpServer.URL)
	stranger.call("GET", "/api/v1/admin/library", nil, 403, nil)
	stranger.call("POST", "/api/v1/admin/library/sync", nil, 403, nil)
	stranger.call("POST", "/api/v1/watchlist/"+tenet.ID.Hex()+"/library/refresh", nil, 404, nil)
}

func TestLibrarySearchWithoutTools(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	var movie store.Media
	alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": "movie", "title": "Arrival"}, 201, &movie)
	alex.call("POST", "/api/v1/watchlist/"+movie.ID.Hex()+"/search", nil, 503, nil)
	// Without Radarr, refresh returns the title as it is.
	alex.call("POST", "/api/v1/watchlist/"+movie.ID.Hex()+"/library/refresh", nil, 200, nil)
	var state adminLibraryState
	alex.call("POST", "/api/v1/admin/library/sync", nil, 200, &state)
	if state.LastSync == nil || !state.LastSync.OK || state.LastSync.Radarr != nil || len(state.Tools) != 2 || state.Tools[0].Configured {
		t.Fatalf("sync without tools: %+v", state)
	}
}

func TestLibraryStateRules(t *testing.T) {
	now := store.Now()
	movie := store.Media{Kind: store.MediaKindMovie}
	show := store.Media{Kind: store.MediaKindShow}
	wanted := &arr.LibraryTitle{ID: 1, Kind: store.MediaKindMovie, Monitored: true}
	partial := &arr.LibraryTitle{ID: 2, Kind: store.MediaKindShow, Monitored: true, EpisodeFiles: 3, Episodes: 8}
	complete := &arr.LibraryTitle{ID: 3, Kind: store.MediaKindShow, EpisodeFiles: 8, Episodes: 8}
	failed := []arr.QueueItem{{Size: 10, SizeLeft: 20, Status: "failed"}}
	cases := []struct {
		name  string
		title store.Media
		match *arr.LibraryTitle
		queue []arr.QueueItem
		want  string
	}{
		{"wanted movie", movie, wanted, nil, store.LibraryWanted},
		{"partial show is still wanted", show, partial, nil, store.LibraryWanted},
		{"complete show", show, complete, nil, store.LibraryDownloaded},
		{"failed download", movie, wanted, failed, store.LibraryDownloadIssue},
		{"Jellyfin wins", store.Media{Kind: store.MediaKindMovie, Jellyfin: &store.MediaJellyfin{Available: true}}, wanted, failed, store.LibraryInJellyfin},
		{"gone from Jellyfin", store.Media{Kind: store.MediaKindMovie, Jellyfin: &store.MediaJellyfin{Available: false}}, nil, nil, store.LibraryNone},
	}
	for _, c := range cases {
		if got := libraryState(c.title, toolFor(c.title.Kind), c.match, c.queue, now); got.State != c.want {
			t.Errorf("%s: %s, want %s", c.name, got.State, c.want)
		}
	}
	// More left than the size (a bad report) never gives a negative progress.
	if download := downloadOf(failed); download.Progress != 0 {
		t.Errorf("progress: %v", download.Progress)
	}
	if arrKey(store.MediaKindShow, store.ExternalIDs{TMDB: 5}) != "" || arrKey(store.MediaKindMovie, store.ExternalIDs{TMDB: 5}) != "movie:tmdb:5" {
		t.Error("arrKey")
	}
}

// mediaByID reads a title from the store, with its hidden fields.
func mediaByID(t *testing.T, server *Server, id bson.ObjectID) store.Media {
	t.Helper()
	all, err := server.store.LibraryMedia(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, media := range all {
		if media.ID == id {
			return media
		}
	}
	t.Fatalf("media %s not found", id.Hex())
	return store.Media{}
}
