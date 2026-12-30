package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"familyapp/internal/arr"
	"familyapp/internal/config"
	"familyapp/internal/store"
)

// removalTool is a Radarr (resource "movie") or Sonarr ("series") that
// deletes, and writes down the order of the calls about files.
type removalTool struct {
	mu     sync.Mutex
	titles map[int]string
	files  map[int]removalFile
	queue  map[int]int // queue record id → title id
	// seasonQueue gives a queue record its season and download id. Without it
	// a record has no season, and the download of its title.
	seasonQueue map[int]removalDownload
	recycleBin  string
	// failDelete refuses the file deletions, keepFiles accepts them and
	// deletes nothing, allFiles ignores the title filter.
	failDelete, keepFiles, allFiles, failRemove bool
	calls                                       []string
}

type removalDownload struct {
	season int // -1: unknown
	id     string
}

type removalFile struct {
	title, season int
	name          string
	size          int64
}

func (f *removalTool) do(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *removalTool) taken() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	calls := f.calls
	f.calls = nil
	return calls
}

// deletions are the calls that changed something.
func deletions(calls []string) []string {
	return slices.DeleteFunc(calls, func(call string) bool { return !strings.HasPrefix(call, "DELETE") })
}

func newRemovalTool(t *testing.T, resource string, titles map[int]string, files map[int]removalFile) (*removalTool, config.ArrConfig) {
	t.Helper()
	fake := &removalTool{titles: titles, files: files, queue: map[int]int{}}
	fileResource, owner := "moviefile", "movieId"
	if resource == "series" {
		fileResource, owner = "episodefile", "seriesId"
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		path := strings.TrimPrefix(r.URL.Path, "/api/v3/")
		body, _ := io.ReadAll(r.Body)
		call := r.Method + " " + path
		if r.URL.RawQuery != "" {
			call += "?" + r.URL.RawQuery
		}
		if len(body) > 0 {
			call += " " + string(body)
		}
		if r.Method != http.MethodGet || path == fileResource || strings.HasPrefix(path, resource+"/") {
			fake.calls = append(fake.calls, call)
		}
		switch {
		case r.Method == http.MethodGet && path == resource:
			list := []string{}
			for _, title := range fake.titles {
				list = append(list, title)
			}
			_, _ = w.Write([]byte("[" + strings.Join(list, ",") + "]"))
		case r.Method == http.MethodGet && path == fileResource:
			wanted, _ := strconv.Atoi(r.URL.Query().Get(owner))
			list := []map[string]any{}
			for id, file := range fake.files {
				if file.title == wanted || fake.allFiles {
					list = append(list, map[string]any{"id": id, owner: file.title, "seasonNumber": file.season,
						"relativePath": "Folder/" + file.name, "path": "/media/secret/" + file.name, "size": file.size})
				}
			}
			slices.SortFunc(list, func(a, b map[string]any) int { return a["id"].(int) - b["id"].(int) })
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodGet && path == "queue":
			records := []map[string]any{}
			for id, title := range fake.queue {
				record := map[string]any{"id": id, owner: title, "downloadId": "pack-" + strconv.Itoa(title), "status": "downloading"}
				if download, found := fake.seasonQueue[id]; found {
					record["downloadId"] = download.id
					if download.season >= 0 {
						record["seasonNumber"] = download.season
					}
				}
				records = append(records, record)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"totalRecords": len(records), "records": records})
		case r.Method == http.MethodGet && path == "episode":
			list := []map[string]any{}
			for id, file := range fake.files {
				list = append(list, map[string]any{"id": id + 1000, "seasonNumber": file.season, "episodeNumber": id,
					"episodeFileId": id, "hasFile": true})
			}
			_ = json.NewEncoder(w).Encode(list)
		case r.Method == http.MethodGet && strings.HasPrefix(path, resource+"/"):
			id, _ := strconv.Atoi(strings.TrimPrefix(path, resource+"/"))
			_, _ = w.Write([]byte(fake.titles[id]))
		case r.Method == http.MethodPut && strings.HasPrefix(path, resource+"/"):
			id, _ := strconv.Atoi(strings.TrimPrefix(path, resource+"/"))
			fake.titles[id] = string(body)
			w.WriteHeader(http.StatusAccepted)
		case r.Method == http.MethodGet && path == "config/mediamanagement":
			_ = json.NewEncoder(w).Encode(map[string]string{"recycleBin": fake.recycleBin})
		case r.Method == http.MethodGet && path == "history":
			_, _ = w.Write([]byte(`{"records":[]}`))
		case r.Method == http.MethodGet && path == "history/since":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodDelete && path == "queue/bulk":
			var request struct{ IDs []int }
			_ = json.Unmarshal(body, &request)
			for _, id := range request.IDs {
				delete(fake.queue, id)
			}
		case r.Method == http.MethodDelete && strings.HasPrefix(path, fileResource+"/"):
			if fake.failDelete {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"message":"read-only file system"}`))
				return
			}
			if fake.keepFiles {
				return
			}
			if path == fileResource+"/bulk" {
				var request struct{ EpisodeFileIDs []int }
				_ = json.Unmarshal(body, &request)
				for _, id := range request.EpisodeFileIDs {
					delete(fake.files, id)
				}
				return
			}
			id, _ := strconv.Atoi(strings.TrimPrefix(path, fileResource+"/"))
			delete(fake.files, id)
		case r.Method == http.MethodDelete && strings.HasPrefix(path, resource+"/"):
			if fake.failRemove {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			id, _ := strconv.Atoi(strings.TrimPrefix(path, resource+"/"))
			delete(fake.titles, id)
		default:
			t.Errorf("unexpected %s", call)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return fake, config.ArrConfig{URL: server.URL, APIKey: "arr-key"}
}

// removalJellyfin has items with a path, and keeps the news it was sent.
type removalJellyfin struct {
	mu    sync.Mutex
	items map[string]string
	// episodes are the episodes of the show s1.
	episodes map[string]string
	news     []string
}

func newRemovalJellyfin(t *testing.T) (*removalJellyfin, config.JellyfinConfig) {
	t.Helper()
	fake := &removalJellyfin{items: map[string]string{
		"m1": `{"Id":"m1","Name":"Arrival","Type":"Movie","ProductionYear":2016,"Path":"/films/Arrival/a.mkv","ProviderIds":{"Tmdb":"329865"},"UserData":{"Played":true}}`,
		"s1": `{"Id":"s1","Name":"Severance","Type":"Series","ProductionYear":2022,"Path":"/shows/Severance","ProviderIds":{"Tvdb":"371980"},"UserData":{"Played":true}}`,
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/Items":
			query := r.URL.Query()
			list := []string{}
			if query.Get("Ids") != "" {
				for id, episode := range fake.episodes {
					if slices.Contains(strings.Split(query.Get("Ids"), ","), id) {
						list = append(list, episode)
					}
				}
			}
			for id, item := range fake.items {
				wanted := query.Get("IncludeItemTypes") != "Episode" && query.Get("userId") == "u1"
				if ids := query.Get("Ids"); ids != "" {
					wanted = slices.Contains(strings.Split(ids, ","), id)
				}
				if wanted {
					list = append(list, item)
				}
			}
			_, _ = w.Write([]byte(`{"Items":[` + strings.Join(list, ",") + `],"TotalRecordCount":` + strconv.Itoa(len(list)) + `}`))
		case r.Method == http.MethodGet && r.URL.Path == "/Shows/s1/Episodes":
			list := []string{}
			for _, episode := range fake.episodes {
				list = append(list, episode)
			}
			_, _ = w.Write([]byte(`{"Items":[` + strings.Join(list, ",") + `]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/Shows/NextUp":
			_, _ = w.Write([]byte(`{"Items":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/Library/Media/Updated":
			body, _ := io.ReadAll(r.Body)
			fake.news = append(fake.news, string(body))
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/System/Info":
			_, _ = w.Write([]byte(`{"Version":"12.4.0"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/Users":
			_, _ = w.Write([]byte(`[{"Id":"u1","Name":"Home"}]`))
		default:
			t.Errorf("unexpected Jellyfin %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return fake, config.JellyfinConfig{URL: server.URL, APIKey: "jf-key"}
}

type removalSetup struct {
	server                    *Server
	base                      string
	admin                     *client
	radarr, sonarr            *removalTool
	jellyfin                  *removalJellyfin
	arrival, tenet, severance store.Media
}

func newRemovalSetup(t *testing.T) *removalSetup {
	t.Helper()
	poll := jellyfinGonePoll
	jellyfinGonePoll = 10 * time.Millisecond
	t.Cleanup(func() { jellyfinGonePoll = poll })

	setup := &removalSetup{}
	radarr, radarrConfig := newRemovalTool(t, "movie", map[int]string{
		1: `{"id":1,"title":"Arrival","year":2016,"tmdbId":329865,"hasFile":true,"monitored":true}`,
		2: `{"id":2,"title":"Tenet","year":2020,"tmdbId":577922,"hasFile":true,"monitored":true}`,
	}, map[int]removalFile{
		11: {title: 1, name: "a.mkv", size: 100},
		12: {title: 1, name: "a-part2.mkv", size: 20},
		21: {title: 2, name: "t.mkv", size: 300},
	})
	sonarr, sonarrConfig := newRemovalTool(t, "series", map[int]string{
		10: `{"id":10,"title":"Severance","year":2022,"tvdbId":371980,"monitored":true,"statistics":{"episodeFileCount":3,"episodeCount":3}}`,
	}, map[int]removalFile{
		31: {title: 10, season: 2, name: "s02e01.mkv", size: 7},
		32: {title: 10, season: 1, name: "s01e01.mkv", size: 5},
		33: {title: 10, season: 1, name: "s01e02.mkv", size: 6},
	})
	jellyfinFake, jellyfinConfig := newRemovalJellyfin(t)
	setup.radarr, setup.sonarr, setup.jellyfin = radarr, sonarr, jellyfinFake
	server, httpServer := newTestServerWith(t, Options{SessionTTL: time.Hour, Admin: testAdmin,
		Settings: config.Settings{Jellyfin: jellyfinConfig, Radarr: radarrConfig, Sonarr: sonarrConfig}})
	setup.server, setup.base = server, httpServer.URL
	setup.admin = signUp(t, server, httpServer.URL)
	add := func(kind, title, id string, value int, out *store.Media) {
		setup.admin.call("POST", "/api/v1/watchlist", map[string]any{"kind": kind, "title": title, "externalIds": map[string]int{id: value}}, 201, out)
	}
	add("movie", "Arrival", "tmdb", 329865, &setup.arrival)
	add("movie", "Tenet", "tmdb", 577922, &setup.tenet)
	add("show", "Severance", "tvdb", 371980, &setup.severance)
	setup.admin.call("PUT", "/api/v1/admin/jellyfin/household", map[string]string{"jellyfinUserId": "u1"}, 200, nil)
	setup.sync()
	return setup
}

func (s *removalSetup) sync() {
	s.admin.call("POST", "/api/v1/admin/library/sync", nil, 200, nil)
}

func removalPath(media store.Media, action string) string {
	return "/api/v1/watchlist/" + media.ID.Hex() + "/files/" + action
}

func (s *removalSetup) preview(media store.Media) removalPreview {
	var preview removalPreview
	s.admin.call("GET", removalPath(media, "removal"), nil, 200, &preview)
	return preview
}

// expect removes the files and wants this answer status and error code.
func (s *removalSetup) expect(media store.Media, token string, removeFromList bool, status int, code string) removalAnswer {
	s.admin.t.Helper()
	var answer struct {
		removalAnswer
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	s.admin.call("POST", removalPath(media, "delete"), map[string]any{"token": token, "removeFromList": removeFromList}, status, &answer)
	if code != "" && answer.Code != code && answer.Error != code {
		s.admin.t.Fatalf("want error %s, got %+v", code, answer)
	}
	return answer.removalAnswer
}

func wantCalls(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("calls:\n got %q\nwant %q", got, want)
	}
}

func TestRemovalIsForAdmins(t *testing.T) {
	setup := newRemovalSetup(t)
	stranger := strangerClient(t, setup.server, setup.base)
	stranger.call("GET", removalPath(setup.arrival, "removal"), nil, 403, nil)
	stranger.call("POST", removalPath(setup.arrival, "delete"), map[string]any{"token": "x", "removeFromList": true}, 403, nil)
	wantCalls(t, deletions(setup.radarr.taken()))
}

func TestRemoveMovieAndKeepItListed(t *testing.T) {
	setup := newRemovalSetup(t)
	setup.radarr.do(func() { setup.radarr.queue = map[int]int{501: 1, 502: 1, 503: 2} })

	preview := setup.preview(setup.arrival)
	if preview.Tool != toolRadarr || preview.Title != "Arrival" || preview.Year != 2016 || preview.Files != 2 || preview.Size != 120 ||
		!slices.Equal(preview.Names, []string{"a.mkv", "a-part2.mkv"}) || preview.Seasons == nil || len(preview.Seasons) != 0 ||
		preview.Downloads != 1 || preview.RecycleBin || preview.Token == "" {
		t.Fatalf("preview: %+v", preview)
	}
	setup.radarr.taken()
	answer := setup.expect(setup.arrival, preview.Token, false, 200, "")
	calls := setup.radarr.taken()
	// The queue records come from a map: their order is free.
	cancel := "DELETE queue/bulk?blocklist=false&removeFromClient=true "
	if len(calls) > 1 && calls[1] == cancel+`{"ids":[502,501]}` {
		calls[1] = cancel + `{"ids":[501,502]}`
	}
	wantCalls(t, calls,
		"GET moviefile?movieId=1",
		cancel+`{"ids":[501,502]}`,
		"DELETE moviefile/11",
		"DELETE moviefile/12",
		"GET moviefile?movieId=1",
		"DELETE movie/1?addImportExclusion=false&deleteFiles=true",
	)
	setup.radarr.do(func() {
		if _, ok := setup.radarr.files[21]; !ok || len(setup.radarr.files) != 1 || len(setup.radarr.queue) != 1 {
			t.Fatalf("the other movie must stay: %v %v", setup.radarr.files, setup.radarr.queue)
		}
	})

	check := func(media *store.Media) {
		t.Helper()
		if media.Library == nil || media.Library.State != store.LibraryNone || media.Library.Tool != "" ||
			media.Jellyfin == nil || media.Jellyfin.Available || media.Status != store.MediaStatusWatched {
			t.Fatalf("kept title: %+v library %+v jellyfin %+v", media, media.Library, media.Jellyfin)
		}
	}
	if answer.RemovedFromList || answer.Media == nil || answer.Media.JellyfinItemID != "" {
		t.Fatalf("answer: %+v", answer)
	}
	check(answer.Media)
	// Jellyfin still lists the movie: a sync must not bring it back.
	setup.sync()
	stored := mediaByID(t, setup.server, setup.arrival.ID)
	check(&stored)
	setup.jellyfin.mu.Lock()
	news := slices.Clone(setup.jellyfin.news)
	delete(setup.jellyfin.items, "m1")
	setup.jellyfin.mu.Unlock()
	wantCalls(t, news, `{"Updates":[{"Path":"/films/Arrival/a.mkv","UpdateType":"Deleted"}]}`)
	for deadline := time.Now().Add(5 * time.Second); setup.server.removed.has("m1"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the item is still hidden after Jellyfin dropped it")
		}
	}
	setup.sync()
	stored = mediaByID(t, setup.server, setup.arrival.ID)
	check(&stored)
	if tenet := mediaByID(t, setup.server, setup.tenet.ID); tenet.Library.State != store.LibraryDownloading {
		t.Fatalf("other title: %+v", tenet.Library)
	}
}

func TestRemoveShowAndFromList(t *testing.T) {
	setup := newRemovalSetup(t)
	setup.sonarr.do(func() { setup.sonarr.recycleBin = "/media/bin" })
	preview := setup.preview(setup.severance)
	encoded, _ := json.Marshal(preview)
	if preview.Tool != toolSonarr || preview.Files != 3 || preview.Size != 18 || len(preview.Names) != 0 || preview.Names == nil ||
		len(preview.Seasons) != 2 || *preview.Seasons[0].Season != 1 || preview.Seasons[0].Files != 2 || preview.Seasons[0].Size != 11 ||
		*preview.Seasons[1].Season != 2 || !preview.RecycleBin || strings.Contains(string(encoded), "/media") {
		t.Fatalf("preview: %s", encoded)
	}
	setup.sonarr.taken()
	answer := setup.expect(setup.severance, preview.Token, true, 200, "")
	wantCalls(t, setup.sonarr.taken(),
		"GET episodefile?seriesId=10",
		`DELETE episodefile/bulk {"episodeFileIds":[31,32,33]}`,
		"GET episodefile?seriesId=10",
		"DELETE series/10?addImportListExclusion=false&deleteFiles=true",
	)
	if !answer.RemovedFromList || answer.Media != nil {
		t.Fatalf("answer: %+v", answer)
	}
	// Someone adds it again in Sonarr, and Jellyfin still has it: not imported.
	setup.sonarr.do(func() {
		setup.sonarr.titles[12] = `{"id":12,"title":"Severance","year":2022,"tvdbId":371980,"monitored":true}`
	})
	setup.sync()
	listed := watchlistByTitle(t, setup.admin)
	if _, back := listed["Severance"]; back || len(listed) != 2 {
		t.Fatalf("watchlist: %v", listed)
	}
}

func TestRemovalRefusals(t *testing.T) {
	setup := newRemovalSetup(t)
	preview := setup.preview(setup.arrival)
	setup.radarr.taken()

	// The files changed since the preview.
	setup.radarr.do(func() { setup.radarr.files[13] = removalFile{title: 1, name: "new.mkv", size: 1} })
	setup.expect(setup.arrival, preview.Token, true, 409, "files_changed")
	wantCalls(t, deletions(setup.radarr.taken()))
	setup.admin.call("POST", removalPath(setup.arrival, "delete"), map[string]any{"token": preview.Token}, 400, nil)

	// A tool that lists the files of other titles is not trusted.
	setup.radarr.do(func() { setup.radarr.allFiles = true })
	setup.admin.call("GET", removalPath(setup.arrival, "removal"), nil, 502, nil)
	setup.radarr.do(func() { setup.radarr.allFiles = false })

	// Same name, no shared id.
	for _, body := range []map[string]any{
		{"kind": "movie", "title": "Arrival", "year": 2016},
		{"kind": "movie", "title": "Tenet", "year": 2020, "externalIds": map[string]int{"tmdb": 1}},
	} {
		var other store.Media
		setup.admin.call("POST", "/api/v1/watchlist", body, 201, &other)
		setup.admin.call("GET", removalPath(other, "removal"), nil, 409, nil)
		setup.expect(other, preview.Token, true, 409, "not_in_library")
	}
	wantCalls(t, deletions(setup.radarr.taken()))
}

func TestRemovalFailure(t *testing.T) {
	setup := newRemovalSetup(t)
	preview := setup.preview(setup.arrival)
	for _, mode := range []*bool{&setup.radarr.failDelete, &setup.radarr.keepFiles} {
		setup.radarr.do(func() { *mode = true })
		setup.radarr.taken()
		setup.expect(setup.arrival, preview.Token, true, 502, "files_not_deleted")
		for _, call := range setup.radarr.taken() {
			if strings.HasPrefix(call, "DELETE movie/") {
				t.Fatalf("the movie must stay in Radarr: %s", call)
			}
		}
		setup.radarr.do(func() { *mode = false })
	}
	stored := mediaByID(t, setup.server, setup.arrival.ID)
	if stored.Library.State != store.LibraryInJellyfin || !stored.Jellyfin.Available {
		t.Fatalf("title: %+v", stored.Library)
	}

	// The files go but Radarr keeps the entry: an error, and a retry works.
	setup.radarr.do(func() { setup.radarr.failRemove = true })
	setup.expect(setup.arrival, preview.Token, true, 502, "")
	setup.radarr.do(func() { setup.radarr.failRemove = false })
	retry := setup.preview(setup.arrival)
	if retry.Files != 0 {
		t.Fatalf("retry preview: %+v", retry)
	}
	setup.radarr.taken()
	setup.expect(setup.arrival, retry.Token, true, 200, "")
	// No known file: the folder stays, it may hold files the preview did not show.
	wantCalls(t, deletions(setup.radarr.taken()), "DELETE movie/1?addImportExclusion=false&deleteFiles=false")
}

func TestLibraryCacheForgets(t *testing.T) {
	cache := &libraryCache{}
	before := cache.mark()
	cache.update(toolRadarr, func(data *toolData) {
		data.titles = []arr.LibraryTitle{{ID: 1}, {ID: 2}}
		data.queue = map[int][]arr.QueueItem{1: nil, 2: nil}
	})
	cache.forget(toolRadarr, 1)
	data := cache.get(toolRadarr)
	if len(data.titles) != 1 || data.titles[0].ID != 2 || len(data.queue) != 1 {
		t.Fatalf("cache: %+v", data)
	}
	// A read that started before the removal must not bring it back, a later
	// one may use the id again.
	if cache.keeps(toolRadarr, 1, before) || !cache.keeps(toolRadarr, 1, cache.mark()) || !cache.keeps(toolRadarr, 2, before) {
		t.Fatal("wrong tombstone")
	}
}
