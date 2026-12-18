package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"familyapp/internal/config"
	"familyapp/internal/jellyfin"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// historyItem is a movie, show or episode of the fake Jellyfin.
type historyItem struct {
	ID        string            `json:"Id"`
	Name      string            `json:"Name"`
	Type      string            `json:"Type"`
	Year      int               `json:"ProductionYear,omitempty"`
	Providers map[string]string `json:"ProviderIds"`
	Genres    []string          `json:"Genres"`
	SeriesID  string            `json:"SeriesId,omitempty"`
}

// historyData is what one user did with one item.
type historyData struct {
	Played    bool
	PlayCount int
	Last      *time.Time
	// Saved is when Jellyfin saved this user data (MinDateLastSavedForUser).
	Saved time.Time
}

// fakeHistoryJellyfin is a Jellyfin with two users who watch different things.
type fakeHistoryJellyfin struct {
	mu    sync.Mutex
	items []historyItem
	data  map[string]map[string]historyData // user → item → data
	// since lists the MinDateLastSavedForUser values asked, per user.
	since map[string][]string
}

func (f *fakeHistoryJellyfin) play(user, item string, count int, last time.Time, saved time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data[user][item] = historyData{Played: true, PlayCount: count, Last: &last, Saved: saved}
}

func (f *fakeHistoryJellyfin) unplay(user, item string, saved time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data[user][item] = historyData{Saved: saved}
}

// userData is the JSON UserData of an item for a user. A show is played when
// all its episodes are.
func (f *fakeHistoryJellyfin) userData(user string, item historyItem) (map[string]any, historyData) {
	data := f.data[user][item.ID]
	if item.Type == "Series" {
		all, any := true, false
		for _, episode := range f.items {
			if episode.SeriesID == item.ID {
				played := f.data[user][episode.ID].Played
				all = all && played
				any = any || played
			}
		}
		data.Played = all && any
	}
	answer := map[string]any{"Played": data.Played, "PlayCount": data.PlayCount}
	if data.Last != nil {
		answer["LastPlayedDate"] = data.Last.Format(time.RFC3339)
	}
	return answer, data
}

func date(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return parsed
}

func newFakeHistoryJellyfin(t *testing.T) (*fakeHistoryJellyfin, *httptest.Server) {
	t.Helper()
	old := date("2026-01-01T00:00:00Z")
	fake := &fakeHistoryJellyfin{
		items: []historyItem{
			{ID: "m1", Name: "Arrival", Type: "Movie", Year: 2016, Providers: map[string]string{"Tmdb": "329865", "Imdb": "tt2543164"}, Genres: []string{"Science Fiction", "Drama"}},
			{ID: "m2", Name: "Heat", Type: "Movie", Year: 1995, Providers: map[string]string{"Tmdb": "949", "Imdb": "tt0113277"}, Genres: []string{"Crime", "Drama"}},
			{ID: "m3", Name: "Dune", Type: "Movie", Year: 2021, Providers: map[string]string{"Tmdb": "438631"}, Genres: []string{"Science Fiction", "Adventure"}},
			{ID: "m4", Name: "Paddington", Type: "Movie", Year: 2014, Providers: map[string]string{"Tmdb": "116149"}, Genres: []string{"Family", "Comedy"}},
			{ID: "m5", Name: "Interstellar", Type: "Movie", Year: 2014, Providers: map[string]string{"Tmdb": "157336"}, Genres: []string{"Science Fiction"}},
			{ID: "m6", Name: "Gravity", Type: "Movie", Year: 2013, Providers: map[string]string{"Tmdb": "49047"}, Genres: []string{"Science Fiction"}},
			// A home video: no ids. In the history, never matched.
			{ID: "h1", Name: "Holidays 2025", Type: "Movie", Providers: map[string]string{}, Genres: []string{}},
			{ID: "s1", Name: "Severance", Type: "Series", Year: 2022, Providers: map[string]string{"Tmdb": "95396", "Tvdb": "371980"}, Genres: []string{"Drama", "Science Fiction"}},
			{ID: "e1", Name: "Good News About Hell", Type: "Episode", SeriesID: "s1", Providers: map[string]string{}},
			{ID: "e2", Name: "Half Loop", Type: "Episode", SeriesID: "s1", Providers: map[string]string{}},
			{ID: "e3", Name: "In Perpetuity", Type: "Episode", SeriesID: "s1", Providers: map[string]string{}},
		},
		data:  map[string]map[string]historyData{"ua": {}, "us": {}, "ux": {}},
		since: map[string][]string{},
	}
	// Alex: Arrival twice, two Severance episodes, a home video.
	fake.play("ua", "m1", 2, date("2026-11-12T21:00:00Z"), old)
	fake.play("ua", "e1", 1, date("2026-11-03T20:00:00Z"), old)
	fake.play("ua", "e2", 1, date("2026-11-17T20:00:00Z"), old)
	fake.play("ua", "h1", 1, date("2026-10-01T10:00:00Z"), old)
	// Sam: Arrival the same evening, Heat in October.
	fake.play("us", "m1", 1, date("2026-11-12T22:30:00Z"), old)
	fake.play("us", "m2", 1, date("2026-10-05T20:00:00Z"), old)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != `MediaBrowser Token="jf-key"` {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			t.Errorf("the sync must only read Jellyfin: %s %s", r.Method, r.URL.Path)
		}
		fake.mu.Lock()
		defer fake.mu.Unlock()
		query := r.URL.Query()
		switch r.URL.Path {
		case "/Users":
			_, _ = w.Write([]byte(`[{"Id":"ua","Name":"alex"},{"Id":"us","Name":"sam"},{"Id":"ux","Name":"guest"}]`))
		case "/Items":
			user := query.Get("userId")
			if _, ok := fake.data[user]; !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var since *time.Time
			if value := query.Get("MinDateLastSavedForUser"); value != "" {
				parsed := date(value)
				since = &parsed
				fake.since[user] = append(fake.since[user], value)
			}
			var types, ids []string
			if value := query.Get("IncludeItemTypes"); value != "" {
				types = strings.Split(value, ",")
			}
			if value := query.Get("Ids"); value != "" {
				ids = strings.Split(value, ",")
			}
			list := []map[string]any{}
			for _, item := range fake.items {
				userData, data := fake.userData(user, item)
				switch {
				case types != nil && !slices.Contains(types, item.Type):
					continue
				case ids != nil && !slices.Contains(ids, item.ID):
					continue
				case query.Get("ParentId") != "" && item.SeriesID != query.Get("ParentId"):
					continue
				case query.Get("Filters") == "IsPlayed" && !data.Played:
					continue
				case since != nil && data.Saved.Before(*since):
					continue
				}
				entry := map[string]any{}
				raw, _ := json.Marshal(item)
				_ = json.Unmarshal(raw, &entry)
				entry["UserData"] = userData
				list = append(list, entry)
			}
			total := len(list)
			start, _ := strconv.Atoi(query.Get("StartIndex"))
			limit, _ := strconv.Atoi(query.Get("Limit"))
			list = list[min(start, total):min(start+limit, total)]
			data, _ := json.Marshal(map[string]any{"Items": list, "TotalRecordCount": total})
			_, _ = w.Write(data)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return fake, server
}

// fakeRecommendations is a TMDB that only knows recommendations.
func fakeRecommendations(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "tmdb-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/movie/329865/recommendations":
			_, _ = w.Write([]byte(`{"results":[
				{"id":27205,"title":"Inception","release_date":"2010-07-15","poster_path":"/i.jpg","vote_average":8.4,"vote_count":30000},
				{"id":157336,"title":"Interstellar","release_date":"2014-11-05","vote_average":8.4,"vote_count":30000},
				{"id":1,"title":"Badly rated","release_date":"2010-01-01","vote_average":4.1,"vote_count":3000}]}`))
		case "/movie/949/recommendations":
			_, _ = w.Write([]byte(`{"results":[{"id":680,"title":"Pulp Fiction","release_date":"1994-09-10","vote_average":8.5,"vote_count":25000}]}`))
		case "/tv/95396/recommendations":
			_, _ = w.Write([]byte(`{"results":[]}`))
		case "/movie/438631", "/movie/49047":
			_, _ = w.Write([]byte(`{"id":1,"title":"Library title","poster_path":"/lib.jpg"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status_message":"not found"}`))
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestJellyfinHistory(t *testing.T) {
	jellyfin.PageSize = 2 // read in several pages
	t.Cleanup(func() { jellyfin.PageSize = 500 })
	fake, jellyfinServer := newFakeHistoryJellyfin(t)
	tmdbServer := fakeRecommendations(t)
	settings := config.Settings{
		Jellyfin: config.JellyfinConfig{URL: jellyfinServer.URL, APIKey: "jf-key", PublicURL: "https://jellyfin.example"},
		TMDB:     config.TMDBConfig{APIKey: "tmdb-key"},
	}
	server, httpServer := newTestServerWith(t, Options{
		SessionTTL: time.Hour, Admin: testAdmin, Settings: settings,
		SettingsFile: filepath.Join(t.TempDir(), "settings.json"), TMDBBaseURL: tmdbServer.URL,
	})
	alex := signUp(t, server, httpServer.URL)
	var invite inviteResponse
	alex.call("POST", "/api/v1/household/invites", nil, 201, &invite)
	var samAuth authResponse
	(&client{t: t, base: httpServer.URL}).call("POST", "/api/v1/auth/register", map[string]string{"username": "sam", "password": "password-2", "displayName": "Sam", "inviteCode": invite.Code}, 201, &samAuth)
	sam := &client{t: t, base: httpServer.URL, token: samAuth.Token}
	var me meResponse
	alex.call("GET", "/api/v1/me", nil, 200, &me)
	alexID, samID := me.User.ID.Hex(), samAuth.User.ID.Hex()
	if me.Integrations.JellyfinURL != "https://jellyfin.example" {
		t.Fatalf("jellyfinUrl: %q", me.Integrations.JellyfinURL)
	}

	// The watchlist: Arrival (both want it), Heat (Sam, IMDb id only),
	// Severance (Alex), Interstellar (nobody played it).
	var arrival, heat, severance, interstellar store.Media
	alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": "movie", "title": "Arrival", "externalIds": map[string]int{"tmdb": 329865}}, 201, &arrival)
	sam.call("PATCH", "/api/v1/watchlist/"+arrival.ID.Hex(), map[string]bool{"interested": true}, 200, nil)
	sam.call("POST", "/api/v1/watchlist", map[string]any{"kind": "movie", "title": "Heat", "externalIds": map[string]string{"imdb": "tt0113277"}}, 201, &heat)
	alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": "show", "title": "Severance", "externalIds": map[string]int{"tvdb": 371980}}, 201, &severance)
	alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": "movie", "title": "Interstellar", "externalIds": map[string]int{"tmdb": 157336}}, 201, &interstellar)

	// --- Mapping members to Jellyfin users. ---
	sam.call("GET", "/api/v1/admin/jellyfin/members", nil, 403, nil)
	var members []jellyfinMember
	alex.call("GET", "/api/v1/admin/jellyfin/members", nil, 200, &members)
	if len(members) != 2 || members[0].JellyfinUserID != "" {
		t.Fatalf("members: %+v", members)
	}
	alex.call("PUT", "/api/v1/admin/jellyfin/members", map[string]any{"members": map[string]string{}}, 400, nil)
	alex.call("PUT", "/api/v1/admin/jellyfin/members", map[string]any{"members": map[string]string{alexID: "nobody"}}, 400, nil)
	stranger := strangerClient(t, server, httpServer.URL)
	var strangerMe meResponse
	stranger.call("GET", "/api/v1/me", nil, 200, &strangerMe)
	alex.call("PUT", "/api/v1/admin/jellyfin/members", map[string]any{"members": map[string]string{strangerMe.User.ID.Hex(): "ux"}}, 400, nil)
	alex.call("PUT", "/api/v1/admin/jellyfin/members", map[string]any{"members": map[string]string{alexID: "ua", samID: "us"}}, 200, &members)
	if members[0].JellyfinUserID != "ua" || members[1].JellyfinUserID != "us" {
		t.Fatalf("members after PUT: %+v", members)
	}

	// --- First sync: everything is read. ---
	var result jellyfinSyncResult
	alex.call("POST", "/api/v1/admin/jellyfin/sync", nil, 200, &result)
	if !result.OK || result.History == nil || result.History.Members != 2 || result.History.Viewings != 5 || result.History.Library != 7 {
		t.Fatalf("first sync: %+v %+v", result, result.History)
	}
	if len(fake.since["ua"]) != 0 || len(fake.since["us"]) != 0 {
		t.Fatalf("the first read must be a full read: %v", fake.since)
	}
	// Both wanted Arrival and both saw it; Sam wanted Heat and saw it.
	if result.History.MarkedWatched != 2 {
		t.Fatalf("marked watched: %+v", result.History)
	}

	watchlist := func() map[string]store.Media {
		var items []store.Media
		alex.call("GET", "/api/v1/watchlist", nil, 200, &items)
		byTitle := map[string]store.Media{}
		for _, item := range items {
			byTitle[item.Title] = item
		}
		return byTitle
	}
	titles := watchlist()
	got := titles["Arrival"]
	if got.Status != store.MediaStatusWatched || got.StatusSetBy != store.StatusSetByJellyfin || got.WatchedAt == nil || !got.WatchedAt.Equal(date("2026-11-12T22:30:00Z")) {
		t.Fatalf("Arrival must move to Watched from Jellyfin: %+v", got)
	}
	if len(got.Seen) != 2 || got.Seen[0].UserID.Hex() != samID || got.Seen[1].PlayCount != 2 || got.JellyfinItemID != "m1" {
		t.Fatalf("Arrival seen by: %+v (item %q)", got.Seen, got.JellyfinItemID)
	}
	if got := titles["Heat"]; got.Status != store.MediaStatusWatched || len(got.Seen) != 1 || got.Seen[0].UserID.Hex() != samID {
		t.Fatalf("Heat (matched by IMDb id): %+v", got)
	}
	// Severance: only some episodes, not every interested person → not moved.
	if got := titles["Severance"]; got.Status != store.MediaStatusToWatch || len(got.Seen) != 1 || got.Seen[0].Played || got.JellyfinItemID != "s1" {
		t.Fatalf("Severance: %+v", got)
	}
	if got := titles["Interstellar"]; len(got.Seen) != 0 || got.JellyfinItemID != "m5" {
		t.Fatalf("Interstellar (on Jellyfin, not seen): %+v", got)
	}

	// --- History. ---
	history := func(c *client, query string, status int) []historyEntry {
		var entries []historyEntry
		if status != http.StatusOK {
			c.call("GET", "/api/v1/history"+query, nil, status, nil)
			return nil
		}
		c.call("GET", "/api/v1/history"+query, nil, status, &entries)
		return entries
	}
	itemIDs := func(entries []historyEntry) string {
		ids := []string{}
		for _, entry := range entries {
			ids = append(ids, entry.JellyfinItemID)
		}
		return strings.Join(ids, ",")
	}
	all := history(alex, "", 200)
	if itemIDs(all) != "s1,m1,m2,h1" {
		t.Fatalf("history order: %s", itemIDs(all))
	}
	if show := all[0]; show.EpisodesSeen != 2 || show.FirstPlayedAt == nil || !show.FirstPlayedAt.Equal(date("2026-11-03T20:00:00Z")) || show.Together {
		t.Fatalf("show entry: %+v", show)
	}
	if movie := all[1]; len(movie.Viewers) != 2 || !movie.Together {
		t.Fatalf("Arrival entry: %+v", movie)
	}
	if ids := itemIDs(history(alex, "?member="+alexID, 200)); ids != "s1,m1,h1" {
		t.Fatalf("Alex's history: %s", ids)
	}
	if ids := itemIDs(history(alex, "?member=together", 200)); ids != "m1" {
		t.Fatalf("together: %s", ids)
	}
	// 21:00 and 22:30 UTC are two days in Helsinki (23:00, then 00:30).
	if ids := itemIDs(history(alex, "?member=together&tz=Europe/Helsinki", 200)); ids != "" {
		t.Fatalf("together in Helsinki: %s", ids)
	}
	if ids := itemIDs(history(alex, "?kind=show", 200)); ids != "s1" {
		t.Fatalf("shows: %s", ids)
	}
	if ids := itemIDs(history(alex, "?from=2026-11-01", 200)); ids != "s1,m1" {
		t.Fatalf("from: %s", ids)
	}
	if ids := itemIDs(history(alex, "?to=2026-10-31", 200)); ids != "m2,h1" {
		t.Fatalf("to: %s", ids)
	}
	history(alex, "?kind=book", 400)
	history(alex, "?member="+strangerMe.User.ID.Hex(), 400)
	history(alex, "?tz=Nowhere/City", 400)
	history(alex, "?from=12/11/2026", 400)
	if entries := history(stranger, "", 200); len(entries) != 0 {
		t.Fatalf("another household's history: %+v", entries)
	}

	// --- Suggestions. ---
	suggestions := func(c *client) map[int]suggestion {
		var list []suggestion
		c.call("GET", "/api/v1/suggestions", nil, 200, &list)
		byID := map[int]suggestion{}
		for _, entry := range list {
			byID[entry.TMDBID] = entry
		}
		return byID
	}
	found := suggestions(alex)
	// Dune, Gravity: on Jellyfin, nobody saw them, favourite genre.
	// Inception, Pulp Fiction: TMDB after Arrival and Heat.
	// Not: Paddington (other genres), Interstellar (on the watchlist),
	// Arrival (seen), the badly rated one.
	if len(found) != 4 {
		t.Fatalf("suggestions: %+v", found)
	}
	if dune := found[438631]; dune.Reason != reasonNotSeen || !dune.OnJellyfin || dune.JellyfinItemID != "m3" || dune.PosterURL == "" {
		t.Fatalf("Dune: %+v", dune)
	}
	if inception := found[27205]; inception.Reason != reasonBecause || inception.BasedOn != "Arrival" || inception.OnJellyfin {
		t.Fatalf("Inception: %+v", inception)
	}
	if _, ok := found[680]; !ok {
		t.Fatal("Pulp Fiction is missing")
	}
	alex.call("POST", "/api/v1/suggestions/book/49047/dismiss", nil, 400, nil)
	alex.call("POST", "/api/v1/suggestions/movie/abc/dismiss", nil, 400, nil)
	sam.call("POST", "/api/v1/suggestions/movie/49047/dismiss", nil, 204, nil)
	sam.call("POST", "/api/v1/suggestions/movie/49047/dismiss", nil, 204, nil)
	if _, ok := suggestions(alex)[49047]; ok {
		t.Fatal("a dismissed suggestion is still there")
	}
	if found := suggestions(stranger); len(found) != 0 {
		t.Fatalf("another household's suggestions: %+v", found)
	}

	// --- Incremental sync. ---
	// Alex puts Arrival back: the sync must not move it again.
	alex.call("PATCH", "/api/v1/watchlist/"+arrival.ID.Hex(), map[string]string{"status": "toWatch"}, 200, nil)
	now := time.Now().UTC()
	fake.play("us", "e1", 1, date("2026-11-20T20:00:00Z"), now)
	fake.unplay("ua", "h1", now)
	alex.call("POST", "/api/v1/admin/jellyfin/sync", nil, 200, &result)
	if !result.OK || len(fake.since["ua"]) == 0 || len(fake.since["us"]) == 0 {
		t.Fatalf("the second read must be incremental: %+v %v", result, fake.since)
	}
	if result.History.Viewings != 1 {
		t.Fatalf("only Sam's Severance changed: %+v", result.History)
	}
	all = history(alex, "", 200)
	if itemIDs(all) != "s1,m1,m2" || len(all[0].Viewers) != 2 {
		t.Fatalf("history after the incremental sync: %s %+v", itemIDs(all), all[0])
	}
	if got := watchlist()["Arrival"]; got.Status != store.MediaStatusToWatch {
		t.Fatalf("a status set back by a user must stay: %+v", got)
	}

	// --- Unlinking a member removes their history. ---
	alex.call("PUT", "/api/v1/admin/jellyfin/members", map[string]any{"members": map[string]string{samID: ""}}, 200, nil)
	if ids := itemIDs(history(alex, "?member="+samID, 200)); ids != "" {
		t.Fatalf("Sam's history after unlinking: %s", ids)
	}
}

func TestSeenByAll(t *testing.T) {
	alex, sam, kid := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()
	last := date("2026-11-12T22:30:00Z")
	seen := []store.SeenBy{{UserID: alex, Played: true}, {UserID: sam, Played: true, LastPlayedAt: &last}, {UserID: kid, Played: false}}
	if at, ok := seenByAll([]bson.ObjectID{alex, sam}, seen); !ok || at == nil || !at.Equal(last) {
		t.Fatalf("Alex and Sam saw it: %v %v", at, ok)
	}
	if _, ok := seenByAll([]bson.ObjectID{alex, kid}, seen); ok {
		t.Fatal("the kid only saw a part")
	}
	if _, ok := seenByAll([]bson.ObjectID{alex, bson.NewObjectID()}, seen); ok {
		t.Fatal("someone not linked to Jellyfin never saw it")
	}
}
