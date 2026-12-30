package api

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"familyapp/internal/arr"
	"familyapp/internal/jellyfin"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Removal of one season of a show: Sonarr stops monitoring it, then its
// downloads and files go. The show stays in Sonarr, Jellyfin and the
// watchlist, and nothing of the other seasons is touched.

var errSharedDownload = &apiError{Status: http.StatusConflict, Code: "shared_download",
	Message: "a download holds this season and others"}

// entriesOfSeason are the queue records of one season.
func entriesOfSeason(queue []arr.QueueEntry, season int) []arr.QueueEntry {
	var entries []arr.QueueEntry
	for _, entry := range queue {
		if entry.Season != nil && *entry.Season == season {
			entries = append(entries, entry)
		}
	}
	return entries
}

// seasonDownloads are the queue records to cancel for a season. Cancelling one
// record removes the whole download, so a download that also holds another (or
// an unknown) season is refused.
func seasonDownloads(queue []arr.QueueEntry, season int) ([]arr.QueueEntry, error) {
	entries := entriesOfSeason(queue, season)
	ids := map[string]bool{}
	for _, entry := range entries {
		if entry.DownloadID != "" {
			ids[entry.DownloadID] = true
		}
	}
	for _, entry := range queue {
		if ids[entry.DownloadID] && (entry.Season == nil || *entry.Season != season) {
			return nil, errSharedDownload
		}
	}
	return entries, nil
}

// removeSeason deletes the files of one season. The caller holds the removal
// locks.
func (s *Server) removeSeason(ctx context.Context, w http.ResponseWriter, r *http.Request, caller principal,
	media *store.Media, show *removalTarget, season int, token string) error {
	target := show.ofSeason(season)
	if len(target.files) == 0 || target.token() != token {
		return errFilesChanged
	}
	queue, err := target.library.QueueEntries(ctx, target.title.ID)
	if err != nil {
		return arrError(err)
	}
	downloads, err := seasonDownloads(queue, season)
	if err != nil {
		return err
	}
	listed, itemIDs, err := s.removalRecords(ctx, media, target)
	if err != nil {
		return err
	}
	// Read before the files go: the show's folders and the season's episodes.
	locations := s.jellyfinLocations(ctx, itemIDs)
	episodeIDs := s.jellyfinSeason(ctx, itemIDs, season)

	// First the monitoring and the downloads: they would bring files back.
	if err := target.library.StopMonitoringSeason(ctx, target.title.ID, season); err != nil {
		return arrError(err)
	}
	if err := target.library.CancelDownloads(ctx, downloads); err != nil {
		return arrError(err)
	}
	if err := s.deleteFiles(ctx, target); err != nil {
		s.log.Warn("removal: files not deleted", "by", caller.User.Username, "title", target.title.Title,
			"season", season, "error", errorText(err))
		s.triggerLibrary()
		return errFilesNotDeleted
	}
	s.log.Info("season files removed", "by", caller.User.Username, "title", target.title.Title,
		"season", season, "files", len(target.files))
	// Hidden before the answer: the next reads must not show them.
	s.removed.add(episodeIDs)
	s.watching.reset()
	defer s.reportRemoval(ctx, episodeIDs, locations, (*jellyfin.Client).ReportModified)
	// The download history follows at once.
	defer s.triggerLibrary()
	if err := s.refreshSeasonState(ctx, listed, target, len(show.files) == len(target.files)); err != nil {
		return err
	}
	return s.writeKept(ctx, w, r, caller, media)
}

// jellyfinSeason returns the items of the episodes Jellyfin has in a season of
// the show. Best effort: without them the episodes show until Jellyfin scanned.
func (s *Server) jellyfinSeason(ctx context.Context, seriesIDs []string, season int) []string {
	client := s.jellyfinClient()
	if client == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, jellyfinNewsTimeout)
	defer cancel()
	var ids []string
	for _, seriesID := range seriesIDs {
		episodes, err := client.Episodes(ctx, seriesID, "")
		if err != nil {
			s.log.Warn("removal: Jellyfin episodes", "error", err)
			continue
		}
		for _, episode := range episodes {
			if !episode.Virtual && episode.Season == season {
				ids = append(ids, episode.ID)
			}
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// refreshSeasonState reads Sonarr again and stores the new library state of the
// show. A show without any file left (empty) is not said to be available.
func (s *Server) refreshSeasonState(ctx context.Context, listed []store.Media, target *removalTarget, empty bool) error {
	// A read that fails keeps the old data: the next sync corrects it.
	if err := s.readTitles(ctx, target.tool, target.library); err != nil {
		s.log.Warn("removal: Sonarr titles", "error", errorText(err))
	}
	if _, err := s.readQueue(ctx, target.tool, target.library); err != nil {
		s.log.Warn("removal: Sonarr queue", "error", errorText(err))
	}
	s.libraryStateMu.Lock()
	defer s.libraryStateMu.Unlock()
	data := s.library.get(target.tool)
	index := newArrIndex(data.titles)
	now := store.Now()
	for _, title := range listed {
		set := bson.M{}
		update := bson.M{"$set": set}
		if empty {
			if title.Jellyfin != nil {
				title.Jellyfin.Available = false
				set["jellyfin.available"] = false
			}
			update["$unset"] = bson.M{"downloadRequestedAt": ""}
		}
		match := index.find(title)
		var queue []arr.QueueItem
		if match != nil {
			queue = data.queue[match.ID]
		}
		set["library"] = libraryState(title, target.tool, match, queue, now)
		if _, err := s.store.UpdateMedia(ctx, title.HouseholdID, title.ID, update); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return nil
}
