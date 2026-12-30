package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"familyapp/internal/jellyfin"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// "Tonight": what the caller can go on watching, the next episodes of the
// household's shows, and what is ready to watch.

const (
	maxContinue     = 12
	maxNextEpisodes = 20
	maxReady        = 30
	// watchingLimit and playedLimit are how much is read from Jellyfin.
	watchingLimit = 50
	playedLimit   = 200
	// watchingTimeout keeps the page quick when Jellyfin is slow.
	watchingTimeout = 4 * time.Second
)

// watchingTTL is how long a person's progress stays in memory.
var watchingTTL = time.Minute

// watchNext is what to watch next of one title.
type watchNext struct {
	Media       store.Media `json:"media"`
	Season      *int        `json:"season,omitempty"`
	Episode     *int        `json:"episode,omitempty"`
	EpisodeName string      `json:"episodeName,omitempty"`
	Progress    *float64    `json:"progress,omitempty"`
	// JellyfinItemID is the exact episode or movie to open.
	JellyfinItemID string `json:"jellyfinItemId"`
}

type tonightResponse struct {
	Continue     []watchNext   `json:"continue"`
	NextEpisodes []store.Media `json:"nextEpisodes"`
	Ready        []store.Media `json:"ready"`
}

// --- Jellyfin accounts and progress ------------------------------------------------

// watchAccounts returns the Jellyfin accounts of a request. progress is the
// one whose played state is the caller's: their own, else the household's,
// but never one that is another member's own account. ids is an account to
// find items with ("" when there is none).
func (s *Server) watchAccounts(ctx context.Context, caller principal) (progress, ids string, err error) {
	household, err := s.store.HouseholdByID(ctx, caller.HouseholdID)
	if err != nil {
		return "", "", err
	}
	if own := caller.User.JellyfinUserID; own != "" {
		return own, own, nil
	}
	shared := household.JellyfinUserID
	if shared == "" {
		return "", "", nil
	}
	members, err := s.store.HouseholdMembers(ctx, caller.HouseholdID)
	if err != nil {
		return "", "", err
	}
	for _, member := range members {
		if member.ID != caller.User.ID && member.JellyfinUserID == shared {
			return "", shared, nil
		}
	}
	return shared, shared, nil
}

// watching is one account's progress in Jellyfin.
type watching struct {
	resume []jellyfin.Playable
	nextUp []jellyfin.Playable
	played []jellyfin.Playable
}

type watchingEntry struct {
	// client is the one it was read with: new settings drop the entry.
	client *jellyfin.Client
	at     time.Time
	data   watching
}

// watchingCache keeps the progress per Jellyfin account.
type watchingCache struct {
	mu      sync.Mutex
	entries map[string]watchingEntry
}

// reset forgets every account: files were removed.
func (c *watchingCache) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = nil
}

// readWatching reads an account's progress. A part Jellyfin does not answer
// stays empty (and nothing is cached).
func (s *Server) readWatching(ctx context.Context, account string) watching {
	client := s.jellyfinClient()
	if client == nil || account == "" {
		return watching{}
	}
	cache := &s.watching
	cache.mu.Lock()
	entry, found := cache.entries[account]
	cache.mu.Unlock()
	if found && entry.client == client && time.Since(entry.at) < watchingTTL {
		return entry.data
	}
	ctx, cancel := context.WithTimeout(ctx, watchingTimeout)
	defer cancel()
	var data watching
	var resumeErr, nextErr, playedErr error
	var wait sync.WaitGroup
	wait.Go(func() { data.resume, resumeErr = client.Resume(ctx, account, watchingLimit) })
	wait.Go(func() { data.nextUp, nextErr = client.NextUp(ctx, account, "", watchingLimit) })
	wait.Go(func() { data.played, playedErr = client.PlayedEpisodes(ctx, account, playedLimit) })
	wait.Wait()
	for _, err := range []error{resumeErr, nextErr, playedErr} {
		if err != nil {
			s.log.Warn("tonight: Jellyfin", "error", err)
			return data
		}
	}
	data.resume, data.nextUp, data.played = s.removed.without(data.resume), s.removed.without(data.nextUp), s.removed.without(data.played)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.entries == nil {
		cache.entries = map[string]watchingEntry{}
	}
	cache.entries[account] = watchingEntry{client: client, at: time.Now(), data: data}
	return data
}

// --- Choosing what to watch next ---------------------------------------------------

// nextOf is what to watch of one movie or show, and when it was last watched.
type nextOf struct {
	item jellyfin.Playable
	at   *time.Time
}

// pickNext chooses between the half-watched item and the next episode of a
// title: the half-watched one, unless an episode was finished after it.
// lastPlayed is the date of the last finished episode.
func pickNext(resume, next *jellyfin.Playable, lastPlayed *time.Time) (nextOf, bool) {
	switch {
	case resume != nil && (next == nil || next.ID == resume.ID || !laterThan(lastPlayed, resume.LastPlayedAt)):
		return nextOf{item: *resume, at: latest(resume.LastPlayedAt, lastPlayed)}, true
	case next != nil:
		return nextOf{item: *next, at: latest(next.LastPlayedAt, lastPlayed)}, true
	}
	return nextOf{}, false
}

func latest(a, b *time.Time) *time.Time {
	if laterThan(b, a) {
		return b
	}
	return a
}

// titleKeyOf is the Jellyfin item a playable belongs to: its show, or itself.
func titleKeyOf(item jellyfin.Playable) string {
	if item.Kind == jellyfin.KindEpisode {
		return item.SeriesID
	}
	return item.ID
}

// newWatchNext describes an item of a title.
func newWatchNext(media store.Media, item jellyfin.Playable) watchNext {
	next := watchNext{Media: media, JellyfinItemID: item.ID}
	if item.Kind == jellyfin.KindEpisode {
		season, episode := item.Season, item.Episode
		next.Season, next.Episode, next.EpisodeName = &season, &episode, item.Name
	}
	if item.Progress > 0 {
		progress := item.Progress
		next.Progress = &progress
	}
	return next
}

// continueList is one entry per watchlist title the account is watching,
// latest watched first. Items that match no title are left out.
func continueList(titles []store.Media, data watching) []watchNext {
	byItem := make(map[string]store.Media, len(titles))
	for _, title := range titles {
		if _, taken := byItem[title.JellyfinItemID]; !taken && title.JellyfinItemID != "" {
			byItem[title.JellyfinItemID] = title
		}
	}
	resume, next := map[string]*jellyfin.Playable{}, map[string]*jellyfin.Playable{}
	order := []string{}
	add := func(found map[string]*jellyfin.Playable, item *jellyfin.Playable) {
		key := titleKeyOf(*item)
		if _, known := byItem[key]; !known || item.Virtual {
			return
		}
		if resume[key] == nil && next[key] == nil {
			order = append(order, key)
		}
		if previous := found[key]; previous == nil || laterThan(item.LastPlayedAt, previous.LastPlayedAt) {
			found[key] = item
		}
	}
	for i := range data.resume {
		add(resume, &data.resume[i])
	}
	for i := range data.nextUp {
		add(next, &data.nextUp[i])
	}
	lastPlayed := map[string]*time.Time{}
	for _, item := range data.played {
		lastPlayed[item.SeriesID] = latest(lastPlayed[item.SeriesID], item.LastPlayedAt)
	}

	picked := make([]nextOf, 0, len(order))
	for _, key := range order {
		if choice, ok := pickNext(resume[key], next[key], lastPlayed[key]); ok {
			picked = append(picked, choice)
		}
	}
	slices.SortStableFunc(picked, func(a, b nextOf) int {
		switch {
		case laterThan(a.at, b.at):
			return -1
		case laterThan(b.at, a.at):
			return 1
		}
		return 0
	})
	result := make([]watchNext, 0, min(len(picked), maxContinue))
	for _, choice := range picked[:min(len(picked), maxContinue)] {
		result = append(result, newWatchNext(byItem[titleKeyOf(choice.item)], choice.item))
	}
	return result
}

// --- Lists from the watchlist ---------------------------------------------------------

// upcoming lists the shows with a dated next episode, soonest first. A show
// the family has watched only comes back for a new season.
func upcoming(titles []store.Media) []store.Media {
	result := []store.Media{}
	for _, title := range titles {
		next := title.NextEpisode
		if next == nil || (title.Status == store.MediaStatusWatched && next.Episode != 1) {
			continue
		}
		result = append(result, title)
	}
	slices.SortStableFunc(result, func(a, b store.Media) int {
		if order := strings.Compare(a.NextEpisode.Date, b.NextEpisode.Date); order != 0 {
			return order
		}
		return strings.Compare(a.Title, b.Title)
	})
	return result[:min(len(result), maxNextEpisodes)]
}

// readyToWatch lists the titles to watch that are in Jellyfin, newest in the
// library first.
func (s *Server) readyToWatch(ctx context.Context, householdID bson.ObjectID, titles []store.Media) ([]store.Media, error) {
	library, err := s.store.Library(ctx, householdID)
	if err != nil {
		return nil, err
	}
	added := make(map[string]time.Time, len(library))
	for _, item := range library {
		added[item.JellyfinItemID] = item.AddedAt
	}
	addedAt := func(title store.Media) time.Time {
		if at, ok := added[title.JellyfinItemID]; ok {
			return at
		}
		return title.CreatedAt
	}
	result := []store.Media{}
	for _, title := range titles {
		if title.Status == store.MediaStatusToWatch && title.JellyfinItemID != "" {
			result = append(result, title)
		}
	}
	slices.SortStableFunc(result, func(a, b store.Media) int { return addedAt(b).Compare(addedAt(a)) })
	return result[:min(len(result), maxReady)], nil
}

func (s *Server) tonight(w http.ResponseWriter, r *http.Request, caller principal) error {
	ctx := r.Context()
	titles, err := s.store.MediaItems(ctx, caller.HouseholdID, "")
	if err != nil {
		return err
	}
	if err := s.decorateMedia(ctx, caller.HouseholdID, requestLanguage(r), titles); err != nil {
		return err
	}
	account, _, err := s.watchAccounts(ctx, caller)
	if err != nil {
		return err
	}
	ready, err := s.readyToWatch(ctx, caller.HouseholdID, titles)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tonightResponse{
		Continue:     continueList(titles, s.readWatching(ctx, account)),
		NextEpisodes: upcoming(titles),
		Ready:        ready,
	})
	return nil
}
