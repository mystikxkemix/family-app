package api

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"familyapp/internal/arr"
	"familyapp/internal/push"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// The library sync (issue #17) tells, for each movie and show of the
// watchlist, where it is: in Jellyfin, downloading, wanted by Radarr/Sonarr...
// It only reads Radarr and Sonarr: it never adds or changes a title there.
// (An admin can remove one with its files: removal.go.)
//
// One loop runs it:
//   - every librarySyncInterval, a full sync: Radarr/Sonarr titles and queues,
//     import of the Radarr/Sonarr titles the watchlist does not have, the
//     Jellyfin sync, then the library state of every title;
//   - every libraryQueueInterval while something downloads, only the queues.
//     When a download leaves the queue, a full sync runs at once.
//
// A tool that fails keeps its last data. When a title downloaded from the app
// arrives in Jellyfin, the household gets a "ready to watch" push.

// librarySyncInterval is the time between two full syncs.
var librarySyncInterval = 15 * time.Minute

// libraryQueueInterval is the time between two queue checks while something
// downloads.
var libraryQueueInterval = 5 * time.Minute

// libraryAutoSync turns the background loop on. Tests turn it off and call
// the sync themselves.
var libraryAutoSync = true

// librarySyncTimeout limits one full sync.
const librarySyncTimeout = 4 * time.Minute

// Tool names, as stored in MediaLibrary.Tool.
const (
	toolRadarr = store.SourceRadarr
	toolSonarr = store.SourceSonarr
)

// toolNames are the names shown in errors.
var toolNames = map[string]string{toolRadarr: "Radarr", toolSonarr: "Sonarr"}

var errLibrarySyncRunning = &apiError{Status: http.StatusConflict, Code: "sync_running", Message: "a library sync is already running"}

// --- Cache of the Radarr/Sonarr data -------------------------------------------------

// toolData is the last data read from Radarr or Sonarr.
type toolData struct {
	// loaded is true once the titles were read at least once.
	loaded bool
	titles []arr.LibraryTitle
	// queue holds the downloads by title id.
	queue    map[int][]arr.QueueItem
	titlesAt time.Time
	queueAt  time.Time
	// err is the last error, "" after a success.
	err   string
	errAt time.Time
}

// libraryCache keeps the Radarr/Sonarr data between two syncs, so a tool that
// fails keeps its last data and the queue check does not read every title.
type libraryCache struct {
	mu    sync.Mutex
	tools map[string]*toolData
	// removals counts the titles removed, removed tells when each one was:
	// a read that started before must not bring it back.
	removals int
	removed  map[removedTitle]int
}

type removedTitle struct {
	tool string
	id   int
}

// mark is taken before a read, to give to keeps after it.
func (c *libraryCache) mark() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.removals
}

// forget drops a removed title and its downloads at once.
func (c *libraryCache) forget(tool string, titleID int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.removals++
	if c.removed == nil {
		c.removed = map[removedTitle]int{}
	}
	c.removed[removedTitle{tool, titleID}] = c.removals
	data := c.tools[tool]
	if data == nil {
		return
	}
	data.titles = slices.DeleteFunc(slices.Clone(data.titles), func(title arr.LibraryTitle) bool { return title.ID == titleID })
	queue := maps.Clone(data.queue)
	delete(queue, titleID)
	data.queue = queue
}

// keeps is false for a title removed since the mark. The caller holds mu
// (inside update).
func (c *libraryCache) keeps(tool string, titleID, mark int) bool {
	return c.removed[removedTitle{tool, titleID}] <= mark
}

// get returns a copy of a tool's data (the slices are never changed in place).
func (c *libraryCache) get(tool string) toolData {
	c.mu.Lock()
	defer c.mu.Unlock()
	if data := c.tools[tool]; data != nil {
		return *data
	}
	return toolData{}
}

// update changes a tool's data under the lock.
func (c *libraryCache) update(tool string, change func(*toolData)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tools == nil {
		c.tools = make(map[string]*toolData, 2)
	}
	data := c.tools[tool]
	if data == nil {
		data = &toolData{}
		c.tools[tool] = data
	}
	change(data)
}

// reset forgets everything (the tool settings changed).
func (c *libraryCache) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tools = nil
}

// downloading returns true when a tool has something in its queue.
func (c *libraryCache) downloading() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, data := range c.tools {
		if len(data.queue) > 0 {
			return true
		}
	}
	return false
}

// toolFor returns the tool name of a kind of title.
func toolFor(kind string) string {
	if kind == store.MediaKindMovie {
		return toolRadarr
	}
	return toolSonarr
}

// libraries returns the configured tools by name.
func (s *Server) libraries() map[string]*arr.Library {
	services := s.arrServices()
	libraries := make(map[string]*arr.Library, 2)
	if services.Radarr != nil {
		libraries[toolRadarr] = services.Radarr
	}
	if services.Sonarr != nil {
		libraries[toolSonarr] = services.Sonarr
	}
	return libraries
}

// errorText is an error without the "media tool error: " prefix.
func errorText(err error) string {
	return strings.TrimPrefix(err.Error(), arr.ErrUpstream.Error()+": ")
}

// readTitles reads a tool's titles into the cache.
func (s *Server) readTitles(ctx context.Context, tool string, library *arr.Library) error {
	mark := s.library.mark()
	titles, err := library.Titles(ctx)
	now := store.Now()
	s.library.update(tool, func(data *toolData) {
		if err != nil {
			data.err, data.errAt = errorText(err), now
			return
		}
		titles = slices.DeleteFunc(titles, func(title arr.LibraryTitle) bool { return !s.library.keeps(tool, title.ID, mark) })
		data.loaded, data.titles, data.titlesAt, data.err = true, titles, now, ""
	})
	return err
}

// readQueue reads a tool's queue into the cache. It returns the title ids
// that left the queue since the last read.
func (s *Server) readQueue(ctx context.Context, tool string, library *arr.Library) ([]int, error) {
	mark := s.library.mark()
	items, err := library.Queue(ctx)
	now := store.Now()
	var finished []int
	s.library.update(tool, func(data *toolData) {
		if err != nil {
			data.err, data.errAt = errorText(err), now
			return
		}
		queue := make(map[int][]arr.QueueItem, len(items))
		for _, item := range items {
			if !s.library.keeps(tool, item.TitleID, mark) {
				continue
			}
			queue[item.TitleID] = append(queue[item.TitleID], item)
		}
		for titleID := range data.queue {
			if _, still := queue[titleID]; !still {
				finished = append(finished, titleID)
			}
		}
		data.queue, data.queueAt = queue, now
		if data.loaded {
			data.err = ""
		}
	})
	return finished, err
}

// --- Background loop ---------------------------------------------------------------

// startLibrarySync runs a full sync at start, every librarySyncInterval and
// when asked (settings saved, household linked, download finished), and checks
// the queues every libraryQueueInterval while something downloads.
func (s *Server) startLibrarySync() {
	if !libraryAutoSync {
		return
	}
	s.libraryTrigger = make(chan struct{}, 1)
	s.libraryStop = make(chan struct{})
	s.libraryDone = make(chan struct{})
	go func() {
		defer close(s.libraryDone)
		ticker := time.NewTicker(libraryQueueInterval)
		defer ticker.Stop()
		var lastFull time.Time
		for {
			full := false
			select {
			case <-s.libraryStop:
				return
			case <-ticker.C:
				full = time.Since(lastFull) >= librarySyncInterval
			case <-s.libraryTrigger:
				full = true
			}
			ctx, cancel := context.WithTimeout(context.Background(), librarySyncTimeout)
			switch {
			case full:
				lastFull = time.Now()
				s.syncLibrary(ctx)
				cancel()
				s.fillImportedPosters()
				continue
			case s.library.downloading():
				if finished, _ := s.checkQueues(ctx); finished {
					// The file is on disk: read the titles and Jellyfin again.
					s.triggerLibrary()
				}
			}
			cancel()
		}
	}()
	s.triggerLibrary()
}

// triggerLibrary asks for a full sync (it never blocks).
func (s *Server) triggerLibrary() {
	if s.libraryTrigger == nil {
		return
	}
	select {
	case s.libraryTrigger <- struct{}{}:
	default: // a run is already pending
	}
}

// --- Full sync ----------------------------------------------------------------------

// librarySyncResult is the outcome of one full sync, shown in the admin page.
type librarySyncResult struct {
	At time.Time `json:"at"`
	OK bool      `json:"ok"`
	// Radarr and Sonarr are nil when the tool is not set up.
	Radarr *toolSyncResult `json:"radarr,omitempty"`
	Sonarr *toolSyncResult `json:"sonarr,omitempty"`
	// Jellyfin is nil when Jellyfin is not set up.
	Jellyfin *jellyfinSyncResult `json:"jellyfin,omitempty"`
	// Imported is how many Radarr/Sonarr titles were added to watchlists.
	Imported int `json:"imported"`
	// Titles is how many watchlist titles got a library state.
	Titles      int    `json:"titles"`
	Downloading int    `json:"downloading"`
	Message     string `json:"message,omitempty"`
	DurationMS  int64  `json:"durationMs"`
}

// toolSyncResult is the part of a sync about Radarr or Sonarr.
type toolSyncResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
	// Titles is how many titles the tool has.
	Titles int `json:"titles"`
	// Downloads is how many downloads are in its queue.
	Downloads int `json:"downloads"`
}

// syncLibrary runs a full sync. It returns false when a sync is running.
func (s *Server) syncLibrary(ctx context.Context) (*librarySyncResult, bool) {
	if !s.libraryRunning.CompareAndSwap(false, true) {
		return nil, false
	}
	defer s.libraryRunning.Store(false)
	start := time.Now()
	result := &librarySyncResult{At: store.Now(), OK: true}
	var failures []string

	for tool, library := range s.libraries() {
		toolResult := &toolSyncResult{OK: true}
		if err := s.readTitles(ctx, tool, library); err != nil {
			toolResult.OK, toolResult.Message = false, errorText(err)
		}
		if _, err := s.readQueue(ctx, tool, library); err != nil && toolResult.OK {
			toolResult.OK, toolResult.Message = false, errorText(err)
		}
		data := s.library.get(tool)
		toolResult.Titles = len(data.titles)
		for _, items := range data.queue {
			toolResult.Downloads += len(items)
		}
		if !toolResult.OK {
			failures = append(failures, library.Name()+": "+toolResult.Message)
			s.log.Warn("library sync: tool failed", "tool", tool, "error", toolResult.Message)
		}
		if tool == toolRadarr {
			result.Radarr = toolResult
		} else {
			result.Sonarr = toolResult
		}
	}

	imported, err := s.importArrTitles(ctx)
	result.Imported = imported
	if err != nil {
		failures = append(failures, "import: "+err.Error())
	}

	if s.jellyfinClient() != nil {
		if jellyfinResult, ran := s.syncJellyfin(ctx); ran {
			result.Jellyfin = jellyfinResult
		} else {
			result.Jellyfin = s.lastJellyfinSync.Load()
		}
		if result.Jellyfin != nil && !result.Jellyfin.OK {
			failures = append(failures, "Jellyfin: "+result.Jellyfin.Message)
		}
	}

	titles, downloading, err := s.updateLibraryStates(ctx)
	result.Titles, result.Downloading = titles, downloading
	if err != nil {
		failures = append(failures, "states: "+err.Error())
	}

	// Last: the titles imported above can be linked to their downloads.
	failures = append(failures, s.syncDownloads(ctx)...)

	if len(failures) > 0 {
		result.OK = false
		result.Message = strings.Join(failures, "; ")
	}
	result.DurationMS = time.Since(start).Milliseconds()
	s.lastLibrarySync.Store(result)
	s.log.Info("library sync", "ok", result.OK, "imported", result.Imported, "titles", result.Titles, "downloading", result.Downloading)
	return result, true
}

// checkQueues reads the queues only and updates the states. finished is true
// when a download left a queue.
func (s *Server) checkQueues(ctx context.Context) (finished bool, ran bool) {
	if !s.libraryRunning.CompareAndSwap(false, true) {
		return false, false
	}
	defer s.libraryRunning.Store(false)
	for tool, library := range s.libraries() {
		done, err := s.readQueue(ctx, tool, library)
		if err != nil {
			s.log.Warn("library queue check failed", "tool", tool, "error", errorText(err))
		}
		finished = finished || len(done) > 0
	}
	if _, _, err := s.updateLibraryStates(ctx); err != nil {
		s.log.Warn("library queue check: states", "error", err)
	}
	return finished, true
}

// --- Import ----------------------------------------------------------------------

// arrKey is the ignore-list key of a Radarr/Sonarr title: TMDB id for a
// movie, TVDB id for a show. "" when the id is missing.
func arrKey(kind string, ids store.ExternalIDs) string {
	switch {
	case kind == store.MediaKindMovie && ids.TMDB > 0:
		return fmt.Sprintf("movie:tmdb:%d", ids.TMDB)
	case kind == store.MediaKindShow && ids.TVDB > 0:
		return fmt.Sprintf("show:tvdb:%d", ids.TVDB)
	}
	return ""
}

func newArrIndex(titles []arr.LibraryTitle) titleIndex[arr.LibraryTitle] {
	return newTitleIndex(titles, func(title *arr.LibraryTitle) indexKeys {
		return indexKeys{Kind: title.Kind, Title: title.Title, Year: title.Year, TMDB: title.ExternalIDs.TMDB, TVDB: title.ExternalIDs.TVDB}
	})
}

// importArrTitles adds the Radarr/Sonarr titles a watchlist does not have, as
// "to watch", to the households linked to Jellyfin (the households that use
// the media server). Titles the household deleted are skipped.
func (s *Server) importArrTitles(ctx context.Context) (int, error) {
	// The lock comes first: a title being removed is not in the cache after it.
	s.jellyfinMu.Lock()
	defer s.jellyfinMu.Unlock()
	var titles []arr.LibraryTitle
	for _, tool := range []string{toolRadarr, toolSonarr} {
		if data := s.library.get(tool); data.loaded {
			titles = append(titles, data.titles...)
		}
	}
	if len(titles) == 0 {
		return 0, nil
	}
	households, err := s.store.JellyfinHouseholds(ctx)
	if err != nil {
		return 0, err
	}
	index := newArrIndex(titles)
	imported := 0
	now := store.Now()
	for _, household := range households {
		media, err := s.store.MediaItems(ctx, household.ID, "")
		if err != nil {
			return imported, err
		}
		have := make(map[*arr.LibraryTitle]bool, len(media))
		for _, title := range media {
			if match := index.find(title); match != nil {
				have[match] = true
			}
		}
		ignored := make(map[string]bool, len(household.ArrIgnoredItems))
		for _, key := range household.ArrIgnoredItems {
			ignored[key] = true
		}
		for i := range titles {
			title := &titles[i]
			key := arrKey(title.Kind, title.ExternalIDs)
			// Index entries point into titles, so the pointers match.
			if key == "" || ignored[key] || have[title] {
				continue
			}
			if err := s.store.CreateMedia(ctx, importedArrMedia(household.ID, *title, now)); err != nil {
				return imported, err
			}
			ignored[key] = true
			imported++
		}
	}
	return imported, nil
}

// importedArrMedia is a watchlist title made from a Radarr/Sonarr title.
func importedArrMedia(householdID bson.ObjectID, title arr.LibraryTitle, now time.Time) *store.Media {
	media := &store.Media{
		HouseholdID:       householdID,
		Kind:              title.Kind,
		Title:             title.Title,
		Year:              title.Year,
		Overview:          title.Overview,
		PosterURL:         title.PosterURL,
		Status:            store.MediaStatusToWatch,
		InterestedUserIDs: []bson.ObjectID{},
		ExternalIDs:       title.ExternalIDs,
		Source:            toolFor(title.Kind),
	}
	if media.PosterURL != "" {
		// Radarr/Sonarr gave the poster: no TMDB lookup needed.
		media.MatchCheckedAt = &now
	}
	return media
}

// --- Library states -------------------------------------------------------------

// updateLibraryStates computes and stores the library state of every movie and
// show. It returns how many titles got a state and how many are downloading.
func (s *Server) updateLibraryStates(ctx context.Context) (int, int, error) {
	s.libraryStateMu.Lock()
	defer s.libraryStateMu.Unlock()
	media, err := s.store.LibraryMedia(ctx)
	if err != nil {
		return 0, 0, err
	}
	libraries := s.libraries()
	data := map[string]toolData{toolRadarr: s.library.get(toolRadarr), toolSonarr: s.library.get(toolSonarr)}
	indexes := map[string]titleIndex[arr.LibraryTitle]{
		toolRadarr: newArrIndex(data[toolRadarr].titles),
		toolSonarr: newArrIndex(data[toolSonarr].titles),
	}
	now := store.Now()
	titles, downloading := 0, 0
	for _, title := range media {
		tool := toolFor(title.Kind)
		_, configured := libraries[tool]
		if configured && !data[tool].loaded {
			// The tool never answered: keep the last state.
			continue
		}
		var match *arr.LibraryTitle
		var queue []arr.QueueItem
		if configured {
			match = indexes[tool].find(title)
			if match != nil {
				queue = data[tool].queue[match.ID]
			}
		}
		library := libraryState(title, tool, match, queue, now)
		s.notifyReady(title, &library, now)
		if err := s.store.SetMediaLibrary(ctx, title.ID, library); err != nil {
			return titles, downloading, err
		}
		titles++
		if library.State == store.LibraryDownloading {
			downloading++
		}
	}
	return titles, downloading, nil
}

// libraryState computes the state of a title from Jellyfin (already on the
// title) and its Radarr/Sonarr entry and downloads (nil when not there).
func libraryState(title store.Media, tool string, match *arr.LibraryTitle, queue []arr.QueueItem, now time.Time) store.MediaLibrary {
	library := store.MediaLibrary{State: store.LibraryNone, CheckedAt: now}
	if title.Library != nil {
		library.ReadyNotifiedAt = title.Library.ReadyNotifiedAt
	}
	if match != nil {
		library.Tool, library.Monitored, library.ArrID = tool, match.Monitored, match.ID
		if match.Kind == store.MediaKindShow {
			library.Episodes = &store.LibraryEpisodes{Downloaded: match.EpisodeFiles, Total: match.Episodes}
		}
	}
	if len(queue) > 0 {
		library.Download = downloadOf(queue)
	}
	switch {
	case title.Jellyfin != nil && title.Jellyfin.Available:
		library.State = store.LibraryInJellyfin
	case match == nil:
		library.State = store.LibraryNone
	case library.Download != nil && downloadHasIssue(queue):
		library.State = store.LibraryDownloadIssue
	case library.Download != nil:
		library.State = store.LibraryDownloading
	case match.HasFile || (match.Kind == store.MediaKindShow && match.EpisodeFiles > 0 && match.EpisodeFiles >= match.Episodes):
		library.State = store.LibraryDownloaded
	case match.Monitored:
		library.State = store.LibraryWanted
	default:
		library.State = store.LibraryNotMonitored
	}
	return library
}

// downloadOf adds up the downloads of a title (one per episode for a show).
func downloadOf(queue []arr.QueueItem) *store.LibraryDownload {
	download := &store.LibraryDownload{Items: len(queue), Quality: queue[0].Quality, Status: queue[0].Status}
	var size, left int64
	for _, item := range queue {
		size += item.Size
		left += item.SizeLeft
		download.TimeLeft = max(download.TimeLeft, int64(item.TimeLeft.Seconds()))
		if download.Message == "" && item.Message != "" {
			download.Message = item.Message
		}
		if item.TrackedStatus == "error" || item.TrackedStatus == "warning" {
			download.Status = item.Status
		}
	}
	download.Size = size
	if size > 0 {
		download.Progress = float64(size-min(left, size)) / float64(size)
	}
	return download
}

// downloadHasIssue is true when a download failed or is stuck (Radarr/Sonarr
// show it orange or red).
func downloadHasIssue(queue []arr.QueueItem) bool {
	for _, item := range queue {
		switch {
		case item.TrackedStatus == "error", item.TrackedStatus == "warning":
			return true
		case item.Status == "failed", item.Status == "warning":
			return true
		}
	}
	return false
}

// notifyReady sends "<title> is ready in Jellyfin" once, when a title that
// someone downloaded from the app arrives in Jellyfin.
func (s *Server) notifyReady(title store.Media, library *store.MediaLibrary, now time.Time) {
	arrived := title.Library != nil && title.Library.State != store.LibraryInJellyfin && library.State == store.LibraryInJellyfin
	if !arrived || title.DownloadRequestedAt == nil || library.ReadyNotifiedAt != nil {
		return
	}
	library.ReadyNotifiedAt = &now
	// A zero actor: everyone in the household gets it.
	s.notifier.Notify(title.HouseholdID, bson.ObjectID{}, push.Notification{
		Title:       "Ready to watch",
		Body:        fmt.Sprintf("%s is now in Jellyfin.", title.Title),
		TitleLocKey: "push.library.ready.title",
		BodyLocKey:  "push.library.ready.body",
		BodyLocArgs: []string{title.Title},
		ThreadID:    "watchlist",
		Data:        map[string]string{"kind": "media", "mediaId": title.ID.Hex()},
	})
}

// --- Routes ---------------------------------------------------------------------

// refreshLibrary reads the title's tool again (queue, and titles when the title
// is not known yet) and returns the title with its new state. It is rate
// limited per user, as the app calls it when a title is opened.
func (s *Server) refreshLibrary(w http.ResponseWriter, r *http.Request, caller principal) error {
	media, err := s.mediaFromPath(r, caller)
	if err != nil {
		return err
	}
	shows := []store.Media{*media}
	if err := s.fillShowFields(r.Context(), caller.HouseholdID, requestLanguage(r), shows); err != nil {
		return err
	}
	*media = shows[0]
	tool := toolFor(media.Kind)
	library := s.libraries()[tool]
	if media.Kind != store.MediaKindMovie && media.Kind != store.MediaKindShow || library == nil {
		writeJSON(w, http.StatusOK, media)
		return nil
	}
	if !s.refreshLimiter.Allow(caller.User.ID.Hex()) {
		// Too soon after the last refresh: the stored state is fresh enough.
		writeJSON(w, http.StatusOK, media)
		return nil
	}
	ctx := r.Context()
	data := s.library.get(tool)
	if !data.loaded || newArrIndex(data.titles).find(*media) == nil {
		if err := s.readTitles(ctx, tool, library); err != nil {
			return arrError(err)
		}
	}
	finished, err := s.readQueue(ctx, tool, library)
	if err != nil {
		return arrError(err)
	}
	if len(finished) > 0 {
		// A download ended: read the titles again to see the new file, and
		// let the loop check Jellyfin.
		if err := s.readTitles(ctx, tool, library); err != nil {
			return arrError(err)
		}
		s.triggerLibrary()
	}
	// The title and the cache are read again under the lock: it may have just
	// been removed with its files.
	s.libraryStateMu.Lock()
	defer s.libraryStateMu.Unlock()
	current, err := s.store.MediaByID(ctx, caller.HouseholdID, media.ID)
	if err != nil {
		return err
	}
	current.TV, current.NextEpisode, current.ShowStatus = media.TV, media.NextEpisode, media.ShowStatus
	media = current
	data = s.library.get(tool)
	match := newArrIndex(data.titles).find(*media)
	var queue []arr.QueueItem
	if match != nil {
		queue = data.queue[match.ID]
	}
	now := store.Now()
	state := libraryState(*media, tool, match, queue, now)
	s.notifyReady(*media, &state, now)
	if err := s.store.SetMediaLibrary(ctx, media.ID, state); err != nil {
		return err
	}
	media.Library = &state
	writeJSON(w, http.StatusOK, media)
	return nil
}

// mediaFromPath loads the watchlist title of the {mediaId} path value.
func (s *Server) mediaFromPath(r *http.Request, caller principal) (*store.Media, error) {
	mediaID, err := pathID(r, "mediaId")
	if err != nil {
		return nil, err
	}
	return s.store.MediaByID(r.Context(), caller.HouseholdID, mediaID)
}

var errNotInLibrary = &apiError{Status: http.StatusConflict, Code: "not_in_library", Message: "this title is not in Radarr/Sonarr"}

// searchAgain asks Radarr/Sonarr to look for a release of the title now.
func (s *Server) searchAgain(w http.ResponseWriter, r *http.Request, caller principal) error {
	media, err := s.mediaFromPath(r, caller)
	if err != nil {
		return err
	}
	library := s.arrServices().Library(media.Kind)
	if library == nil {
		return notConfigured(toolNames[toolFor(media.Kind)])
	}
	arrID := 0
	if media.Library != nil {
		arrID = media.Library.ArrID
	}
	if arrID == 0 {
		if err := s.readTitles(r.Context(), toolFor(media.Kind), library); err != nil {
			return arrError(err)
		}
		if match := newArrIndex(s.library.get(toolFor(media.Kind)).titles).find(*media); match != nil {
			arrID = match.ID
		}
	}
	if arrID == 0 {
		return errNotInLibrary
	}
	if err := library.SearchAgain(r.Context(), arrID); err != nil {
		return arrError(err)
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"searching": true})
	return nil
}

// adminLibraryState is the "Library sync" card of the admin page.
type adminLibraryState struct {
	Running  bool               `json:"running"`
	LastSync *librarySyncResult `json:"lastSync"`
	Tools    []adminToolState   `json:"tools"`
	Jellyfin adminJellyfinState `json:"jellyfin"`
}

// adminToolState is the cached state of one tool.
type adminToolState struct {
	Tool       string     `json:"tool"`
	Configured bool       `json:"configured"`
	Titles     int        `json:"titles"`
	Downloads  int        `json:"downloads"`
	TitlesAt   *time.Time `json:"titlesAt,omitempty"`
	QueueAt    *time.Time `json:"queueAt,omitempty"`
	Error      string     `json:"error,omitempty"`
	ErrorAt    *time.Time `json:"errorAt,omitempty"`
}

func (s *Server) libraryAdminState(ctx context.Context, caller principal) (adminLibraryState, error) {
	jellyfinState, err := s.jellyfinState(ctx, caller.HouseholdID)
	if err != nil {
		return adminLibraryState{}, err
	}
	state := adminLibraryState{
		Running:  s.libraryRunning.Load(),
		LastSync: s.lastLibrarySync.Load(),
		Jellyfin: jellyfinState,
	}
	libraries := s.libraries()
	for _, tool := range []string{toolRadarr, toolSonarr} {
		data := s.library.get(tool)
		_, configured := libraries[tool]
		toolState := adminToolState{Tool: tool, Configured: configured, Titles: len(data.titles), Error: data.err}
		for _, items := range data.queue {
			toolState.Downloads += len(items)
		}
		toolState.TitlesAt = timeOrNil(data.titlesAt)
		toolState.QueueAt = timeOrNil(data.queueAt)
		if data.err != "" {
			toolState.ErrorAt = timeOrNil(data.errAt)
		}
		state.Tools = append(state.Tools, toolState)
	}
	return state, nil
}

func timeOrNil(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	return &value
}

func (s *Server) adminLibrary(w http.ResponseWriter, r *http.Request, caller principal) error {
	state, err := s.libraryAdminState(r.Context(), caller)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, state)
	return nil
}

// adminSyncLibrary runs a full sync now and returns the new admin state.
func (s *Server) adminSyncLibrary(w http.ResponseWriter, r *http.Request, caller principal) error {
	ctx, cancel := context.WithTimeout(r.Context(), librarySyncTimeout)
	defer cancel()
	result, ran := s.syncLibrary(ctx)
	if !ran {
		return errLibrarySyncRunning
	}
	if result.Imported > 0 || (result.Jellyfin != nil && result.Jellyfin.Imported > 0) {
		// The posters of the new titles come from TMDB, in the background.
		s.triggerLibrary()
	}
	state, err := s.libraryAdminState(r.Context(), caller)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, state)
	return nil
}
