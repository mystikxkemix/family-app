// Package jellyfin reads a Jellyfin server: its users, the movies and shows of
// a user, and what that user played. It only writes the identification of an
// item (identify.go) and the news of deleted files (removal.go).
package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrUpstream wraps every error that comes from Jellyfin (down, bad key...).
var ErrUpstream = errors.New("Jellyfin error")

// PageSize is how many items one /Items call returns (tests make it small).
var PageSize = 500

// Kinds of Item, the same words as the watchlist.
const (
	KindMovie = "movie"
	KindShow  = "show"
)

// Client calls one Jellyfin server with an API key.
type Client struct {
	baseURL string
	key     string
	http    *http.Client
	// slow is for the identification calls, which ask the metadata providers
	// and refresh an item: their context limits them.
	slow *http.Client
}

// New returns a client for the server at baseURL (for example
// http://host.docker.internal:8096) with an API key from the Jellyfin
// dashboard (Dashboard > API Keys).
func New(baseURL, key string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		key:     strings.TrimSpace(key),
		http:    &http.Client{Timeout: 30 * time.Second},
		slow:    &http.Client{},
	}
}

// User is a Jellyfin account.
type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Item is a movie or a show of the library, with the played state of one user.
type Item struct {
	ID    string
	Kind  string
	Title string
	Year  int
	TMDB  int
	TVDB  int
	// Genres are the Jellyfin genres ("Science Fiction", "Drama"...).
	Genres []string
	// Played is true for a watched movie, or a show with every episode watched.
	Played bool
	// Partly is true for a show with some episodes watched, not all.
	Partly bool
	// PlayedAt is the last time the movie (or an episode of the show) was
	// played. Nil when Jellyfin does not know.
	PlayedAt *time.Time
}

// Ping checks the address and the key. It returns "Jellyfin <version>".
func (c *Client) Ping(ctx context.Context) (string, error) {
	var answer struct {
		Version string `json:"Version"`
	}
	if err := c.get(ctx, "/System/Info", nil, &answer); err != nil {
		return "", err
	}
	return strings.TrimSpace("Jellyfin " + answer.Version), nil
}

// Users lists the Jellyfin accounts.
func (c *Client) Users(ctx context.Context) ([]User, error) {
	var answer []struct {
		ID   string `json:"Id"`
		Name string `json:"Name"`
	}
	if err := c.get(ctx, "/Users", nil, &answer); err != nil {
		return nil, err
	}
	users := make([]User, 0, len(answer))
	for _, user := range answer {
		users = append(users, User{ID: user.ID, Name: user.Name})
	}
	return users, nil
}

// rawItem is the part of a Jellyfin item we read.
type rawItem struct {
	ID             string            `json:"Id"`
	Name           string            `json:"Name"`
	Type           string            `json:"Type"`
	ProductionYear int               `json:"ProductionYear"`
	ProviderIDs    map[string]string `json:"ProviderIds"`
	Genres         []string          `json:"Genres"`
	Path           string            `json:"Path"`
	ImageTags      map[string]string `json:"ImageTags"`
	SeriesID       string            `json:"SeriesId"`
	UserData       struct {
		Played           bool       `json:"Played"`
		PlayedPercentage float64    `json:"PlayedPercentage"`
		PlayCount        int        `json:"PlayCount"`
		LastPlayedDate   *time.Time `json:"LastPlayedDate"`
	} `json:"UserData"`
}

type itemsPage struct {
	Items            []rawItem `json:"Items"`
	TotalRecordCount int       `json:"TotalRecordCount"`
}

// Library returns the movies and shows a user can see, with their played
// state. Items without a TMDB and a TVDB id (home videos, YouTube downloads...)
// are left out: they can never match a watchlist title.
func (c *Client) Library(ctx context.Context, userID string) ([]Item, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: no Jellyfin user", ErrUpstream)
	}
	raw, err := c.items(ctx, userID, url.Values{
		"IncludeItemTypes": {"Movie,Series"},
		"Fields":           {"ProviderIds,ProductionYear,Genres"},
	})
	if err != nil {
		return nil, err
	}
	// Shows have no "last played" date of their own: it is the date of their
	// last played episode.
	episodes, err := c.items(ctx, userID, url.Values{
		"IncludeItemTypes": {"Episode"},
		"Filters":          {"IsPlayed"},
	})
	if err != nil {
		return nil, err
	}
	showPlayedAt := make(map[string]time.Time)
	for _, episode := range episodes {
		date := episode.UserData.LastPlayedDate
		if episode.SeriesID == "" || date == nil {
			continue
		}
		if latest, ok := showPlayedAt[episode.SeriesID]; !ok || date.After(latest) {
			showPlayedAt[episode.SeriesID] = *date
		}
	}

	items := make([]Item, 0, len(raw))
	for _, entry := range raw {
		item := Item{
			ID:     entry.ID,
			Title:  strings.TrimSpace(entry.Name),
			Year:   entry.ProductionYear,
			TMDB:   providerID(entry.ProviderIDs, "Tmdb"),
			TVDB:   providerID(entry.ProviderIDs, "Tvdb"),
			Genres: genres(entry.Genres),
			Played: entry.UserData.Played,
		}
		if item.TMDB == 0 && item.TVDB == 0 {
			continue
		}
		switch entry.Type {
		case "Movie":
			item.Kind = KindMovie
			item.PlayedAt = utc(entry.UserData.LastPlayedDate)
		case "Series":
			item.Kind = KindShow
			date, watchedEpisode := showPlayedAt[entry.ID]
			if watchedEpisode {
				item.PlayedAt = utc(&date)
			}
			item.Partly = !item.Played && (entry.UserData.PlayedPercentage > 0 || watchedEpisode)
		default:
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

// Viewing is what one user watched: a movie, or a show (all its episodes
// added up). Jellyfin keeps, per user and per item, the play count and the
// last played date, not each viewing date.
type Viewing struct {
	ItemID string
	Kind   string
	Title  string
	Year   int
	// TMDB, TVDB and IMDB are 0 / "" when Jellyfin does not know them (home
	// videos): such a viewing stays in the history but never matches a title.
	TMDB   int
	TVDB   int
	IMDB   string
	Genres []string
	// Played is true for a watched movie, or a show with every episode watched.
	Played bool
	// PlayCount is how many times the movie was played; for a show, how many
	// times its most played episode was played.
	PlayCount int
	// LastPlayedAt is the last time it was played (the last episode for a show).
	LastPlayedAt *time.Time
	// FirstPlayedAt is the oldest "last played" date of the show's episodes
	// (shows only; nil for a movie).
	FirstPlayedAt *time.Time
	// Episodes counts the played episodes (shows only).
	Episodes int
}

// History is the result of one history read.
type History struct {
	Viewings []Viewing
	// Unplayed are items read that the user has not played (or no longer):
	// their old viewing must be removed. Only filled by an incremental read.
	Unplayed []string
}

// History reads what a user played. With since nil it reads everything
// played; with a date it only reads the items whose user data changed since
// then (an incremental sync), including those marked unplayed again.
func (c *Client) History(ctx context.Context, userID string, since *time.Time) (*History, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: no Jellyfin user", ErrUpstream)
	}
	changed := url.Values{"Filters": {"IsPlayed"}}
	if since != nil {
		changed = url.Values{"MinDateLastSavedForUser": {since.UTC().Format(time.RFC3339)}}
	}
	fields := "ProviderIds,ProductionYear,Genres"
	movies, err := c.items(ctx, userID, merge(changed, url.Values{"IncludeItemTypes": {"Movie"}, "Fields": {fields}}))
	if err != nil {
		return nil, err
	}
	history := &History{Viewings: []Viewing{}, Unplayed: []string{}}
	for _, movie := range movies {
		played := movie.UserData.Played || movie.UserData.PlayCount > 0
		if !played {
			history.Unplayed = append(history.Unplayed, movie.ID)
			continue
		}
		viewing := viewingOf(movie, KindMovie)
		viewing.Played = movie.UserData.Played
		viewing.PlayCount = max(movie.UserData.PlayCount, 1)
		viewing.LastPlayedAt = utc(movie.UserData.LastPlayedDate)
		history.Viewings = append(history.Viewings, viewing)
	}

	// Shows: the played episodes of every show (full read), or of the shows
	// with a changed episode (incremental read).
	episodes, err := c.items(ctx, userID, merge(changed, url.Values{"IncludeItemTypes": {"Episode"}}))
	if err != nil {
		return nil, err
	}
	seriesIDs := []string{}
	seen := map[string]bool{}
	for _, episode := range episodes {
		if episode.SeriesID != "" && !seen[episode.SeriesID] {
			seen[episode.SeriesID] = true
			seriesIDs = append(seriesIDs, episode.SeriesID)
		}
	}
	if since != nil {
		// Changed episodes are only a hint: read all the played episodes of
		// those shows to count them again.
		episodes = episodes[:0]
		for _, seriesID := range seriesIDs {
			more, err := c.items(ctx, userID, url.Values{"IncludeItemTypes": {"Episode"}, "Filters": {"IsPlayed"}, "ParentId": {seriesID}})
			if err != nil {
				return nil, err
			}
			episodes = append(episodes, more...)
		}
	}
	shows, err := c.itemsByID(ctx, userID, seriesIDs, fields)
	if err != nil {
		return nil, err
	}
	bySeries := make(map[string][]rawItem, len(seriesIDs))
	for _, episode := range episodes {
		if episode.SeriesID != "" && (episode.UserData.Played || episode.UserData.PlayCount > 0) {
			bySeries[episode.SeriesID] = append(bySeries[episode.SeriesID], episode)
		}
	}
	for _, show := range shows {
		played := bySeries[show.ID]
		if len(played) == 0 {
			history.Unplayed = append(history.Unplayed, show.ID)
			continue
		}
		viewing := viewingOf(show, KindShow)
		viewing.Played = show.UserData.Played
		viewing.Episodes = len(played)
		for _, episode := range played {
			viewing.PlayCount = max(viewing.PlayCount, episode.UserData.PlayCount, 1)
			date := utc(episode.UserData.LastPlayedDate)
			if date == nil {
				continue
			}
			if viewing.LastPlayedAt == nil || date.After(*viewing.LastPlayedAt) {
				viewing.LastPlayedAt = date
			}
			if viewing.FirstPlayedAt == nil || date.Before(*viewing.FirstPlayedAt) {
				viewing.FirstPlayedAt = date
			}
		}
		history.Viewings = append(history.Viewings, viewing)
	}
	if since == nil {
		history.Unplayed = []string{}
	}
	return history, nil
}

// viewingOf copies the item fields of a movie or a show.
func viewingOf(item rawItem, kind string) Viewing {
	return Viewing{
		ItemID: item.ID,
		Kind:   kind,
		Title:  strings.TrimSpace(item.Name),
		Year:   item.ProductionYear,
		TMDB:   providerID(item.ProviderIDs, "Tmdb"),
		TVDB:   providerID(item.ProviderIDs, "Tvdb"),
		IMDB:   imdbID(item.ProviderIDs["Imdb"]),
		Genres: genres(item.Genres),
	}
}

// itemsByID reads items by id, in groups (the ids go in the URL).
func (c *Client) itemsByID(ctx context.Context, userID string, ids []string, fields string) ([]rawItem, error) {
	const group = 100
	all := []rawItem{}
	for start := 0; start < len(ids); start += group {
		end := min(start+group, len(ids))
		items, err := c.items(ctx, userID, url.Values{"Ids": {strings.Join(ids[start:end], ",")}, "Fields": {fields}})
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
	}
	return all, nil
}

// merge returns a copy of a with the values of b added.
func merge(a, b url.Values) url.Values {
	result := url.Values{}
	for key, values := range a {
		result[key] = values
	}
	for key, values := range b {
		result[key] = values
	}
	return result
}

// genres cleans the genre names (never nil).
func genres(names []string) []string {
	result := make([]string, 0, len(names))
	for _, name := range names {
		if name = strings.TrimSpace(name); name != "" {
			result = append(result, name)
		}
	}
	return result
}

// imdbID keeps a valid IMDb id ("tt0111161"), "" otherwise.
func imdbID(value string) string {
	value = strings.TrimSpace(value)
	if len(value) < 3 || !strings.HasPrefix(value, "tt") {
		return ""
	}
	if _, err := strconv.Atoi(value[2:]); err != nil {
		return ""
	}
	return value
}

// items reads every page of /Items for a user.
func (c *Client) items(ctx context.Context, userID string, filter url.Values) ([]rawItem, error) {
	all := []rawItem{}
	for start := 0; ; start += PageSize {
		query := url.Values{
			"userId":         {userID},
			"Recursive":      {"true"},
			"StartIndex":     {strconv.Itoa(start)},
			"Limit":          {strconv.Itoa(PageSize)},
			"enableImages":   {"false"},
			"EnableUserData": {"true"},
		}
		for key, values := range filter {
			query[key] = values
		}
		var page itemsPage
		if err := c.get(ctx, "/Items", query, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if len(page.Items) < PageSize || len(all) >= page.TotalRecordCount {
			return all, nil
		}
	}
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	return c.send(ctx, c.http, http.MethodGet, path, query, nil, out)
}

// send calls Jellyfin. body and out may be nil.
func (c *Client) send(ctx context.Context, client *http.Client, method, path string, query url.Values, body, out any) error {
	address := c.baseURL + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, address, reader)
	if err != nil {
		return fmt.Errorf("%w: bad address: %v", ErrUpstream, err)
	}
	request.Header.Set("Authorization", `MediaBrowser Token="`+c.key+`"`)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("%w: Jellyfin is not reachable", ErrUpstream)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 50<<20))
	if err != nil {
		return fmt.Errorf("%w: read answer: %v", ErrUpstream, err)
	}
	switch {
	case response.StatusCode == http.StatusForbidden && method != http.MethodGet:
		return fmt.Errorf("%w: Jellyfin answered 403: the API key has no admin right", ErrUpstream)
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: Jellyfin answered %d: the API key is not valid", ErrUpstream, response.StatusCode)
	case response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNoContent:
		return fmt.Errorf("%w: Jellyfin answered %d", ErrUpstream, response.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: unexpected answer: %v", ErrUpstream, err)
	}
	return nil
}

// providerID reads a numeric provider id ("Tmdb": "329865"); 0 when missing.
func providerID(ids map[string]string, name string) int {
	value, err := strconv.Atoi(strings.TrimSpace(ids[name]))
	if err != nil || value < 0 {
		return 0
	}
	return value
}

// utc returns a copy of a date in UTC, rounded to milliseconds like MongoDB.
func utc(date *time.Time) *time.Time {
	if date == nil || date.IsZero() || date.Year() < 2000 {
		return nil
	}
	value := date.UTC().Truncate(time.Millisecond)
	return &value
}
