package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"familyapp/internal/arr"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Routes of the releases and downloads: search a release, send it, and see
// what was downloaded (downloadsync.go fills in the rest).

const (
	// maxDownloads is the size of the household's download list.
	maxDownloads = 200
	// liveTimeout limits the live reads of a page: the stored data is shown
	// when a tool is slow or down.
	liveTimeout = 15 * time.Second
	// parseTimeout keeps the old grab route quick.
	parseTimeout = 5 * time.Second
	// releaseTTL is how long a search result is remembered.
	releaseTTL = time.Hour
)

// A new series has no episodes until Sonarr has read them.
var (
	episodeWait  = 2 * time.Second
	episodeTries = 15
)

var errReleaseExpired = &apiError{Status: http.StatusConflict, Code: "release_expired", Message: "this search is too old, search again"}

// --- Search results -------------------------------------------------------------------

type releaseKey struct {
	household bson.ObjectID
	guid      string
	indexerID int
}

type cachedRelease struct {
	// guid is the real one, when the client got a reference instead.
	guid    string
	kind    string
	title   string
	indexer string
	size    int64
	at      time.Time
}

// releaseCache remembers the search results of the last hour.
type releaseCache struct {
	mu      sync.Mutex
	entries map[releaseKey]cachedRelease
}

func (c *releaseCache) put(key releaseKey, entry cachedRelease) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[releaseKey]cachedRelease{}
	}
	entry.at = time.Now()
	c.entries[key] = entry
}

func (c *releaseCache) get(key releaseKey) (cachedRelease, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, found := c.entries[key]
	return entry, found && time.Since(entry.at) < releaseTTL
}

func (c *releaseCache) prune() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, entry := range c.entries {
		if time.Since(entry.at) >= releaseTTL {
			delete(c.entries, key)
		}
	}
}

const guidReference = "ref:"

// publicGUID replaces a guid that is a link (it can hold a secret key) with a
// reference to it.
func publicGUID(guid string) string {
	lower := strings.ToLower(guid)
	if !strings.Contains(lower, "://") && !strings.HasPrefix(lower, "magnet:") {
		return guid
	}
	sum := sha256.Sum256([]byte(guid))
	return guidReference + hex.EncodeToString(sum[:16])
}

// --- Search -----------------------------------------------------------------------

type episodeRequest struct {
	Season  *int `json:"season"`
	Episode *int `json:"episode"`
}

func (request episodeRequest) check() error {
	switch {
	case request.Season != nil && (*request.Season < 0 || *request.Season > 10000):
		return badRequest("season is not valid")
	case request.Episode != nil && (*request.Episode < 0 || *request.Episode > 100000):
		return badRequest("episode is not valid")
	case request.Episode != nil && request.Season == nil:
		return badRequest("season is required")
	}
	return nil
}

// titleInTool returns the Radarr/Sonarr id of a watchlist title, 0 when the
// tool does not have it.
func (s *Server) titleInTool(ctx context.Context, library *arr.Library, media store.Media) (int, error) {
	tool := toolFor(media.Kind)
	if data := s.library.get(tool); data.loaded {
		if match := newArrIndex(data.titles).find(media); match != nil {
			return match.ID, nil
		}
	}
	if err := s.readTitles(ctx, tool, library); err != nil {
		return 0, err
	}
	if match := newArrIndex(s.library.get(tool).titles).find(media); match != nil {
		return match.ID, nil
	}
	return 0, nil
}

// searchMediaReleases lists the releases of a watchlist title.
func (s *Server) searchMediaReleases(w http.ResponseWriter, r *http.Request, caller principal) error {
	media, err := s.mediaFromPath(r, caller)
	if err != nil {
		return err
	}
	var request episodeRequest
	// A movie may be searched without any body.
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return badRequest("invalid body")
	}
	if len(bytes.TrimSpace(body)) > 0 {
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := decodeJSON(r, &request); err != nil {
			return err
		}
	}
	if media.Kind == store.MediaKindShow && request.Season == nil {
		return badRequest("season is required for a show")
	}
	if err := request.check(); err != nil {
		return err
	}
	services := s.arrServices()
	library := services.Library(media.Kind)
	if library == nil && services.Prowlarr == nil {
		return notConfigured(toolNames[toolFor(media.Kind)] + " or Prowlarr")
	}
	key := searchKey{household: caller.HouseholdID, media: media.ID, season: -1, episode: -1}
	// A movie has no season: one search, whatever the body says.
	if media.Kind == store.MediaKindShow {
		key.season = *request.Season
		if request.Episode != nil {
			key.episode = *request.Episode
		}
	}
	household, title := caller.HouseholdID, *media
	job := s.searches.join(key, func(ctx context.Context) ([]arr.MediaRelease, error) {
		return s.findReleases(ctx, household, title, request)
	})
	wait := time.NewTimer(searchWait)
	defer wait.Stop()
	select {
	case <-job.done:
	case <-wait.C:
		writeJSON(w, http.StatusAccepted, map[string]bool{"searching": true})
		return nil
	case <-r.Context().Done():
		// The client left: the search goes on, its result stays for later.
		return nil
	}
	s.searches.forget(key, job)
	if job.err != nil {
		return arrError(job.err)
	}
	writeJSON(w, http.StatusOK, job.releases)
	return nil
}

// findReleases runs one search and remembers its results for the grab.
func (s *Server) findReleases(ctx context.Context, householdID bson.ObjectID, media store.Media, request episodeRequest) ([]arr.MediaRelease, error) {
	services := s.arrServices()
	var releases []arr.MediaRelease
	var err error
	if library := services.Library(media.Kind); library != nil {
		releases, err = s.arrReleases(ctx, library, media, request)
	} else if services.Prowlarr != nil {
		term := media.Title
		switch {
		case media.Kind == store.MediaKindShow:
			term += fmt.Sprintf(" S%02d", *request.Season)
			if request.Episode != nil {
				term += fmt.Sprintf("E%02d", *request.Episode)
			}
		case media.Year > 0:
			term += fmt.Sprintf(" %d", media.Year)
		}
		releases, err = services.Prowlarr.SearchReleases(ctx, term, media.Kind)
	} else {
		return nil, notConfigured(toolNames[toolFor(media.Kind)] + " or Prowlarr")
	}
	if err != nil {
		return nil, err
	}
	s.releases.prune()
	for i := range releases {
		release := &releases[i]
		public := publicGUID(release.GUID)
		s.releases.put(releaseKey{householdID, public, release.IndexerID}, cachedRelease{
			guid: release.GUID, kind: media.Kind, title: release.Title, indexer: release.Indexer, size: release.Size,
		})
		release.GUID = public
	}
	return releases, nil
}

var errEpisodeNotFound = &apiError{Status: http.StatusNotFound, Code: "not_found", Message: "Sonarr does not know this episode"}

func (s *Server) arrReleases(ctx context.Context, library *arr.Library, media store.Media, request episodeRequest) ([]arr.MediaRelease, error) {
	id, err := s.titleInTool(ctx, library, media)
	if err != nil {
		return nil, err
	}
	added := false
	if id == 0 {
		// Not monitored, like downloadMedia: only this release is downloaded.
		if _, err := library.Add(ctx, media.ExternalIDs); err != nil {
			return nil, err
		}
		added = true
		s.triggerLibrary()
		if id, err = s.titleInTool(ctx, library, media); err != nil {
			return nil, err
		}
		if id == 0 {
			return nil, errNotInLibrary
		}
	}
	search := arr.ReleaseQuery{TitleID: id}
	if media.Kind == store.MediaKindShow {
		search.Season = *request.Season
		if added || request.Episode != nil {
			if search.EpisodeID, err = findEpisode(ctx, library, id, request, added); err != nil {
				return nil, err
			}
		}
	}
	return library.Releases(ctx, search)
}

// findEpisode returns the Sonarr id of the asked episode (0 for a season),
// waiting for the episodes of a series just added.
func findEpisode(ctx context.Context, library *arr.Library, seriesID int, request episodeRequest, added bool) (int, error) {
	for try := 1; ; try++ {
		episodes, err := library.Episodes(ctx, seriesID)
		if err != nil {
			return 0, err
		}
		if len(episodes) > 0 && request.Episode == nil {
			return 0, nil
		}
		for _, episode := range episodes {
			if request.Episode != nil && episode.SeasonNumber == *request.Season && episode.EpisodeNumber == *request.Episode {
				return episode.ID, nil
			}
		}
		if !added || len(episodes) > 0 || try >= episodeTries {
			if request.Episode == nil {
				return 0, nil
			}
			return 0, errEpisodeNotFound
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(episodeWait):
		}
	}
}

// --- Grab -----------------------------------------------------------------------------

type releaseInfo struct {
	Title     string   `json:"title"`
	Quality   string   `json:"quality"`
	Languages []string `json:"languages"`
	Size      int64    `json:"size"`
	Indexer   string   `json:"indexer"`
}

type mediaGrabRequest struct {
	GUID      string      `json:"guid"`
	IndexerID int         `json:"indexerId"`
	Season    *int        `json:"season"`
	Episode   *int        `json:"episode"`
	Release   releaseInfo `json:"release"`
}

func (request *mediaGrabRequest) check() error {
	if strings.TrimSpace(request.GUID) == "" || len(request.GUID) > 2000 || request.IndexerID <= 0 {
		return badRequest("guid and indexerId are required")
	}
	if err := (episodeRequest{request.Season, request.Episode}).check(); err != nil {
		return err
	}
	info := &request.Release
	var err error
	if info.Title, err = cleanText("release.title", info.Title, true, 500); err != nil {
		return err
	}
	if info.Quality, err = cleanText("release.quality", info.Quality, false, 100); err != nil {
		return err
	}
	if info.Indexer, err = cleanText("release.indexer", info.Indexer, false, 200); err != nil {
		return err
	}
	if len(info.Languages) > 50 || slices.ContainsFunc(info.Languages, func(l string) bool { return len(l) > 100 }) {
		return badRequest("release.languages is not valid")
	}
	if info.Size < 0 {
		return badRequest("release.size is not valid")
	}
	return nil
}

// grabMediaRelease sends a release of a watchlist title and keeps its trace.
func (s *Server) grabMediaRelease(w http.ResponseWriter, r *http.Request, caller principal) error {
	media, err := s.mediaFromPath(r, caller)
	if err != nil {
		return err
	}
	var request mediaGrabRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	if err := request.check(); err != nil {
		return err
	}
	services := s.arrServices()
	library := services.Library(media.Kind)
	if library == nil && services.Prowlarr == nil {
		return notConfigured(toolNames[toolFor(media.Kind)] + " or Prowlarr")
	}
	guid := request.GUID
	if cached, found := s.releases.get(releaseKey{caller.HouseholdID, request.GUID, request.IndexerID}); found {
		guid = cached.guid
	} else if strings.HasPrefix(guid, guidReference) {
		return errReleaseExpired
	}

	// Detached: once asked, the release is sent and saved even when the client
	// (or the server's write timeout) gives up.
	ctx := context.WithoutCancel(r.Context())
	info := request.Release
	download := &store.Download{
		HouseholdID: caller.HouseholdID, MediaID: &media.ID, Kind: media.Kind,
		ReleaseTitle: arr.Scrub(info.Title), Season: request.Season, Episode: request.Episode,
		Quality: arr.Scrub(info.Quality), Languages: info.Languages, Size: info.Size, Indexer: arr.Scrub(info.Indexer),
		Source: store.SourceApp, RequestedBy: &caller.User.ID, GrabbedAt: store.Now(),
	}
	download.TitleKey = titleKey(download.ReleaseTitle)
	if media.Kind != store.MediaKindShow {
		download.Season, download.Episode = nil, nil
	}
	if library != nil {
		download.Tool, download.State = toolFor(media.Kind), store.DownloadDownloading
		if media.Library != nil {
			download.ArrID = media.Library.ArrID
		}
		if match := newArrIndex(s.library.get(download.Tool).titles).find(*media); match != nil {
			download.ArrID = match.ID
		}
		err = library.Grab(ctx, guid, request.IndexerID)
	} else {
		download.Tool, download.State = store.SourceProwlarr, store.DownloadUnknown
		err = services.Prowlarr.GrabRelease(ctx, guid, request.IndexerID)
	}
	if errors.Is(err, arr.ErrReleaseExpired) {
		return errReleaseExpired
	}
	if err != nil {
		return arrError(err)
	}
	if download, err = s.saveAppDownload(ctx, download); err != nil {
		return err
	}
	// The household gets the "ready to watch" push when it arrives.
	if _, err := s.store.UpdateMedia(ctx, caller.HouseholdID, media.ID, bson.M{"$set": bson.M{"downloadRequestedAt": store.Now()}}); err != nil {
		return err
	}
	s.log.Info("release grabbed", "user", caller.User.Username, "indexerId", request.IndexerID)
	s.triggerLibrary()
	decorated := []store.Download{*download}
	if err := s.decorateDownloads(ctx, caller.HouseholdID, decorated); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, decorated[0])
	return nil
}

// saveAppDownload saves a download sent from the app. The sync may have seen
// it first, or the same release was just sent: that download is completed
// instead of adding a second one.
func (s *Server) saveAppDownload(ctx context.Context, download *store.Download) (*store.Download, error) {
	s.downloadsMu.Lock()
	defer s.downloadsMu.Unlock()
	candidates, err := s.store.DownloadsByTitle(ctx, download.HouseholdID, download.TitleKey)
	if err != nil {
		return nil, err
	}
	for _, seen := range candidates {
		recent := !seen.GrabbedAt.Before(download.GrabbedAt.Add(-sameGrabBefore))
		sameTool := seen.Tool == download.Tool || seen.Tool == store.SourceProwlarr
		notSent := seen.RequestedBy == nil || seen.DownloadID == ""
		if !recent || !sameTool || !notSent {
			continue
		}
		seen.Source, seen.RequestedBy = store.SourceApp, download.RequestedBy
		if !seen.LinkedByHand {
			seen.MediaID, seen.Kind = download.MediaID, download.Kind
		}
		if seen.Season == nil {
			seen.Season, seen.Episode = download.Season, download.Episode
		}
		if seen.Tool == store.SourceProwlarr && download.Tool != store.SourceProwlarr {
			seen.Tool, seen.State = download.Tool, download.State
		}
		if seen.ArrID == 0 {
			seen.ArrID = download.ArrID
		}
		return &seen, s.store.SaveDownload(ctx, &seen)
	}
	return download, s.store.SaveDownload(ctx, download)
}

// traceOldGrab saves a release sent with POST /releases/grab (installed iPhone
// apps), which only names the guid. Without its title, the next sync finds it
// in Prowlarr's history.
func (s *Server) traceOldGrab(ctx context.Context, caller principal, guid string, indexerID int) error {
	cached, found := s.releases.get(releaseKey{caller.HouseholdID, guid, indexerID})
	if !found || cached.title == "" {
		return nil
	}
	download := &store.Download{
		HouseholdID: caller.HouseholdID, Kind: cached.kind, ReleaseTitle: arr.Scrub(cached.title),
		Indexer: arr.Scrub(cached.indexer), Size: cached.size, Source: store.SourceApp, RequestedBy: &caller.User.ID,
		GrabbedAt: store.Now(), State: store.DownloadUnknown, Tool: store.SourceProwlarr,
	}
	download.TitleKey = titleKey(download.ReleaseTitle)
	media, err := s.store.MediaItems(ctx, caller.HouseholdID, "")
	if err != nil {
		return err
	}
	parseCtx, cancel := context.WithTimeout(ctx, parseTimeout)
	defer cancel()
	s.parseRelease(parseCtx, download, s.arrMedia(media))
	_, err = s.saveAppDownload(ctx, download)
	return err
}

// --- Lists ------------------------------------------------------------------------

// decorateDownloads adds the title's name and poster, and the progress from
// the queues in memory.
func (s *Server) decorateDownloads(ctx context.Context, householdID bson.ObjectID, downloads []store.Download) error {
	if len(downloads) == 0 {
		return nil
	}
	media, err := s.store.MediaItems(ctx, householdID, "")
	if err != nil {
		return err
	}
	byID := make(map[bson.ObjectID]store.Media, len(media))
	for _, title := range media {
		byID[title.ID] = title
	}
	queues := map[string]map[int][]arr.QueueItem{
		toolRadarr: s.library.get(toolRadarr).queue,
		toolSonarr: s.library.get(toolSonarr).queue,
	}
	for i := range downloads {
		download := &downloads[i]
		if download.MediaID != nil {
			if title, found := byID[*download.MediaID]; found {
				download.MediaTitle, download.MediaPosterURL, download.Kind = title.Title, title.PosterURL, title.Kind
			}
		}
		if download.State == store.DownloadDownloading {
			addProgress(download, queues[download.Tool])
		}
	}
	return nil
}

// addProgress reads a download's progress in a queue. A season pack has one
// queue item per episode.
func addProgress(download *store.Download, queue map[int][]arr.QueueItem) {
	var size, left, timeLeft int64
	message := ""
	for _, items := range queue {
		for _, item := range items {
			if !sameRelease(download, item.DownloadID, item.Title) {
				continue
			}
			size += item.Size
			left += item.SizeLeft
			timeLeft = max(timeLeft, int64(item.TimeLeft.Seconds()))
			if message == "" {
				message = item.Message
			}
		}
	}
	if size > 0 {
		progress := float64(size-min(left, size)) / float64(size)
		download.Progress = &progress
	}
	download.TimeLeft = timeLeft
	if message != "" {
		download.Message = message
	}
}

// refreshQueues reads the queues again, for the progress of a page.
func (s *Server) refreshQueues(ctx context.Context, downloads []store.Download) {
	libraries := s.libraries()
	for tool, library := range libraries {
		active := slices.ContainsFunc(downloads, func(d store.Download) bool {
			return d.Tool == tool && d.State == store.DownloadDownloading
		})
		if !active {
			continue
		}
		finished, err := s.readQueue(ctx, tool, library)
		if err != nil {
			s.log.Warn("downloads: queue", "tool", tool, "error", errorText(err))
		}
		if len(finished) > 0 {
			s.triggerLibrary()
		}
	}
}

type mediaDownloads struct {
	Files     []arr.File       `json:"files"`
	Downloads []store.Download `json:"downloads"`
}

// mediaFiles returns the files of a title, none when its tool is off or down.
func (s *Server) mediaFiles(ctx context.Context, media store.Media) []arr.File {
	library := s.arrServices().Library(media.Kind)
	if library == nil {
		return []arr.File{}
	}
	id, err := s.titleInTool(ctx, library, media)
	var files []arr.File
	if err == nil && id != 0 {
		files, err = library.Files(ctx, id)
	}
	if err != nil {
		s.log.Warn("downloads: files", "tool", toolFor(media.Kind), "error", errorText(err))
	}
	if files == nil {
		return []arr.File{}
	}
	slices.SortStableFunc(files, func(a, b arr.File) int {
		return deref(b.AddedAt).Compare(deref(a.AddedAt))
	})
	return files
}

// listMediaDownloads is the file on the disk and the past downloads of a title.
func (s *Server) listMediaDownloads(w http.ResponseWriter, r *http.Request, caller principal) error {
	media, err := s.mediaFromPath(r, caller)
	if err != nil {
		return err
	}
	downloads, err := s.store.MediaDownloads(r.Context(), caller.HouseholdID, media.ID)
	if err != nil {
		return err
	}
	live, cancel := context.WithTimeout(r.Context(), liveTimeout)
	defer cancel()
	files := s.mediaFiles(live, *media)
	s.refreshQueues(live, downloads)
	if err := s.decorateDownloads(r.Context(), caller.HouseholdID, downloads); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, mediaDownloads{Files: files, Downloads: downloads})
	return nil
}

// listDownloads is every download of the household.
func (s *Server) listDownloads(w http.ResponseWriter, r *http.Request, caller principal) error {
	downloads, err := s.store.Downloads(r.Context(), caller.HouseholdID, maxDownloads)
	if err != nil {
		return err
	}
	live, cancel := context.WithTimeout(r.Context(), liveTimeout)
	defer cancel()
	s.refreshQueues(live, downloads)
	if err := s.decorateDownloads(r.Context(), caller.HouseholdID, downloads); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, downloads)
	return nil
}

// linkDownloadByHand links a download to a title, or unlinks it (null).
func (s *Server) linkDownloadByHand(w http.ResponseWriter, r *http.Request, caller principal) error {
	downloadID, err := pathID(r, "downloadId")
	if err != nil {
		return err
	}
	var request struct {
		// Raw, to tell null (unlink) from a missing field.
		MediaID json.RawMessage `json:"mediaId"`
	}
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	var hexID *string
	if request.MediaID == nil || json.Unmarshal(request.MediaID, &hexID) != nil {
		return badRequest("mediaId must be an id or null")
	}
	var media *store.Media
	if hexID != nil {
		mediaID, err := bson.ObjectIDFromHex(*hexID)
		if err != nil {
			return errNotFound
		}
		if media, err = s.store.MediaByID(r.Context(), caller.HouseholdID, mediaID); err != nil {
			return err
		}
	}

	s.downloadsMu.Lock()
	defer s.downloadsMu.Unlock()
	download, err := s.store.DownloadByID(r.Context(), caller.HouseholdID, downloadID)
	if err != nil {
		return err
	}
	download.LinkedByHand, download.MediaID = true, nil
	if media != nil {
		if media.Kind != download.Kind {
			// The id of the other tool, season and episode do not apply.
			download.ArrID, download.Season, download.Episode = 0, nil, nil
		}
		download.MediaID, download.Kind = &media.ID, media.Kind
	}
	if err := s.store.SaveDownload(r.Context(), download); err != nil {
		return err
	}
	decorated := []store.Download{*download}
	if err := s.decorateDownloads(r.Context(), caller.HouseholdID, decorated); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, decorated[0])
	return nil
}
