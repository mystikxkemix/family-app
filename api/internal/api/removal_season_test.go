package api

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"familyapp/internal/arr"
	"familyapp/internal/store"
)

// severanceSeasons is Severance as Sonarr has it, with fields the app does not
// know: they must come back as they were.
const severanceSeasons = `{"id":10,"title":"Severance","year":2022,"tvdbId":371980,"monitored":true,` +
	`"unknown":{"big":9007199254740993,"ratio":1.50},"seasons":[` +
	`{"seasonNumber":0,"monitored":true},` +
	`{"seasonNumber":1,"monitored":true,"statistics":{"sizeOnDisk":12345678901234567}},` +
	`{"seasonNumber":2,"monitored":true}],` +
	`"statistics":{"episodeFileCount":4,"episodeCount":4}}`

const seasonCancel = "DELETE queue/bulk?blocklist=false&removeFromClient=true "

// newSeasonSetup adds a special to Severance, downloads of its seasons and the
// Jellyfin episodes.
func newSeasonSetup(t *testing.T) *removalSetup {
	t.Helper()
	setup := newRemovalSetup(t)
	setup.sonarr.do(func() {
		setup.sonarr.titles[10] = severanceSeasons
		setup.sonarr.files[30] = removalFile{title: 10, season: 0, name: "s00e01.mkv", size: 3}
		setup.sonarr.queue = map[int]int{601: 10, 602: 10, 603: 10, 604: 10}
		setup.sonarr.seasonQueue = map[int]removalDownload{
			601: {1, "one"}, 602: {1, "one"}, 603: {2, "two"}, 604: {-1, "unknown"},
		}
	})
	setup.jellyfin.mu.Lock()
	setup.jellyfin.episodes = map[string]string{
		"e11": `{"Id":"e11","Type":"Episode","SeriesId":"s1","ParentIndexNumber":1,"IndexNumber":32}`,
		"e21": `{"Id":"e21","Type":"Episode","SeriesId":"s1","ParentIndexNumber":2,"IndexNumber":31}`,
	}
	setup.jellyfin.mu.Unlock()
	return setup
}

// removeSeason asks to remove one season and wants this status and error code.
func (s *removalSetup) removeSeason(media store.Media, season int, token string, removeFromList bool, status int, code string) removalAnswer {
	s.admin.t.Helper()
	var answer struct {
		removalAnswer
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	s.admin.call("POST", removalPath(media, "delete"),
		map[string]any{"token": token, "season": season, "removeFromList": removeFromList}, status, &answer)
	if code != "" && answer.Code != code && answer.Error != code {
		s.admin.t.Fatalf("want error %s, got %+v", code, answer)
	}
	return answer.removalAnswer
}

// changes are the calls that changed something.
func changes(calls []string) []string {
	return slices.DeleteFunc(calls, func(call string) bool { return strings.HasPrefix(call, "GET") })
}

// seasonToken is the preview token of a season.
func seasonToken(t *testing.T, preview removalPreview, season int) string {
	t.Helper()
	for _, entry := range preview.Seasons {
		if entry.Season != nil && *entry.Season == season && entry.Token != "" {
			return entry.Token
		}
	}
	t.Fatalf("no token for season %d: %+v", season, preview.Seasons)
	return ""
}

// sortCancel puts the ids of a queue cancel in order: they come from a map.
func sortCancel(calls []string) []string {
	for i, call := range calls {
		if body, found := strings.CutPrefix(call, seasonCancel); found {
			var request struct {
				IDs []int `json:"ids"`
			}
			_ = json.Unmarshal([]byte(body), &request)
			slices.Sort(request.IDs)
			sorted, _ := json.Marshal(request)
			calls[i] = seasonCancel + string(sorted)
		}
	}
	return calls
}

// monitoredSeasons reads the series as Sonarr has it now.
func (f *removalTool) monitoredSeasons(t *testing.T) (string, map[int]bool) {
	t.Helper()
	var raw string
	f.do(func() { raw = f.titles[10] })
	var series struct {
		Seasons []struct {
			SeasonNumber int
			Monitored    bool
		}
	}
	if err := json.Unmarshal([]byte(raw), &series); err != nil {
		t.Fatal(err)
	}
	monitored := map[int]bool{}
	for _, season := range series.Seasons {
		monitored[season.SeasonNumber] = season.Monitored
	}
	return raw, monitored
}

func arrFile(id int, size int64) arr.DiskFile {
	return arr.DiskFile{ID: id, Size: size}
}

func TestSeasonPreview(t *testing.T) {
	setup := newSeasonSetup(t)
	preview := setup.preview(setup.severance)
	if preview.Files != 4 || preview.Downloads != 3 || len(preview.Seasons) != 3 {
		t.Fatalf("preview: %+v", preview)
	}
	tokens := map[string]bool{preview.Token: true}
	for i, want := range []struct {
		season, files, downloads int
		size                     int64
	}{{0, 1, 0, 3}, {1, 2, 1, 11}, {2, 1, 1, 7}} {
		got := preview.Seasons[i]
		if *got.Season != want.season || got.Files != want.files || got.Downloads != want.downloads || got.Size != want.size || got.Token == "" {
			t.Fatalf("season %d: %+v", want.season, got)
		}
		tokens[got.Token] = true
	}
	if len(tokens) != 4 {
		t.Fatalf("tokens must differ: %+v", preview)
	}

	// The show token is the one of the files, as before the seasons had theirs.
	target := removalTarget{tool: toolSonarr}
	target.title.ID = 10
	target.files = append(target.files, arrFile(30, 3), arrFile(31, 7), arrFile(32, 5), arrFile(33, 6))
	if preview.Token != target.token() {
		t.Fatal("the show token changed")
	}

	// A file without a season: it cannot be chosen.
	unknown := previewOf(&removalTarget{tool: toolSonarr, files: append(target.files[:0:0], arrFile(1, 1))}, nil, false)
	encoded, _ := json.Marshal(unknown.Seasons)
	if string(encoded) != `[{"season":null,"files":1,"size":1,"downloads":0}]` {
		t.Fatalf("unknown season: %s", encoded)
	}
}

func TestRemoveOneSeason(t *testing.T) {
	setup := newSeasonSetup(t)
	token := seasonToken(t, setup.preview(setup.severance), 1)
	// Other seasons change: the token of season 1 stays good.
	setup.sonarr.do(func() { setup.sonarr.files[34] = removalFile{title: 10, season: 2, name: "s02e02.mkv", size: 9} })
	setup.sonarr.taken()

	answer := setup.removeSeason(setup.severance, 1, token, false, 200, "")
	calls := sortCancel(changes(setup.sonarr.taken()))
	if len(calls) != 3 || !strings.HasPrefix(calls[0], "PUT series/10 ") {
		t.Fatalf("calls: %q", calls)
	}
	wantCalls(t, calls[1:],
		seasonCancel+`{"ids":[601,602]}`,
		`DELETE episodefile/bulk {"episodeFileIds":[32,33]}`,
	)
	raw, monitored := setup.sonarr.monitoredSeasons(t)
	if !maps.Equal(monitored, map[int]bool{0: true, 1: false, 2: true}) {
		t.Fatalf("monitored: %v", monitored)
	}
	for _, kept := range []string{`"big":9007199254740993`, `"ratio":1.50`, `"sizeOnDisk":12345678901234567`, `"monitored":true,"seasons"`} {
		if !strings.Contains(raw, kept) {
			t.Fatalf("%s is lost: %s", kept, raw)
		}
	}
	setup.sonarr.do(func() {
		files := slices.Sorted(maps.Keys(setup.sonarr.files))
		queue := slices.Sorted(maps.Keys(setup.sonarr.queue))
		if !slices.Equal(files, []int{30, 31, 34}) || !slices.Equal(queue, []int{603, 604}) {
			t.Fatalf("other seasons: files %v queue %v", files, queue)
		}
	})
	media := answer.Media
	if answer.RemovedFromList || media == nil || media.Library == nil || media.Library.State != store.LibraryInJellyfin ||
		!media.Jellyfin.Available || media.JellyfinItemID != "s1" {
		t.Fatalf("answer: %+v", answer)
	}

	setup.jellyfin.mu.Lock()
	news := slices.Clone(setup.jellyfin.news)
	setup.jellyfin.mu.Unlock()
	wantCalls(t, news, `{"Updates":[{"Path":"/shows/Severance","UpdateType":"Modified"}]}`)
	// The show stays visible, the episodes Jellyfin still lists do not.
	if setup.server.removed.has("s1") || !setup.server.removed.has("e11") || setup.server.removed.has("e21") {
		t.Fatal("wrong hidden items")
	}
	var episodes episodesResponse
	setup.admin.call("GET", "/api/v1/watchlist/"+setup.severance.ID.Hex()+"/episodes?season=1", nil, 200, &episodes)
	for _, episode := range episodes.Episodes {
		if episode.State == episodeReady {
			t.Fatalf("season 1 still ready: %+v", episodes)
		}
	}
	var downloads mediaDownloads
	setup.admin.call("GET", "/api/v1/watchlist/"+setup.severance.ID.Hex()+"/downloads", nil, 200, &downloads)
	if len(downloads.Files) != 3 {
		t.Fatalf("files: %+v", downloads.Files)
	}
	setup.jellyfin.mu.Lock()
	delete(setup.jellyfin.episodes, "e11")
	setup.jellyfin.mu.Unlock()
	for deadline := time.Now().Add(5 * time.Second); setup.server.removed.has("e11"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the episode is still hidden after Jellyfin dropped it")
		}
	}

	// The same token does not work twice.
	setup.removeSeason(setup.severance, 1, token, false, 409, "files_changed")
	wantCalls(t, changes(setup.sonarr.taken()))
}

func TestRemoveSpecialsThenEveryFile(t *testing.T) {
	setup := newSeasonSetup(t)
	setup.sonarr.do(func() { setup.sonarr.queue = map[int]int{} })
	preview := setup.preview(setup.severance)
	setup.sonarr.taken()
	setup.removeSeason(setup.severance, 0, seasonToken(t, preview, 0), false, 200, "")
	calls := changes(setup.sonarr.taken())
	if len(calls) != 2 || calls[1] != `DELETE episodefile/bulk {"episodeFileIds":[30]}` {
		t.Fatalf("calls: %q", calls)
	}
	if _, monitored := setup.sonarr.monitoredSeasons(t); monitored[0] || !monitored[1] || !monitored[2] {
		t.Fatalf("monitored: %v", monitored)
	}

	// The last files: the show is not said to be available anymore.
	setup.removeSeason(setup.severance, 1, seasonToken(t, preview, 1), false, 200, "")
	// Sonarr counts its files.
	setup.sonarr.do(func() {
		setup.sonarr.titles[10] = strings.Replace(setup.sonarr.titles[10], `"episodeFileCount":4`, `"episodeFileCount":0`, 1)
	})
	answer := setup.removeSeason(setup.severance, 2, seasonToken(t, preview, 2), false, 200, "")
	media := answer.Media
	if media == nil || media.Jellyfin.Available || media.Library.State == store.LibraryInJellyfin ||
		media.Library.State == store.LibraryDownloaded || media.Library.Episodes.Downloaded != 0 {
		t.Fatalf("answer: %+v library %+v", media, media.Library)
	}
}

func TestSeasonRemovalRefusals(t *testing.T) {
	setup := newSeasonSetup(t)
	preview := setup.preview(setup.severance)
	one, two := seasonToken(t, preview, 1), seasonToken(t, preview, 2)
	setup.sonarr.taken()

	// A token only works for what it was made for.
	setup.removeSeason(setup.severance, 1, preview.Token, false, 409, "files_changed")
	setup.removeSeason(setup.severance, 1, two, false, 409, "files_changed")
	setup.expect(setup.severance, one, false, 409, "files_changed")
	// A season without files.
	setup.removeSeason(setup.severance, 7, one, false, 409, "files_changed")
	// Bad requests.
	setup.removeSeason(setup.severance, -1, one, false, 400, "")
	setup.removeSeason(setup.severance, 1, one, true, 400, "")
	setup.removeSeason(setup.arrival, 1, one, false, 400, "")
	stranger := strangerClient(t, setup.server, setup.base)
	stranger.call("POST", removalPath(setup.severance, "delete"), map[string]any{"token": one, "season": 1, "removeFromList": false}, 403, nil)
	// A new file in the season.
	setup.sonarr.do(func() { setup.sonarr.files[35] = removalFile{title: 10, season: 1, name: "s01e03.mkv", size: 1} })
	setup.removeSeason(setup.severance, 1, one, false, 409, "files_changed")

	// A download with this season and another one, or an unknown one.
	for _, other := range []int{2, -1} {
		setup.sonarr.do(func() { setup.sonarr.seasonQueue[602] = removalDownload{other, "one"} })
		fresh := seasonToken(t, setup.preview(setup.severance), 1)
		setup.removeSeason(setup.severance, 1, fresh, false, 409, "shared_download")
	}
	wantCalls(t, changes(setup.sonarr.taken()))
	wantCalls(t, changes(setup.radarr.taken()))
	if _, monitored := setup.sonarr.monitoredSeasons(t); !monitored[1] {
		t.Fatal("the season must stay monitored")
	}
}

func TestSeasonRemovalFailure(t *testing.T) {
	setup := newSeasonSetup(t)
	token := seasonToken(t, setup.preview(setup.severance), 1)
	for _, mode := range []*bool{&setup.sonarr.failDelete, &setup.sonarr.keepFiles} {
		setup.sonarr.do(func() { *mode = true })
		setup.removeSeason(setup.severance, 1, token, false, 502, "files_not_deleted")
		setup.sonarr.do(func() { *mode = false })
	}
	// A retry works, and does not write the series again.
	setup.sonarr.taken()
	setup.removeSeason(setup.severance, 1, token, false, 200, "")
	wantCalls(t, changes(setup.sonarr.taken()), `DELETE episodefile/bulk {"episodeFileIds":[32,33]}`)
}
