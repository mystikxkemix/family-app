package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"familyapp/internal/config"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type linkFakeItem struct {
	kind, path, name string
	year             int
	ids              map[string]string
	played           bool
}

// linkFake is a Jellyfin server that can search and apply identifications.
type linkFake struct {
	mu      sync.Mutex
	items   map[string]*linkFakeItem
	results []map[string]any // every remote search answers these
	forbid  bool             // the API key has no admin right
	ignore  bool             // Apply answers 204 and changes nothing
	gate    chan struct{}    // holds Apply
	calls   []string         // searches and applies
}

func (f *linkFake) set(change func(*linkFake)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *linkFake) takeCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.calls
	f.calls = nil
	return calls
}

func (f *linkFake) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/Items/RemoteSearch/Apply/") {
		f.mu.Lock()
		gate := f.gate
		f.mu.Unlock()
		if gate != nil {
			<-gate
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/Users":
		writeJSON(w, http.StatusOK, []map[string]string{{"Id": "u1", "Name": "Home"}, {"Id": "u2", "Name": "Guest"}})
	case r.Method == http.MethodGet && r.URL.Path == "/Items":
		query := r.URL.Query()
		list := []map[string]any{}
		if query.Get("userId") == "u1" && query.Get("IncludeItemTypes") != "Episode" {
			for id, item := range f.items {
				if ids := query.Get("Ids"); ids != "" && ids != id {
					continue
				}
				list = append(list, map[string]any{"Id": id, "Name": item.name, "Type": item.kind, "Path": item.path,
					"ProductionYear": item.year, "ProviderIds": item.ids, "UserData": map[string]any{"Played": item.played}})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"Items": list, "TotalRecordCount": len(list)})
	case f.forbid && r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/Items/RemoteSearch/Apply/"):
		w.WriteHeader(http.StatusForbidden)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/Items/RemoteSearch/Apply/"):
		id := strings.TrimPrefix(r.URL.Path, "/Items/RemoteSearch/Apply/")
		var result struct {
			Name           string
			ProductionYear int
			ProviderIds    map[string]string
		}
		_ = json.NewDecoder(r.Body).Decode(&result)
		f.calls = append(f.calls, "apply "+id)
		if item := f.items[id]; item != nil && !f.ignore {
			item.name, item.year, item.ids = result.Name, result.ProductionYear, result.ProviderIds
		}
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/Items/RemoteSearch/"):
		f.calls = append(f.calls, "search")
		writeJSON(w, http.StatusOK, f.results)
	default:
		t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

func searchResult(name string, year int, ids map[string]string) map[string]any {
	return map[string]any{"Name": name, "ProductionYear": year, "ProviderIds": ids,
		"ImageUrl": "https://image.example.com/" + name + ".jpg", "Overview": "About " + name}
}

const (
	linkMovies = `[
		{"id":1,"title":"Arrival","year":2016,"tmdbId":329865,"path":"/movies/Arrival (2016)","movieFile":{"relativePath":"Arrival (2016).mkv"}},
		{"id":2,"title":"Heat","year":1995,"tmdbId":949,"imdbId":"tt0113277","remotePoster":"https://image.example.com/heat.jpg","path":"/movies/Heat (1995)","movieFile":{"relativePath":"Heat.mkv"}},
		{"id":3,"title":"Jaws","year":1975,"tmdbId":578,"path":"/movies/Jaws (1975)","movieFile":{"relativePath":"x42.mkv"}},
		{"id":4,"title":"Tenet","year":2020,"tmdbId":577922,"path":"/movies/Tenet (2020)"},
		{"id":5,"title":"Twin A","year":2001,"tmdbId":11,"path":"/a/Twin","movieFile":{"relativePath":"movie.mkv"}},
		{"id":6,"title":"Twin B","year":2002,"tmdbId":12,"path":"/b/Twin","movieFile":{"relativePath":"movie.mkv"}},
		{"id":7,"title":"Folder One","year":2003,"tmdbId":13,"path":"/movies/One","movieFile":{"relativePath":"film.mkv"}},
		{"id":8,"title":"Folder Two","year":2004,"tmdbId":14,"path":"/movies/Two","movieFile":{"relativePath":"film.mkv"}}]`
	linkSeries = `[{"id":10,"title":"Dark","year":2017,"tvdbId":334824,"path":"/tv/Dark","statistics":{"episodeFileCount":1,"episodeCount":1}}]`
)

type linkTest struct {
	server *Server
	url    string
	alex   *client
	fake   *linkFake
}

func newLinkTest(t *testing.T) *linkTest {
	t.Helper()
	fake := &linkFake{items: map[string]*linkFakeItem{
		// Windows paths and another case: still the same file.
		"same":    {kind: "Movie", path: `D:\Films\Arrival (2016)\ARRIVAL (2016).MKV`, name: "Premier Contact", year: 2016, ids: map[string]string{"Tmdb": "329865"}},
		"wrong":   {kind: "Movie", path: "/data/films/Heat (1995)/Heat.mkv", name: "Alien", year: 1979, ids: map[string]string{"Tmdb": "348"}, played: true},
		"unknown": {kind: "Movie", path: "/data/films/Jaws (1975)/x42.mkv", name: "x42", ids: map[string]string{}},
		"video":   {kind: "Movie", path: "/data/films/Clips/clip.mp4", name: "clip", ids: map[string]string{}},
		"noref":   {kind: "Movie", path: "/data/films/Holiday/holiday.mkv", name: "Holiday", year: 2020, ids: map[string]string{"Tmdb": "1"}},
		// Both Radarr entries have this file and folder: no match.
		"twin": {kind: "Movie", path: "/data/films/Twin/movie.mkv", name: "Twin", ids: map[string]string{"Tmdb": "99"}},
		// The same file name twice: the folder decides.
		"one":  {kind: "Movie", path: "/data/films/One/film.mkv", name: "Folder One", year: 2003, ids: map[string]string{"Tmdb": "13"}},
		"two":  {kind: "Movie", path: "/data/films/Two/film.mkv", name: "Wrong Two", year: 2004, ids: map[string]string{"Tmdb": "500"}},
		"dark": {kind: "Series", path: `\\nas\tv\Dark\`, name: "Darkness", year: 2000, ids: map[string]string{"Tvdb": "999"}},
	}}
	jellyfinServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fake.serve(t, w, r) }))
	t.Cleanup(jellyfinServer.Close)
	_, radarr := newFakeArrTool(t, "movie", linkMovies, `[]`)
	_, sonarr := newFakeArrTool(t, "series", linkSeries, `[]`)
	settings := config.Settings{Jellyfin: config.JellyfinConfig{URL: jellyfinServer.URL, APIKey: "jf-key"}, Radarr: radarr, Sonarr: sonarr}
	server, httpServer := newTestServerWith(t, Options{SessionTTL: time.Hour, Admin: testAdmin, Settings: settings})
	alex := signUp(t, server, httpServer.URL)
	alex.call("PUT", "/api/v1/admin/jellyfin/household", map[string]string{"jellyfinUserId": "u1"}, 200, nil)
	return &linkTest{server: server, url: httpServer.URL, alex: alex, fake: fake}
}

// answer reads a JSON answer and checks that it holds no path.
func (l *linkTest) answer(t *testing.T, method, path string, body any, status int, out any) {
	t.Helper()
	var raw json.RawMessage
	l.alex.call(method, path, body, status, &raw)
	for _, part := range []string{"/data/", "/movies/", "/tv/", "Films", "nas", "films/"} {
		if strings.Contains(string(raw), part) {
			t.Fatalf("a path in the answer (%s): %s", part, raw)
		}
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%v: %s", err, raw)
		}
	}
}

func (l *linkTest) add(t *testing.T, kind, title string, ids map[string]int) store.Media {
	t.Helper()
	var media store.Media
	l.alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": kind, "title": title, "externalIds": ids}, 201, &media)
	return media
}

func (l *linkTest) sync(t *testing.T) {
	t.Helper()
	l.alex.call("POST", "/api/v1/admin/library/sync", nil, 200, nil)
	l.alex.call("POST", "/api/v1/admin/jellyfin/sync", nil, 200, nil)
}

func (l *linkTest) titles(t *testing.T) []store.Media {
	t.Helper()
	var items []store.Media
	l.alex.call("GET", "/api/v1/watchlist", nil, 200, &items)
	return items
}

func countTitle(items []store.Media, title string) int {
	count := 0
	for _, item := range items {
		if item.Title == title {
			count++
		}
	}
	return count
}

func TestLinkStatuses(t *testing.T) {
	l := newLinkTest(t)
	var problems []titleLink
	l.answer(t, "GET", "/api/v1/links/problems", nil, 200, &problems)
	got := []string{}
	for _, problem := range problems {
		got = append(got, problem.JellyfinItemID+":"+problem.Status)
	}
	// Movies then shows, by file name: film.mkv, Heat.mkv, x42.mkv, Dark.
	want := []string{"two:different", "wrong:different", "unknown:unrecognized", "dark:different"}
	if !slices.Equal(got, want) {
		t.Fatalf("problems: %v", got)
	}
	wrong := problems[1]
	if wrong.FileName != "Heat.mkv" || wrong.Tool != "radarr" || wrong.Reference.Title != "Heat" || wrong.Jellyfin.Title != "Alien" || wrong.App != nil {
		t.Fatalf("wrong: %+v", wrong)
	}

	// A video nobody knows is left out of the problems, not of its own page.
	clip := l.add(t, "movie", "clip", map[string]int{})
	var page titleLink
	l.answer(t, "GET", "/api/v1/watchlist/"+clip.ID.Hex()+"/link", nil, 200, &page)
	if page.Status != linkUnrecognized || page.JellyfinItemID != "video" || page.Reference != nil {
		t.Fatalf("video: %+v", page)
	}

	for _, test := range []struct {
		kind, title, key string
		id               int
		status, item     string
	}{
		{"movie", "Arrival", "tmdb", 329865, linkSame, "same"},
		{"movie", "Heat", "tmdb", 949, linkDifferent, "wrong"},
		{"movie", "Jaws", "tmdb", 578, linkUnrecognized, "unknown"},
		{"movie", "Holiday", "tmdb", 1, linkNoReference, "noref"},
		{"movie", "Tenet", "tmdb", 577922, linkNotInJellyfin, ""},
		{"movie", "Twin A", "tmdb", 11, linkNotInJellyfin, ""},
		{"movie", "Folder One", "tmdb", 13, linkSame, "one"},
		{"show", "Dark", "tvdb", 334824, linkDifferent, "dark"},
	} {
		media := l.add(t, test.kind, test.title, map[string]int{test.key: test.id})
		var link titleLink
		l.answer(t, "GET", "/api/v1/watchlist/"+media.ID.Hex()+"/link", nil, 200, &link)
		if link.Status != test.status || link.JellyfinItemID != test.item || link.MediaID != media.ID.Hex() || link.App == nil {
			t.Fatalf("%s: %+v", test.title, link)
		}
	}
}

func TestLinkFixWithReference(t *testing.T) {
	l := newLinkTest(t)
	// The sync imports the played, wrongly named film.
	l.alex.call("POST", "/api/v1/admin/jellyfin/sync", nil, 200, nil)
	before := watchlistByTitle(t, l.alex)["Alien"]
	if before.Jellyfin == nil || before.Status != store.MediaStatusWatched {
		t.Fatalf("import: %+v", before)
	}
	l.fake.set(func(f *linkFake) {
		f.results = []map[string]any{
			searchResult("Alien", 1979, map[string]string{"Tmdb": "348"}),
			searchResult("Heat", 1995, map[string]string{"Tmdb": "949"}),
		}
	})

	var link titleLink
	l.answer(t, "POST", "/api/v1/links/wrong/fix", map[string]any{}, 200, &link)
	if link.Status != linkSame || link.Jellyfin.Title != "Heat" || link.App == nil || link.App.Title != "Heat" || link.MediaID != before.ID.Hex() {
		t.Fatalf("fix: %+v", link)
	}
	if calls := l.fake.takeCalls(); !slices.Equal(calls, []string{"search", "apply wrong"}) {
		t.Fatalf("calls: %v", calls)
	}
	after := mediaByID(t, l.server, before.ID)
	if after.ExternalIDs.TMDB != 949 || after.ExternalIDs.IMDB != "tt0113277" || after.Status != store.MediaStatusWatched ||
		after.PosterURL != "https://image.example.com/heat.jpg" || after.Jellyfin == nil || after.Jellyfin.ItemID != "wrong" ||
		after.Library == nil || after.Library.State != store.LibraryInJellyfin || after.Library.ArrID != 2 {
		t.Fatalf("watchlist: %+v %+v %+v", after, after.Jellyfin, after.Library)
	}

	// The next syncs add no second "Heat" and do not bring "Alien" back.
	l.sync(t)
	titles := l.titles(t)
	if countTitle(titles, "Heat") != 1 || countTitle(titles, "Alien") != 0 {
		t.Fatalf("after sync: %+v", titles)
	}
	// Fixing again changes nothing.
	l.answer(t, "POST", "/api/v1/links/wrong/fix", map[string]any{}, 200, &link)
	if calls := l.fake.takeCalls(); len(calls) != 0 || link.Status != linkSame {
		t.Fatalf("second fix: %v %+v", calls, link)
	}
}

func TestLinkFixAppOnly(t *testing.T) {
	l := newLinkTest(t)
	media := l.add(t, "movie", "Old name", map[string]int{"tmdb": 5555})
	stored := mediaByID(t, l.server, media.ID)
	if _, err := l.server.store.UpdateMedia(t.Context(), stored.HouseholdID, media.ID,
		bson.M{"$set": bson.M{"jellyfin": store.MediaJellyfin{ItemID: "same", Available: true, State: store.JellyfinStateNone}}}); err != nil {
		t.Fatal(err)
	}
	var link titleLink
	l.answer(t, "GET", "/api/v1/watchlist/"+media.ID.Hex()+"/link", nil, 200, &link)
	if link.Status != linkSame || link.App.Title != "Old name" {
		t.Fatalf("before: %+v", link)
	}
	l.answer(t, "POST", "/api/v1/links/same/fix", map[string]any{}, 200, &link)
	if link.App == nil || link.App.Title != "Arrival" || link.App.ExternalIDs.TMDB != 329865 {
		t.Fatalf("after: %+v", link)
	}
	if calls := l.fake.takeCalls(); len(calls) != 0 {
		t.Fatalf("Jellyfin was right already: %v", calls)
	}
}

// wrongImport syncs, so that the played "Heat" file is imported as "Alien",
// gives that entry a download, then adds the right title by hand.
func wrongImport(t *testing.T, l *linkTest) (trace, heat store.Media) {
	t.Helper()
	l.alex.call("POST", "/api/v1/admin/jellyfin/sync", nil, 200, nil)
	trace = watchlistByTitle(t, l.alex)["Alien"]
	heat = l.add(t, "movie", "Heat", map[string]int{"tmdb": 949})
	trace = mediaByID(t, l.server, trace.ID)
	download := store.Download{HouseholdID: trace.HouseholdID, MediaID: &trace.ID, Kind: "movie", ReleaseTitle: "Heat.1995",
		Source: store.SourceApp, State: store.DownloadUnknown, GrabbedAt: store.Now(), Tool: "radarr"}
	if err := l.server.store.SaveDownload(t.Context(), &download); err != nil {
		t.Fatal(err)
	}
	l.fake.set(func(f *linkFake) {
		f.results = []map[string]any{searchResult("Heat", 1995, map[string]string{"Tmdb": "949"})}
	})
	return trace, heat
}

func (l *linkTest) downloadCount(t *testing.T, media store.Media) int {
	t.Helper()
	stored := mediaByID(t, l.server, media.ID)
	downloads, err := l.server.store.MediaDownloads(t.Context(), stored.HouseholdID, media.ID)
	if err != nil {
		t.Fatal(err)
	}
	return len(downloads)
}

func (l *linkTest) update(t *testing.T, media store.Media, set bson.M) {
	t.Helper()
	if _, err := l.server.store.UpdateMedia(t.Context(), media.HouseholdID, media.ID, bson.M{"$set": set}); err != nil {
		t.Fatal(err)
	}
}

func TestLinkFixMergesWrongImport(t *testing.T) {
	for name, linkedElsewhere := range map[string]bool{"not linked": false, "linked to another item": true} {
		t.Run(name, func(t *testing.T) {
			l := newLinkTest(t)
			trace, heat := wrongImport(t, l)
			if linkedElsewhere {
				// A played state of another item must not hide this one.
				l.update(t, mediaByID(t, l.server, heat.ID), bson.M{"jellyfin": store.MediaJellyfin{ItemID: "old", State: store.JellyfinStateWatched}})
			}
			var link titleLink
			l.answer(t, "POST", "/api/v1/links/wrong/fix", map[string]any{}, 200, &link)
			if link.Status != linkSame || link.MediaID != heat.ID.Hex() || link.App.Title != "Heat" {
				t.Fatalf("fix: %+v", link)
			}
			check := func() {
				t.Helper()
				titles := l.titles(t)
				if countTitle(titles, "Heat") != 1 || countTitle(titles, "Alien") != 0 {
					t.Fatalf("one title expected: %+v", titles)
				}
				got := mediaByID(t, l.server, heat.ID)
				if got.Status != store.MediaStatusWatched || got.WatchedAt == nil || got.Jellyfin == nil || got.Jellyfin.ItemID != "wrong" {
					t.Fatalf("watched and linked: %+v %+v", got, got.Jellyfin)
				}
				if count := l.downloadCount(t, heat); count != 1 {
					t.Fatalf("downloads: %d", count)
				}
			}
			check()
			l.sync(t)
			l.sync(t)
			check()
			household, err := l.server.store.HouseholdByID(t.Context(), trace.HouseholdID)
			if err != nil || len(household.JellyfinIgnoredItems) != 0 || len(household.ArrIgnoredItems) != 0 {
				t.Fatalf("nothing is ignored: %+v %v", household, err)
			}
		})
	}
}

// A merge that stopped before the delete is finished by the next fix.
func TestLinkFixFinishesMerge(t *testing.T) {
	l := newLinkTest(t)
	_, heat := wrongImport(t, l)
	l.fake.set(func(f *linkFake) {
		item := f.items["wrong"]
		item.name, item.year, item.ids = "Heat", 1995, map[string]string{"Tmdb": "949"}
	})
	l.update(t, mediaByID(t, l.server, heat.ID), bson.M{"jellyfin": store.MediaJellyfin{ItemID: "wrong", Available: true, State: store.JellyfinStateNone}})
	var link titleLink
	l.answer(t, "POST", "/api/v1/links/wrong/fix", map[string]any{}, 200, &link)
	if titles := l.titles(t); countTitle(titles, "Alien") != 0 || link.MediaID != heat.ID.Hex() || l.downloadCount(t, heat) != 1 {
		t.Fatalf("merge: %+v %+v", titles, link)
	}
}

func TestLinkFixAlreadyListed(t *testing.T) {
	l := newLinkTest(t)
	trace, heat := wrongImport(t, l)
	for name, set := range map[string]bson.M{
		"a note":           {"note": "keep me"},
		"a chosen status":  {"statusSetBy": store.StatusSetByUser},
		"someone wants it": {"interestedUserIds": []bson.ObjectID{bson.NewObjectID()}},
		"not an import":    {"source": ""},
	} {
		l.update(t, trace, set)
		before := []store.Media{mediaByID(t, l.server, trace.ID), mediaByID(t, l.server, heat.ID)}
		var refusal struct{ Code string }
		l.alex.call("POST", "/api/v1/links/wrong/fix", map[string]any{}, 409, &refusal)
		after := []store.Media{mediaByID(t, l.server, trace.ID), mediaByID(t, l.server, heat.ID)}
		if refusal.Code != "already_listed" || len(l.fake.takeCalls()) != 0 || !reflect.DeepEqual(before, after) || l.downloadCount(t, trace) != 1 {
			t.Fatalf("%s: nothing must change: %+v %+v", name, refusal, after)
		}
		l.update(t, trace, bson.M{"note": "", "statusSetBy": store.StatusSetByJellyfin, "interestedUserIds": []bson.ObjectID{}, "source": store.SourceJellyfin})
	}
}

func TestLinkFixMergeKeepsBothWhenJellyfinFails(t *testing.T) {
	l := newLinkTest(t)
	trace, heat := wrongImport(t, l)
	l.fake.set(func(f *linkFake) { f.forbid = true })
	l.alex.call("POST", "/api/v1/links/wrong/fix", map[string]any{}, 502, nil)
	got := mediaByID(t, l.server, trace.ID)
	if got.Jellyfin == nil || got.Jellyfin.ItemID != "wrong" || mediaByID(t, l.server, heat.ID).Jellyfin != nil || l.downloadCount(t, trace) != 1 {
		t.Fatalf("both entries must stay: %+v", l.titles(t))
	}
}

func TestLinkFixWithChosenTitle(t *testing.T) {
	l := newLinkTest(t)
	l.alex.call("POST", "/api/v1/admin/jellyfin/sync", nil, 200, nil)
	l.fake.set(func(f *linkFake) {
		f.results = []map[string]any{searchResult("Ronin", 1998, map[string]string{"Tmdb": "8195"})}
	})
	var link titleLink
	l.answer(t, "POST", "/api/v1/links/wrong/fix", map[string]any{"externalIds": map[string]int{"tmdb": 8195}}, 200, &link)
	if link.Status != linkDifferent || link.Reference.Title != "Heat" || link.App == nil || link.App.Title != "Ronin" ||
		link.App.PosterURL != "https://image.example.com/Ronin.jpg" {
		t.Fatalf("chosen: %+v", link)
	}
	// Radarr still has Heat: the sync must not add it next to the fixed title.
	l.sync(t)
	titles := l.titles(t)
	if countTitle(titles, "Ronin") != 1 || countTitle(titles, "Heat") != 0 || countTitle(titles, "Alien") != 0 {
		t.Fatalf("after sync: %+v", titles)
	}
}

func TestLinkFixRefusals(t *testing.T) {
	l := newLinkTest(t)
	var refusal struct {
		Error string
		Code  string
	}
	fix := func(item string, body any, status int, code string) {
		t.Helper()
		refusal.Error, refusal.Code = "", ""
		l.alex.call("POST", "/api/v1/links/"+item+"/fix", body, status, &refusal)
		if refusal.Code != code {
			t.Fatalf("%s: %+v", item, refusal)
		}
	}
	right := searchResult("Heat", 1995, map[string]string{"Tmdb": "949"})

	fix("noref", map[string]any{}, 409, "no_reference")
	fix("twin", map[string]any{}, 409, "no_reference")
	fix("nothing", map[string]any{}, 404, "not_found")
	fix("wrong", map[string]any{"externalIds": map[string]int{}}, 400, "bad_request")

	// No result with the exact id: nothing is applied.
	l.fake.set(func(f *linkFake) {
		f.results = []map[string]any{searchResult("Heat", 1986, map[string]string{"Tmdb": "123"})}
	})
	fix("wrong", map[string]any{}, 502, "upstream")
	if calls := l.fake.takeCalls(); !slices.Equal(calls, []string{"search"}) {
		t.Fatalf("calls: %v", calls)
	}

	l.fake.set(func(f *linkFake) { f.results, f.ignore = []map[string]any{right}, true })
	fix("wrong", map[string]any{}, 409, "not_kept")

	l.fake.set(func(f *linkFake) { f.ignore, f.forbid = false, true })
	fix("wrong", map[string]any{}, 502, "upstream")
	if !strings.Contains(refusal.Error, "admin") {
		t.Fatalf("refused by Jellyfin: %+v", refusal)
	}

	// A household linked to another Jellyfin account, then not linked.
	stranger := strangerClient(t, l.server, l.url)
	stranger.call("POST", "/api/v1/links/wrong/fix", map[string]any{}, 404, nil)
	var problems []titleLink
	stranger.call("GET", "/api/v1/links/problems", nil, 200, &problems)
	if len(problems) != 0 {
		t.Fatalf("not linked: %+v", problems)
	}
	var theirs store.Media
	stranger.call("POST", "/api/v1/watchlist", map[string]any{"kind": "movie", "title": "Heat"}, 201, &theirs)
	stranger.call("GET", "/api/v1/watchlist/"+theirs.ID.Hex()+"/link", nil, 404, nil)
	l.alex.call("GET", "/api/v1/watchlist/"+theirs.ID.Hex()+"/link", nil, 404, nil)
	if _, err := l.server.store.SetHouseholdJellyfinUser(t.Context(), mediaByID(t, l.server, theirs.ID).HouseholdID, "u2"); err != nil {
		t.Fatal(err)
	}
	stranger.call("POST", "/api/v1/links/wrong/fix", map[string]any{}, 404, nil)
}

func TestLinkFixInSteps(t *testing.T) {
	previous := searchWait
	searchWait = 50 * time.Millisecond
	t.Cleanup(func() { searchWait = previous })
	l := newLinkTest(t)
	gate := make(chan struct{})
	l.fake.set(func(f *linkFake) {
		f.gate = gate
		f.results = []map[string]any{searchResult("Dark", 2017, map[string]string{"Tvdb": "334824"})}
	})
	var working struct{ Working bool }
	l.alex.call("POST", "/api/v1/links/dark/fix", map[string]any{}, 202, &working)
	l.alex.call("POST", "/api/v1/links/dark/fix", map[string]any{}, 202, nil)
	if !working.Working {
		t.Fatal("202 must say working")
	}
	close(gate)
	searchWait = 10 * time.Second
	var link titleLink
	l.answer(t, "POST", "/api/v1/links/dark/fix", map[string]any{}, 200, &link)
	if link.Status != linkSame || link.Kind != "show" || link.FileName != "Dark" || link.Tool != "sonarr" {
		t.Fatalf("fix: %+v", link)
	}
	if calls := l.fake.takeCalls(); !slices.Equal(calls, []string{"search", "apply dark"}) {
		t.Fatalf("one fix expected: %v", calls)
	}
}

// Two Jellyfin items with the same ids (two copies, or a fix that gives a file
// the title of another one) make one watchlist title, sync after sync.
func TestLinkSameIDsImportedOnce(t *testing.T) {
	l := newLinkTest(t)
	l.fake.set(func(f *linkFake) {
		f.items["copy"] = &linkFakeItem{kind: "Movie", path: "/data/films/Copy/copy.mkv", name: "Alien", year: 1979, ids: map[string]string{"Tmdb": "348"}, played: true}
	})
	for range 3 {
		l.alex.call("POST", "/api/v1/admin/jellyfin/sync", nil, 200, nil)
	}
	if titles := l.titles(t); countTitle(titles, "Alien") != 1 {
		t.Fatalf("one title expected: %+v", titles)
	}
}
