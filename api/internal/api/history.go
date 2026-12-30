package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	// The Docker image has no time zone files: the history needs them.
	_ "time/tzdata"

	"familyapp/internal/jellyfin"
	"familyapp/internal/store"
	"familyapp/internal/tmdb"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// The history sync (issue #6) reads, for each member linked to their own
// Jellyfin account, what they played: one viewing per movie or show, with the
// play count and the last played date. It also keeps the household's
// Jellyfin library. Both feed:
//
// - "Seen by" on the watchlist, and the move to Watched once every
//   interested person has seen a title;
// - the History screen;
// - the suggestions ("For you").
//
// It runs with the Jellyfin sync (library loop and "Sync now"). After the
// first read of a member, it only asks Jellyfin for the items changed since
// the last read. It only reads Jellyfin.

// historyMargin is subtracted from the last read date, so an item saved
// while the previous read ran is not missed.
const historyMargin = 2 * time.Minute

// historySyncResult is the history part of a Jellyfin sync.
type historySyncResult struct {
	// Members is how many people are linked to a Jellyfin account.
	Members int `json:"members"`
	// Viewings is how many viewings were read (all of them on a first read,
	// only the changed ones after).
	Viewings int `json:"viewings"`
	// Library is how many movies and shows the households' Jellyfin has.
	Library int `json:"library"`
	// MarkedWatched is how many titles moved to Watched because every
	// interested person has seen them.
	MarkedWatched int `json:"markedWatched"`
}

// syncHistory reads the history of every linked member and the library of
// every household that uses Jellyfin. libraries holds the Jellyfin libraries
// already read by the household sync (Jellyfin user → items).
func (s *Server) syncHistory(ctx context.Context, client *jellyfin.Client, libraries map[string][]jellyfin.Item, result *historySyncResult) error {
	members, err := s.store.JellyfinMembers(ctx)
	if err != nil {
		return err
	}
	byHousehold := make(map[bson.ObjectID][]store.User)
	order := []bson.ObjectID{}
	for _, member := range members {
		if _, ok := byHousehold[member.HouseholdID]; !ok {
			order = append(order, member.HouseholdID)
		}
		byHousehold[member.HouseholdID] = append(byHousehold[member.HouseholdID], member)
	}
	linkedHouseholds, err := s.store.JellyfinHouseholds(ctx)
	if err != nil {
		return err
	}
	households := make(map[bson.ObjectID]store.Household, len(linkedHouseholds))
	for _, household := range linkedHouseholds {
		households[household.ID] = household
		if _, ok := byHousehold[household.ID]; !ok {
			order = append(order, household.ID)
			byHousehold[household.ID] = nil
		}
	}

	var firstErr error
	for _, householdID := range order {
		household, ok := households[householdID]
		if !ok {
			household = store.Household{ID: householdID}
		}
		if err := s.syncHouseholdHistory(ctx, client, household, byHousehold[householdID], libraries, result); err != nil {
			// One household (or one Jellyfin account) failing does not stop
			// the others; its screens keep the last data.
			s.log.Warn("history sync failed", "household", householdID.Hex(), "error", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (s *Server) syncHouseholdHistory(ctx context.Context, client *jellyfin.Client, household store.Household, members []store.User, libraries map[string][]jellyfin.Item, result *historySyncResult) error {
	linked := make([]bson.ObjectID, 0, len(members))
	for _, member := range members {
		linked = append(linked, member.ID)
		count, err := s.syncMemberHistory(ctx, client, member)
		if err != nil {
			return err
		}
		result.Members++
		result.Viewings += count
	}
	// People unlinked since the last sync (or gone) have no history.
	if err := s.store.DeleteViewingsOfOthers(ctx, household.ID, linked); err != nil {
		return err
	}

	// The library: the household account if there is one, else the first
	// linked member (everyone sees the same library in practice).
	account := household.JellyfinUserID
	if account == "" && len(members) > 0 {
		account = members[0].JellyfinUserID
	}
	if account != "" {
		items, ok := libraries[account]
		if !ok {
			var err error
			if items, err = s.jellyfinLibrary(ctx, client, account); err != nil {
				return err
			}
			libraries[account] = items
		}
		library := make([]store.LibraryItem, 0, len(items))
		for _, item := range items {
			library = append(library, store.LibraryItem{
				Kind:           item.Kind,
				JellyfinItemID: item.ID,
				ExternalIDs:    store.ExternalIDs{TMDB: item.TMDB, TVDB: item.TVDB},
				Title:          item.Title,
				Year:           item.Year,
				Genres:         item.Genres,
			})
		}
		if err := s.store.ReplaceLibrary(ctx, household.ID, library); err != nil {
			return err
		}
		result.Library += len(library)
	}

	if len(members) > 0 {
		marked, err := s.markSeenByAll(ctx, household.ID)
		if err != nil {
			return err
		}
		result.MarkedWatched += marked
	}
	return nil
}

// syncMemberHistory reads one member's Jellyfin history: everything the first
// time, then only what changed. It returns how many viewings it read.
func (s *Server) syncMemberHistory(ctx context.Context, client *jellyfin.Client, member store.User) (int, error) {
	start := store.Now()
	var since *time.Time
	if member.JellyfinHistoryAt != nil {
		value := member.JellyfinHistoryAt.Add(-historyMargin)
		since = &value
	}
	history, err := client.History(ctx, member.JellyfinUserID, since)
	if err != nil {
		return 0, err
	}
	viewings := make([]store.Viewing, 0, len(history.Viewings))
	itemIDs := make([]string, 0, len(history.Viewings))
	for _, viewing := range history.Viewings {
		itemIDs = append(itemIDs, viewing.ItemID)
		viewings = append(viewings, store.Viewing{
			HouseholdID:    member.HouseholdID,
			UserID:         member.ID,
			Kind:           viewing.Kind,
			JellyfinItemID: viewing.ItemID,
			ExternalIDs:    store.ExternalIDs{TMDB: viewing.TMDB, TVDB: viewing.TVDB, IMDB: viewing.IMDB},
			Title:          viewing.Title,
			Year:           viewing.Year,
			Genres:         viewing.Genres,
			Played:         viewing.Played,
			PlayCount:      viewing.PlayCount,
			LastPlayedAt:   viewing.LastPlayedAt,
			FirstPlayedAt:  viewing.FirstPlayedAt,
			EpisodesSeen:   viewing.Episodes,
			SyncedAt:       start,
		})
	}
	if err := s.store.SaveViewings(ctx, viewings); err != nil {
		return 0, err
	}
	if since == nil {
		// A full read: anything else is no longer played.
		_, err = s.store.DeleteViewings(ctx, member.HouseholdID, member.ID, itemIDs, true)
	} else {
		_, err = s.store.DeleteViewings(ctx, member.HouseholdID, member.ID, history.Unplayed, false)
	}
	if err != nil {
		return 0, err
	}
	return len(viewings), s.store.SetJellyfinHistoryAt(ctx, member.ID, start)
}

// markSeenByAll moves to Watched the titles that every interested person has
// fully watched in Jellyfin. A title moves once (SeenByAllAt): if someone
// sets it back, their choice stays.
func (s *Server) markSeenByAll(ctx context.Context, householdID bson.ObjectID) (int, error) {
	titles, err := s.store.MediaItems(ctx, householdID, "")
	if err != nil {
		return 0, err
	}
	viewings, err := s.store.Viewings(ctx, householdID)
	if err != nil {
		return 0, err
	}
	index := newViewingIndex(viewings)
	now := store.Now()
	marked := 0
	for _, title := range titles {
		if title.Status == store.MediaStatusWatched || title.SeenByAllAt != nil || len(title.InterestedUserIDs) == 0 {
			continue
		}
		seen := index.seen(title)
		watchedAt, all := seenByAll(title.InterestedUserIDs, seen)
		if !all {
			continue
		}
		if watchedAt == nil {
			watchedAt = &now
		}
		set := bson.M{
			"status":      store.MediaStatusWatched,
			"statusSetBy": store.StatusSetByJellyfin,
			"watchedAt":   *watchedAt,
			"seenByAllAt": now,
		}
		if _, err := s.store.UpdateMedia(ctx, householdID, title.ID, bson.M{"$set": set}); err != nil {
			return marked, err
		}
		marked++
	}
	return marked, nil
}

// seenByAll reports whether every interested person fully watched the title,
// and the last date one of them played it.
func seenByAll(interested []bson.ObjectID, seen []store.SeenBy) (*time.Time, bool) {
	var last *time.Time
	for _, userID := range interested {
		index := slices.IndexFunc(seen, func(entry store.SeenBy) bool { return entry.UserID == userID })
		if index < 0 || !seen[index].Played {
			return nil, false
		}
		if date := seen[index].LastPlayedAt; date != nil && (last == nil || date.After(*last)) {
			last = date
		}
	}
	return last, true
}

// --- Matching viewings and library items to watchlist titles --------------------------

// externalKeys are the keys a title is matched on: its ids and its Jellyfin item.
func externalKeys(kind string, ids store.ExternalIDs, itemID string) []string {
	keys := make([]string, 0, 4)
	if ids.TMDB > 0 {
		keys = append(keys, kind+":tmdb:"+strconv.Itoa(ids.TMDB))
	}
	if ids.TVDB > 0 {
		keys = append(keys, kind+":tvdb:"+strconv.Itoa(ids.TVDB))
	}
	if ids.IMDB != "" {
		keys = append(keys, kind+":imdb:"+ids.IMDB)
	}
	if itemID != "" {
		keys = append(keys, "item:"+itemID)
	}
	return keys
}

// mediaKeys are the keys of a watchlist title.
func mediaKeys(title store.Media) []string {
	itemID := ""
	if title.Jellyfin != nil {
		itemID = title.Jellyfin.ItemID
	}
	return externalKeys(title.Kind, title.ExternalIDs, itemID)
}

// viewingIndex finds who watched a watchlist title. Titles match by TMDB,
// TVDB or IMDb id, or by Jellyfin item; never by name (home videos without
// ids never match).
type viewingIndex map[string][]*store.Viewing

func newViewingIndex(viewings []store.Viewing) viewingIndex {
	index := make(viewingIndex, len(viewings))
	for i := range viewings {
		viewing := &viewings[i]
		ids := viewing.ExternalIDs
		if ids.TMDB == 0 && ids.TVDB == 0 && ids.IMDB == "" {
			continue
		}
		for _, key := range externalKeys(viewing.Kind, ids, viewing.JellyfinItemID) {
			index[key] = append(index[key], viewing)
		}
	}
	return index
}

// seen returns who watched a title, last played first (one entry per person).
func (index viewingIndex) seen(title store.Media) []store.SeenBy {
	byUser := map[bson.ObjectID]*store.Viewing{}
	for _, key := range mediaKeys(title) {
		for _, viewing := range index[key] {
			best := byUser[viewing.UserID]
			if best == nil || laterThan(viewing.LastPlayedAt, best.LastPlayedAt) || (viewing.Played && !best.Played) {
				byUser[viewing.UserID] = viewing
			}
		}
	}
	seen := make([]store.SeenBy, 0, len(byUser))
	for _, viewing := range byUser {
		seen = append(seen, store.SeenBy{UserID: viewing.UserID, PlayCount: viewing.PlayCount, LastPlayedAt: viewing.LastPlayedAt, Played: viewing.Played})
	}
	slices.SortFunc(seen, func(a, b store.SeenBy) int {
		switch {
		case laterThan(a.LastPlayedAt, b.LastPlayedAt):
			return -1
		case laterThan(b.LastPlayedAt, a.LastPlayedAt):
			return 1
		}
		return strings.Compare(a.UserID.Hex(), b.UserID.Hex())
	})
	return seen
}

// laterThan reports whether a is after b (a date is later than no date).
func laterThan(a, b *time.Time) bool {
	if a == nil {
		return false
	}
	return b == nil || a.After(*b)
}

// libraryIndex finds the Jellyfin item of a watchlist title.
type libraryIndex map[string]*store.LibraryItem

func newLibraryIndex(items []store.LibraryItem) libraryIndex {
	index := make(libraryIndex, len(items))
	for i := range items {
		item := &items[i]
		for _, key := range externalKeys(item.Kind, item.ExternalIDs, item.JellyfinItemID) {
			index[key] = item
		}
	}
	return index
}

func (index libraryIndex) find(kind string, ids store.ExternalIDs, itemID string) *store.LibraryItem {
	for _, key := range externalKeys(kind, ids, itemID) {
		if item := index[key]; item != nil {
			return item
		}
	}
	return nil
}

// decorateMedia fills the computed fields of titles: "seen",
// "jellyfinItemId" and, for shows, "nextEpisode" and "showStatus".
func (s *Server) decorateMedia(ctx context.Context, householdID bson.ObjectID, language string, titles []store.Media) error {
	if len(titles) == 0 {
		return nil
	}
	viewings, err := s.store.Viewings(ctx, householdID)
	if err != nil {
		return err
	}
	library, err := s.store.Library(ctx, householdID)
	if err != nil {
		return err
	}
	if err := s.fillShowFields(ctx, householdID, language, titles); err != nil {
		return err
	}
	seen := newViewingIndex(viewings)
	items := newLibraryIndex(library)
	for i := range titles {
		title := &titles[i]
		if entries := seen.seen(*title); len(entries) > 0 {
			title.Seen = entries
		}
		if title.Jellyfin != nil && title.Jellyfin.Available && title.Jellyfin.ItemID != "" {
			title.JellyfinItemID = title.Jellyfin.ItemID
		} else if item := items.find(title.Kind, title.ExternalIDs, ""); item != nil {
			title.JellyfinItemID = item.JellyfinItemID
		}
	}
	return nil
}

// --- Posters of the history --------------------------------------------------------------

// fillViewingPosters gets the posters of the history from TMDB (cached
// details). It returns false when it had to stop.
func (s *Server) fillViewingPosters(client *tmdb.Client) bool {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		pending, err := s.store.ViewingsWithoutPoster(ctx, 50)
		cancel()
		if err != nil {
			s.log.Warn("history posters: load viewings", "error", err)
			return false
		}
		if len(pending) == 0 {
			return true
		}
		for _, viewing := range pending {
			select {
			case <-s.libraryStop:
				return false
			default:
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			poster := ""
			details, err := s.cachedDetails(ctx, client, viewing.Kind, viewing.ExternalIDs.TMDB, "en-US")
			switch {
			case errors.Is(err, tmdb.ErrUpstream) && strings.Contains(err.Error(), "404"):
				// Unknown at TMDB: no poster.
			case err != nil:
				cancel()
				s.log.Warn("history posters stopped", "error", err)
				return false
			default:
				poster = details.PosterURL
			}
			err = s.store.SetViewingPoster(ctx, viewing.Kind, viewing.ExternalIDs.TMDB, poster)
			cancel()
			if err != nil {
				s.log.Warn("history posters: save", "error", err)
				return false
			}
			time.Sleep(matchDelay)
		}
	}
}

// --- History route -------------------------------------------------------------------------

// historyViewer is one person who watched a history entry.
type historyViewer struct {
	UserID       bson.ObjectID `json:"userId"`
	PlayCount    int           `json:"playCount"`
	LastPlayedAt *time.Time    `json:"lastPlayedAt,omitempty"`
	// EpisodesSeen is for shows only.
	EpisodesSeen int  `json:"episodesSeen,omitempty"`
	Played       bool `json:"played"`
}

// historyEntry is one movie or show of the history, with everyone who
// watched it.
type historyEntry struct {
	Kind           string            `json:"kind"`
	JellyfinItemID string            `json:"jellyfinItemId"`
	ExternalIDs    store.ExternalIDs `json:"externalIds"`
	Title          string            `json:"title"`
	Year           int               `json:"year,omitempty"`
	PosterURL      string            `json:"posterUrl,omitempty"`
	// LastPlayedAt is the last time someone played it; FirstPlayedAt (shows)
	// the oldest episode date. Nil when Jellyfin does not know.
	LastPlayedAt  *time.Time `json:"lastPlayedAt,omitempty"`
	FirstPlayedAt *time.Time `json:"firstPlayedAt,omitempty"`
	// EpisodesSeen is the most episodes one person watched (shows only).
	EpisodesSeen int             `json:"episodesSeen,omitempty"`
	Viewers      []historyViewer `json:"viewers"`
	// Together is true when two people or more played it on the same day.
	Together bool `json:"together"`
}

// maxHistoryEntries caps one answer.
const maxHistoryEntries = 2000

// listHistory answers GET /history?member=&kind=&from=&to=&tz=. member is a
// user id or "together"; from/to are days (YYYY-MM-DD, inclusive) in the time
// zone tz (an IANA name like "Europe/Paris", UTC by default), which also
// decides what "the same day" means.
func (s *Server) listHistory(w http.ResponseWriter, r *http.Request, caller principal) error {
	query := r.URL.Query()
	location := time.UTC
	if name := strings.TrimSpace(query.Get("tz")); name != "" {
		loaded, err := time.LoadLocation(name)
		if err != nil {
			return badRequest("tz is not a valid time zone")
		}
		location = loaded
	}
	kind := query.Get("kind")
	if kind != "" {
		if err := oneOf("kind", kind, store.MediaKindMovie, store.MediaKindShow); err != nil {
			return err
		}
	}
	from, err := dayParam(query.Get("from"), location, false)
	if err != nil {
		return err
	}
	to, err := dayParam(query.Get("to"), location, true)
	if err != nil {
		return err
	}
	member := strings.TrimSpace(query.Get("member"))
	var memberID bson.ObjectID
	together := member == "together"
	if member != "" && !together {
		if memberID, err = bson.ObjectIDFromHex(member); err != nil {
			return badRequest("member must be a user id or \"together\"")
		}
		members, err := s.store.HouseholdMembers(r.Context(), caller.HouseholdID)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(members, func(user store.User) bool { return user.ID == memberID }) {
			return badRequest("member is not in your household")
		}
	}

	viewings, err := s.store.Viewings(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	entries := groupHistory(viewings, location)
	result := make([]historyEntry, 0, len(entries))
	for _, entry := range entries {
		switch {
		case kind != "" && entry.Kind != kind:
			continue
		case together && !entry.Together:
			continue
		case !memberID.IsZero() && !slices.ContainsFunc(entry.Viewers, func(viewer historyViewer) bool { return viewer.UserID == memberID }):
			continue
		case from != nil && (entry.LastPlayedAt == nil || entry.LastPlayedAt.Before(*from)):
			continue
		case to != nil && (entry.LastPlayedAt == nil || !entry.LastPlayedAt.Before(*to)):
			continue
		}
		result = append(result, entry)
		if len(result) == maxHistoryEntries {
			break
		}
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

// dayParam reads a YYYY-MM-DD day: its start, or the start of the next day
// when end is true. Empty: nil.
func dayParam(value string, location *time.Location, end bool) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	day, err := time.ParseInLocation(time.DateOnly, value, location)
	if err != nil {
		return nil, badRequest("dates must look like 2026-03-31")
	}
	if end {
		day = day.AddDate(0, 0, 1)
	}
	return &day, nil
}

// groupHistory groups the viewings by Jellyfin item, last played first.
func groupHistory(viewings []store.Viewing, location *time.Location) []historyEntry {
	entries := []historyEntry{}
	positions := map[string]int{}
	for _, viewing := range viewings {
		position, ok := positions[viewing.JellyfinItemID]
		if !ok {
			position = len(entries)
			positions[viewing.JellyfinItemID] = position
			entries = append(entries, historyEntry{
				Kind:           viewing.Kind,
				JellyfinItemID: viewing.JellyfinItemID,
				ExternalIDs:    viewing.ExternalIDs,
				Title:          viewing.Title,
				Year:           viewing.Year,
				Viewers:        []historyViewer{},
			})
		}
		entry := &entries[position]
		if entry.PosterURL == "" {
			entry.PosterURL = viewing.PosterURL
		}
		entry.Viewers = append(entry.Viewers, historyViewer{
			UserID:       viewing.UserID,
			PlayCount:    viewing.PlayCount,
			LastPlayedAt: viewing.LastPlayedAt,
			EpisodesSeen: viewing.EpisodesSeen,
			Played:       viewing.Played,
		})
		if laterThan(viewing.LastPlayedAt, entry.LastPlayedAt) {
			entry.LastPlayedAt = viewing.LastPlayedAt
		}
		if viewing.FirstPlayedAt != nil && (entry.FirstPlayedAt == nil || viewing.FirstPlayedAt.Before(*entry.FirstPlayedAt)) {
			entry.FirstPlayedAt = viewing.FirstPlayedAt
		}
		entry.EpisodesSeen = max(entry.EpisodesSeen, viewing.EpisodesSeen)
	}
	for i := range entries {
		entries[i].Together = watchedTogether(entries[i].Viewers, location)
	}
	// Viewings come last played first, but an entry's date is the latest of
	// its viewers: sort again.
	slices.SortStableFunc(entries, func(a, b historyEntry) int {
		switch {
		case laterThan(a.LastPlayedAt, b.LastPlayedAt):
			return -1
		case laterThan(b.LastPlayedAt, a.LastPlayedAt):
			return 1
		}
		return 0
	})
	return entries
}

// watchedTogether reports whether two people or more last played it on the
// same day. Jellyfin cannot know if they sat on the same sofa.
func watchedTogether(viewers []historyViewer, location *time.Location) bool {
	days := map[string]int{}
	for _, viewer := range viewers {
		if viewer.LastPlayedAt == nil {
			continue
		}
		day := viewer.LastPlayedAt.In(location).Format(time.DateOnly)
		days[day]++
		if days[day] >= 2 {
			return true
		}
	}
	return false
}
