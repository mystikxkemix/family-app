package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"familyapp/internal/arr"
	"familyapp/internal/config"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// fakeTool is a Radarr, Sonarr or Prowlarr: answers are chosen by "METHOD
// path", anything else is an empty list.
type fakeTool struct {
	mu      sync.Mutex
	answers map[string]string
	status  map[string]int
	hits    map[string]int
	queries map[string]string
	bodies  map[string]string
	// block holds the answers of a route until it is closed.
	block map[string]chan struct{}
	// after changes an answer when a route is called.
	after map[string][2]string
}

// then sets the answer of route "target" once "route" is called.
func (f *fakeTool) then(route, target, answer string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.after[route] = [2]string{target, answer}
}

func (f *fakeTool) set(route, answer string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[route] = answer
}

func (f *fakeTool) setStatus(route string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status[route] = status
}

func (f *fakeTool) hit(route string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[route]
}

func newFakeTool(t *testing.T) (*fakeTool, config.ArrConfig) {
	t.Helper()
	fake := &fakeTool{answers: map[string]string{}, status: map[string]int{}, hits: map[string]int{},
		queries: map[string]string{}, bodies: map[string]string{}, block: map[string]chan struct{}{}, after: map[string][2]string{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := r.Method + " " + r.URL.Path
		body, _ := io.ReadAll(r.Body)
		fake.mu.Lock()
		fake.hits[route]++
		fake.queries[route] = r.URL.RawQuery
		if change, ok := fake.after[route]; ok {
			fake.answers[change[0]] = change[1]
		}
		fake.bodies[route] = string(body)
		block, status := fake.block[route], fake.status[route]
		answer, found := fake.answers[route]
		if title := r.URL.Query().Get("title"); title != "" {
			if byTitle, ok := fake.answers[route+" "+title]; ok {
				answer, found = byTitle, true
			}
		}
		fake.mu.Unlock()
		if block != nil {
			select {
			case <-block:
			case <-r.Context().Done():
				return
			}
		}
		if !found {
			switch r.URL.Path {
			case "/api/v3/queue", "/api/v3/history", "/api/v1/history":
				answer = `{"records":[]}`
			case "/api/v3/parse":
				answer = `{}`
			default:
				answer = `[]`
			}
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	return fake, config.ArrConfig{URL: server.URL, APIKey: "arr-key"}
}

// downloadTest is a server with fake tools, one user and the sync loop off.
type downloadTest struct {
	server *Server
	alex   *client
	base   string
}

func newDownloadTest(t *testing.T, settings config.Settings) downloadTest {
	t.Helper()
	previous := libraryAutoSync
	libraryAutoSync = false
	t.Cleanup(func() { libraryAutoSync = previous })
	server, httpServer := newTestServerWith(t, Options{SessionTTL: time.Hour, Admin: testAdmin, Settings: settings})
	return downloadTest{server: server, alex: signUp(t, server, httpServer.URL), base: httpServer.URL}
}

func (d downloadTest) add(t *testing.T, kind, title string, ids map[string]int) store.Media {
	t.Helper()
	var media store.Media
	d.alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": kind, "title": title, "externalIds": ids}, 201, &media)
	return media
}

// raw returns the body of an answer as text.
func (d downloadTest) raw(t *testing.T, method, path string, body any, status int) string {
	t.Helper()
	var answer json.RawMessage
	d.alex.call(method, path, body, status, &answer)
	return string(answer)
}

const (
	secretGUID   = "https://indexer.example.com/dl?apikey=SECRET1"
	arrivalName  = "Arrival.2016.1080p.WEB-GRP"
	movieRelease = `[{"guid":"` + secretGUID + `","indexerId":3,"indexer":"Idx","title":"` + arrivalName + `","size":1000,"protocol":"torrent",
		"publishDate":"2020-01-02T03:04:05Z","seeders":4,"leechers":1,"customFormatScore":10,"approved":false,
		"rejections":["see http://indexer.example.com/x?apikey=SECRET2","file /data/movies/A B/x.mkv exists"],
		"languages":[{"name":"French"}],"quality":{"quality":{"name":"WEBDL-1080p"}},"downloadUrl":"http://indexer.example.com/SECRET3"}]`
)

func TestReleaseSearchGrabAndSync(t *testing.T) {
	radarr, radarrConfig := newFakeTool(t)
	d := newDownloadTest(t, config.Settings{Radarr: radarrConfig})
	movie := d.add(t, "movie", "Arrival", map[string]int{"tmdb": 329865})
	// Not in Radarr yet: the search adds it first.
	radarr.set("GET /api/v3/movie/lookup", `[{"title":"Arrival","year":2016,"tmdbId":329865}]`)
	radarr.set("GET /api/v3/qualityprofile", `[{"id":1}]`)
	radarr.set("GET /api/v3/rootfolder", `[{"path":"/movies"}]`)
	radarr.set("POST /api/v3/movie", `{}`)
	radarr.set("GET /api/v3/release", movieRelease)
	// Radarr lists the title once it is added.
	radarr.then("POST /api/v3/movie", "GET /api/v3/movie", `[{"id":7,"title":"Arrival","year":2016,"tmdbId":329865}]`)

	base := "/api/v1/watchlist/" + movie.ID.Hex()
	text := d.raw(t, "POST", base+"/releases/search", map[string]any{}, 200)
	if strings.Contains(text, "SECRET") || strings.Contains(text, "indexer.example.com") || strings.Contains(text, "/data/") {
		t.Fatalf("search leaks a link or a path: %s", text)
	}
	var releases []arr.MediaRelease
	if err := json.Unmarshal([]byte(text), &releases); err != nil || len(releases) != 1 {
		t.Fatalf("search: %v %s", err, text)
	}
	found := releases[0]
	if found.Quality != "WEBDL-1080p" || found.Score == nil || *found.Score != 10 || len(found.Languages) != 1 || found.Approved ||
		len(found.Rejections) != 2 || radarr.hit("POST /api/v3/movie") != 1 {
		t.Fatalf("release: %+v", found)
	}

	grab := map[string]any{"guid": found.GUID, "indexerId": 3, "release": map[string]any{
		"title": found.Title, "quality": found.Quality, "languages": found.Languages, "size": found.Size, "indexer": found.Indexer}}
	radarr.setStatus("POST /api/v3/release", 404)
	if answer := d.raw(t, "POST", base+"/releases/grab", grab, 409); !strings.Contains(answer, "search again") {
		t.Fatalf("409: %s", answer)
	}
	radarr.setStatus("POST /api/v3/release", 0)
	radarr.set("POST /api/v3/release", `{}`)
	var sent store.Download
	d.alex.call("POST", base+"/releases/grab", grab, 201, &sent)
	radarr.mu.Lock()
	posted := radarr.bodies["POST /api/v3/release"]
	radarr.mu.Unlock()
	if !strings.Contains(posted, "apikey=SECRET1") {
		t.Fatalf("Radarr needs the real guid: %s", posted)
	}
	if sent.Source != store.SourceApp || sent.RequestedBy == nil || sent.State != store.DownloadDownloading ||
		sent.MediaTitle != "Arrival" || sent.MediaID == nil || sent.Size != 1000 {
		t.Fatalf("grab: %+v", sent)
	}

	// The queue gives the progress, by title until the download id is known.
	radarr.set("GET /api/v3/queue", `{"records":[{"movieId":7,"size":1000,"sizeleft":250,"timeleft":"00:01:00",
		"status":"downloading","downloadId":"ABC123","title":"`+arrivalName+`"}]}`)
	var page mediaDownloads
	d.alex.call("GET", base+"/downloads", nil, 200, &page)
	if len(page.Downloads) != 1 || page.Downloads[0].Progress == nil || *page.Downloads[0].Progress != 0.75 || page.Downloads[0].TimeLeft != 60 {
		t.Fatalf("progress: %+v", page.Downloads)
	}

	// The history attaches the download id to the same record.
	now := time.Now().UTC().Format(time.RFC3339Nano)
	radarr.set("GET /api/v3/history", `{"records":[
		{"id":1,"movieId":7,"sourceTitle":"`+arrivalName+`","date":"`+now+`","downloadId":"ABC123","eventType":"grabbed",
		 "data":{"indexer":"Idx","size":"1000","guid":"`+secretGUID+`","downloadUrl":"http://x/SECRET4"}},
		{"id":2,"movieId":7,"sourceTitle":"/data/movies/Arrival.mkv","date":"`+now+`","downloadId":"abc123","eventType":"downloadFolderImported","data":{}}]}`)
	radarr.set("GET /api/v3/history/since", `[]`)
	radarr.set("GET /api/v3/queue", `{"records":[]}`)
	radarr.set("GET /api/v3/moviefile", `[{"id":1,"relativePath":"Arrival (2016)/Arrival.mkv","sceneName":"`+arrivalName+`",
		"size":1000,"dateAdded":"`+now+`","quality":{"quality":{"name":"WEBDL-1080p"}}}]`)
	for range 2 {
		var state adminLibraryState
		d.alex.call("POST", "/api/v1/admin/library/sync", nil, 200, &state)
		if !state.LastSync.OK {
			t.Fatalf("sync: %s", state.LastSync.Message)
		}
	}
	if radarr.hit("GET /api/v3/history") != 1 || radarr.hit("GET /api/v3/history/since") != 1 {
		t.Fatalf("full import once, then since: %d %d", radarr.hit("GET /api/v3/history"), radarr.hit("GET /api/v3/history/since"))
	}
	text = d.raw(t, "GET", base+"/downloads", nil, 200)
	if strings.Contains(text, "SECRET") || strings.Contains(text, "/data/") || strings.Contains(text, "Arrival (2016)/") {
		t.Fatalf("downloads leak: %s", text)
	}
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Downloads) != 1 || page.Downloads[0].State != store.DownloadImported || page.Downloads[0].Source != store.SourceApp ||
		page.Downloads[0].FinishedAt == nil || len(page.Files) != 1 || page.Files[0].Name != "Arrival.mkv" {
		t.Fatalf("after sync: %s", text)
	}

	// Radarr down: the stored downloads are still there.
	radarr.setStatus("GET /api/v3/moviefile", 500)
	d.alex.call("GET", base+"/downloads", nil, 200, &page)
	if len(page.Downloads) != 1 || page.Files == nil || len(page.Files) != 0 {
		t.Fatalf("tool down: %+v", page)
	}
}

// The sync sees a grab before the app's record is saved: one download.
func TestSyncBeforeAppRecord(t *testing.T) {
	_, radarrConfig := newFakeTool(t)
	d := newDownloadTest(t, config.Settings{Radarr: radarrConfig})
	movie := d.add(t, "movie", "Arrival", nil)
	ctx := context.Background()
	// HouseholdID is not in the JSON answer.
	household := downloadHousehold{id: mediaByID(t, d.server, movie.ID).HouseholdID, imports: true}
	now := store.Now()
	events := []arr.HistoryEvent{{TitleID: 7, Event: arr.EventGrabbed, Title: arrivalName, Date: now, DownloadID: "A"}}
	if err := d.server.mergeHistory(ctx, household, toolRadarr, store.MediaKindMovie, "a", events); err != nil {
		t.Fatal(err)
	}
	user := bson.NewObjectID()
	app := &store.Download{HouseholdID: household.id, MediaID: &movie.ID, Kind: store.MediaKindMovie, ReleaseTitle: arrivalName,
		TitleKey: titleKey(arrivalName), Source: store.SourceApp, RequestedBy: &user, Tool: toolRadarr, GrabbedAt: now.Add(time.Second)}
	if _, err := d.server.saveAppDownload(ctx, app); err != nil {
		t.Fatal(err)
	}
	// The same events again change nothing about who sent it.
	if err := d.server.mergeHistory(ctx, household, toolRadarr, store.MediaKindMovie, "a", events); err != nil {
		t.Fatal(err)
	}
	downloads, err := d.server.store.Downloads(ctx, household.id, 10)
	if err != nil || len(downloads) != 1 || downloads[0].Source != store.SourceApp || downloads[0].RequestedBy == nil ||
		downloads[0].MediaID == nil || downloads[0].DownloadID != "a" {
		t.Fatalf("race: %v %+v", err, downloads)
	}
}

func TestDownloadImportAndLinks(t *testing.T) {
	radarr, radarrConfig := newFakeTool(t)
	sonarr, sonarrConfig := newFakeTool(t)
	prowlarr, prowlarrConfig := newFakeTool(t)
	d := newDownloadTest(t, config.Settings{Radarr: radarrConfig, Sonarr: sonarrConfig, Prowlarr: prowlarrConfig})
	radarr.set("GET /api/v3/movie", `[{"id":7,"title":"Arrival","year":2016,"tmdbId":1}]`)
	sonarr.set("GET /api/v3/series", `[{"id":10,"title":"Severance","year":2022,"tvdbId":2}]`)
	movie := d.add(t, "movie", "Arrival", map[string]int{"tmdb": 1})
	show := d.add(t, "show", "Severance", map[string]int{"tvdb": 2})
	ctx := context.Background()
	householdID := mediaByID(t, d.server, movie.ID).HouseholdID
	if _, err := d.server.store.SetHouseholdJellyfinUser(ctx, householdID, "u1"); err != nil {
		t.Fatal(err)
	}

	date := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	radarr.set("GET /api/v3/history", `{"records":[{"id":1,"movieId":7,"sourceTitle":"`+arrivalName+`","date":"`+date+`",
		"downloadId":"AAA","eventType":"grabbed","languages":[{"name":"French"}],"data":{"indexer":"Idx","size":"50"}}]}`)
	episode := func(id, number int, event string) string {
		data, _ := json.Marshal(map[string]any{"id": id, "seriesId": 10, "sourceTitle": "Severance.S01.1080p", "date": date,
			"downloadId": "BBB", "eventType": event, "episode": map[string]int{"seasonNumber": 1, "episodeNumber": number},
			"data": map[string]string{"message": "Failed at http://t/SECRET"}})
		return string(data)
	}
	sonarr.set("GET /api/v3/history", `{"records":[`+episode(1, 1, "grabbed")+`,`+episode(2, 2, "grabbed")+`,`+episode(3, 2, "downloadFailed")+`]}`)
	grabbed := func(id int, title string) string {
		data, _ := json.Marshal(map[string]any{"id": id, "indexerId": 3, "date": date, "eventType": "releaseGrabbed",
			"successful": true, "data": map[string]string{"GrabTitle": title, "url": "http://t/SECRET"}})
		return string(data)
	}
	prowlarr.set("GET /api/v1/history", `{"records":[`+grabbed(1, "arrival 2016 1080p web grp")+`,`+
		grabbed(2, "Arrival.2016.2160p")+`,`+grabbed(3, "Something.Else")+`]}`)
	prowlarr.set("GET /api/v1/indexer", `[{"id":3,"name":"Idx","fields":[{"value":"SECRET"}]}]`)
	radarr.set("GET /api/v3/parse Arrival.2016.2160p", `{"movie":{"id":7}}`)

	sync := func() librarySyncResult {
		var state adminLibraryState
		d.alex.call("POST", "/api/v1/admin/library/sync", nil, 200, &state)
		return *state.LastSync
	}
	list := func() map[string]store.Download {
		text := d.raw(t, "GET", "/api/v1/downloads", nil, 200)
		if strings.Contains(text, "SECRET") {
			t.Fatalf("secret link: %s", text)
		}
		var downloads []store.Download
		if err := json.Unmarshal([]byte(text), &downloads); err != nil {
			t.Fatal(err)
		}
		byTitle := map[string]store.Download{}
		for _, download := range downloads {
			byTitle[download.ReleaseTitle] = download
		}
		if len(byTitle) != len(downloads) {
			t.Fatalf("duplicates: %s", text)
		}
		return byTitle
	}
	if result := sync(); !result.OK {
		t.Fatalf("sync: %s", result.Message)
	}
	downloads := list()
	if len(downloads) != 4 {
		t.Fatalf("want 4 downloads: %+v", downloads)
	}
	if got := downloads[arrivalName]; got.Source != "radarr" || got.MediaID == nil || got.Size != 50 || got.Indexer != "Idx" {
		t.Errorf("movie: %+v", got)
	}
	if got := downloads["Severance.S01.1080p"]; got.Season == nil || *got.Season != 1 || got.Episode != nil ||
		got.State != store.DownloadFailed || got.Message != "Failed at [link]" || got.MediaID == nil || *got.MediaID != show.ID {
		t.Errorf("season pack: %+v", got)
	}
	parsed := downloads["Arrival.2016.2160p"]
	if parsed.Source != "prowlarr" || parsed.State != store.DownloadUnknown || parsed.MediaID == nil || parsed.Indexer != "Idx" {
		t.Errorf("parsed: %+v", parsed)
	}
	other := downloads["Something.Else"]
	if other.MediaID != nil {
		t.Errorf("unknown release: %+v", other)
	}

	// By hand: unlink, link, and the sync keeps both.
	d.alex.call("PUT", "/api/v1/downloads/"+parsed.ID.Hex()+"/link", map[string]any{"mediaId": nil}, 200, nil)
	d.alex.call("PUT", "/api/v1/downloads/"+other.ID.Hex()+"/link", map[string]any{"mediaId": movie.ID}, 200, nil)
	d.alex.call("PUT", "/api/v1/downloads/"+other.ID.Hex()+"/link", map[string]any{}, 400, nil)
	stranger := strangerClient(t, d.server, d.base)
	stranger.call("PUT", "/api/v1/downloads/"+other.ID.Hex()+"/link", map[string]any{"mediaId": nil}, 404, nil)
	stranger.call("GET", "/api/v1/watchlist/"+movie.ID.Hex()+"/downloads", nil, 404, nil)
	stranger.call("POST", "/api/v1/watchlist/"+movie.ID.Hex()+"/releases/search", map[string]any{}, 404, nil)
	stranger.call("POST", "/api/v1/watchlist/"+movie.ID.Hex()+"/releases/grab",
		map[string]any{"guid": "g", "indexerId": 1, "release": map[string]any{"title": "x"}}, 404, nil)
	var theirs []store.Download
	stranger.call("GET", "/api/v1/downloads", nil, 200, &theirs)
	if len(theirs) != 0 {
		t.Fatalf("stranger sees: %+v", theirs)
	}
	var theirMovie store.Media
	stranger.call("POST", "/api/v1/watchlist", map[string]any{"kind": "movie", "title": "Mine"}, 201, &theirMovie)
	d.alex.call("PUT", "/api/v1/downloads/"+other.ID.Hex()+"/link", map[string]any{"mediaId": theirMovie.ID}, 404, nil)

	// A second sync, with one tool down: the others still run.
	sonarr.setStatus("GET /api/v3/history/since", 500)
	radarr.set("GET /api/v3/history/since", `[{"id":9,"movieId":7,"date":"`+time.Now().UTC().Format(time.RFC3339)+`",
		"downloadId":"aaa","eventType":"downloadFolderImported"}]`)
	if result := sync(); result.OK || !strings.Contains(result.Message, "Sonarr history") {
		t.Fatalf("sonarr down: %+v", result)
	}
	downloads = list()
	if len(downloads) != 4 || downloads["Arrival.2016.2160p"].MediaID != nil || downloads["Something.Else"].MediaID == nil ||
		downloads[arrivalName].State != store.DownloadImported {
		t.Fatalf("second sync: %+v", downloads)
	}

	// Deleting a title keeps its downloads, unlinked.
	d.alex.call("DELETE", "/api/v1/watchlist/"+movie.ID.Hex(), nil, 204, nil)
	sync()
	downloads = list()
	if len(downloads) != 4 || downloads[arrivalName].MediaID != nil {
		t.Fatalf("after delete: %+v", downloads)
	}
}

// Without Radarr the search and the grab go through Prowlarr, and the old grab
// route of installed apps leaves a trace too.
func TestProwlarrOnlyAndOldGrab(t *testing.T) {
	prowlarr, prowlarrConfig := newFakeTool(t)
	d := newDownloadTest(t, config.Settings{Prowlarr: prowlarrConfig})
	show := d.add(t, "show", "Severance", nil)
	prowlarr.set("GET /api/v1/search", `[{"guid":"g1","indexerId":2,"title":"Severance.S01E02","size":5,"protocol":"torrent","publishDate":"2020-01-02T03:04:05Z"}]`)
	prowlarr.set("POST /api/v1/search", `{}`)
	path := "/api/v1/watchlist/" + show.ID.Hex() + "/releases/"
	d.alex.call("POST", path+"search", map[string]any{}, 400, nil)
	var releases []arr.MediaRelease
	d.alex.call("POST", path+"search", map[string]any{"season": 1, "episode": 2}, 200, &releases)
	prowlarr.mu.Lock()
	query := prowlarr.queries["GET /api/v1/search"]
	prowlarr.mu.Unlock()
	if len(releases) != 1 || !releases[0].Approved || releases[0].Rejections == nil || !strings.Contains(query, "query=Severance+S01E02") {
		t.Fatalf("search: %+v %s", releases, query)
	}
	d.alex.call("POST", "/api/v1/releases/grab", map[string]any{"guid": "g1", "indexerId": 2}, 204, nil)
	var downloads []store.Download
	d.alex.call("GET", "/api/v1/downloads", nil, 200, &downloads)
	if len(downloads) != 1 || downloads[0].RequestedBy == nil || downloads[0].State != store.DownloadUnknown || downloads[0].ReleaseTitle != "Severance.S01E02" {
		t.Fatalf("old grab: %+v", downloads)
	}
	// Prowlarr's history then lists it: no second download.
	prowlarr.set("GET /api/v1/history", `{"records":[{"id":4,"indexerId":2,"date":"`+time.Now().UTC().Format(time.RFC3339)+`",
		"eventType":"releaseGrabbed","data":{"grabTitle":"Severance.S01E02"}}]}`)
	d.alex.call("POST", "/api/v1/admin/library/sync", nil, 200, nil)
	d.alex.call("GET", "/api/v1/downloads", nil, 200, &downloads)
	if len(downloads) != 1 || downloads[0].Source != store.SourceApp {
		t.Fatalf("after sync: %+v", downloads)
	}
}

func TestReleaseSearchInSteps(t *testing.T) {
	previous := searchWait
	searchWait = 50 * time.Millisecond
	t.Cleanup(func() { searchWait = previous })
	radarr, radarrConfig := newFakeTool(t)
	d := newDownloadTest(t, config.Settings{Radarr: radarrConfig})
	movie := d.add(t, "movie", "Arrival", map[string]int{"tmdb": 1})
	radarr.set("GET /api/v3/movie", `[{"id":7,"title":"Arrival","tmdbId":1}]`)
	radarr.set("GET /api/v3/release", movieRelease)
	hold := func() chan struct{} {
		gate := make(chan struct{})
		radarr.mu.Lock()
		radarr.block["GET /api/v3/release"] = gate
		radarr.mu.Unlock()
		return gate
	}
	path := "/api/v1/watchlist/" + movie.ID.Hex() + "/releases/search"
	search := func(status int) { d.alex.call("POST", path, map[string]any{}, status, nil) }

	// Slow: 202, two requests share the search, then 200.
	gate := hold()
	search(202)
	search(202)
	close(gate)
	searchWait = 10 * time.Second
	search(200)
	if hits := radarr.hit("GET /api/v3/release"); hits != 1 {
		t.Fatalf("one search expected, got %d", hits)
	}
	// Given once: the next request searches again.
	search(200)
	if hits := radarr.hit("GET /api/v3/release"); hits != 2 {
		t.Fatalf("a new search expected, got %d", hits)
	}
	// A failure is forgotten.
	radarr.setStatus("GET /api/v3/release", 500)
	search(502)
	radarr.setStatus("GET /api/v3/release", 0)
	search(200)

	// Closing the server stops a running search.
	searchWait = 50 * time.Millisecond
	gate = hold()
	defer close(gate)
	search(202)
	done := make(chan struct{})
	go func() {
		d.server.searches.close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the search did not stop")
	}
}

func TestStaleDownloads(t *testing.T) {
	radarr, radarrConfig := newFakeTool(t)
	d := newDownloadTest(t, config.Settings{Radarr: radarrConfig})
	radarr.set("GET /api/v3/movie", `[{"id":7,"title":"Arrival","year":2016,"tmdbId":1}]`)
	movie := d.add(t, "movie", "Arrival", map[string]int{"tmdb": 1})
	householdID := mediaByID(t, d.server, movie.ID).HouseholdID
	if _, err := d.server.store.SetHouseholdJellyfinUser(context.Background(), householdID, "u1"); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	event := func(id int, title, downloadID, kind string) string {
		data, _ := json.Marshal(map[string]any{"id": id, "movieId": 7, "sourceTitle": title, "date": old,
			"downloadId": downloadID, "eventType": kind})
		return string(data)
	}
	gone, queued, noID := event(1, "Gone", "AAA", "grabbed"), event(2, "Queued", "BBB", "grabbed"), event(3, "No.Id", "", "grabbed")
	history := func(events ...string) {
		radarr.set("GET /api/v3/history", `{"records":[`+strings.Join(events, ",")+`]}`)
		radarr.set("GET /api/v3/history/since", `[`+strings.Join(events, ",")+`]`)
	}
	history(gone, queued, noID)
	queue := func(total int) {
		radarr.set("GET /api/v3/queue", fmt.Sprintf(`{"totalRecords":%d,"records":[
			{"movieId":7,"downloadId":"bbb","title":"Queued","trackedDownloadState":"importPending",
				"trackedDownloadStatus":"warning","errorMessage":"Blocked"},
			{"movieId":0,"title":"no id"}]}`, total))
	}
	queue(2)
	expect := func(want ...string) {
		t.Helper()
		d.alex.call("POST", "/api/v1/admin/library/sync", nil, 200, nil)
		var downloads []store.Download
		d.alex.call("GET", "/api/v1/downloads", nil, 200, &downloads)
		states := map[string]string{}
		for _, download := range downloads {
			states[download.ReleaseTitle] = download.State
		}
		for i, title := range []string{"Gone", "Queued", "No.Id"} {
			if states[title] != want[i] {
				t.Fatalf("%s is %q, want %q (%v)", title, states[title], want[i], states)
			}
		}
	}

	// A queue that fails or does not fit in one page changes nothing.
	radarr.setStatus("GET /api/v3/queue", 500)
	expect("downloading", "downloading", "downloading")
	radarr.setStatus("GET /api/v3/queue", 0)
	queue(501)
	expect("downloading", "downloading", "downloading")

	queue(2)
	expect("unknown", "downloading", "downloading")

	// It comes back to the queue, then gets its import.
	radarr.set("GET /api/v3/queue", `{"records":[{"movieId":7,"downloadId":"aaa","title":"Gone"}]}`)
	expect("downloading", "unknown", "unknown")
	radarr.set("GET /api/v3/queue", `{"records":[]}`)
	expect("unknown", "unknown", "unknown")
	history(gone, queued, noID, event(4, "Gone", "AAA", "downloadFolderImported"), event(5, "Queued", "BBB", "downloadFailed"))
	expect("imported", "failed", "unknown")
}

func TestProwlarrGrabLinkedByName(t *testing.T) {
	prowlarr, prowlarrConfig := newFakeTool(t)
	d := newDownloadTest(t, config.Settings{Prowlarr: prowlarrConfig})
	first := d.add(t, "movie", "Other", nil)
	householdID := mediaByID(t, d.server, first.ID).HouseholdID
	if _, err := d.server.store.SetHouseholdJellyfinUser(context.Background(), householdID, "u1"); err != nil {
		t.Fatal(err)
	}
	prowlarr.set("GET /api/v1/history", `{"records":[{"id":1,"eventType":"releaseGrabbed","successful":true,
		"date":"`+time.Now().UTC().Format(time.RFC3339)+`","data":{"grabTitle":"Severance.S02E03.1080p"}}]}`)
	sync := func() store.Download {
		t.Helper()
		d.alex.call("POST", "/api/v1/admin/library/sync", nil, 200, nil)
		var downloads []store.Download
		d.alex.call("GET", "/api/v1/downloads", nil, 200, &downloads)
		if len(downloads) != 1 {
			t.Fatalf("downloads: %+v", downloads)
		}
		return downloads[0]
	}
	if download := sync(); download.MediaID != nil {
		t.Fatalf("linked without a title: %+v", download)
	}
	show := d.add(t, "show", "Severance", nil)
	download := sync()
	if download.MediaID == nil || *download.MediaID != show.ID || download.Kind != "show" ||
		download.Season == nil || *download.Season != 2 || download.Episode == nil || *download.Episode != 3 {
		t.Fatalf("not linked: %+v", download)
	}
	// Unlinked by hand stays so.
	d.alex.call("PUT", "/api/v1/downloads/"+download.ID.Hex()+"/link", map[string]any{"mediaId": nil}, 200, nil)
	if download := sync(); download.MediaID != nil {
		t.Fatalf("linked again: %+v", download)
	}
}
