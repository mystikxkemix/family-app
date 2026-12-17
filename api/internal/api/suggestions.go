package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"familyapp/internal/jellyfin"
	"familyapp/internal/store"
	"familyapp/internal/tmdb"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Suggestions ("For you", issue #6) come from two sources:
//
//  1. TMDB recommendations of the titles the household watched last in
//     Jellyfin, kept when TMDB rates them well;
//  2. titles of the Jellyfin library that nobody has played yet, matching the
//     genres the household watches most.
//
// Titles already seen, already on the watchlist or dismissed ("Not
// interested") are left out. Only titles with a TMDB id are suggested.

const (
	// maxSuggestions is how many suggestions one answer has.
	maxSuggestions = 10
	// suggestionSeeds is how many recently watched titles feed source 1.
	suggestionSeeds = 5
	// minSuggestionRating and minSuggestionVotes are the TMDB rating a
	// recommendation needs.
	minSuggestionRating = 6.5
	minSuggestionVotes  = 50
	// topGenres is how many favourite genres source 2 looks at.
	topGenres = 3
	// recommendationsTTL is how long TMDB recommendations stay in memory.
	recommendationsTTL = 12 * time.Hour
)

// Reasons of a suggestion (the apps translate them).
const (
	// reasonBecause: TMDB recommends it after a title we watched (BasedOn).
	reasonBecause = "because"
	// reasonNotSeen: on Jellyfin, nobody has played it yet.
	reasonNotSeen = "notSeen"
)

// suggestion is one title of "For you".
type suggestion struct {
	Kind      string `json:"kind"`
	TMDBID    int    `json:"tmdbId"`
	Title     string `json:"title"`
	Year      int    `json:"year,omitempty"`
	PosterURL string `json:"posterUrl,omitempty"`
	Reason    string `json:"reason"`
	// BasedOn is the watched title that led to it (reason "because").
	BasedOn string `json:"basedOn,omitempty"`
	// OnJellyfin is true when the title is in our Jellyfin library.
	OnJellyfin     bool   `json:"onJellyfin"`
	JellyfinItemID string `json:"jellyfinItemId,omitempty"`
}

// recommendationCache keeps TMDB recommendations in memory, per title and
// language, so the watchlist does not call TMDB at every visit.
type recommendationCache struct {
	mu      sync.Mutex
	entries map[string]cachedRecommendations
}

type cachedRecommendations struct {
	at      time.Time
	results []tmdb.Recommendation
}

func (c *recommendationCache) get(ctx context.Context, client *tmdb.Client, kind string, id int, language string) ([]tmdb.Recommendation, error) {
	key := kind + ":" + strconv.Itoa(id) + ":" + language
	c.mu.Lock()
	entry, ok := c.entries[key]
	c.mu.Unlock()
	if ok && time.Since(entry.at) < recommendationsTTL {
		return entry.results, nil
	}
	results, err := client.Recommendations(ctx, kind, id, language)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]cachedRecommendations{}
	}
	c.entries[key] = cachedRecommendations{at: time.Now(), results: results}
	c.mu.Unlock()
	return results, nil
}

// tmdbKey is the key of a title in the suggestion sets.
func tmdbKey(kind string, id int) string {
	return kind + ":" + strconv.Itoa(id)
}

func (s *Server) listSuggestions(w http.ResponseWriter, r *http.Request, caller principal) error {
	ctx := r.Context()
	viewings, err := s.store.Viewings(ctx, caller.HouseholdID)
	if err != nil {
		return err
	}
	library, err := s.store.Library(ctx, caller.HouseholdID)
	if err != nil {
		return err
	}
	titles, err := s.store.MediaItems(ctx, caller.HouseholdID, "")
	if err != nil {
		return err
	}
	dismissed, err := s.store.DismissedSuggestions(ctx, caller.HouseholdID)
	if err != nil {
		return err
	}

	// Titles never suggested: seen, on the watchlist, dismissed.
	excluded := map[string]bool{}
	for _, viewing := range viewings {
		if viewing.ExternalIDs.TMDB > 0 {
			excluded[tmdbKey(viewing.Kind, viewing.ExternalIDs.TMDB)] = true
		}
	}
	for _, title := range titles {
		if title.ExternalIDs.TMDB > 0 {
			excluded[tmdbKey(title.Kind, title.ExternalIDs.TMDB)] = true
		}
	}
	for _, entry := range dismissed {
		excluded[tmdbKey(entry.Kind, entry.TMDBID)] = true
	}
	onJellyfin := make(map[string]*store.LibraryItem, len(library))
	for i := range library {
		if item := &library[i]; item.ExternalIDs.TMDB > 0 {
			onJellyfin[tmdbKey(item.Kind, item.ExternalIDs.TMDB)] = item
		}
	}

	language := requestLanguage(r)
	client := s.tmdbClient()
	var fromTMDB []suggestion
	if client != nil {
		fromTMDB = s.recommendedAfter(ctx, client, viewings, language)
	}
	fromLibrary := notSeenInLibrary(library, viewings)

	// Mix both sources, one of each in turn.
	result := []suggestion{}
	added := map[string]bool{}
	take := func(candidate suggestion) {
		key := tmdbKey(candidate.Kind, candidate.TMDBID)
		if excluded[key] || added[key] || len(result) == maxSuggestions {
			return
		}
		if item := onJellyfin[key]; item != nil {
			candidate.OnJellyfin = true
			candidate.JellyfinItemID = item.JellyfinItemID
		}
		added[key] = true
		result = append(result, candidate)
	}
	for i := 0; i < max(len(fromTMDB), len(fromLibrary)) && len(result) < maxSuggestions; i++ {
		if i < len(fromLibrary) {
			take(fromLibrary[i])
		}
		if i < len(fromTMDB) {
			take(fromTMDB[i])
		}
	}

	// Library titles have no poster: TMDB has one (cached details).
	if client != nil {
		for i := range result {
			if result[i].PosterURL != "" {
				continue
			}
			detailsCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			details, err := s.cachedDetails(detailsCtx, client, result[i].Kind, result[i].TMDBID, language)
			cancel()
			if err != nil {
				s.log.Warn("suggestions: poster", "error", err)
				break
			}
			result[i].PosterURL = details.PosterURL
		}
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

// recommendedAfter is source 1: TMDB recommendations of the last watched
// titles, well rated, best first for each title.
func (s *Server) recommendedAfter(ctx context.Context, client *tmdb.Client, viewings []store.Viewing, language string) []suggestion {
	seeds := []store.Viewing{}
	seen := map[string]bool{}
	for _, viewing := range viewings { // last played first
		key := tmdbKey(viewing.Kind, viewing.ExternalIDs.TMDB)
		if viewing.ExternalIDs.TMDB == 0 || seen[key] {
			continue
		}
		seen[key] = true
		seeds = append(seeds, viewing)
		if len(seeds) == suggestionSeeds {
			break
		}
	}
	perSeed := make([][]suggestion, 0, len(seeds))
	for _, seed := range seeds {
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		recommendations, err := s.recommendations.get(callCtx, client, seed.Kind, seed.ExternalIDs.TMDB, language)
		cancel()
		if err != nil {
			// TMDB down or key wrong: the library suggestions still work.
			s.log.Warn("suggestions: TMDB recommendations", "error", err)
			break
		}
		list := []suggestion{}
		for _, recommendation := range recommendations {
			if recommendation.Rating < minSuggestionRating || recommendation.Votes < minSuggestionVotes {
				continue
			}
			list = append(list, suggestion{
				Kind:      recommendation.Kind,
				TMDBID:    recommendation.TMDBID,
				Title:     recommendation.Title,
				Year:      recommendation.Year,
				PosterURL: recommendation.PosterURL,
				Reason:    reasonBecause,
				BasedOn:   seed.Title,
			})
		}
		perSeed = append(perSeed, list)
	}
	// One of each watched title in turn, so the last one does not take all.
	result := []suggestion{}
	for i := 0; ; i++ {
		more := false
		for _, list := range perSeed {
			if i < len(list) {
				result = append(result, list[i])
				more = true
			}
		}
		if !more {
			return result
		}
	}
}

// notSeenInLibrary is source 2: library titles nobody played, those with the
// most favourite genres first, then the newest.
func notSeenInLibrary(library []store.LibraryItem, viewings []store.Viewing) []suggestion {
	played := map[string]bool{}
	counts := map[string]int{}
	for _, viewing := range viewings {
		played[viewing.JellyfinItemID] = true
		for _, genre := range viewing.Genres {
			counts[genre]++
		}
	}
	favourite := make([]string, 0, len(counts))
	for genre := range counts {
		favourite = append(favourite, genre)
	}
	slices.SortFunc(favourite, func(a, b string) int {
		if counts[a] != counts[b] {
			return counts[b] - counts[a]
		}
		if a < b {
			return -1
		}
		return 1
	})
	favourite = favourite[:min(topGenres, len(favourite))]

	type candidate struct {
		item  *store.LibraryItem
		score int
	}
	candidates := []candidate{}
	for i := range library {
		item := &library[i]
		if item.ExternalIDs.TMDB == 0 || played[item.JellyfinItemID] {
			continue
		}
		score := 0
		for _, genre := range item.Genres {
			if slices.Contains(favourite, genre) {
				score++
			}
		}
		if len(favourite) > 0 && score == 0 {
			continue
		}
		candidates = append(candidates, candidate{item: item, score: score})
	}
	// Library is newest first: a stable sort keeps that order inside a score.
	slices.SortStableFunc(candidates, func(a, b candidate) int { return b.score - a.score })
	result := make([]suggestion, 0, len(candidates))
	for _, entry := range candidates {
		result = append(result, suggestion{
			Kind:   entry.item.Kind,
			TMDBID: entry.item.ExternalIDs.TMDB,
			Title:  entry.item.Title,
			Year:   entry.item.Year,
			Reason: reasonNotSeen,
		})
	}
	return result
}

// dismissSuggestion hides a suggestion for the whole household.
func (s *Server) dismissSuggestion(w http.ResponseWriter, r *http.Request, caller principal) error {
	kind := r.PathValue("kind")
	if err := oneOf("kind", kind, store.MediaKindMovie, store.MediaKindShow); err != nil {
		return err
	}
	tmdbID, err := strconv.Atoi(r.PathValue("tmdbId"))
	if err != nil || tmdbID <= 0 {
		return badRequest("tmdbId is not valid")
	}
	if err := s.store.DismissSuggestion(r.Context(), caller.HouseholdID, caller.User.ID, kind, tmdbID); err != nil {
		return err
	}
	noContent(w)
	return nil
}

// --- Admin: Jellyfin account of each member ------------------------------------------

// jellyfinMember is a member of the admin's household and their Jellyfin account.
type jellyfinMember struct {
	UserID         bson.ObjectID `json:"userId"`
	DisplayName    string        `json:"displayName"`
	Username       string        `json:"username"`
	JellyfinUserID string        `json:"jellyfinUserId"`
}

func (s *Server) jellyfinMembers(ctx context.Context, householdID bson.ObjectID) ([]jellyfinMember, error) {
	users, err := s.store.HouseholdMembers(ctx, householdID)
	if err != nil {
		return nil, err
	}
	members := make([]jellyfinMember, 0, len(users))
	for _, user := range users {
		members = append(members, jellyfinMember{UserID: user.ID, DisplayName: user.DisplayName, Username: user.Username, JellyfinUserID: user.JellyfinUserID})
	}
	return members, nil
}

func (s *Server) adminJellyfinMembers(w http.ResponseWriter, r *http.Request, caller principal) error {
	members, err := s.jellyfinMembers(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, members)
	return nil
}

type jellyfinMembersRequest struct {
	// Members maps a user id to a Jellyfin user id ("" removes the link).
	// Members left out keep their link.
	Members map[string]string `json:"members"`
}

// adminSetJellyfinMembers links members of the admin's household to their
// Jellyfin accounts, then starts a sync.
func (s *Server) adminSetJellyfinMembers(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request jellyfinMembersRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	if len(request.Members) == 0 {
		return badRequest("members is required")
	}
	users, err := s.store.HouseholdMembers(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	changes := make(map[bson.ObjectID]string, len(request.Members))
	needCheck := false
	for hex, jellyfinUserID := range request.Members {
		userID, err := bson.ObjectIDFromHex(hex)
		if err != nil || !slices.ContainsFunc(users, func(user store.User) bool { return user.ID == userID }) {
			return badRequest("a member is not in your household")
		}
		changes[userID] = jellyfinUserID
		needCheck = needCheck || jellyfinUserID != ""
	}
	if needCheck {
		client := s.jellyfinClient()
		if client == nil {
			return notConfigured("Jellyfin")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		accounts, err := client.Users(ctx)
		if err != nil {
			return jellyfinError(err)
		}
		for _, jellyfinUserID := range changes {
			if jellyfinUserID != "" && !slices.ContainsFunc(accounts, func(account jellyfin.User) bool { return account.ID == jellyfinUserID }) {
				return badRequest("this Jellyfin user does not exist")
			}
		}
	}
	linked := false
	for userID, jellyfinUserID := range changes {
		if err := s.store.SetUserJellyfin(r.Context(), caller.HouseholdID, userID, jellyfinUserID); err != nil {
			return err
		}
		linked = linked || jellyfinUserID != ""
	}
	s.log.Info("Jellyfin accounts of members changed", "by", caller.User.Username, "members", len(changes))
	if linked {
		s.triggerLibrary()
	}
	members, err := s.jellyfinMembers(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, members)
	return nil
}
