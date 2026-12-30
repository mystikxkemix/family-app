package arr

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"familyapp/internal/store"
)

// Library state (issue #17): the titles Radarr/Sonarr know, their download
// queue, and the "search again" command.

// LibraryTitle is one movie (Radarr) or show (Sonarr) of the tool's library.
type LibraryTitle struct {
	// ID is the tool's own id, used by the queue and the search command.
	ID          int
	Kind        string
	Title       string
	Year        int
	Overview    string
	PosterURL   string
	ExternalIDs store.ExternalIDs
	Monitored   bool
	// HasFile is true when the movie file is on disk (Radarr).
	HasFile bool
	// EpisodeFiles and Episodes count the episodes on disk and the aired,
	// monitored episodes (Sonarr).
	EpisodeFiles int
	Episodes     int
	AddedAt      time.Time
	// Folder is the base name of the title's folder, FileName the one of the
	// movie file (Radarr). Full paths are not kept.
	Folder   string
	FileName string
}

// libraryItem holds the fields read from GET /movie and GET /series.
type libraryItem struct {
	lookupItem
	Monitored bool      `json:"monitored"`
	HasFile   bool      `json:"hasFile"`
	Added     time.Time `json:"added"`
	Path      string    `json:"path"`
	MovieFile struct {
		RelativePath string `json:"relativePath"`
	} `json:"movieFile"`
	Statistics struct {
		EpisodeFileCount int `json:"episodeFileCount"`
		EpisodeCount     int `json:"episodeCount"`
	} `json:"statistics"`
}

// Titles returns every title of the library.
func (l *Library) Titles(ctx context.Context) ([]LibraryTitle, error) {
	var items []libraryItem
	if err := l.client.do(ctx, http.MethodGet, l.resourcePath(), nil, nil, &items); err != nil {
		return nil, err
	}
	titles := make([]LibraryTitle, 0, len(items))
	for _, item := range items {
		result := l.toResult(item.lookupItem)
		titles = append(titles, LibraryTitle{
			ID:           item.ID,
			Kind:         l.kind,
			Title:        result.Title,
			Year:         result.Year,
			Overview:     result.Overview,
			PosterURL:    result.PosterURL,
			ExternalIDs:  result.ExternalIDs,
			Monitored:    item.Monitored,
			HasFile:      item.HasFile,
			EpisodeFiles: item.Statistics.EpisodeFileCount,
			Episodes:     item.Statistics.EpisodeCount,
			AddedAt:      item.Added,
			Folder:       fileName(strings.TrimRight(item.Path, `/\`)),
			FileName:     fileName(item.MovieFile.RelativePath),
		})
	}
	return titles, nil
}

// QueueItem is one download of the queue. A show has one item per episode.
type QueueItem struct {
	// TitleID is the movie id (Radarr) or the series id (Sonarr).
	TitleID int
	// EpisodeID is the Sonarr episode of the download, 0 for a movie.
	EpisodeID int
	Size      int64
	SizeLeft  int64
	// TimeLeft is the download client's estimate, 0 when unknown.
	TimeLeft time.Duration
	// Status is the download status ("downloading", "queued", "paused",
	// "completed", "failed", "warning"...).
	Status string
	// TrackedStatus is "ok", "warning" or "error".
	TrackedStatus string
	// TrackedState is "downloading", "importPending", "importing",
	// "failedPending"...
	TrackedState string
	Quality      string
	// Message is the first status or error message, when there is one.
	Message string
	// DownloadID is the download client's id (the torrent hash), Title the
	// release name.
	DownloadID string
	Title      string
}

// queueRecord holds the fields read from GET /queue.
type queueRecord struct {
	ID                    int     `json:"id"`
	MovieID               int     `json:"movieId"`
	SeriesID              int     `json:"seriesId"`
	EpisodeID             int     `json:"episodeId"`
	SeasonNumber          *int    `json:"seasonNumber"`
	Size                  float64 `json:"size"`
	SizeLeft              float64 `json:"sizeleft"`
	TimeLeft              string  `json:"timeleft"`
	Status                string  `json:"status"`
	TrackedDownloadStatus string  `json:"trackedDownloadStatus"`
	TrackedDownloadState  string  `json:"trackedDownloadState"`
	ErrorMessage          string  `json:"errorMessage"`
	DownloadID            string  `json:"downloadId"`
	Title                 string  `json:"title"`
	StatusMessages        []struct {
		Title    string   `json:"title"`
		Messages []string `json:"messages"`
	} `json:"statusMessages"`
	Quality struct {
		Quality struct {
			Name string `json:"name"`
		} `json:"quality"`
	} `json:"quality"`
}

// queuePageSize is large enough for a family library in one page.
const queuePageSize = 500

type queuePage struct {
	TotalRecords int           `json:"totalRecords"`
	Records      []queueRecord `json:"records"`
}

func (l *Library) queuePage(ctx context.Context) (queuePage, error) {
	query := url.Values{"page": {"1"}, "pageSize": {strconv.Itoa(queuePageSize)}}
	var page queuePage
	err := l.client.do(ctx, http.MethodGet, "/api/v3/queue", query, nil, &page)
	return page, err
}

// QueuedRelease identifies one download of the queue.
type QueuedRelease struct {
	DownloadID string
	Title      string
}

// QueuedReleases returns every download of the queue, also those without a
// title. complete is false when the queue does not fit in one page.
func (l *Library) QueuedReleases(ctx context.Context) (releases []QueuedRelease, complete bool, err error) {
	page, err := l.queuePage(ctx)
	if err != nil {
		return nil, false, err
	}
	releases = make([]QueuedRelease, 0, len(page.Records))
	for _, record := range page.Records {
		releases = append(releases, QueuedRelease{DownloadID: record.DownloadID, Title: record.Title})
	}
	return releases, page.TotalRecords <= len(page.Records), nil
}

// Queue returns the current downloads.
func (l *Library) Queue(ctx context.Context) ([]QueueItem, error) {
	page, err := l.queuePage(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]QueueItem, 0, len(page.Records))
	for _, record := range page.Records {
		titleID := record.MovieID
		if l.kind == store.MediaKindShow {
			titleID = record.SeriesID
		}
		if titleID == 0 {
			// A download the tool could not link to a title.
			continue
		}
		items = append(items, QueueItem{
			TitleID:       titleID,
			EpisodeID:     record.EpisodeID,
			Size:          int64(record.Size),
			SizeLeft:      int64(record.SizeLeft),
			TimeLeft:      parseTimeLeft(record.TimeLeft),
			Status:        strings.ToLower(record.Status),
			TrackedStatus: strings.ToLower(record.TrackedDownloadStatus),
			TrackedState:  record.TrackedDownloadState,
			Quality:       record.Quality.Quality.Name,
			Message:       record.message(),
			DownloadID:    record.DownloadID,
			Title:         record.Title,
		})
	}
	return items, nil
}

// maxMessage is the longest status message kept.
const maxMessage = 200

func (r queueRecord) message() string {
	text := r.ErrorMessage
	if text == "" {
		for _, status := range r.StatusMessages {
			if len(status.Messages) > 0 && status.Messages[0] != "" {
				text = status.Messages[0]
				break
			}
			if status.Title != "" {
				text = status.Title
				break
			}
		}
	}
	return shortMessage(text)
}

// shortMessage cleans and cuts a status message of a tool.
func shortMessage(text string) string {
	text = strings.TrimSpace(Scrub(text))
	if len(text) > maxMessage {
		text = strings.ToValidUTF8(text[:maxMessage], "")
	}
	return text
}

// parseTimeLeft reads the queue's "[d.]hh:mm:ss" time left. It returns 0 when
// the value is empty or unreadable.
func parseTimeLeft(value string) time.Duration {
	if value == "" {
		return 0
	}
	var days int
	if before, after, found := strings.Cut(value, "."); found && !strings.Contains(before, ":") {
		parsed, err := strconv.Atoi(before)
		if err != nil {
			return 0
		}
		days, value = parsed, after
	}
	parts := strings.Split(value, ":")
	if len(parts) != 3 {
		return 0
	}
	var total time.Duration
	for i, unit := range []time.Duration{time.Hour, time.Minute, time.Second} {
		// Seconds may have a fraction ("12.5").
		number, err := strconv.ParseFloat(parts[i], 64)
		if err != nil || number < 0 {
			return 0
		}
		total += time.Duration(number * float64(unit))
	}
	return total + time.Duration(days)*24*time.Hour
}

// SearchAgain asks the tool to look for a release of a title it already has
// (Radarr MoviesSearch, Sonarr SeriesSearch).
func (l *Library) SearchAgain(ctx context.Context, titleID int) error {
	body := map[string]any{"name": "SeriesSearch", "seriesId": titleID}
	if l.kind == store.MediaKindMovie {
		body = map[string]any{"name": "MoviesSearch", "movieIds": []int{titleID}}
	}
	return l.client.do(ctx, http.MethodPost, "/api/v3/command", nil, body, nil)
}

// Name is "Radarr" or "Sonarr".
func (l *Library) Name() string {
	return l.client.name
}
