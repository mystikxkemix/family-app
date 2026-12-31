package arr

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"

	"familyapp/internal/config"
	"familyapp/internal/store"
)

// fakeArr imitates the Radarr, Sonarr and Prowlarr endpoints we use.
type fakeArr struct {
	mu      sync.Mutex
	posted  map[string]any // last body posted to /api/v3/movie or /series
	grabbed map[string]any
	query   string
}

func (f *fakeArr) handler(t *testing.T) http.Handler {
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, value any) { _ = json.NewEncoder(w).Encode(value) }
	mux.HandleFunc("GET /api/v3/movie/lookup", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("term") {
		case "tmdb:1":
			reply(w, []map[string]any{{"title": "Arrival", "year": 2016, "tmdbId": 1, "remotePoster": "https://img/p.jpg", "extra": "kept"}})
		case "tmdb:2":
			reply(w, []map[string]any{{"id": 7, "title": "Owned", "tmdbId": 2}})
		default:
			reply(w, []map[string]any{
				{"title": "Arrival", "year": 2016, "tmdbId": 1, "imdbId": "tt1", "remotePoster": "https://img/p.jpg"},
				{"id": 3, "title": "Arrival 2", "tmdbId": 9, "images": []map[string]string{{"coverType": "poster", "remoteUrl": "http://insecure/p.jpg"}}},
			})
		}
	})
	mux.HandleFunc("GET /api/v3/series/lookup", func(w http.ResponseWriter, r *http.Request) {
		reply(w, []map[string]any{{"title": "Severance", "tvdbId": 5, "images": []map[string]string{{"coverType": "poster", "remoteUrl": "https://img/s.jpg"}},
			"seasons": []map[string]any{{"seasonNumber": 0, "monitored": false}, {"seasonNumber": 1, "monitored": true}}}})
	})
	mux.HandleFunc("GET /api/v3/qualityprofile", func(w http.ResponseWriter, r *http.Request) {
		reply(w, []map[string]any{{"id": 4}, {"id": 6}})
	})
	mux.HandleFunc("GET /api/v3/rootfolder", func(w http.ResponseWriter, r *http.Request) {
		reply(w, []map[string]any{{"path": "/movies"}})
	})
	post := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewDecoder(r.Body).Decode(&f.posted)
		w.WriteHeader(http.StatusCreated)
		reply(w, map[string]any{"id": 99})
	}
	mux.HandleFunc("POST /api/v3/movie", post)
	mux.HandleFunc("POST /api/v3/series", post)
	mux.HandleFunc("GET /api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.query = r.URL.RawQuery
		f.mu.Unlock()
		if r.URL.Query().Get("query") == "boom" {
			w.WriteHeader(http.StatusBadRequest)
			reply(w, map[string]string{"message": "indexer down"})
			return
		}
		reply(w, []map[string]any{{"guid": "g1", "indexerId": 2, "indexer": "Idx", "title": "Arrival.2016.1080p", "size": 123, "seeders": 10, "protocol": "torrent", "publishDate": "2020-01-02T03:04:05Z"}})
	})
	mux.HandleFunc("POST /api/v1/search", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewDecoder(r.Body).Decode(&f.grabbed)
		reply(w, map[string]any{})
	})
	return mux
}

func newFake(t *testing.T) (*fakeArr, *Services) {
	fake := &fakeArr{}
	server := httptest.NewServer(fake.handler(t))
	t.Cleanup(server.Close)
	cfg := config.ArrConfig{URL: server.URL + "/", APIKey: "secret"}
	return fake, New(cfg, cfg, cfg)
}

func TestSearchMapsResults(t *testing.T) {
	_, services := newFake(t)
	results, err := services.Radarr.Search(context.Background(), "arrival")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("want 2 results, got %+v", results)
	}
	first, second := results[0], results[1]
	if first.Kind != store.MediaKindMovie || first.ExternalIDs.TMDB != 1 || first.ExternalIDs.IMDB != "tt1" || first.PosterURL != "https://img/p.jpg" || first.InLibrary {
		t.Fatalf("bad first result: %+v", first)
	}
	if !second.InLibrary || second.PosterURL != "" {
		t.Fatalf("second result must be in library with no http poster: %+v", second)
	}
	shows, err := services.Sonarr.Search(context.Background(), "severance")
	if err != nil || len(shows) != 1 || shows[0].ExternalIDs.TVDB != 5 || shows[0].PosterURL != "https://img/s.jpg" {
		t.Fatalf("bad show search: %+v %v", shows, err)
	}
}

// lookupServices answers every Radarr/Sonarr lookup with the given JSON and
// keeps what is posted back.
func lookupServices(t *testing.T, lookup string, posted *map[string]any) *Services {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(posted)
		case r.URL.Path == "/api/v3/qualityprofile":
			_, _ = w.Write([]byte(`[{"id":1}]`))
		case r.URL.Path == "/api/v3/rootfolder":
			_, _ = w.Write([]byte(`[{"path":"/media"}]`))
		default:
			_, _ = w.Write([]byte(lookup))
		}
	}))
	t.Cleanup(server.Close)
	cfg := config.ArrConfig{URL: server.URL, APIKey: "secret"}
	return New(cfg, cfg, cfg)
}

// searchOne searches a lookup answer holding one title.
func searchOne(t *testing.T, kind, fields string) SearchResult {
	t.Helper()
	services := lookupServices(t, `[{"title":"Arrival","tmdbId":1,"tvdbId":5`+fields+`}]`, nil)
	results, err := services.Library(kind).Search(context.Background(), "arrival")
	if err != nil || len(results) != 1 {
		t.Fatalf("search %s: %+v %v", fields, results, err)
	}
	return results[0]
}

// bare is the result of searchOne when the lookup has no usable optional field.
func bare(kind string) SearchResult {
	return SearchResult{Kind: kind, Title: "Arrival", ExternalIDs: store.ExternalIDs{TMDB: 1, TVDB: 5}}
}

func TestSearchFillsMovieFacts(t *testing.T) {
	got := searchOne(t, store.MediaKindMovie, `,"originalTitle":"Premier Contact","runtime":116,"genres":["Drama","Science Fiction"],`+
		`"ratings":{"imdb":{"votes":800,"value":7.9},"tmdb":{"votes":20,"value":7.57},"metacritic":{"votes":5,"value":81}},`+
		`"youTubeTrailerId":"tFMo3UJ4B4g"`)
	want := bare(store.MediaKindMovie)
	want.OriginalTitle, want.RuntimeMinutes, want.Rating = "Premier Contact", 116, 7.6
	want.Genres = []string{"Drama", "Science Fiction"}
	want.TrailerURL = "https://www.youtube.com/watch?v=tFMo3UJ4B4g"
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if same := searchOne(t, store.MediaKindMovie, `,"originalTitle":"Arrival"`); same.OriginalTitle != "" {
		t.Fatalf("same original title must be omitted: %+v", same)
	}
}

func TestSearchMovieRatingSources(t *testing.T) {
	for ratings, want := range map[string]float64{
		`{"imdb":{"votes":800,"value":7.94}}`:                                 7.9,
		`{"tmdb":{"votes":0,"value":7},"imdb":{"votes":8,"value":6}}`:         6,
		`{"tmdb":{"votes":3,"value":0},"imdb":{"votes":8,"value":6}}`:         6,
		`{"tmdb":{"votes":"3","value":7},"imdb":{"votes":8,"value":6}}`:       6,
		`{"tmdb":null,"imdb":{"votes":0,"value":6}}`:                          0,
		`{"metacritic":{"votes":5,"value":81},"rottenTomatoes":{"value":94}}`: 0,
	} {
		if got := searchOne(t, store.MediaKindMovie, `,"ratings":`+ratings).Rating; got != want {
			t.Errorf("%s: rating %v, want %v", ratings, got, want)
		}
	}
}

func TestSearchRefusesOddTrailerIDs(t *testing.T) {
	for _, id := range []string{"", "a b", "abc&list=1", "../x", "https://example.com"} {
		encoded, _ := json.Marshal(id)
		if got := searchOne(t, store.MediaKindMovie, `,"youTubeTrailerId":`+string(encoded)); got.TrailerURL != "" {
			t.Errorf("%q: trailer %q", id, got.TrailerURL)
		}
	}
}

func TestSearchFillsShowFacts(t *testing.T) {
	got := searchOne(t, store.MediaKindShow, `,"runtime":50,"genres":[null,"Thriller",""],"ratings":{"votes":100,"value":8.44},`+
		`"seasons":[{"seasonNumber":0},{"seasonNumber":1},{"seasonNumber":2}],"originalTitle":"Other","youTubeTrailerId":"abc"`)
	want := bare(store.MediaKindShow)
	want.RuntimeMinutes, want.Seasons, want.Rating, want.Genres = 50, 2, 8.4, []string{"Thriller"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if unrated := searchOne(t, store.MediaKindShow, `,"ratings":{"votes":0,"value":8}`); unrated.Rating != 0 {
		t.Fatalf("no votes, no rating: %+v", unrated)
	}
}

func TestOddOptionalFieldsDoNotBreakSearchOrAdd(t *testing.T) {
	cases := map[string]string{
		"missing": ``,
		"null":    `,"originalTitle":null,"runtime":null,"genres":null,"ratings":null,"seasons":null,"youTubeTrailerId":null`,
		"wrong types": `,"originalTitle":3,"runtime":"116","genres":"Drama","ratings":[1],"seasons":"two",` +
			`"youTubeTrailerId":{"id":"x"}`,
		"wrong inner types": `,"runtime":-5,"genres":[{"name":"Drama"}],"ratings":{"votes":"many","value":"high","tmdb":7},` +
			`"seasons":[null,"one",{"seasonNumber":"1"}]`,
	}
	for name, fields := range cases {
		for _, kind := range []string{store.MediaKindMovie, store.MediaKindShow} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				if got := searchOne(t, kind, fields); !reflect.DeepEqual(got, bare(kind)) {
					t.Fatalf("got %+v", got)
				}
				var posted map[string]any
				services := lookupServices(t, `[{"title":"Arrival"`+fields+`}]`, &posted)
				already, err := services.Library(kind).Add(context.Background(), store.ExternalIDs{TMDB: 1, TVDB: 5})
				if err != nil || already {
					t.Fatalf("add: already=%v err=%v", already, err)
				}
				// The odd values are posted back untouched.
				var sent map[string]any
				if err := json.Unmarshal([]byte(`{"title":"Arrival"`+fields+`}`), &sent); err != nil {
					t.Fatal(err)
				}
				for key, value := range sent {
					// Add itself unmonitors the seasons of a show.
					if key != "seasons" && !reflect.DeepEqual(posted[key], value) {
						t.Fatalf("%s changed: %v, want %v", key, posted[key], value)
					}
				}
			})
		}
	}
}

func TestAddPostsLookupWithDestination(t *testing.T) {
	fake, services := newFake(t)
	already, err := services.Radarr.Add(context.Background(), store.ExternalIDs{TMDB: 1})
	if err != nil || already {
		t.Fatalf("add: already=%v err=%v", already, err)
	}
	body := fake.posted
	if body["qualityProfileId"] != float64(4) || body["rootFolderPath"] != "/movies" || body["extra"] != "kept" || body["monitored"] != false {
		t.Fatalf("bad posted body: %v", body)
	}
	options, _ := body["addOptions"].(map[string]any)
	if options["searchForMovie"] != false || options["monitor"] != "none" || body["minimumAvailability"] != "released" {
		t.Fatalf("movie must be added without monitoring or search: %v", body)
	}

	fake.posted = nil
	already, err = services.Radarr.Add(context.Background(), store.ExternalIDs{TMDB: 2})
	if err != nil || !already || fake.posted != nil {
		t.Fatalf("title in library must not be posted again: already=%v err=%v", already, err)
	}

	if _, err := services.Sonarr.Add(context.Background(), store.ExternalIDs{TMDB: 1}); !errors.Is(err, ErrMissingID) {
		t.Fatalf("a show needs a TVDB id, got %v", err)
	}
	if _, err := services.Sonarr.Add(context.Background(), store.ExternalIDs{TVDB: 5}); err != nil {
		t.Fatal(err)
	}
	show := fake.posted
	if show["seasonFolder"] != true || show["monitored"] != false || show["monitorNewItems"] != "none" {
		t.Fatalf("bad series body: %v", show)
	}
	options, _ = show["addOptions"].(map[string]any)
	if options["searchForMissingEpisodes"] != false || options["monitor"] != "none" {
		t.Fatalf("show must be added without monitoring or search: %v", show)
	}
	seasons, _ := show["seasons"].([]any)
	if len(seasons) != 2 {
		t.Fatalf("seasons must be kept: %v", show)
	}
	for number, entry := range seasons {
		season, _ := entry.(map[string]any)
		if season["monitored"] != false || season["seasonNumber"] != float64(number) {
			t.Fatalf("season must be unmonitored and otherwise unchanged: %v", show)
		}
	}
}

func TestProwlarrSearchAndGrab(t *testing.T) {
	fake, services := newFake(t)
	releases, err := services.Prowlarr.Search(context.Background(), "arrival", store.MediaKindMovie)
	if err != nil || len(releases) != 1 || releases[0].GUID != "g1" || *releases[0].Seeders != 10 {
		t.Fatalf("search: %+v %v", releases, err)
	}
	if fake.query != "categories=2000&limit=100&query=arrival&type=search" {
		t.Fatalf("bad query: %s", fake.query)
	}
	if err := services.Prowlarr.Grab(context.Background(), "g1", 2); err != nil {
		t.Fatal(err)
	}
	if fake.grabbed["guid"] != "g1" || fake.grabbed["indexerId"] != float64(2) {
		t.Fatalf("bad grab body: %v", fake.grabbed)
	}
	_, err = services.Prowlarr.Search(context.Background(), "boom", "")
	if !errors.Is(err, ErrUpstream) || err.Error() == "" {
		t.Fatalf("want upstream error, got %v", err)
	}
}

func TestDisabledTools(t *testing.T) {
	services := New(config.ArrConfig{}, config.ArrConfig{URL: "x"}, config.ArrConfig{APIKey: "y"})
	if services.Radarr != nil || services.Sonarr != nil || services.Prowlarr != nil {
		t.Fatal("tools without URL and key must be off")
	}
	if services.Library(store.MediaKindMovie) != nil {
		t.Fatal("Library must be nil when off")
	}
}
