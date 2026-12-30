package arr

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"familyapp/internal/store"
)

// Releases, history and files: what was sent to the download client, and what
// is on the disk. Indexer links never leave this package, except the release
// guid that Radarr/Sonarr/Prowlarr need back.

// ReleaseTimeout limits an interactive search: every indexer is asked.
const ReleaseTimeout = 3 * time.Minute

// ErrReleaseExpired means the tool forgot the search result (after 30 minutes).
var ErrReleaseExpired = errors.New("this search is too old")

// MediaRelease is one result of a release search.
type MediaRelease struct {
	GUID        string    `json:"guid"`
	IndexerID   int       `json:"indexerId"`
	Indexer     string    `json:"indexer"`
	Title       string    `json:"title"`
	Size        int64     `json:"size"`
	Seeders     *int      `json:"seeders,omitempty"`
	Leechers    *int      `json:"leechers,omitempty"`
	Protocol    string    `json:"protocol"`
	PublishDate time.Time `json:"publishDate"`
	Quality     string    `json:"quality,omitempty"`
	Languages   []string  `json:"languages,omitempty"`
	Score       *int      `json:"score,omitempty"`
	Approved    bool      `json:"approved"`
	Rejections  []string  `json:"rejections"`
}

// ReleaseQuery names what to search: a movie, an episode, or a season.
type ReleaseQuery struct {
	TitleID   int
	Season    int
	EpisodeID int
}

type named struct {
	Name string `json:"name"`
}

type qualityValue struct {
	Quality named `json:"quality"`
}

func names(values []named) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value.Name != "" {
			result = append(result, value.Name)
		}
	}
	return result
}

// Releases runs an interactive search in Radarr or Sonarr.
func (l *Library) Releases(ctx context.Context, search ReleaseQuery) ([]MediaRelease, error) {
	query := url.Values{}
	switch {
	case l.kind == store.MediaKindMovie:
		query.Set("movieId", strconv.Itoa(search.TitleID))
	case search.EpisodeID != 0:
		query.Set("episodeId", strconv.Itoa(search.EpisodeID))
	default:
		query.Set("seriesId", strconv.Itoa(search.TitleID))
		query.Set("seasonNumber", strconv.Itoa(search.Season))
	}
	var records []struct {
		MediaRelease
		Languages         []named      `json:"languages"`
		Quality           qualityValue `json:"quality"`
		CustomFormatScore *int         `json:"customFormatScore"`
	}
	if err := l.client.doSlow(ctx, "/api/v3/release", query, &records); err != nil {
		return nil, err
	}
	releases := make([]MediaRelease, 0, len(records))
	for _, record := range records {
		release := record.MediaRelease
		release.Quality = record.Quality.Quality.Name
		release.Languages = names(record.Languages)
		release.Score = record.CustomFormatScore
		release.Indexer = Scrub(release.Indexer)
		rejections := make([]string, 0, len(release.Rejections))
		for _, rejection := range release.Rejections {
			rejections = append(rejections, Scrub(rejection))
		}
		release.Rejections = rejections
		releases = append(releases, release)
	}
	return releases, nil
}

// Grab sends a search result to the download client, through Radarr/Sonarr so
// it imports and renames the files.
func (l *Library) Grab(ctx context.Context, guid string, indexerID int) error {
	body := map[string]any{"guid": guid, "indexerId": indexerID}
	return expired(l.client.do(ctx, http.MethodPost, "/api/v3/release", nil, body, nil))
}

// expired maps the 404 of a grab to ErrReleaseExpired.
func expired(err error) error {
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return ErrReleaseExpired
	}
	return err
}

// GrabRelease is Grab for the new routes: a forgotten result is
// ErrReleaseExpired.
func (p *Indexers) GrabRelease(ctx context.Context, guid string, indexerID int) error {
	return expired(p.Grab(ctx, guid, indexerID))
}

// SearchReleases is Search with the longer timeout of an interactive search.
func (p *Indexers) SearchReleases(ctx context.Context, term, kind string) ([]MediaRelease, error) {
	query := url.Values{"query": {term}, "type": {"search"}, "limit": {"100"}}
	if category, ok := categories[kind]; ok {
		query.Set("categories", category)
	}
	releases := []MediaRelease{}
	if err := p.client.doSlow(ctx, "/api/v1/search", query, &releases); err != nil {
		return nil, err
	}
	for i := range releases {
		// Prowlarr does not judge releases.
		releases[i].Approved, releases[i].Rejections = true, []string{}
		releases[i].Quality, releases[i].Languages, releases[i].Score = "", nil, nil
		releases[i].Indexer = Scrub(releases[i].Indexer)
	}
	return releases, nil
}

// --- Episodes and files -------------------------------------------------------------

// Episode is one episode of a Sonarr series.
type Episode struct {
	ID            int    `json:"id"`
	SeasonNumber  int    `json:"seasonNumber"`
	EpisodeNumber int    `json:"episodeNumber"`
	EpisodeFileID int    `json:"episodeFileId"`
	Title         string `json:"title"`
	// AirDate is the calendar day (YYYY-MM-DD), "" when not announced.
	AirDate string `json:"airDate"`
	HasFile bool   `json:"hasFile"`
}

// Episodes returns the episodes of a series.
func (l *Library) Episodes(ctx context.Context, seriesID int) ([]Episode, error) {
	var episodes []Episode
	query := url.Values{"seriesId": {strconv.Itoa(seriesID)}}
	if err := l.client.do(ctx, http.MethodGet, "/api/v3/episode", query, nil, &episodes); err != nil {
		return nil, err
	}
	return episodes, nil
}

// File is one video file on the disk. Name is the file name only.
type File struct {
	Name         string     `json:"name"`
	ReleaseTitle string     `json:"releaseTitle,omitempty"`
	Season       *int       `json:"season,omitempty"`
	Episode      *int       `json:"episode,omitempty"`
	Quality      string     `json:"quality,omitempty"`
	Languages    []string   `json:"languages,omitempty"`
	Size         int64      `json:"size"`
	AddedAt      *time.Time `json:"addedAt,omitempty"`
}

// fileName drops every folder of a path (Linux or Windows).
func fileName(value string) string {
	if value == "" {
		return ""
	}
	return path.Base(strings.ReplaceAll(value, `\`, "/"))
}

// Files returns the files of a movie or series.
func (l *Library) Files(ctx context.Context, titleID int) ([]File, error) {
	resource, parameter := "/api/v3/moviefile", "movieId"
	if l.kind == store.MediaKindShow {
		resource, parameter = "/api/v3/episodefile", "seriesId"
	}
	var records []struct {
		ID           int          `json:"id"`
		SceneName    string       `json:"sceneName"`
		RelativePath string       `json:"relativePath"`
		Quality      qualityValue `json:"quality"`
		Languages    []named      `json:"languages"`
		Size         int64        `json:"size"`
		DateAdded    *time.Time   `json:"dateAdded"`
		SeasonNumber *int         `json:"seasonNumber"`
	}
	query := url.Values{parameter: {strconv.Itoa(titleID)}}
	if err := l.client.do(ctx, http.MethodGet, resource, query, nil, &records); err != nil {
		return nil, err
	}
	// The episode number is on the episode, not on the file. A file with
	// several episodes gets none.
	numbers := map[int][]int{}
	if l.kind == store.MediaKindShow && len(records) > 0 {
		episodes, err := l.Episodes(ctx, titleID)
		if err != nil {
			return nil, err
		}
		for _, episode := range episodes {
			numbers[episode.EpisodeFileID] = append(numbers[episode.EpisodeFileID], episode.EpisodeNumber)
		}
	}
	files := make([]File, 0, len(records))
	for _, record := range records {
		file := File{
			Name:         fileName(record.RelativePath),
			ReleaseTitle: fileName(record.SceneName),
			Quality:      record.Quality.Quality.Name,
			Languages:    names(record.Languages),
			Size:         record.Size,
			AddedAt:      record.DateAdded,
		}
		if l.kind == store.MediaKindShow {
			file.Season = record.SeasonNumber
			if found := numbers[record.ID]; len(found) == 1 {
				file.Episode = &found[0]
			}
		}
		files = append(files, file)
	}
	return files, nil
}

// --- History ------------------------------------------------------------------------

// History events that change a download.
const (
	EventGrabbed  = "grabbed"
	EventImported = "imported"
	EventFailed   = "failed"
)

// HistoryEvent is one event of the Radarr/Sonarr history.
type HistoryEvent struct {
	ID int
	// TitleID is the movie id (Radarr) or the series id (Sonarr).
	TitleID    int
	Event      string
	Title      string
	Date       time.Time
	DownloadID string
	Quality    string
	Languages  []string
	Indexer    string
	Size       int64
	Message    string
	// Season and Episode are set for a show.
	Season  *int
	Episode *int
}

type historyRecord struct {
	ID          int            `json:"id"`
	MovieID     int            `json:"movieId"`
	SeriesID    int            `json:"seriesId"`
	SourceTitle string         `json:"sourceTitle"`
	Date        time.Time      `json:"date"`
	DownloadID  string         `json:"downloadId"`
	EventType   string         `json:"eventType"`
	Quality     qualityValue   `json:"quality"`
	Languages   []named        `json:"languages"`
	Data        map[string]any `json:"data"`
	Episode     *struct {
		SeasonNumber  int `json:"seasonNumber"`
		EpisodeNumber int `json:"episodeNumber"`
	} `json:"episode"`
}

// dataValue reads a value of a history "data" object, whatever the key's case.
func dataValue(data map[string]any, key string) string {
	for name, value := range data {
		if strings.EqualFold(name, key) && value != nil {
			return fmt.Sprint(value)
		}
	}
	return ""
}

const (
	historyPageSize = 500
	// maxHistoryPages stops a first import that would never end.
	maxHistoryPages = 200
)

// History returns the events since a date (everything when it is zero),
// in no given order.
func (l *Library) History(ctx context.Context, since time.Time) ([]HistoryEvent, error) {
	query := url.Values{}
	if l.kind == store.MediaKindShow {
		query.Set("includeEpisode", "true")
	}
	var records []historyRecord
	if since.IsZero() {
		// The first import is read in pages: it can be large.
		query.Set("pageSize", strconv.Itoa(historyPageSize))
		query.Set("sortKey", "date")
		query.Set("sortDirection", "ascending")
		for page := 1; page <= maxHistoryPages; page++ {
			query.Set("page", strconv.Itoa(page))
			var answer struct {
				Records []historyRecord `json:"records"`
			}
			if err := l.client.do(ctx, http.MethodGet, "/api/v3/history", query, nil, &answer); err != nil {
				return nil, err
			}
			records = append(records, answer.Records...)
			if len(answer.Records) < historyPageSize {
				break
			}
		}
	} else {
		query.Set("date", since.UTC().Format(time.RFC3339))
		if err := l.client.do(ctx, http.MethodGet, "/api/v3/history/since", query, nil, &records); err != nil {
			return nil, err
		}
	}

	events := make([]HistoryEvent, 0, len(records))
	for _, record := range records {
		event := HistoryEvent{
			ID:         record.ID,
			TitleID:    record.MovieID,
			Date:       record.Date.UTC().Truncate(time.Millisecond),
			DownloadID: record.DownloadID,
			Quality:    record.Quality.Quality.Name,
			Languages:  names(record.Languages),
		}
		switch record.EventType {
		case "grabbed":
			event.Event = EventGrabbed
			event.Title = fileName(record.SourceTitle)
			event.Indexer = Scrub(dataValue(record.Data, "indexer"))
			event.Size, _ = strconv.ParseInt(dataValue(record.Data, "size"), 10, 64)
		case "downloadFolderImported":
			// Its source title can be a full path: it is not read.
			event.Event = EventImported
		case "downloadFailed":
			event.Event = EventFailed
			event.Message = shortMessage(dataValue(record.Data, "message"))
		default:
			continue
		}
		if l.kind == store.MediaKindShow {
			event.TitleID = record.SeriesID
			if record.Episode != nil {
				event.Season, event.Episode = &record.Episode.SeasonNumber, &record.Episode.EpisodeNumber
			}
		}
		events = append(events, event)
	}
	return events, nil
}

// --- Parse --------------------------------------------------------------------------

// Parsed is what Radarr/Sonarr understand from a release name.
type Parsed struct {
	// TitleID is the matched movie or series, 0 when not recognised.
	TitleID int
	Season  *int
	Episode *int
}

// Parse asks the tool which of its titles a release name belongs to.
func (l *Library) Parse(ctx context.Context, title string) (Parsed, error) {
	type reference struct {
		ID int `json:"id"`
	}
	var answer struct {
		Movie             *reference `json:"movie"`
		Series            *reference `json:"series"`
		ParsedEpisodeInfo *struct {
			SeasonNumber   int   `json:"seasonNumber"`
			EpisodeNumbers []int `json:"episodeNumbers"`
		} `json:"parsedEpisodeInfo"`
	}
	if err := l.client.do(ctx, http.MethodGet, "/api/v3/parse", url.Values{"title": {title}}, nil, &answer); err != nil {
		return Parsed{}, err
	}
	var parsed Parsed
	switch {
	case l.kind == store.MediaKindMovie && answer.Movie != nil:
		parsed.TitleID = answer.Movie.ID
	case l.kind == store.MediaKindShow && answer.Series != nil:
		parsed.TitleID = answer.Series.ID
		if info := answer.ParsedEpisodeInfo; info != nil {
			parsed.Season = &info.SeasonNumber
			if len(info.EpisodeNumbers) == 1 {
				parsed.Episode = &info.EpisodeNumbers[0]
			}
		}
	}
	return parsed, nil
}

// --- Prowlarr history ----------------------------------------------------------------

// ProwlarrGrab is one release Prowlarr sent to a download client (its own grabs and
// the ones of Radarr/Sonarr).
type ProwlarrGrab struct {
	ID      int
	Date    time.Time
	Title   string
	Indexer string
	Size    int64
}

// Grabs returns Prowlarr's grabs since a date (everything it keeps when zero).
func (p *Indexers) Grabs(ctx context.Context, since time.Time) ([]ProwlarrGrab, error) {
	query := url.Values{
		"pageSize": {strconv.Itoa(historyPageSize)}, "eventType": {"1"},
		"sortKey": {"date"}, "sortDirection": {"descending"},
	}
	var grabs []ProwlarrGrab
	var indexerIDs []int
	for page := 1; page <= maxHistoryPages; page++ {
		query.Set("page", strconv.Itoa(page))
		var answer struct {
			Records []struct {
				ID         int            `json:"id"`
				IndexerID  int            `json:"indexerId"`
				Date       time.Time      `json:"date"`
				EventType  string         `json:"eventType"`
				Successful *bool          `json:"successful"`
				Data       map[string]any `json:"data"`
			} `json:"records"`
		}
		if err := p.client.do(ctx, http.MethodGet, "/api/v1/history", query, nil, &answer); err != nil {
			return nil, err
		}
		older := false
		for _, record := range answer.Records {
			if record.Date.Before(since) {
				older = true
				continue
			}
			title := fileName(dataValue(record.Data, "grabTitle"))
			if record.EventType != "releaseGrabbed" || title == "" || record.Successful != nil && !*record.Successful {
				continue
			}
			size, _ := strconv.ParseInt(dataValue(record.Data, "size"), 10, 64)
			grabs = append(grabs, ProwlarrGrab{ID: record.ID, Date: record.Date.UTC().Truncate(time.Millisecond), Title: title, Size: size})
			indexerIDs = append(indexerIDs, record.IndexerID)
		}
		if older || len(answer.Records) < historyPageSize {
			break
		}
	}
	if len(grabs) == 0 {
		return grabs, nil
	}
	// The history only has indexer ids. Without names the grabs are still kept.
	var indexers []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	if err := p.client.do(ctx, http.MethodGet, "/api/v1/indexer", nil, nil, &indexers); err != nil {
		return grabs, nil
	}
	byID := make(map[int]string, len(indexers))
	for _, indexer := range indexers {
		byID[indexer.ID] = indexer.Name
	}
	for i := range grabs {
		grabs[i].Indexer = byID[indexerIDs[i]]
	}
	return grabs, nil
}
