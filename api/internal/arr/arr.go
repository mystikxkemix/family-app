// Package arr talks to Radarr (movies), Sonarr (TV shows) and Prowlarr
// (indexer search). Their API keys stay on the server: the app only talks to
// this API.
package arr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"familyapp/internal/config"
	"familyapp/internal/store"
)

// ErrUpstream means the tool did not answer or answered with an error.
var ErrUpstream = errors.New("media tool error")

// client is the HTTP part shared by the three tools (same auth, same JSON).
type client struct {
	name    string
	baseURL string
	apiKey  string
	http    *http.Client
	// slow is for the calls that ask every indexer (interactive search).
	slow *http.Client
}

func newClient(name string, cfg config.ArrConfig) *client {
	return &client{
		name:    name,
		baseURL: strings.TrimRight(cfg.URL, "/"),
		apiKey:  cfg.APIKey,
		// A Prowlarr search asks every indexer, so it can take a while.
		http: &http.Client{Timeout: 60 * time.Second},
		slow: &http.Client{Timeout: ReleaseTimeout},
	}
}

// do sends a request and decodes the JSON answer into out (when not nil).
func (c *client) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	return c.send(ctx, c.http, method, path, query, body, out)
}

// doSlow is do with the longer timeout of an interactive search.
func (c *client) doSlow(ctx context.Context, path string, query url.Values, out any) error {
	return c.send(ctx, c.slow, http.MethodGet, path, query, nil, out)
}

func (c *client) send(ctx context.Context, httpClient *http.Client, method, path string, query url.Values, body, out any) error {
	target := c.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return err
	}
	request.Header.Set("X-Api-Key", c.apiKey)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := httpClient.Do(request)
	if err != nil {
		// The error text holds the address of the call: links are removed.
		return fmt.Errorf("%w: %s is not reachable: %s", ErrUpstream, c.name, Scrub(err.Error()))
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 20<<20))
	if err != nil {
		return fmt.Errorf("%w: read %s answer: %v", ErrUpstream, c.name, err)
	}
	if response.StatusCode >= 300 {
		return &statusError{code: response.StatusCode,
			text: fmt.Sprintf("%s: %s answered %d: %s", ErrUpstream, c.name, response.StatusCode, Scrub(upstreamMessage(data)))}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: unexpected %s answer: %v", ErrUpstream, c.name, err)
	}
	return nil
}

// statusError is an error answer of a tool, with its HTTP status.
type statusError struct {
	code int
	text string
}

func (e *statusError) Error() string { return e.text }

func (e *statusError) Unwrap() error { return ErrUpstream }

var (
	linkPattern = regexp.MustCompile(`(?i)\b(?:[a-z][a-z0-9+.-]*://|magnet:)[^\s"']*`)
	// A server path may hold spaces, so everything after it is removed too.
	pathPattern = regexp.MustCompile(`(^|[\s"'(=:\[])(?:/[^/\s]+/|[A-Za-z]:\\).*`)
)

// Scrub removes links (they can hold secret keys) and server paths from a text
// that comes from a tool.
func Scrub(text string) string {
	text = linkPattern.ReplaceAllString(text, "[link]")
	return pathPattern.ReplaceAllString(text, "${1}[path]")
}

// upstreamMessage extracts a short reason from an *arr error body. Radarr and
// Sonarr answer validation errors as [{"errorMessage": "..."}].
func upstreamMessage(data []byte) string {
	var validation []struct {
		ErrorMessage string `json:"errorMessage"`
	}
	if json.Unmarshal(data, &validation) == nil && len(validation) > 0 && validation[0].ErrorMessage != "" {
		return validation[0].ErrorMessage
	}
	var single struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &single) == nil && single.Message != "" {
		return single.Message
	}
	text := strings.TrimSpace(string(data))
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

// --- Radarr and Sonarr ----------------------------------------------------------

// SearchResult is a movie or show found by TMDB, Radarr or Sonarr, ready to be
// added to the watchlist.
type SearchResult struct {
	Kind        string            `json:"kind"`
	Title       string            `json:"title"`
	Year        int               `json:"year,omitempty"`
	Overview    string            `json:"overview,omitempty"`
	PosterURL   string            `json:"posterUrl,omitempty"`
	ExternalIDs store.ExternalIDs `json:"externalIds"`
	// InLibrary is true when the tool already has this title.
	InLibrary bool `json:"inLibrary"`

	// The fields below help to tell similar titles apart. A TMDB search fills
	// them; a Radarr/Sonarr search fills those its lookup gives (no Directors
	// or Cast). Each one can be missing.

	// OriginalTitle is set only when it differs from Title.
	OriginalTitle string `json:"originalTitle,omitempty"`
	// RuntimeMinutes is the length of the movie, or of one episode of a show.
	RuntimeMinutes int `json:"runtimeMinutes,omitempty"`
	// Seasons is for shows.
	Seasons int      `json:"seasons,omitempty"`
	Genres  []string `json:"genres,omitempty"`
	// Directors holds the creators for a show.
	Directors []string `json:"directors,omitempty"`
	// Cast is the names of the main actors.
	Cast []string `json:"cast,omitempty"`
	// Rating is out of 10, with one decimal; 0 (omitted) without votes. It is
	// the TMDB rating, but a Radarr search can fall back to IMDb, and Sonarr
	// does not name its source.
	Rating     float64 `json:"rating,omitempty"`
	TrailerURL string  `json:"trailerUrl,omitempty"`
}

// Library is Radarr or Sonarr: both search titles and add them.
type Library struct {
	client *client
	kind   string // store.MediaKindMovie or store.MediaKindShow
	cfg    config.ArrConfig
}

// lookupItem holds the fields read from a Radarr/Sonarr lookup result. The raw
// object is kept too, because adding a title means posting it back.
type lookupItem struct {
	ID           int    `json:"id"`
	Title        string `json:"title"`
	Year         int    `json:"year"`
	Overview     string `json:"overview"`
	RemotePoster string `json:"remotePoster"`
	TMDBID       int    `json:"tmdbId"`
	TVDBID       int    `json:"tvdbId"`
	IMDBID       string `json:"imdbId"`
	Images       []struct {
		CoverType string `json:"coverType"`
		RemoteURL string `json:"remoteUrl"`
	} `json:"images"`

	// Optional facts, decoded one by one with optional(): an unexpected type
	// must not break the search, nor Add which reads the same lookup.
	OriginalTitle    json.RawMessage `json:"originalTitle"`
	Runtime          json.RawMessage `json:"runtime"`
	Genres           json.RawMessage `json:"genres"`
	Ratings          json.RawMessage `json:"ratings"`
	Seasons          json.RawMessage `json:"seasons"`
	YouTubeTrailerID json.RawMessage `json:"youTubeTrailerId"`
}

// optional decodes a field that may be missing: the zero value when it is
// absent, null or not of the expected type.
func optional[T any](data json.RawMessage) T {
	var value T
	if json.Unmarshal(data, &value) != nil {
		var zero T
		return zero
	}
	return value
}

// score is one rating of a lookup result.
type score struct {
	Votes float64 `json:"votes"`
	Value float64 `json:"value"`
}

// rating rounds to one decimal, like the TMDB search; 0 without votes.
func (s score) rating() float64 {
	if s.Votes <= 0 || s.Value <= 0 {
		return 0
	}
	return math.Round(s.Value*10) / 10
}

var youTubeIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// addFacts copies the optional fields of a lookup result. Radarr and Sonarr
// give no directors or cast.
func (l *Library) addFacts(result *SearchResult, item lookupItem) {
	result.RuntimeMinutes = max(optional[int](item.Runtime), 0)
	// A null entry decodes as an empty name: dropped.
	result.Genres = slices.DeleteFunc(optional[[]string](item.Genres), func(name string) bool { return name == "" })

	if l.kind == store.MediaKindShow {
		// Sonarr has one flat rating.
		result.Rating = optional[score](item.Ratings).rating()
		for _, season := range optional[[]json.RawMessage](item.Seasons) {
			// Season 0 holds the specials.
			number := optional[struct {
				SeasonNumber int `json:"seasonNumber"`
			}](season).SeasonNumber
			if number > 0 {
				result.Seasons++
			}
		}
		return
	}

	if original := optional[string](item.OriginalTitle); original != result.Title {
		result.OriginalTitle = original
	}
	// Radarr has one rating per source; only these two are out of 10.
	sources := optional[map[string]json.RawMessage](item.Ratings)
	for _, source := range []string{"tmdb", "imdb"} {
		if result.Rating = optional[score](sources[source]).rating(); result.Rating > 0 {
			break
		}
	}
	if id := optional[string](item.YouTubeTrailerID); youTubeIDPattern.MatchString(id) {
		result.TrailerURL = "https://www.youtube.com/watch?v=" + id
	}
}

func (l *Library) resourcePath() string {
	if l.kind == store.MediaKindMovie {
		return "/api/v3/movie"
	}
	return "/api/v3/series"
}

// Search finds titles by name.
func (l *Library) Search(ctx context.Context, term string) ([]SearchResult, error) {
	_, items, err := l.lookup(ctx, term)
	if err != nil {
		return nil, err
	}
	results := make([]SearchResult, 0, len(items))
	for _, item := range items {
		results = append(results, l.toResult(item))
	}
	return results, nil
}

// Add adds a title to the tool, found by its TMDB id (movies) or TVDB id
// (shows): not monitored, without any search or download. The user starts the
// download by hand. It does nothing when the title is already there.
func (l *Library) Add(ctx context.Context, ids store.ExternalIDs) (alreadyThere bool, err error) {
	var term string
	switch {
	case l.kind == store.MediaKindMovie && ids.TMDB != 0:
		term = fmt.Sprintf("tmdb:%d", ids.TMDB)
	case l.kind == store.MediaKindShow && ids.TVDB != 0:
		term = fmt.Sprintf("tvdb:%d", ids.TVDB)
	default:
		return false, ErrMissingID
	}
	raw, items, err := l.lookup(ctx, term)
	if err != nil {
		return false, err
	}
	if len(items) == 0 {
		return false, fmt.Errorf("%w: %s found no title for %s", ErrUpstream, l.client.name, term)
	}
	if items[0].ID != 0 {
		return true, nil
	}

	profileID, rootFolder, err := l.destination(ctx)
	if err != nil {
		return false, err
	}
	body := raw[0]
	body["qualityProfileId"] = profileID
	body["rootFolderPath"] = rootFolder
	body["monitored"] = false
	if l.kind == store.MediaKindMovie {
		body["minimumAvailability"] = "released"
		body["addOptions"] = map[string]any{"monitor": "none", "searchForMovie": false}
	} else {
		body["seasonFolder"] = true
		body["addOptions"] = map[string]any{"monitor": "none", "searchForMissingEpisodes": false}
		body["monitorNewItems"] = "none"
		unmonitorSeasons(body)
	}
	return false, l.client.do(ctx, http.MethodPost, l.resourcePath(), nil, body, nil)
}

// unmonitorSeasons turns monitoring off on every season of a looked up show:
// the lookup JSON we post back may have them on.
func unmonitorSeasons(show map[string]any) {
	seasons, _ := show["seasons"].([]any)
	for _, entry := range seasons {
		if season, ok := entry.(map[string]any); ok {
			season["monitored"] = false
		}
	}
}

// ErrMissingID means the watchlist entry has no TMDB/TVDB id to send.
var ErrMissingID = errors.New("this title has no TMDB/TVDB id")

func (l *Library) lookup(ctx context.Context, term string) ([]map[string]any, []lookupItem, error) {
	query := url.Values{"term": {term}}
	var raw []map[string]any
	if err := l.client.do(ctx, http.MethodGet, l.resourcePath()+"/lookup", query, nil, &raw); err != nil {
		return nil, nil, err
	}
	// Decode the same JSON a second time into typed fields.
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, nil, err
	}
	var items []lookupItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, nil, err
	}
	return raw, items, nil
}

func (l *Library) toResult(item lookupItem) SearchResult {
	poster := item.RemotePoster
	if poster == "" {
		for _, image := range item.Images {
			if image.CoverType == "poster" {
				poster = image.RemoteURL
				break
			}
		}
	}
	// The watchlist only keeps https posters.
	if !strings.HasPrefix(poster, "https://") {
		poster = ""
	}
	result := SearchResult{
		Kind:        l.kind,
		Title:       item.Title,
		Year:        item.Year,
		Overview:    item.Overview,
		PosterURL:   poster,
		ExternalIDs: store.ExternalIDs{TMDB: item.TMDBID, TVDB: item.TVDBID, IMDB: item.IMDBID},
		InLibrary:   item.ID != 0,
	}
	l.addFacts(&result, item)
	return result
}

// destination returns the quality profile and root folder to add titles with:
// the configured ones, or the first ones of the tool.
func (l *Library) destination(ctx context.Context) (int, string, error) {
	profileID, rootFolder := l.cfg.QualityProfileID, l.cfg.RootFolder
	if profileID == 0 {
		var profiles []struct {
			ID int `json:"id"`
		}
		if err := l.client.do(ctx, http.MethodGet, "/api/v3/qualityprofile", nil, nil, &profiles); err != nil {
			return 0, "", err
		}
		if len(profiles) == 0 {
			return 0, "", fmt.Errorf("%w: %s has no quality profile", ErrUpstream, l.client.name)
		}
		profileID = profiles[0].ID
	}
	if rootFolder == "" {
		var folders []struct {
			Path string `json:"path"`
		}
		if err := l.client.do(ctx, http.MethodGet, "/api/v3/rootfolder", nil, nil, &folders); err != nil {
			return 0, "", err
		}
		if len(folders) == 0 {
			return 0, "", fmt.Errorf("%w: %s has no root folder", ErrUpstream, l.client.name)
		}
		rootFolder = folders[0].Path
	}
	return profileID, rootFolder, nil
}

// --- Prowlarr -------------------------------------------------------------------

// Release is one result of an indexer search.
type Release struct {
	GUID        string    `json:"guid"`
	IndexerID   int       `json:"indexerId"`
	Indexer     string    `json:"indexer"`
	Title       string    `json:"title"`
	Size        int64     `json:"size"`
	Seeders     *int      `json:"seeders,omitempty"`
	Leechers    *int      `json:"leechers,omitempty"`
	Protocol    string    `json:"protocol"`
	PublishDate time.Time `json:"publishDate"`
}

// Indexers is Prowlarr: it searches every indexer and sends a release to the
// download client.
type Indexers struct {
	client *client
}

// Newznab categories Prowlarr uses: 2000 movies, 5000 TV.
var categories = map[string]string{
	store.MediaKindMovie: "2000",
	store.MediaKindShow:  "5000",
}

// Search runs an interactive search. kind may be empty to search everything.
func (p *Indexers) Search(ctx context.Context, term, kind string) ([]Release, error) {
	query := url.Values{"query": {term}, "type": {"search"}, "limit": {"100"}}
	if category, ok := categories[kind]; ok {
		query.Set("categories", category)
	}
	releases := []Release{}
	if err := p.client.do(ctx, http.MethodGet, "/api/v1/search", query, nil, &releases); err != nil {
		return nil, err
	}
	return releases, nil
}

// Grab sends a release to the download client set in Prowlarr.
func (p *Indexers) Grab(ctx context.Context, guid string, indexerID int) error {
	body := map[string]any{"guid": guid, "indexerId": indexerID}
	return p.client.do(ctx, http.MethodPost, "/api/v1/search", nil, body, nil)
}

// --- Connection test -----------------------------------------------------------

// systemStatus is the part of /system/status we show.
type systemStatus struct {
	AppName string `json:"appName"`
	Version string `json:"version"`
}

// Ping asks the tool for its status and returns "<name> <version>".
func (c *client) ping(ctx context.Context, path string) (string, error) {
	var status systemStatus
	if err := c.do(ctx, http.MethodGet, path, nil, nil, &status); err != nil {
		return "", err
	}
	name := status.AppName
	if name == "" {
		name = c.name
	}
	return strings.TrimSpace(name + " " + status.Version), nil
}

// Ping checks the address and the API key of Radarr or Sonarr.
func (l *Library) Ping(ctx context.Context) (string, error) {
	return l.client.ping(ctx, "/api/v3/system/status")
}

// Ping checks the address and the API key of Prowlarr.
func (p *Indexers) Ping(ctx context.Context) (string, error) {
	return p.client.ping(ctx, "/api/v1/system/status")
}

// --- All tools ------------------------------------------------------------------

// Services holds the configured tools. A nil field means "not configured".
type Services struct {
	Radarr   *Library
	Sonarr   *Library
	Prowlarr *Indexers
}

// New builds the services from the config, skipping the tools without a URL/key.
func New(radarr, sonarr, prowlarr config.ArrConfig) *Services {
	services := &Services{}
	if radarr.Enabled() {
		services.Radarr = &Library{client: newClient("Radarr", radarr), kind: store.MediaKindMovie, cfg: radarr}
	}
	if sonarr.Enabled() {
		services.Sonarr = &Library{client: newClient("Sonarr", sonarr), kind: store.MediaKindShow, cfg: sonarr}
	}
	if prowlarr.Enabled() {
		services.Prowlarr = &Indexers{client: newClient("Prowlarr", prowlarr)}
	}
	return services
}

// Library returns Radarr for movies and Sonarr for shows, or nil.
func (s *Services) Library(kind string) *Library {
	switch kind {
	case store.MediaKindMovie:
		return s.Radarr
	case store.MediaKindShow:
		return s.Sonarr
	}
	return nil
}
