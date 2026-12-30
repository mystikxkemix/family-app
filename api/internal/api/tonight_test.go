package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"familyapp/internal/config"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func init() {
	// Tests read the next episodes themselves (refreshDueShows), and want
	// Jellyfin read on every request.
	showAutoRefresh = false
	watchingTTL = 0
}

// day is a calendar day from today, in the default household time zone.
func day(offset int) string {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		panic(err)
	}
	return time.Now().In(paris).AddDate(0, 0, offset).Format("2006-01-02")
}

// scheduleTMDB is a TMDB that knows the schedule of a few shows.
type scheduleTMDB struct {
	mu sync.Mutex
	// shows: "/tv/1" or "/tv/1/season/2" → JSON; "fr:" prefixes French.
	shows  map[string]string
	broken map[string]bool
	calls  map[string]int
}

func (f *scheduleTMDB) set(path, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shows[path] = body
}

func (f *scheduleTMDB) called(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[path]
}

func newScheduleTMDB(t *testing.T) (*scheduleTMDB, *httptest.Server) {
	t.Helper()
	fake := &scheduleTMDB{shows: map[string]string{}, broken: map[string]bool{}, calls: map[string]int{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		fake.calls[r.URL.Path]++
		if fake.broken[r.URL.Path] {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		body, found := fake.shows[r.URL.Path]
		if french, ok := fake.shows["fr:"+r.URL.Path]; ok && r.URL.Query().Get("language") == "fr-FR" {
			body, found = french, true
		}
		if !found {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return fake, server
}

// showJSON is a TMDB show with an optional next episode.
func showJSON(status, date string, season, episode int, name string) string {
	next := "null"
	if date != "" {
		next = `{"air_date":"` + date + `","season_number":` + strconv.Itoa(season) + `,"episode_number":` + strconv.Itoa(episode) + `,"name":"` + name + `"}`
	}
	return `{"status":"` + status + `","next_episode_to_air":` + next + `}`
}

func addShow(c *client, title string, tmdbID int) store.Media {
	var media store.Media
	c.call("POST", "/api/v1/watchlist", map[string]any{"kind": "show", "title": title, "externalIds": map[string]int{"tmdb": tmdbID}}, 201, &media)
	return media
}

func titlesOf(list []store.Media) string {
	names := make([]string, len(list))
	for i, media := range list {
		names[i] = media.Title
	}
	return strings.Join(names, ",")
}

func TestNextEpisodes(t *testing.T) {
	matchDelay = time.Millisecond
	tmdbFake, tmdbServer := newScheduleTMDB(t)
	tmdbFake.set("/tv/1", showJSON("Returning Series", day(3), 2, 4, "The Return"))
	tmdbFake.set("fr:/tv/1", showJSON("Returning Series", day(3), 2, 4, "Le Retour"))
	tmdbFake.set("/tv/2", showJSON("Returning Series", day(-2), 1, 2, "Yesterday"))
	tmdbFake.set("/tv/3", showJSON("Canceled", "", 0, 0, ""))
	tmdbFake.set("/tv/4", showJSON("In Production", day(0), 3, 1, "Premiere"))
	tmdbFake.set("/tv/5", showJSON("Returning Series", day(10), 2, 5, "Later"))
	settings := config.Settings{TMDB: config.TMDBConfig{APIKey: "tmdb-key"}}
	server, httpServer := newTestServerWith(t, Options{SessionTTL: time.Hour, Admin: testAdmin, Settings: settings, TMDBBaseURL: tmdbServer.URL})
	alex := signUp(t, server, httpServer.URL)
	ctx := context.Background()

	soon := addShow(alex, "Soon", 1)
	past := addShow(alex, "Past", 2)
	ended := addShow(alex, "Ended", 3)
	premiere := addShow(alex, "Premiere", 4)
	later := addShow(alex, "Later", 5)
	gone := addShow(alex, "Gone", 404)
	server.refreshDueShows()

	list := func(query string) map[string]store.Media {
		var titles []store.Media
		alex.call("GET", "/api/v1/watchlist"+query, nil, 200, &titles)
		byTitle := map[string]store.Media{}
		for _, media := range titles {
			byTitle[media.Title] = media
		}
		return byTitle
	}
	got := list("")
	if next := got["Soon"].NextEpisode; next == nil || *next != (store.NextEpisode{Date: day(3), Season: 2, Episode: 4, Name: "The Return"}) {
		t.Fatalf("next episode: %+v", next)
	}
	if got["Past"].NextEpisode != nil || got["Past"].ShowStatus != "returning" {
		t.Fatalf("a past date must be hidden: %+v", got["Past"])
	}
	if got["Ended"].ShowStatus != "ended" || got["Ended"].NextEpisode != nil {
		t.Fatalf("canceled show: %+v", got["Ended"])
	}
	if got["Premiere"].NextEpisode == nil || got["Premiere"].ShowStatus != "returning" {
		t.Fatalf("today is still shown: %+v", got["Premiere"])
	}
	if got["Gone"].ShowStatus != "unknown" {
		t.Fatalf("unknown to TMDB: %+v", got["Gone"])
	}
	if next := list("?lang=fr-FR")["Soon"].NextEpisode; next == nil || next.Name != "Le Retour" {
		t.Fatalf("French name: %+v", next)
	}

	// Soonest first. A show watched by the family only returns for a new season.
	for _, media := range []store.Media{premiere, later} {
		alex.call("PATCH", "/api/v1/watchlist/"+media.ID.Hex(), map[string]string{"status": "watched"}, 200, nil)
	}
	var tonight tonightResponse
	alex.call("GET", "/api/v1/tonight", nil, 200, &tonight)
	if titlesOf(tonight.NextEpisodes) != "Premiere,Soon" || len(tonight.Continue) != 0 || tonight.Continue == nil || tonight.Ready == nil {
		t.Fatalf("tonight: %s %+v", titlesOf(tonight.NextEpisodes), tonight)
	}
	// Another household sees none of it.
	stranger := strangerClient(t, server, httpServer.URL)
	stranger.call("GET", "/api/v1/tonight", nil, 200, &tonight)
	if len(tonight.NextEpisodes) != 0 || len(tonight.Ready) != 0 {
		t.Fatalf("another household: %+v", tonight)
	}
	stranger.call("GET", "/api/v1/watchlist/"+soon.ID.Hex()+"/episodes", nil, 404, nil)

	// Refreshed once a day, ended shows every 30 days.
	calls := tmdbFake.called("/tv/2")
	server.refreshDueShows()
	if tmdbFake.called("/tv/2") != calls {
		t.Fatalf("read again too soon: %d", tmdbFake.called("/tv/2"))
	}
	server.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	tmdbFake.broken["/tv/1"] = true
	tmdbFake.set("/tv/2", showJSON("Returning Series", day(7), 1, 3, "Next week"))
	server.refreshDueShows()
	got = list("")
	// A failure keeps the old value and the others are still read.
	if got["Soon"].NextEpisode == nil || got["Past"].NextEpisode == nil || got["Past"].NextEpisode.Date != day(7) {
		t.Fatalf("after a failure: %+v / %+v", got["Soon"], got["Past"])
	}
	if tmdbFake.called("/tv/3") != 1 {
		t.Fatalf("an ended show was read after a day: %d", tmdbFake.called("/tv/3"))
	}
	server.now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	server.refreshDueShows()
	if tmdbFake.called("/tv/3") != 2 {
		t.Fatalf("an ended show after 30 days: %d", tmdbFake.called("/tv/3"))
	}

	// A new match drops what was read for the old one.
	if _, err := server.store.UpdateMedia(ctx, meOf(alex).Household.ID, past.ID, bson.M{"$set": bson.M{"externalIds.tmdb": 99}}); err != nil {
		t.Fatal(err)
	}
	if media := list("")["Past"]; media.NextEpisode != nil || media.ShowStatus != "" {
		t.Fatalf("stale schedule: %+v", media)
	}
	_, _ = ended, gone
}

// tonightJellyfin is a Jellyfin where each user watched different things.
type tonightJellyfin struct {
	mu sync.Mutex
	// library are the movies and shows.
	library []string
	// Per user.
	resume, nextUp, played map[string][]string
	// episodes: "series/user" → episodes of a show.
	episodes map[string][]string
	down     bool
	// legacy is a Jellyfin without /UserItems/Resume.
	legacy bool
}

func newTonightJellyfin(t *testing.T) (*tonightJellyfin, *httptest.Server) {
	t.Helper()
	fake := &tonightJellyfin{resume: map[string][]string{}, nextUp: map[string][]string{}, played: map[string][]string{}, episodes: map[string][]string{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if fake.down {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		query := r.URL.Query()
		user := query.Get("userId")
		items := func(list []string) {
			_, _ = w.Write([]byte(`{"Items":[` + strings.Join(list, ",") + `],"TotalRecordCount":` + strconv.Itoa(len(list)) + `}`))
		}
		series := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/Shows/"), "/Episodes")
		switch {
		case r.URL.Path == "/System/Info":
			_, _ = w.Write([]byte(`{"Version":"12.4.0"}`))
		case r.URL.Path == "/Users":
			_, _ = w.Write([]byte(`[{"Id":"u1","Name":"Home"},{"Id":"ua","Name":"Alex"},{"Id":"us","Name":"Sam"}]`))
		case r.URL.Path == "/UserItems/Resume" && !fake.legacy:
			if query.Get("MediaTypes") != "Video" {
				t.Errorf("resume without MediaTypes: %s", r.URL.RawQuery)
			}
			items(fake.resume[user])
		case fake.legacy && strings.HasPrefix(r.URL.Path, "/Users/") && strings.HasSuffix(r.URL.Path, "/Items/Resume"):
			items(fake.resume[strings.Split(r.URL.Path, "/")[2]])
		case r.URL.Path == "/Shows/NextUp":
			list := []string{}
			for _, item := range fake.nextUp[user] {
				if id := query.Get("seriesId"); id == "" || strings.Contains(item, `"SeriesId":"`+id+`"`) {
					list = append(list, item)
				}
			}
			items(list)
		case strings.HasSuffix(r.URL.Path, "/Episodes"):
			items(fake.episodes[series+"/"+user])
		case r.URL.Path == "/Items" && query.Get("IncludeItemTypes") == "Episode":
			items(fake.played[user])
		case r.URL.Path == "/Items" && !strings.Contains(query.Get("Filters"), "IsPlayed"):
			items(fake.library)
		case r.URL.Path == "/Items":
			items(nil)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return fake, server
}

// episodeJSON is a Jellyfin episode. progress is 0 to 100.
func episodeJSON(id, series string, season, episode, progress int, played bool, last string) string {
	data := `"Played":` + strconv.FormatBool(played)
	if progress > 0 {
		data += `,"PlaybackPositionTicks":1000,"PlayedPercentage":` + strconv.Itoa(progress)
	}
	if last != "" {
		data += `,"LastPlayedDate":"` + last + `"`
	}
	return `{"Id":"` + id + `","Name":"Name ` + id + `","Type":"Episode","SeriesId":"` + series + `","ParentIndexNumber":` + strconv.Itoa(season) +
		`,"IndexNumber":` + strconv.Itoa(episode) + `,"LocationType":"FileSystem","UserData":{` + data + `}}`
}

func movieJSON(id string, progress int, last string) string {
	return `{"Id":"` + id + `","Name":"` + id + `","Type":"Movie","UserData":{"PlaybackPositionTicks":1000,"PlayedPercentage":` + strconv.Itoa(progress) + `,"LastPlayedDate":"` + last + `"}}`
}

func watchNextIDs(list []watchNext) string {
	ids := make([]string, len(list))
	for i, next := range list {
		ids[i] = next.JellyfinItemID
	}
	return strings.Join(ids, ",")
}

// tonightHome is a household with three members, two of them with their own
// Jellyfin account, and a synced library.
type tonightHome struct {
	server         *Server
	base           string
	alex, sam, kim *client
	jellyfin       *tonightJellyfin
	show, movie    store.Media
}

func newTonightHome(t *testing.T, settings config.Settings, options Options) tonightHome {
	t.Helper()
	fake, jellyfinServer := newTonightJellyfin(t)
	fake.library = []string{
		`{"Id":"sh","Name":"Severance","Type":"Series","ProviderIds":{"Tmdb":"95396","Tvdb":"371980"},"DateCreated":"2026-01-01T00:00:00Z","UserData":{}}`,
		`{"Id":"mv","Name":"Arrival","Type":"Movie","ProviderIds":{"Tmdb":"329865"},"DateCreated":"2026-02-01T00:00:00Z","UserData":{}}`,
	}
	settings.Jellyfin = config.JellyfinConfig{URL: jellyfinServer.URL, APIKey: "jf-key"}
	options.SessionTTL, options.Admin, options.Settings = time.Hour, testAdmin, settings
	server, httpServer := newTestServerWith(t, options)
	home := tonightHome{server: server, base: httpServer.URL, jellyfin: fake, alex: signUp(t, server, httpServer.URL)}
	home.sam = joinHousehold(t, home.alex, "sam", "Sam")
	home.kim = joinHousehold(t, home.alex, "kim", "Kim")
	home.show = addShow(home.alex, "Severance", 95396)
	home.alex.call("POST", "/api/v1/watchlist", map[string]any{"kind": "movie", "title": "Arrival", "externalIds": map[string]int{"tmdb": 329865}}, 201, &home.movie)
	home.alex.call("PUT", "/api/v1/admin/jellyfin/household", map[string]string{"jellyfinUserId": "u1"}, 200, nil)
	home.alex.call("POST", "/api/v1/admin/jellyfin/sync", nil, 200, nil)
	home.alex.call("PUT", "/api/v1/admin/jellyfin/members", map[string]any{"members": map[string]string{
		meOf(home.alex).User.ID.Hex(): "ua", meOf(home.sam).User.ID.Hex(): "us"}}, 200, nil)
	return home
}

func (h tonightHome) tonight(c *client) tonightResponse {
	var answer tonightResponse
	c.call("GET", "/api/v1/tonight", nil, 200, &answer)
	return answer
}

func TestTonightContinue(t *testing.T) {
	home := newTonightHome(t, config.Settings{}, Options{})
	fake := home.jellyfin
	fake.mu.Lock()
	// Alex: stopped in episode 2 after finishing episode 1, then the movie.
	fake.resume["ua"] = []string{movieJSON("mv", 25, "2026-12-03T10:00:00Z"), episodeJSON("e2", "sh", 1, 2, 50, false, "2026-12-02T10:00:00Z"),
		// Not in the watchlist.
		movieJSON("other", 10, "2026-12-04T10:00:00Z")}
	fake.nextUp["ua"] = []string{episodeJSON("e2", "sh", 1, 2, 50, false, "2026-12-02T10:00:00Z")}
	fake.played["ua"] = []string{episodeJSON("e1", "sh", 1, 1, 0, true, "2026-12-01T10:00:00Z")}
	// Sam: left episode 2 long ago, then finished episode 3: next is 4.
	fake.resume["us"] = []string{episodeJSON("e2", "sh", 1, 2, 5, false, "2026-10-01T10:00:00Z")}
	fake.nextUp["us"] = []string{episodeJSON("e4", "sh", 1, 4, 0, false, "")}
	fake.played["us"] = []string{episodeJSON("e3", "sh", 1, 3, 0, true, "2026-11-01T10:00:00Z")}
	// The household account.
	fake.resume["u1"] = []string{movieJSON("mv", 70, "2026-12-05T10:00:00Z")}
	fake.mu.Unlock()

	alex := home.tonight(home.alex).Continue
	if watchNextIDs(alex) != "mv,e2" || *alex[0].Progress != 0.25 || alex[0].Season != nil ||
		*alex[1].Season != 1 || *alex[1].Episode != 2 || alex[1].EpisodeName != "Name e2" || alex[1].Media.Title != "Severance" {
		t.Fatalf("alex: %+v", alex)
	}
	if sam := home.tonight(home.sam).Continue; watchNextIDs(sam) != "e4" || sam[0].Progress != nil {
		t.Fatalf("sam: %+v", sam)
	}
	// Kim has no account: the household's one.
	if kim := home.tonight(home.kim).Continue; watchNextIDs(kim) != "mv" || *kim[0].Progress != 0.7 {
		t.Fatalf("kim: %+v", kim)
	}

	// Older Jellyfin.
	fake.mu.Lock()
	fake.legacy = true
	fake.mu.Unlock()
	if ids := watchNextIDs(home.tonight(home.alex).Continue); ids != "mv,e2" {
		t.Fatalf("legacy resume: %s", ids)
	}

	// The household account is Alex's own: Kim must not get Alex's progress.
	home.alex.call("PUT", "/api/v1/admin/jellyfin/household", map[string]string{"jellyfinUserId": "ua"}, 200, nil)
	if kim := home.tonight(home.kim).Continue; len(kim) != 0 {
		t.Fatalf("kim must not see Alex's progress: %+v", kim)
	}

	// Jellyfin down: the rest still answers.
	fake.mu.Lock()
	fake.down = true
	fake.mu.Unlock()
	down := home.tonight(home.alex)
	if len(down.Continue) != 0 || titlesOf(down.Ready) != "Arrival,Severance" {
		t.Fatalf("Jellyfin down: %+v", down)
	}

	// Ready is only what is still to watch.
	home.alex.call("PATCH", "/api/v1/watchlist/"+home.movie.ID.Hex(), map[string]string{"status": "watched"}, 200, nil)
	if ready := titlesOf(home.tonight(home.alex).Ready); ready != "Severance" {
		t.Fatalf("ready: %s", ready)
	}
}

// newEpisodeSonarr is a Sonarr with one show: three seasons and specials.
func newEpisodeSonarr(t *testing.T, down *bool) config.ArrConfig {
	t.Helper()
	episode := func(id, season, number int, file bool, airDate string) string {
		fileID := "0"
		if file {
			fileID = strconv.Itoa(id)
		}
		return `{"id":` + strconv.Itoa(id) + `,"seasonNumber":` + strconv.Itoa(season) + `,"episodeNumber":` + strconv.Itoa(number) +
			`,"episodeFileId":` + fileID + `,"hasFile":` + strconv.FormatBool(file) + `,"title":"Sonarr ` + strconv.Itoa(id) + `","airDate":"` + airDate + `"}`
	}
	episodes := []string{
		episode(1, 0, 1, false, day(-500)),
		episode(11, 1, 1, true, day(-400)), episode(12, 1, 2, true, day(-399)),
		episode(21, 2, 1, true, day(-20)), episode(22, 2, 2, false, day(-10)), episode(23, 2, 3, false, day(-3)), episode(24, 2, 4, false, day(4)),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down != nil && *down {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		switch r.URL.Path {
		case "/api/v3/series":
			_, _ = w.Write([]byte(`[{"id":10,"title":"Severance","year":2022,"tvdbId":371980,"tmdbId":95396}]`))
		case "/api/v3/episode":
			_, _ = w.Write([]byte(`[` + strings.Join(episodes, ",") + `]`))
		case "/api/v3/queue":
			_, _ = w.Write([]byte(`{"records":[{"seriesId":10,"episodeId":23,"size":100,"sizeleft":25,"status":"downloading","trackedDownloadStatus":"ok"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return config.ArrConfig{URL: server.URL, APIKey: "arr-key"}
}

func statesOf(episodes []episodeEntry) string {
	states := make([]string, len(episodes))
	for i, episode := range episodes {
		states[i] = strconv.Itoa(episode.Episode) + ":" + episode.State
	}
	return strings.Join(states, " ")
}

func TestEpisodes(t *testing.T) {
	tmdbFake, tmdbServer := newScheduleTMDB(t)
	tmdbFake.set("/tv/95396", `{"status":"Returning Series","last_episode_to_air":{"season_number":2,"episode_number":3,"air_date":"`+day(-3)+`"},
		"next_episode_to_air":{"season_number":2,"episode_number":4,"air_date":"`+day(4)+`"},
		"seasons":[{"season_number":0,"episode_count":1},{"season_number":1,"episode_count":2},{"season_number":2,"episode_count":5}]}`)
	tmdbFake.set("/tv/95396/season/2", `{"episodes":[{"season_number":2,"episode_number":1,"name":"Hello","air_date":"`+day(-20)+`"},
		{"season_number":2,"episode_number":5,"name":"Finale","air_date":""}]}`)
	sonarrDown := false
	settings := config.Settings{TMDB: config.TMDBConfig{APIKey: "tmdb-key"}, Sonarr: newEpisodeSonarr(t, &sonarrDown)}
	home := newTonightHome(t, settings, Options{TMDBBaseURL: tmdbServer.URL})
	fake := home.jellyfin
	// Alex watched season 1 and is in the first episode of season 2.
	finished := episodeJSON("e11", "sh", 1, 1, 0, true, "2026-11-01T10:00:00Z")
	half := episodeJSON("e21", "sh", 2, 1, 40, false, "2026-12-01T10:00:00Z")
	virtual := strings.Replace(episodeJSON("e22", "sh", 2, 2, 0, false, ""), "FileSystem", "Virtual", 1)
	fake.mu.Lock()
	for _, user := range []string{"ua", "u1"} {
		fake.episodes["sh/"+user] = []string{finished, episodeJSON("e12", "sh", 1, 2, 0, true, "2026-11-02T10:00:00Z"), half, virtual}
	}
	fake.nextUp["ua"] = []string{half}
	fake.mu.Unlock()

	path := "/api/v1/watchlist/" + home.show.ID.Hex() + "/episodes"
	get := func(c *client, query string) episodesResponse {
		var answer episodesResponse
		c.call("GET", path+query, nil, 200, &answer)
		return answer
	}
	home.alex.call("GET", "/api/v1/watchlist/"+home.movie.ID.Hex()+"/episodes", nil, 400, nil)
	home.alex.call("GET", path+"?season=x", nil, 400, nil)
	home.alex.call("GET", path+"?season=-1", nil, 400, nil)

	all := get(home.alex, "")
	wantSeasons := []seasonSummary{{Season: 1, Total: 2, Out: 2, Ready: 2}, {Season: 2, Total: 5, Out: 3, Ready: 1}}
	if all.Season != 2 || !slices.Equal(all.Seasons, wantSeasons) {
		t.Fatalf("seasons: %d %+v", all.Season, all.Seasons)
	}
	if states := statesOf(all.Episodes); states != "1:ready 2:missing 3:downloading 4:notOut 5:notOut" {
		t.Fatalf("states: %s", states)
	}
	first := all.Episodes[0]
	if first.Name != "Hello" || first.AirDate != day(-20) || first.JellyfinItemID != "e21" || first.Watched == nil || *first.Watched {
		t.Fatalf("first: %+v", first)
	}
	if *all.Episodes[2].Progress != 0.75 || all.Episodes[1].Name != "Sonarr 22" || all.Episodes[1].JellyfinItemID != "" {
		t.Fatalf("download: %+v", all.Episodes)
	}
	if next := all.Next; next == nil || next.JellyfinItemID != "e21" || *next.Season != 2 || *next.Progress != 0.4 {
		t.Fatalf("next: %+v", next)
	}
	if one := get(home.alex, "?season=1"); one.Season != 1 || statesOf(one.Episodes) != "1:ready 2:ready" || !*one.Episodes[0].Watched {
		t.Fatalf("season 1: %+v", one)
	}
	// Specials without a file are not listed; an unknown season is empty.
	for _, query := range []string{"?season=0", "?season=9"} {
		if empty := get(home.alex, query); len(empty.Episodes) != 0 || empty.Episodes == nil {
			t.Fatalf("%s: %+v", query, empty.Episodes)
		}
	}

	// Sam never started: the last season out, nothing next, their own state.
	if sam := get(home.sam, ""); sam.Next != nil || sam.Season != 2 {
		t.Fatalf("sam: %+v", sam)
	}
	// Kim uses the household account.
	if kim := get(home.kim, "?season=1"); kim.Episodes[0].Watched == nil {
		t.Fatalf("kim: %+v", kim.Episodes)
	}
	// Once that account is Alex's own, Kim sees nothing of what Alex watched.
	home.alex.call("PUT", "/api/v1/admin/jellyfin/household", map[string]string{"jellyfinUserId": "ua"}, 200, nil)
	kim := get(home.kim, "?season=1")
	if kim.Next != nil || kim.Episodes[0].Watched != nil || kim.Episodes[0].JellyfinItemID != "e11" {
		t.Fatalf("kim after the change: %+v", kim)
	}

	// Each tool down in turn.
	fake.mu.Lock()
	fake.down = true
	fake.mu.Unlock()
	if answer := get(home.alex, "?season=2"); statesOf(answer.Episodes) != "1:ready 2:missing 3:downloading 4:notOut 5:notOut" || answer.Next != nil || answer.Episodes[0].Watched != nil {
		t.Fatalf("without Jellyfin: %+v", answer)
	}
	sonarrDown = true
	fake.mu.Lock()
	fake.down = false
	fake.mu.Unlock()
	if answer := get(home.alex, "?season=2"); statesOf(answer.Episodes) != "1:ready 5:notOut" || answer.Next == nil {
		t.Fatalf("without Sonarr: %s %+v", statesOf(answer.Episodes), answer)
	}
	// Without TMDB (a new show, nothing cached).
	tmdbFake.broken["/tv/95396"], tmdbFake.broken["/tv/95396/season/2"] = true, true
	home.server.shows.mu.Lock()
	clear(home.server.shows.entries)
	home.server.shows.mu.Unlock()
	sonarrDown = false
	if answer := get(home.alex, "?season=2"); statesOf(answer.Episodes) != "1:ready 2:missing 3:downloading 4:notOut" || answer.Episodes[0].Name != "Sonarr 21" {
		t.Fatalf("without TMDB: %+v", answer)
	}
}

func TestAddedShowGetsItsNextEpisode(t *testing.T) {
	matchDelay = time.Millisecond
	showAutoRefresh = true
	// Restored after the server is closed (cleanups run last-in first-out).
	t.Cleanup(func() { showAutoRefresh = false })
	tmdbFake, tmdbServer := newScheduleTMDB(t)
	tmdbFake.set("/tv/1", showJSON("Returning Series", day(3), 2, 4, "The Return"))
	settings := config.Settings{TMDB: config.TMDBConfig{APIKey: "tmdb-key"}}
	server, httpServer := newTestServerWith(t, Options{SessionTTL: time.Hour, Admin: testAdmin, Settings: settings, TMDBBaseURL: tmdbServer.URL})
	alex := signUp(t, server, httpServer.URL)
	addShow(alex, "Soon", 1)
	for range 100 {
		var titles []store.Media
		alex.call("GET", "/api/v1/watchlist", nil, 200, &titles)
		if titles[0].NextEpisode != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the next episode was not read after adding the show")
}
