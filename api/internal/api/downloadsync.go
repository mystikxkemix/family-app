package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"familyapp/internal/arr"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// The download sync is the last part of the library sync. It copies the history
// of Radarr, Sonarr and Prowlarr into the downloads of the households, so a
// trace stays after the tools forget it (Prowlarr keeps 30 days).
//
// It can run again and again on the same events: a download is found by its
// download client id (Radarr/Sonarr), its history id (Prowlarr), or else its
// release title. It never takes away "app", requestedBy or a link made by hand.
//
// Server.downloadsMu is held around each find + save, so the sync and a grab
// from the app never create the same download twice.

// staleAfter is the time a new grab has to show up in the queue.
const staleAfter = time.Hour

// syntheticID starts the id of a download whose client gave none.
const syntheticID = "title:"

// downloadsOverlap is read again at each sync, so no event is missed.
const downloadsOverlap = time.Hour

// A release without a download id is the same download as a history event
// when the event is not before it, and not long after.
const (
	sameGrabBefore = 5 * time.Minute
	sameGrabAfter  = 24 * time.Hour
)

// titleKey normalizes a release name: tools change dots, spaces and case.
func titleKey(title string) string {
	words := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return strings.Join(words, " ")
}

// --- Titles of a household -----------------------------------------------------------

type arrTitle struct {
	kind string
	id   int
}

// arrMedia maps the Radarr/Sonarr ids to the household's watchlist titles.
func (s *Server) arrMedia(media []store.Media) map[arrTitle]store.Media {
	indexes := map[string]titleIndex[arr.LibraryTitle]{
		store.MediaKindMovie: newArrIndex(s.library.get(toolRadarr).titles),
		store.MediaKindShow:  newArrIndex(s.library.get(toolSonarr).titles),
	}
	result := make(map[arrTitle]store.Media, len(media))
	for _, title := range media {
		index, known := indexes[title.Kind]
		if !known {
			continue
		}
		if match := index.find(title); match != nil {
			result[arrTitle{title.Kind, match.ID}] = title
		} else if title.Library != nil && title.Library.ArrID > 0 {
			result[arrTitle{title.Kind, title.Library.ArrID}] = title
		}
	}
	return result
}

// linkDownload links a download to its title, when nobody chose otherwise.
func linkDownload(download *store.Download, titles map[arrTitle]store.Media) bool {
	if download.MediaID != nil || download.LinkedByHand || download.ArrID == 0 {
		return false
	}
	media, found := titles[arrTitle{download.Kind, download.ArrID}]
	if !found {
		return false
	}
	download.MediaID = &media.ID
	return true
}

// parseRelease asks Radarr and Sonarr which title a release belongs to, and
// sets it on the download. kind may be empty.
func (s *Server) parseRelease(ctx context.Context, download *store.Download, titles map[arrTitle]store.Media) {
	libraries := s.libraries()
	for _, tool := range []string{toolRadarr, toolSonarr} {
		library := libraries[tool]
		kind := store.MediaKindMovie
		if tool == toolSonarr {
			kind = store.MediaKindShow
		}
		if library == nil || download.Kind != "" && download.Kind != kind {
			continue
		}
		parsed, err := library.Parse(ctx, download.ReleaseTitle)
		if err != nil {
			s.log.Warn("download parse failed", "tool", tool, "error", errorText(err))
			continue
		}
		if _, found := titles[arrTitle{kind, parsed.TitleID}]; !found {
			continue
		}
		download.Kind, download.ArrID = kind, parsed.TitleID
		if download.Season == nil {
			download.Season, download.Episode = parsed.Season, parsed.Episode
		}
		linkDownload(download, titles)
		return
	}
}

// --- Sync --------------------------------------------------------------------------

// downloadHousehold is a household the sync writes downloads for.
type downloadHousehold struct {
	id bson.ObjectID
	// imports is true for the households linked to Jellyfin: they get every
	// download. The others only get news of what they sent from the app.
	imports bool
	titles  map[arrTitle]store.Media
	// media is the whole watchlist, to link by name.
	media []store.Media
}

func (s *Server) downloadHouseholds(ctx context.Context) ([]downloadHousehold, error) {
	linked, err := s.store.JellyfinHouseholds(ctx)
	if err != nil {
		return nil, err
	}
	senders, err := s.store.AppDownloadHouseholds(ctx)
	if err != nil {
		return nil, err
	}
	var households []downloadHousehold
	for _, household := range linked {
		households = append(households, downloadHousehold{id: household.ID, imports: true})
	}
	for _, id := range senders {
		if !slices.ContainsFunc(households, func(h downloadHousehold) bool { return h.id == id }) {
			households = append(households, downloadHousehold{id: id})
		}
	}
	for i := range households {
		if households[i].media, err = s.store.MediaItems(ctx, households[i].id, ""); err != nil {
			return nil, err
		}
		households[i].titles = s.arrMedia(households[i].media)
	}
	return households, nil
}

// syncDownloads copies the histories. It returns one message per tool that
// failed: the others still run.
func (s *Server) syncDownloads(ctx context.Context) []string {
	households, err := s.downloadHouseholds(ctx)
	if err != nil {
		return []string{"downloads: " + err.Error()}
	}
	if len(households) == 0 {
		return nil
	}
	var failures []string
	fail := func(tool string, err error) {
		failures = append(failures, tool+" history: "+errorText(err))
		s.log.Warn("download sync: tool failed", "tool", tool, "error", errorText(err))
	}
	// Radarr/Sonarr first: Prowlarr also lists their grabs.
	libraries := s.libraries()
	for _, tool := range []string{toolRadarr, toolSonarr} {
		if library := libraries[tool]; library != nil {
			if err := s.syncArrHistory(ctx, tool, library, households); err != nil {
				fail(library.Name(), err)
			}
		}
	}
	if prowlarr := s.arrServices().Prowlarr; prowlarr != nil {
		if err := s.syncGrabs(ctx, prowlarr, households); err != nil {
			fail("Prowlarr", err)
		}
	}
	// Titles added to a watchlist since their download was seen.
	for _, household := range households {
		if err := s.linkOldDownloads(ctx, household); err != nil {
			failures = append(failures, "downloads: "+err.Error())
		}
	}
	return failures
}

// readSince returns where to start reading a history: the oldest point any
// household needs.
func (s *Server) readSince(ctx context.Context, tool string, households []downloadHousehold) (time.Time, error) {
	var since time.Time
	for i, household := range households {
		at, err := s.store.DownloadsSyncedAt(ctx, household.id, tool)
		if err != nil {
			return time.Time{}, err
		}
		if at.IsZero() {
			return time.Time{}, nil
		}
		if i == 0 || at.Before(since) {
			since = at
		}
	}
	return since.Add(-downloadsOverlap), nil
}

func (s *Server) saveSynced(ctx context.Context, tool string, households []downloadHousehold, at time.Time) error {
	for _, household := range households {
		if err := s.store.SetDownloadsSyncedAt(ctx, household.id, tool, at); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) syncArrHistory(ctx context.Context, tool string, library *arr.Library, households []downloadHousehold) error {
	since, err := s.readSince(ctx, tool, households)
	if err != nil {
		return err
	}
	start := store.Now()
	// Read before the history: a download that left the queue before this read
	// has its import or failure in the history.
	queue, complete, queueErr := library.QueuedReleases(ctx)
	if queueErr != nil {
		s.log.Warn("download sync: queue", "tool", tool, "error", errorText(queueErr))
	}
	events, err := library.History(ctx, since)
	if err != nil {
		return err
	}
	slices.SortStableFunc(events, func(a, b arr.HistoryEvent) int { return a.Date.Compare(b.Date) })
	// One download may have many events: a season pack has one per episode.
	groups := map[string][]arr.HistoryEvent{}
	var order []string
	for _, event := range events {
		id := strings.ToLower(event.DownloadID)
		if id == "" {
			if event.Event != arr.EventGrabbed {
				continue
			}
			// Some download clients give no id.
			id = fmt.Sprintf(syntheticID+"%s:%s", titleKey(event.Title), event.Date.Format(time.DateOnly))
		}
		if _, known := groups[id]; !known {
			order = append(order, id)
		}
		groups[id] = append(groups[id], event)
	}
	kind := store.MediaKindMovie
	if tool == toolSonarr {
		kind = store.MediaKindShow
	}
	for _, household := range households {
		for _, id := range order {
			if err := s.mergeHistory(ctx, household, tool, kind, id, groups[id]); err != nil {
				return err
			}
		}
	}
	if queueErr == nil && complete {
		for _, household := range households {
			if err := s.checkQueued(ctx, household.id, tool, queue); err != nil {
				return err
			}
		}
	}
	return s.saveSynced(ctx, tool, households, start)
}

// sameRelease tells if a queue item belongs to a download: by download id, or
// by release title when the download has none.
func sameRelease(download *store.Download, downloadID, title string) bool {
	if download.DownloadID != "" && !strings.HasPrefix(download.DownloadID, syntheticID) {
		return strings.EqualFold(downloadID, download.DownloadID)
	}
	return titleKey(title) == download.TitleKey
}

// checkQueued compares the downloads without a result with the whole queue of
// their tool. One that is not there stops being "downloading" (old grabs have
// no import event, others were removed by hand). One that is there again is
// "downloading" again.
func (s *Server) checkQueued(ctx context.Context, householdID bson.ObjectID, tool string, queue []arr.QueuedRelease) error {
	s.downloadsMu.Lock()
	defer s.downloadsMu.Unlock()
	downloads, err := s.store.PendingDownloads(ctx, householdID, tool)
	if err != nil {
		return err
	}
	for _, download := range downloads {
		queued := slices.ContainsFunc(queue, func(item arr.QueuedRelease) bool {
			return sameRelease(&download, item.DownloadID, item.Title)
		})
		switch {
		case queued && download.State == store.DownloadUnknown:
			download.State = store.DownloadDownloading
		case !queued && download.State == store.DownloadDownloading && time.Since(download.GrabbedAt) > staleAfter:
			download.State, download.Message = store.DownloadUnknown, ""
		default:
			continue
		}
		if err := s.store.SaveDownload(ctx, &download); err != nil {
			return err
		}
	}
	return nil
}

// waitingDownload is the download without a download id that a grab of this
// title at this date belongs to (sent from the app, or seen by Prowlarr).
func (s *Server) waitingDownload(ctx context.Context, householdID bson.ObjectID, tool, key string, arrID int, grabbedAt time.Time) (*store.Download, error) {
	if key == "" {
		return nil, nil
	}
	candidates, err := s.store.DownloadsByTitle(ctx, householdID, key)
	if err != nil {
		return nil, err
	}
	for _, candidate := range candidates {
		if candidate.DownloadID != "" || candidate.Tool != tool && candidate.Tool != store.SourceProwlarr {
			continue
		}
		if candidate.ArrID != 0 && arrID != 0 && candidate.ArrID != arrID {
			continue
		}
		if grabbedAt.Before(candidate.GrabbedAt.Add(-sameGrabBefore)) || grabbedAt.After(candidate.GrabbedAt.Add(sameGrabAfter)) {
			continue
		}
		return &candidate, nil
	}
	return nil, nil
}

// mergeHistory applies the events of one download (oldest first) to a household.
func (s *Server) mergeHistory(ctx context.Context, household downloadHousehold, tool, kind, id string, events []arr.HistoryEvent) error {
	var grab *arr.HistoryEvent
	for i := range events {
		if events[i].Event == arr.EventGrabbed {
			grab = &events[i]
		}
	}

	s.downloadsMu.Lock()
	defer s.downloadsMu.Unlock()
	download, err := s.store.DownloadByClientID(ctx, household.id, tool, id)
	if errors.Is(err, store.ErrNotFound) {
		download, err = nil, nil
	}
	if err != nil {
		return err
	}
	var waiting *store.Download
	if grab != nil {
		if waiting, err = s.waitingDownload(ctx, household.id, tool, titleKey(grab.Title), grab.TitleID, grab.Date); err != nil {
			return err
		}
	}
	switch {
	case download == nil && waiting != nil:
		download = waiting
		download.Tool, download.DownloadID = tool, id
		if download.Source == store.SourceProwlarr {
			download.Source = tool
		}
	case download == nil:
		// Without a grab there is no release name to keep.
		if grab == nil || !household.imports {
			return nil
		}
		download = &store.Download{
			HouseholdID: household.id, Kind: kind, Tool: tool, DownloadID: id, Source: tool,
			ReleaseTitle: grab.Title, TitleKey: titleKey(grab.Title), GrabbedAt: grab.Date, State: store.DownloadDownloading,
		}
	case waiting != nil && waiting.ID != download.ID:
		// The same release sent again: keep one download.
		if err := s.store.DeleteDownload(ctx, household.id, waiting.ID); err != nil {
			return err
		}
		absorb(download, waiting)
	}

	if download.ArrID == 0 {
		download.ArrID, download.Kind = events[0].TitleID, kind
	}
	applyEpisodes(download, events)
	for _, event := range events {
		applyEvent(download, event)
	}
	linkDownload(download, household.titles)
	return s.store.SaveDownload(ctx, download)
}

// absorb moves what must not be lost from a duplicate download.
func absorb(download, duplicate *store.Download) {
	if duplicate.Source == store.SourceApp {
		download.Source, download.RequestedBy = store.SourceApp, duplicate.RequestedBy
	}
	if duplicate.LinkedByHand && !download.LinkedByHand {
		download.MediaID, download.LinkedByHand = duplicate.MediaID, true
	} else if download.MediaID == nil && !download.LinkedByHand {
		download.MediaID = duplicate.MediaID
	}
	download.ProwlarrIDs = append(download.ProwlarrIDs, duplicate.ProwlarrIDs...)
}

// applyEpisodes sets the season and episode. Several episodes make a season
// pack, which has no episode number.
func applyEpisodes(download *store.Download, events []arr.HistoryEvent) {
	var season, episode *int
	manySeasons, manyEpisodes := false, false
	for _, event := range events {
		if event.Season == nil || event.Episode == nil {
			continue
		}
		if season == nil {
			season, episode = event.Season, event.Episode
			continue
		}
		manySeasons = manySeasons || *season != *event.Season
		manyEpisodes = manyEpisodes || *season != *event.Season || *episode != *event.Episode
	}
	switch {
	case season == nil:
		return
	case download.Season == nil:
		download.Season, download.Episode = season, episode
	case download.Episode != nil && *download.Episode != *episode:
		download.Episode = nil
	}
	if manyEpisodes {
		download.Episode = nil
	}
	if manySeasons {
		download.Season = nil
	}
}

func applyEvent(download *store.Download, event arr.HistoryEvent) {
	switch event.Event {
	case arr.EventGrabbed:
		download.State, download.FinishedAt, download.Message = store.DownloadDownloading, nil, ""
		if download.Source != store.SourceApp {
			download.GrabbedAt = event.Date
		}
		if event.Quality != "" {
			download.Quality = event.Quality
		}
		if len(event.Languages) > 0 {
			download.Languages = event.Languages
		}
		if event.Size > 0 {
			download.Size = event.Size
		}
		if event.Indexer != "" {
			download.Indexer = event.Indexer
		}
	case arr.EventImported:
		date := event.Date
		download.State, download.FinishedAt, download.Message = store.DownloadImported, &date, ""
	case arr.EventFailed:
		date := event.Date
		download.State, download.FinishedAt, download.Message = store.DownloadFailed, &date, event.Message
	}
}

func (s *Server) syncGrabs(ctx context.Context, prowlarr *arr.Indexers, households []downloadHousehold) error {
	since, err := s.readSince(ctx, store.SourceProwlarr, households)
	if err != nil {
		return err
	}
	start := store.Now()
	grabs, err := prowlarr.Grabs(ctx, since)
	if err != nil {
		return err
	}
	slices.SortStableFunc(grabs, func(a, b arr.ProwlarrGrab) int { return a.Date.Compare(b.Date) })
	for _, household := range households {
		for _, grab := range grabs {
			if err := s.mergeGrab(ctx, household, grab); err != nil {
				return err
			}
		}
	}
	return s.saveSynced(ctx, store.SourceProwlarr, households, start)
}

// mergeGrab adds a Prowlarr grab to a household, unless the download is known.
func (s *Server) mergeGrab(ctx context.Context, household downloadHousehold, grab arr.ProwlarrGrab) error {
	known, err := s.knownGrab(ctx, household.id, grab)
	if err != nil || known || !household.imports {
		return err
	}
	download := &store.Download{
		HouseholdID: household.id, Tool: store.SourceProwlarr, Source: store.SourceProwlarr,
		ReleaseTitle: grab.Title, TitleKey: titleKey(grab.Title), Indexer: arr.Scrub(grab.Indexer),
		Size: grab.Size, GrabbedAt: grab.Date, State: store.DownloadUnknown, ProwlarrIDs: []int{grab.ID},
	}
	// Outside the lock: it calls Radarr and Sonarr.
	s.parseRelease(ctx, download, household.titles)
	linkByName(download, household.media)
	s.downloadsMu.Lock()
	defer s.downloadsMu.Unlock()
	// A grab from the app may have saved it meanwhile.
	if known, err := s.attachGrab(ctx, household.id, grab); err != nil || known {
		return err
	}
	return s.store.SaveDownload(ctx, download)
}

func (s *Server) knownGrab(ctx context.Context, householdID bson.ObjectID, grab arr.ProwlarrGrab) (bool, error) {
	s.downloadsMu.Lock()
	defer s.downloadsMu.Unlock()
	return s.attachGrab(ctx, householdID, grab)
}

// attachGrab returns true when the grab is already saved, or belongs to a
// download with the same release title (which then keeps its history id).
// The caller holds downloadsMu.
func (s *Server) attachGrab(ctx context.Context, householdID bson.ObjectID, grab arr.ProwlarrGrab) (bool, error) {
	_, err := s.store.DownloadByProwlarrID(ctx, householdID, grab.ID)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	candidates, err := s.store.DownloadsByTitle(ctx, householdID, titleKey(grab.Title))
	if err != nil {
		return false, err
	}
	for _, candidate := range candidates {
		fromArr := candidate.Tool == toolRadarr || candidate.Tool == toolSonarr
		if !fromArr && grab.Date.Sub(candidate.GrabbedAt).Abs() > sameGrabAfter {
			continue
		}
		candidate.ProwlarrIDs = append(candidate.ProwlarrIDs, grab.ID)
		if candidate.Size == 0 {
			candidate.Size = grab.Size
		}
		if candidate.Indexer == "" {
			candidate.Indexer = arr.Scrub(grab.Indexer)
		}
		return true, s.store.SaveDownload(ctx, &candidate)
	}
	return false, nil
}

func (s *Server) linkOldDownloads(ctx context.Context, household downloadHousehold) error {
	s.downloadsMu.Lock()
	defer s.downloadsMu.Unlock()
	downloads, err := s.store.UnlinkedDownloads(ctx, household.id)
	if err != nil {
		return err
	}
	for _, download := range downloads {
		if linkDownload(&download, household.titles) || linkByName(&download, household.media) {
			if err := s.store.SaveDownload(ctx, &download); err != nil {
				return err
			}
		}
	}
	return nil
}
