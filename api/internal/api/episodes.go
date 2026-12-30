package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"familyapp/internal/arr"
	"familyapp/internal/jellyfin"
	"familyapp/internal/store"
	"familyapp/internal/tmdb"
)

// The seasons and episodes of a show, put together from TMDB (names, air
// dates), Sonarr (files, downloads) and Jellyfin (watched, item ids). Any of
// the three can be missing. Episodes are matched by season and number.

const (
	episodesTimeout = 6 * time.Second
	// showCacheTTL is how long TMDB seasons stay in memory.
	showCacheTTL = 24 * time.Hour
)

// Episode states.
const (
	episodeReady       = "ready"
	episodeDownloading = "downloading"
	episodeMissing     = "missing"
	episodeNotOut      = "notOut"
)

type seasonSummary struct {
	Season int `json:"season"`
	Total  int `json:"total"`
	Out    int `json:"out"`
	Ready  int `json:"ready"`
}

type episodeEntry struct {
	Season         int      `json:"season"`
	Episode        int      `json:"episode"`
	Name           string   `json:"name,omitempty"`
	AirDate        string   `json:"airDate,omitempty"`
	State          string   `json:"state"`
	Progress       *float64 `json:"progress,omitempty"`
	Watched        *bool    `json:"watched,omitempty"`
	JellyfinItemID string   `json:"jellyfinItemId,omitempty"`
}

type episodesResponse struct {
	Seasons  []seasonSummary `json:"seasons"`
	Season   int             `json:"season"`
	Episodes []episodeEntry  `json:"episodes"`
	Next     *watchNext      `json:"next,omitempty"`
}

// --- TMDB cache ------------------------------------------------------------------------

type showKey struct {
	id       int
	season   int // -1 for the show itself
	language string
}

type showEntry struct {
	at    time.Time
	value any
}

// showCache keeps TMDB answers about shows for a day.
type showCache struct {
	mu      sync.Mutex
	entries map[showKey]showEntry
}

// cached returns the entry of a key, or reads and keeps it.
func cached[T any](cache *showCache, key showKey, read func() (T, error)) (T, error) {
	cache.mu.Lock()
	entry, found := cache.entries[key]
	cache.mu.Unlock()
	if value, ok := entry.value.(T); found && ok && time.Since(entry.at) < showCacheTTL {
		return value, nil
	}
	value, err := read()
	if err != nil {
		return value, err
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.entries == nil {
		cache.entries = map[showKey]showEntry{}
	}
	cache.entries[key] = showEntry{at: time.Now(), value: value}
	return value, nil
}

// --- Sources -----------------------------------------------------------------------------

// sonarrShow is what Sonarr has of a show.
type sonarrShow struct {
	episodes []arr.Episode
	// downloads are the queue items of the show by episode id.
	downloads map[int][]arr.QueueItem
}

func (s *Server) sonarrShow(ctx context.Context, media store.Media) sonarrShow {
	var show sonarrShow
	library := s.arrServices().Library(store.MediaKindShow)
	if library == nil {
		return show
	}
	id, err := s.titleInTool(ctx, library, media)
	if err != nil || id == 0 {
		if err != nil {
			s.log.Warn("episodes: Sonarr", "error", errorText(err))
		}
		return show
	}
	if show.episodes, err = library.Episodes(ctx, id); err != nil {
		s.log.Warn("episodes: Sonarr", "error", errorText(err))
	}
	queue, err := library.Queue(ctx)
	if err != nil {
		s.log.Warn("episodes: Sonarr queue", "error", errorText(err))
	}
	show.downloads = map[int][]arr.QueueItem{}
	for _, item := range queue {
		if item.TitleID == id && item.EpisodeID != 0 {
			show.downloads[item.EpisodeID] = append(show.downloads[item.EpisodeID], item)
		}
	}
	return show
}

// jellyfinShow is what Jellyfin has of a show.
type jellyfinShow struct {
	episodes []jellyfin.Playable
	nextUp   []jellyfin.Playable
}

// jellyfinShow reads the show. progress is the caller's account ("" when
// unknown: then nothing is said about what was watched).
func (s *Server) jellyfinShow(ctx context.Context, seriesID, progress, ids string) jellyfinShow {
	var show jellyfinShow
	client := s.jellyfinClient()
	if client == nil || seriesID == "" {
		return show
	}
	account := ids
	if progress != "" {
		account = progress
	}
	var episodesErr, nextErr error
	var wait sync.WaitGroup
	wait.Go(func() { show.episodes, episodesErr = client.Episodes(ctx, seriesID, account) })
	if progress != "" {
		wait.Go(func() { show.nextUp, nextErr = client.NextUp(ctx, progress, seriesID, 1) })
	}
	wait.Wait()
	// Jellyfin may still list the episodes of a season just removed.
	show.episodes, show.nextUp = s.removed.without(show.episodes), s.removed.without(show.nextUp)
	for _, err := range []error{episodesErr, nextErr} {
		if err != nil {
			s.log.Warn("episodes: Jellyfin", "error", err)
		}
	}
	if progress == "" {
		// Another member's account only helps to find the items.
		for i := range show.episodes {
			item := &show.episodes[i]
			item.Played, item.Progress, item.LastPlayedAt = false, 0, nil
		}
	}
	return show
}

// next is what the caller watches next in the show, nil when they have not
// started it or are done.
func (show jellyfinShow) next() *jellyfin.Playable {
	var resume, next *jellyfin.Playable
	var lastPlayed *time.Time
	started := false
	for i := range show.episodes {
		item := &show.episodes[i]
		if item.Played {
			started = true
			lastPlayed = latest(lastPlayed, item.LastPlayedAt)
		}
		// Also an episode being watched again.
		if item.Progress > 0 && !item.Virtual {
			started = true
			if resume == nil || laterThan(item.LastPlayedAt, resume.LastPlayedAt) {
				resume = item
			}
		}
	}
	if len(show.nextUp) > 0 && !show.nextUp[0].Virtual {
		next = &show.nextUp[0]
	}
	if !started {
		return nil
	}
	choice, ok := pickNext(resume, next, lastPlayed)
	if !ok {
		return nil
	}
	return &choice.item
}

// --- Putting them together --------------------------------------------------------------

type episodeNumber struct{ season, episode int }

// episodeSources holds what each source says about one episode.
type episodeSources struct {
	tmdb     *tmdb.Episode
	sonarr   *arr.Episode
	jellyfin *jellyfin.Playable
}

// file reports whether the episode is on the disk.
func (e episodeSources) file() bool {
	return (e.sonarr != nil && (e.sonarr.HasFile || e.sonarr.EpisodeFileID > 0)) ||
		e.jellyfin != nil
}

func (e episodeSources) airDate() string {
	if e.tmdb != nil && e.tmdb.AirDate != "" {
		return e.tmdb.AirDate
	}
	if e.sonarr != nil {
		return e.sonarr.AirDate
	}
	return ""
}

func (e episodeSources) name() string {
	switch {
	case e.tmdb != nil && e.tmdb.Name != "":
		return e.tmdb.Name
	case e.sonarr != nil && e.sonarr.Title != "":
		return e.sonarr.Title
	case e.jellyfin != nil:
		return e.jellyfin.Name
	}
	return ""
}

// out reports whether the episode has aired. today is YYYY-MM-DD.
func (e episodeSources) out(today string) bool {
	date := e.airDate()
	return e.file() || (date != "" && date <= today)
}

type showEpisodes map[episodeNumber]*episodeSources

func (show showEpisodes) at(season, episode int) *episodeSources {
	key := episodeNumber{season, episode}
	if show[key] == nil {
		show[key] = &episodeSources{}
	}
	return show[key]
}

func mergeEpisodes(sonarr sonarrShow, jf jellyfinShow) showEpisodes {
	episodes := showEpisodes{}
	for i := range sonarr.episodes {
		episode := &sonarr.episodes[i]
		episodes.at(episode.SeasonNumber, episode.EpisodeNumber).sonarr = episode
	}
	for i := range jf.episodes {
		item := &jf.episodes[i]
		// A placeholder for a missing episode: no file, and often no date.
		if item.Virtual {
			continue
		}
		for number := item.Episode; number <= item.EpisodeEnd; number++ {
			episodes.at(item.Season, number).jellyfin = item
		}
	}
	return episodes
}

// airedByTMDB is how many episodes of a season TMDB says are out, from the
// last aired episode (and the one airing today).
func airedByTMDB(schedule *tmdb.Schedule, season tmdb.Season, today string) int {
	aired := 0
	if last := schedule.Last; last != nil && season.Number > 0 {
		switch {
		case season.Number < last.Season:
			aired = season.Episodes
		case season.Number == last.Season:
			aired = min(last.Episode, season.Episodes)
		}
	}
	if next := schedule.Next; next != nil && next.Season == season.Number && next.AirDate != "" && next.AirDate <= today {
		aired = max(aired, min(next.Episode, season.Episodes))
	}
	return aired
}

// summaries counts each season, specials only when there are files.
func summaries(episodes showEpisodes, schedule *tmdb.Schedule, today string) []seasonSummary {
	bySeason := map[int]*seasonSummary{}
	season := func(number int) *seasonSummary {
		if bySeason[number] == nil {
			bySeason[number] = &seasonSummary{Season: number}
		}
		return bySeason[number]
	}
	for key, sources := range episodes {
		summary := season(key.season)
		summary.Total++
		if sources.out(today) {
			summary.Out++
		}
		if sources.file() {
			summary.Ready++
		}
	}
	if schedule != nil {
		for _, known := range schedule.Seasons {
			summary := season(known.Number)
			summary.Total = max(summary.Total, known.Episodes)
			summary.Out = max(summary.Out, airedByTMDB(schedule, known, today))
		}
	}
	result := make([]seasonSummary, 0, len(bySeason))
	for number, summary := range bySeason {
		if number > 0 || summary.Ready > 0 {
			result = append(result, *summary)
		}
	}
	slices.SortFunc(result, func(a, b seasonSummary) int { return a.Season - b.Season })
	return result
}

// lastSeasonOut is the last season with an episode out, else the first one.
func lastSeasonOut(seasons []seasonSummary) int {
	for _, summary := range slices.Backward(seasons) {
		if summary.Season > 0 && summary.Out > 0 {
			return summary.Season
		}
	}
	for _, summary := range seasons {
		if summary.Season > 0 {
			return summary.Season
		}
	}
	return 1
}

// seasonList is the episodes of one season, in order.
func seasonList(episodes showEpisodes, season int, downloads map[int][]arr.QueueItem, today string, watched bool) []episodeEntry {
	result := []episodeEntry{}
	for key, sources := range episodes {
		if key.season != season {
			continue
		}
		entry := episodeEntry{Season: season, Episode: key.episode, Name: sources.name(), AirDate: sources.airDate()}
		var queue []arr.QueueItem
		if sources.sonarr != nil {
			queue = downloads[sources.sonarr.ID]
		}
		switch {
		case sources.file():
			entry.State = episodeReady
		case len(queue) > 0:
			progress := downloadOf(queue).Progress
			entry.State, entry.Progress = episodeDownloading, &progress
		case sources.out(today):
			entry.State = episodeMissing
		default:
			entry.State = episodeNotOut
		}
		if item := sources.jellyfin; item != nil {
			entry.JellyfinItemID = item.ID
			if watched {
				played := item.Played
				entry.Watched = &played
			}
		}
		result = append(result, entry)
	}
	slices.SortFunc(result, func(a, b episodeEntry) int { return a.Episode - b.Episode })
	return result
}

func (s *Server) listEpisodes(w http.ResponseWriter, r *http.Request, caller principal) error {
	media, err := s.mediaFromPath(r, caller)
	if err != nil {
		return err
	}
	if media.Kind != store.MediaKindShow {
		return badRequest("only shows have episodes")
	}
	season := -1
	if value := r.URL.Query().Get("season"); value != "" {
		if season, err = strconv.Atoi(value); err != nil || season < 0 || season > 10000 {
			return badRequest("season is not valid")
		}
	}
	language := requestLanguage(r)
	decorated := []store.Media{*media}
	if err := s.decorateMedia(r.Context(), caller.HouseholdID, language, decorated); err != nil {
		return err
	}
	title := decorated[0]
	progress, ids, err := s.watchAccounts(r.Context(), caller)
	if err != nil {
		return err
	}
	day, err := s.householdToday(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	today := day.Format(dayLayout)

	ctx, cancel := context.WithTimeout(r.Context(), episodesTimeout)
	defer cancel()
	client, tmdbID := s.tmdbClient(), title.ExternalIDs.TMDB
	var schedule *tmdb.Schedule
	var sonarr sonarrShow
	var jf jellyfinShow
	var wait sync.WaitGroup
	if client != nil && tmdbID > 0 {
		wait.Go(func() {
			value, err := cached(&s.shows, showKey{tmdbID, -1, language}, func() (*tmdb.Schedule, error) {
				return client.Schedule(ctx, tmdbID, language)
			})
			if err != nil {
				s.log.Warn("episodes: TMDB", "error", err)
				return
			}
			schedule = value
		})
	}
	wait.Go(func() { sonarr = s.sonarrShow(ctx, title) })
	wait.Go(func() { jf = s.jellyfinShow(ctx, title.JellyfinItemID, progress, ids) })
	wait.Wait()

	episodes := mergeEpisodes(sonarr, jf)
	response := episodesResponse{Seasons: summaries(episodes, schedule, today)}
	next := jf.next()
	if next != nil {
		entry := newWatchNext(title, *next)
		response.Next = &entry
	}
	switch {
	case season >= 0:
	case next != nil:
		season = next.Season
	default:
		season = lastSeasonOut(response.Seasons)
	}
	response.Season = season

	// Names and dates of the season shown. Its own time limit: the tools above
	// may have used all of theirs.
	specials := slices.ContainsFunc(response.Seasons, func(entry seasonSummary) bool { return entry.Season == 0 })
	// Specials without any file are not listed.
	listed := season > 0 || specials
	if client != nil && tmdbID > 0 && listed {
		seasonCtx, cancelSeason := context.WithTimeout(r.Context(), episodesTimeout)
		defer cancelSeason()
		list, err := cached(&s.shows, showKey{tmdbID, season, language}, func() ([]tmdb.Episode, error) {
			return client.SeasonEpisodes(seasonCtx, tmdbID, season, language)
		})
		if err != nil {
			s.log.Warn("episodes: TMDB season", "error", err)
		}
		for i := range list {
			episodes.at(season, list[i].Episode).tmdb = &list[i]
		}
		// Count again with the episodes only TMDB knows.
		response.Seasons = summaries(episodes, schedule, today)
	}
	response.Episodes = []episodeEntry{}
	if listed {
		response.Episodes = seasonList(episodes, season, sonarr.downloads, today, progress != "")
	}
	writeJSON(w, http.StatusOK, response)
	return nil
}
