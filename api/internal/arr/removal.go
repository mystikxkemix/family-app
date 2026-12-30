package arr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"familyapp/internal/store"
)

// Removal of a title: the only calls of this package that delete something.
// Every id is checked: a tool that ignored the title filter must never make us
// delete the files or downloads of another title.

// DiskFile is one video file of a title. Name is the file name only.
type DiskFile struct {
	ID     int
	Name   string
	Season *int
	Size   int64
}

// DiskFiles returns the files of a movie or series, with their ids.
func (l *Library) DiskFiles(ctx context.Context, titleID int) ([]DiskFile, error) {
	resource, parameter := "/api/v3/moviefile", "movieId"
	if l.kind == store.MediaKindShow {
		resource, parameter = "/api/v3/episodefile", "seriesId"
	}
	if titleID <= 0 {
		return nil, fmt.Errorf("%w: no %s title id", ErrUpstream, l.client.name)
	}
	var records []struct {
		ID           int    `json:"id"`
		MovieID      int    `json:"movieId"`
		SeriesID     int    `json:"seriesId"`
		RelativePath string `json:"relativePath"`
		SeasonNumber *int   `json:"seasonNumber"`
		Size         int64  `json:"size"`
	}
	query := url.Values{parameter: {strconv.Itoa(titleID)}}
	if err := l.client.do(ctx, http.MethodGet, resource, query, nil, &records); err != nil {
		return nil, err
	}
	files := make([]DiskFile, 0, len(records))
	for _, record := range records {
		owner := record.MovieID
		if l.kind == store.MediaKindShow {
			owner = record.SeriesID
		}
		if record.ID <= 0 || owner != titleID {
			return nil, fmt.Errorf("%w: unexpected %s file list", ErrUpstream, l.client.name)
		}
		file := DiskFile{ID: record.ID, Name: fileName(record.RelativePath), Size: record.Size}
		if l.kind == store.MediaKindShow {
			file.Season = record.SeasonNumber
		}
		files = append(files, file)
	}
	return files, nil
}

// DeleteFiles deletes files (to the recycle bin when the tool has one). Unlike
// the deletion of a title, it answers once the files are gone, or with the
// reason why they are not.
func (l *Library) DeleteFiles(ctx context.Context, ids []int) error {
	for _, id := range ids {
		if id <= 0 {
			return fmt.Errorf("%w: no %s file id", ErrUpstream, l.client.name)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	if l.kind == store.MediaKindShow {
		body := map[string]any{"episodeFileIds": ids}
		return l.client.remove(ctx, "/api/v3/episodefile/bulk", nil, body)
	}
	for _, id := range ids {
		if err := l.client.remove(ctx, "/api/v3/moviefile/"+strconv.Itoa(id), nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// QueueEntry is one record of the download queue.
type QueueEntry struct {
	ID         int
	DownloadID string
	// Season is the season of a show's download, nil when unknown.
	Season *int
}

// maxQueuePages stops a queue that would never end.
const maxQueuePages = 20

// QueueEntries returns the queue records of one title, on every page.
func (l *Library) QueueEntries(ctx context.Context, titleID int) ([]QueueEntry, error) {
	entries := []QueueEntry{}
	seen := 0
	for page := 1; page <= maxQueuePages && titleID > 0; page++ {
		query := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(queuePageSize)}}
		var answer queuePage
		if err := l.client.do(ctx, http.MethodGet, "/api/v3/queue", query, nil, &answer); err != nil {
			return nil, err
		}
		for _, record := range answer.Records {
			owner := record.MovieID
			if l.kind == store.MediaKindShow {
				owner = record.SeriesID
			}
			if owner == titleID && record.ID > 0 {
				entry := QueueEntry{ID: record.ID, DownloadID: record.DownloadID}
				if l.kind == store.MediaKindShow {
					entry.Season = record.SeasonNumber
				}
				entries = append(entries, entry)
			}
		}
		seen += len(answer.Records)
		if len(answer.Records) == 0 || seen >= answer.TotalRecords {
			break
		}
	}
	return entries, nil
}

// CancelDownloads removes queue records, and their data in the download
// client. The releases are not blocked for later.
func (l *Library) CancelDownloads(ctx context.Context, entries []QueueEntry) error {
	ids := make([]int, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	query := url.Values{"removeFromClient": {"true"}, "blocklist": {"false"}}
	return l.client.remove(ctx, "/api/v3/queue/bulk", query, map[string]any{"ids": ids})
}

// StopMonitoringSeason makes Sonarr stop looking for one season, so its deleted
// episodes are not downloaded again. The series is sent back as it was read,
// with only that season changed.
func (l *Library) StopMonitoringSeason(ctx context.Context, seriesID, season int) error {
	if l.kind != store.MediaKindShow || seriesID <= 0 {
		return fmt.Errorf("%w: no %s series id", ErrUpstream, l.client.name)
	}
	path := l.resourcePath() + "/" + strconv.Itoa(seriesID)
	var raw json.RawMessage
	if err := l.client.do(ctx, http.MethodGet, path, nil, nil, &raw); err != nil {
		return err
	}
	// Numbers stay as written: nothing is rounded on the way back.
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var series map[string]any
	if err := decoder.Decode(&series); err != nil || series["id"] != json.Number(strconv.Itoa(seriesID)) {
		return fmt.Errorf("%w: unexpected %s series", ErrUpstream, l.client.name)
	}
	seasons, _ := series["seasons"].([]any)
	for _, value := range seasons {
		entry, ok := value.(map[string]any)
		if !ok || entry["seasonNumber"] != json.Number(strconv.Itoa(season)) {
			continue
		}
		if entry["monitored"] == false {
			return nil
		}
		entry["monitored"] = false
		return l.client.do(ctx, http.MethodPut, path, nil, series, nil)
	}
	return fmt.Errorf("%w: %s does not have season %d", ErrUpstream, l.client.name, season)
}

// Remove removes a title from the tool, and its folder with everything in it
// when withFolder is true. The tool deletes the folder in the background and
// does not tell when it fails: delete the files with DeleteFiles first. A title
// already gone is a success.
func (l *Library) Remove(ctx context.Context, titleID int, withFolder bool) error {
	if titleID <= 0 {
		return fmt.Errorf("%w: no %s title id", ErrUpstream, l.client.name)
	}
	query := url.Values{"deleteFiles": {strconv.FormatBool(withFolder)}}
	if l.kind == store.MediaKindMovie {
		query.Set("addImportExclusion", "false")
	} else {
		query.Set("addImportListExclusion", "false")
	}
	err := l.client.remove(ctx, l.resourcePath()+"/"+strconv.Itoa(titleID), query, nil)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return nil
	}
	return err
}

// RecycleBin is true when deleted files go to a recycle bin. The folder is not
// kept, and a tool that does not answer counts as no recycle bin.
func (l *Library) RecycleBin(ctx context.Context) bool {
	var config struct {
		RecycleBin string `json:"recycleBin"`
	}
	err := l.client.do(ctx, http.MethodGet, "/api/v3/config/mediamanagement", nil, nil, &config)
	return err == nil && config.RecycleBin != ""
}

// remove is a DELETE with the longer timeout: moving big files to a recycle bin
// on another disk takes time.
func (c *client) remove(ctx context.Context, path string, query url.Values, body any) error {
	return c.send(ctx, c.slow, http.MethodDelete, path, query, body, nil)
}
