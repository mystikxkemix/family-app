package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"familyapp/internal/arr"
	"familyapp/internal/jellyfin"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Removal of a title with its video files, by an admin. Radarr (movies) and
// Sonarr (shows) delete the files; Jellyfin is only told to look again.
//
// The preview gives a token made of the files. The removal reads everything
// again and changes nothing when the token is not the same.
//
// One season of a show can also be removed alone (removal_season.go).

var (
	// removalTimeout limits one removal, once it started.
	removalTimeout = 5 * time.Minute
	// jellyfinGoneWait is how long a removed item is hidden while Jellyfin
	// still has it, jellyfinGonePoll how often Jellyfin is asked.
	jellyfinGoneWait = 3 * time.Minute
	jellyfinGonePoll = 10 * time.Second
)

// jellyfinNewsTimeout limits the calls to Jellyfin: they are best effort.
const jellyfinNewsTimeout = 10 * time.Second

var (
	errFilesChanged    = &apiError{Status: http.StatusConflict, Code: "files_changed", Message: "the files changed: check again"}
	errFilesNotDeleted = &apiError{Status: http.StatusBadGateway, Code: "files_not_deleted", Message: "the files could not be deleted"}
)

type removalPreview struct {
	Tool  string `json:"tool"`
	Title string `json:"title"`
	Year  int    `json:"year,omitempty"`
	Files int    `json:"files"`
	Size  int64  `json:"size"`
	// Names are the file names of a movie, empty for a show.
	Names []string `json:"names"`
	// Seasons is empty for a movie.
	Seasons    []removalSeason `json:"seasons"`
	Downloads  int             `json:"downloads"`
	RecycleBin bool            `json:"recycleBin"`
	Token      string          `json:"token"`
}

type removalSeason struct {
	Season *int  `json:"season"`
	Files  int   `json:"files"`
	Size   int64 `json:"size"`
	// Downloads are the running downloads with episodes of the season.
	Downloads int `json:"downloads"`
	// Token removes this season only. Absent when the season is unknown.
	Token string `json:"token,omitempty"`
}

type removalRequest struct {
	Token          *string `json:"token"`
	RemoveFromList *bool   `json:"removeFromList"`
	// Season removes one season of a show only.
	Season *int `json:"season"`
}

type removalAnswer struct {
	RemovedFromList bool         `json:"removedFromList"`
	Media           *store.Media `json:"media,omitempty"`
}

// removalTarget is a title as Radarr/Sonarr has it now.
type removalTarget struct {
	tool    string
	library *arr.Library
	title   arr.LibraryTitle
	files   []arr.DiskFile
	// season limits files to one season of a show, nil for the whole title.
	season *int
}

// ofSeason is the target limited to the files of one season.
func (t removalTarget) ofSeason(season int) *removalTarget {
	t.season = &season
	t.files = t.inScope(t.files)
	return &t
}

// inScope keeps the files of the target's season.
func (t removalTarget) inScope(files []arr.DiskFile) []arr.DiskFile {
	if t.season == nil {
		return files
	}
	return slices.DeleteFunc(slices.Clone(files), func(file arr.DiskFile) bool {
		return file.Season == nil || *file.Season != *t.season
	})
}

// token changes when the title or one of its files does. A season has its own
// token, which the other seasons do not change.
func (t removalTarget) token() string {
	files := slices.SortedFunc(slices.Values(t.files), func(a, b arr.DiskFile) int { return cmp.Compare(a.ID, b.ID) })
	hash := sha256.New()
	fmt.Fprintf(hash, "%s:%d", t.tool, t.title.ID)
	if t.season != nil {
		fmt.Fprintf(hash, ",season:%d", *t.season)
	}
	for _, file := range files {
		fmt.Fprintf(hash, ",%d:%d", file.ID, file.Size)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// removalTarget reads the tool again and finds the title by its ids, never by
// its name: a wrong match would delete the files of another title.
func (s *Server) removalTarget(ctx context.Context, media *store.Media) (*removalTarget, error) {
	if media.Kind != store.MediaKindMovie && media.Kind != store.MediaKindShow {
		return nil, errNotInLibrary
	}
	target := &removalTarget{tool: toolFor(media.Kind)}
	if target.library = s.libraries()[target.tool]; target.library == nil {
		return nil, notConfigured(toolNames[target.tool])
	}
	if err := s.readTitles(ctx, target.tool, target.library); err != nil {
		return nil, arrError(err)
	}
	var matches []arr.LibraryTitle
	for _, title := range s.library.get(target.tool).titles {
		if title.ID > 0 && sameIDs(media.Kind, media.ExternalIDs, title.ExternalIDs) {
			matches = append(matches, title)
		}
	}
	if len(matches) != 1 {
		return nil, errNotInLibrary
	}
	target.title = matches[0]
	var err error
	if target.files, err = target.library.DiskFiles(ctx, target.title.ID); err != nil {
		return nil, arrError(err)
	}
	return target, nil
}

// previewRemoval says what a removal would delete.
func (s *Server) previewRemoval(w http.ResponseWriter, r *http.Request, caller principal) error {
	media, err := s.mediaFromPath(r, caller)
	if err != nil {
		return err
	}
	target, err := s.removalTarget(r.Context(), media)
	if err != nil {
		return err
	}
	queue, err := target.library.QueueEntries(r.Context(), target.title.ID)
	if err != nil {
		return arrError(err)
	}
	writeJSON(w, http.StatusOK, previewOf(target, queue, target.library.RecycleBin(r.Context())))
	return nil
}

func previewOf(target *removalTarget, queue []arr.QueueEntry, recycleBin bool) removalPreview {
	preview := removalPreview{
		Tool: target.tool, Title: target.title.Title, Year: target.title.Year,
		Files: len(target.files), Names: []string{}, Seasons: []removalSeason{},
		RecycleBin: recycleBin, Token: target.token(),
	}
	preview.Downloads = countDownloads(queue)

	seasons := map[int]*removalSeason{}
	for _, file := range target.files {
		preview.Size += file.Size
		if target.title.Kind == store.MediaKindMovie {
			preview.Names = append(preview.Names, file.Name)
			continue
		}
		number := -1
		if file.Season != nil {
			number = *file.Season
		}
		season := seasons[number]
		if season == nil {
			season = &removalSeason{Season: file.Season}
			seasons[number] = season
		}
		season.Files++
		season.Size += file.Size
	}
	numbers := make([]int, 0, len(seasons))
	for number := range seasons {
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)
	for _, number := range numbers {
		season := seasons[number]
		if season.Season != nil {
			season.Downloads = countDownloads(entriesOfSeason(queue, number))
			season.Token = target.ofSeason(number).token()
		}
		preview.Seasons = append(preview.Seasons, *season)
	}
	return preview
}

// countDownloads counts the downloads of queue records: Sonarr has one record
// per episode of a season pack.
func countDownloads(queue []arr.QueueEntry) int {
	count := 0
	downloads := map[string]bool{}
	for _, entry := range queue {
		if entry.DownloadID == "" {
			count++
		} else {
			downloads[entry.DownloadID] = true
		}
	}
	return count + len(downloads)
}

// removeFiles deletes the files of a title or of one season of a show.
func (s *Server) removeFiles(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request removalRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	if request.Token == nil || request.RemoveFromList == nil {
		return badRequest("token and removeFromList are required")
	}
	media, err := s.mediaFromPath(r, caller)
	if err != nil {
		return err
	}
	if request.Season != nil {
		switch {
		case *request.Season < 0:
			return badRequest("season is not valid")
		case *request.RemoveFromList:
			return badRequest("a season cannot be removed from the list")
		case media.Kind != store.MediaKindShow:
			return badRequest("only shows have seasons")
		}
	}
	// The server's write timeout is too short for a big show or a busy sync.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * removalTimeout)); err != nil {
		s.log.Warn("removal: write deadline", "error", err)
	}

	// One removal at a time, and no Jellyfin sync, import or fix meanwhile.
	s.removalMu.Lock()
	defer s.removalMu.Unlock()
	s.jellyfinMu.Lock()
	defer s.jellyfinMu.Unlock()

	// A client that leaves must not stop the removal halfway.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), removalTimeout)
	defer cancel()
	// Read again: it may have changed while this waited.
	if media, err = s.store.MediaByID(ctx, caller.HouseholdID, media.ID); err != nil {
		return err
	}
	target, err := s.removalTarget(ctx, media)
	if err != nil {
		return err
	}
	if request.Season != nil {
		return s.removeSeason(ctx, w, r, caller, media, target, *request.Season, *request.Token)
	}
	if target.token() != *request.Token {
		return errFilesChanged
	}
	return s.removeTitle(ctx, w, r, caller, media, target, *request.RemoveFromList)
}

// removeTitle deletes the files of a title, removes it from Radarr/Sonarr and,
// when asked, from the watchlist. The caller holds the removal locks.
func (s *Server) removeTitle(ctx context.Context, w http.ResponseWriter, r *http.Request, caller principal,
	media *store.Media, target *removalTarget, removeFromList bool) error {
	listed, itemIDs, err := s.removalRecords(ctx, media, target)
	if err != nil {
		return err
	}
	locations := s.jellyfinLocations(ctx, itemIDs)

	// First the downloads: an import would bring files back.
	queue, err := target.library.QueueEntries(ctx, target.title.ID)
	if err != nil {
		return arrError(err)
	}
	if err := target.library.CancelDownloads(ctx, queue); err != nil {
		return arrError(err)
	}
	if err := s.deleteFiles(ctx, target); err != nil {
		s.log.Warn("removal: files not deleted", "by", caller.User.Username, "title", target.title.Title, "error", errorText(err))
		s.triggerLibrary()
		return errFilesNotDeleted
	}
	// Without a known file the folder stays: it may hold files that the preview
	// could not show.
	removeErr := target.library.Remove(ctx, target.title.ID, len(target.files) > 0)
	s.log.Info("title files removed", "by", caller.User.Username, "title", target.title.Title,
		"files", len(target.files), "tool", target.tool, "entryRemoved", removeErr == nil)
	if removeErr == nil {
		s.library.forget(target.tool, target.title.ID)
	}
	// The files are gone, so Jellyfin hears of it even if removeErr is set. The
	// items are hidden before the syncs can run again (jellyfinMu is still held).
	s.removed.add(itemIDs)
	defer s.reportRemoval(ctx, itemIDs, locations, (*jellyfin.Client).ReportDeleted)
	if err := s.forgetAvailability(ctx, listed, itemIDs, removeErr == nil); err != nil {
		return err
	}
	if removeErr != nil {
		return arrError(removeErr)
	}

	if removeFromList {
		if err := s.removeListed(ctx, caller.HouseholdID, media, target, itemIDs); err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, removalAnswer{RemovedFromList: true})
		return nil
	}
	return s.writeKept(ctx, w, r, caller, media)
}

// writeKept answers with the title that stays in the watchlist.
func (s *Server) writeKept(ctx context.Context, w http.ResponseWriter, r *http.Request, caller principal, media *store.Media) error {
	current, err := s.store.MediaByID(ctx, caller.HouseholdID, media.ID)
	if err != nil {
		return err
	}
	decorated := []store.Media{*current}
	if err := s.decorateMedia(ctx, caller.HouseholdID, requestLanguage(r), decorated); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, removalAnswer{Media: &decorated[0]})
	return nil
}

// deleteFiles deletes the files of the target and reads the list again: the
// tool must say they are all gone.
func (s *Server) deleteFiles(ctx context.Context, target *removalTarget) error {
	if len(target.files) == 0 {
		return nil
	}
	ids := make([]int, 0, len(target.files))
	for _, file := range target.files {
		ids = append(ids, file.ID)
	}
	deleteErr := target.library.DeleteFiles(ctx, ids)
	left, err := target.library.DiskFiles(ctx, target.title.ID)
	left = target.inScope(left)
	switch {
	case deleteErr != nil:
		return deleteErr
	case err != nil:
		return err
	case len(left) > 0:
		return fmt.Errorf("%d files are left", len(left))
	}
	return nil
}

// removalRecords returns the watchlist titles (every household shares the
// files) and the Jellyfin items of the title being removed.
func (s *Server) removalRecords(ctx context.Context, media *store.Media, target *removalTarget) ([]store.Media, []string, error) {
	all, err := s.store.LibraryMedia(ctx)
	if err != nil {
		return nil, nil, err
	}
	kind := target.title.Kind
	var listed []store.Media
	itemIDs := []string{}
	for _, title := range all {
		if title.ID != media.ID && (title.Kind != kind || !sameIDs(kind, title.ExternalIDs, target.title.ExternalIDs)) {
			continue
		}
		listed = append(listed, title)
		if title.Jellyfin != nil && title.Jellyfin.ItemID != "" {
			itemIDs = append(itemIDs, title.Jellyfin.ItemID)
		}
	}
	households, err := s.store.JellyfinHouseholds(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, household := range households {
		items, err := s.store.Library(ctx, household.ID)
		if err != nil {
			return nil, nil, err
		}
		for _, item := range items {
			if item.Kind == kind && sameIDs(kind, item.ExternalIDs, target.title.ExternalIDs) {
				itemIDs = append(itemIDs, item.JellyfinItemID)
			}
		}
	}
	slices.Sort(itemIDs)
	return listed, slices.Compact(itemIDs), nil
}

// forgetAvailability stops saying that the title can be watched. When it left
// Radarr/Sonarr, its library state is also reset. Status, note and played
// state stay.
func (s *Server) forgetAvailability(ctx context.Context, listed []store.Media, itemIDs []string, left bool) error {
	s.libraryStateMu.Lock()
	defer s.libraryStateMu.Unlock()
	now := store.Now()
	for _, title := range listed {
		set := bson.M{}
		if title.Jellyfin != nil {
			set["jellyfin.available"] = false
		}
		update := bson.M{"$set": set}
		if left {
			library := store.MediaLibrary{State: store.LibraryNone, CheckedAt: now}
			if title.Library != nil {
				library.ReadyNotifiedAt = title.Library.ReadyNotifiedAt
			}
			set["library"] = library
			update["$unset"] = bson.M{"downloadRequestedAt": ""}
		}
		if len(set) == 0 {
			continue
		}
		if _, err := s.store.UpdateMedia(ctx, title.HouseholdID, title.ID, update); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return s.store.DeleteLibraryItems(ctx, itemIDs)
}

// removeListed removes the title from the caller's watchlist.
func (s *Server) removeListed(ctx context.Context, householdID bson.ObjectID, media *store.Media, target *removalTarget, itemIDs []string) error {
	// The tool's ids too: the watchlist title may not have them all.
	if key := arrKey(target.title.Kind, target.title.ExternalIDs); key != "" {
		if err := s.store.IgnoreArrItem(ctx, householdID, key); err != nil {
			return err
		}
	}
	for _, itemID := range itemIDs {
		if err := s.store.IgnoreJellyfinItem(ctx, householdID, itemID); err != nil {
			return err
		}
	}
	// Already deleted from the list meanwhile: fine.
	if err := s.removeFromList(ctx, householdID, media); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return nil
}

// --- Jellyfin --------------------------------------------------------------------

// jellyfinLocations reads where the items are, before their files go.
func (s *Server) jellyfinLocations(ctx context.Context, itemIDs []string) []jellyfin.Location {
	client := s.jellyfinClient()
	if client == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, jellyfinNewsTimeout)
	defer cancel()
	_, locations, err := client.Present(ctx, itemIDs)
	if err != nil {
		s.log.Warn("removal: Jellyfin items", "error", err)
	}
	return locations
}

// reportRemoval tells Jellyfin that files are gone, then waits in the
// background until it dropped the hidden items (whole titles, or episodes).
func (s *Server) reportRemoval(ctx context.Context, hidden []string, locations []jellyfin.Location,
	tell func(*jellyfin.Client, context.Context, []jellyfin.Location) error) {
	client := s.jellyfinClient()
	if client == nil {
		s.removed.drop(hidden)
		s.triggerLibrary()
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), jellyfinNewsTimeout)
	defer cancel()
	if err := tell(client, ctx, locations); err != nil {
		s.log.Warn("removal: Jellyfin was not told", "error", err)
	}
	if len(hidden) == 0 {
		s.triggerLibrary()
		return
	}
	s.removed.run(func(ctx context.Context) {
		defer s.triggerLibrary()
		// The progress kept in memory was read without these items.
		defer s.watching.reset()
		defer s.removed.drop(hidden)
		ctx, cancel := context.WithTimeout(ctx, jellyfinGoneWait)
		defer cancel()
		ticker := time.NewTicker(jellyfinGonePoll)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			if present, _, err := client.Present(ctx, hidden); err == nil && len(present) == 0 {
				return
			}
		}
	})
}

// jellyfinLibrary reads the library of an account, without the items whose
// files were just removed: Jellyfin may still list them.
func (s *Server) jellyfinLibrary(ctx context.Context, client *jellyfin.Client, userID string) ([]jellyfin.Item, error) {
	items, err := client.Library(ctx, userID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(item jellyfin.Item) bool { return s.removed.has(item.ID) }), nil
}

// removedItems are the Jellyfin items (movies, shows, episodes) removed but
// maybe not yet gone, and the goroutines that wait for them.
type removedItems struct {
	mu      sync.Mutex
	items   map[string]bool
	ctx     context.Context
	cancel  context.CancelFunc
	running sync.WaitGroup
	closed  bool
}

func (r *removedItems) add(ids []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items == nil {
		r.items = map[string]bool{}
	}
	for _, id := range ids {
		r.items[id] = true
	}
}

// without leaves out the removed items.
func (r *removedItems) without(items []jellyfin.Playable) []jellyfin.Playable {
	return slices.DeleteFunc(items, func(item jellyfin.Playable) bool { return r.has(item.ID) })
}

func (r *removedItems) drop(ids []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		delete(r.items, id)
	}
}

func (r *removedItems) has(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.items[id]
}

// run starts a goroutine that close cancels and waits for.
func (r *removedItems) run(task func(context.Context)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	if r.ctx == nil {
		r.ctx, r.cancel = context.WithCancel(context.Background())
	}
	ctx := r.ctx
	r.running.Go(func() { task(ctx) })
}

func (r *removedItems) close() {
	r.mu.Lock()
	r.closed = true
	if r.cancel != nil {
		r.cancel()
	}
	r.mu.Unlock()
	r.running.Wait()
}
