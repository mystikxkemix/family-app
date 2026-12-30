package jellyfin

// What a user is watching, and the episodes of a show. Checked against
// Jellyfin 12.4:
//   - Resume also lists seasons and shows unless MediaTypes=Video;
//   - NextUp includes the half-watched episode (enableResumable defaults to
//     true) and leaves out shows never started, unless seriesId is given;
//   - /Shows/{id}/Episodes without userId has no UserData.

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Playable is a movie or an episode, with what one user did with it.
type Playable struct {
	ID string
	// Kind is KindMovie or KindEpisode.
	Kind string
	Name string
	// SeriesID, Season and Episode are for episodes. EpisodeEnd is the last
	// number of a file holding several episodes, else the same as Episode.
	SeriesID   string
	Season     int
	Episode    int
	EpisodeEnd int
	// Progress is where the user stopped, from 0 to 1 (0: not started).
	Progress     float64
	Played       bool
	LastPlayedAt *time.Time
	// Virtual is an episode Jellyfin knows about but has no file for.
	Virtual bool
}

// KindEpisode is the kind of a Playable episode.
const KindEpisode = "episode"

type rawPlayable struct {
	ID                string `json:"Id"`
	Name              string `json:"Name"`
	Type              string `json:"Type"`
	SeriesID          string `json:"SeriesId"`
	IndexNumber       *int   `json:"IndexNumber"`
	IndexNumberEnd    int    `json:"IndexNumberEnd"`
	ParentIndexNumber *int   `json:"ParentIndexNumber"`
	LocationType      string `json:"LocationType"`
	UserData          struct {
		Played           bool       `json:"Played"`
		PlayedPercentage float64    `json:"PlayedPercentage"`
		PlaybackPosition int64      `json:"PlaybackPositionTicks"`
		LastPlayedDate   *time.Time `json:"LastPlayedDate"`
	} `json:"UserData"`
}

// playables reads a list of items and keeps the movies and numbered episodes.
func (c *Client) playables(ctx context.Context, path string, query url.Values) ([]Playable, error) {
	var page struct {
		Items []rawPlayable `json:"Items"`
	}
	if err := c.get(ctx, path, query, &page); err != nil {
		return nil, err
	}
	result := make([]Playable, 0, len(page.Items))
	for _, raw := range page.Items {
		item := Playable{
			ID:           raw.ID,
			Name:         strings.TrimSpace(raw.Name),
			Played:       raw.UserData.Played,
			LastPlayedAt: utc(raw.UserData.LastPlayedDate),
			Virtual:      raw.LocationType == "Virtual",
		}
		if raw.UserData.PlaybackPosition > 0 {
			item.Progress = min(max(raw.UserData.PlayedPercentage/100, 0), 1)
		}
		switch raw.Type {
		case "Movie":
			item.Kind = KindMovie
		case "Episode":
			if raw.IndexNumber == nil || raw.ParentIndexNumber == nil {
				continue
			}
			item.Kind, item.SeriesID = KindEpisode, raw.SeriesID
			item.Season, item.Episode = *raw.ParentIndexNumber, *raw.IndexNumber
			item.EpisodeEnd = max(raw.IndexNumberEnd, item.Episode)
		default:
			continue
		}
		result = append(result, item)
	}
	return result, nil
}

// Resume lists the movies and episodes a user stopped in the middle of.
func (c *Client) Resume(ctx context.Context, userID string, limit int) ([]Playable, error) {
	query := url.Values{"userId": {userID}, "MediaTypes": {"Video"}, "Limit": {strconv.Itoa(limit)}}
	items, err := c.playables(ctx, "/UserItems/Resume", query)
	if err != nil && strings.HasSuffix(err.Error(), "answered 404") {
		// Jellyfin before 10.9.
		query.Del("userId")
		items, err = c.playables(ctx, "/Users/"+url.PathEscape(userID)+"/Items/Resume", query)
	}
	return items, err
}

// NextUp lists the next episode of the shows a user is watching. With a
// seriesID it answers for that show only (the first episode when the user
// never started it).
func (c *Client) NextUp(ctx context.Context, userID, seriesID string, limit int) ([]Playable, error) {
	query := url.Values{"userId": {userID}, "Limit": {strconv.Itoa(limit)}}
	if seriesID != "" {
		query.Set("seriesId", seriesID)
	}
	return c.playables(ctx, "/Shows/NextUp", query)
}

// PlayedEpisodes lists the episodes a user watched last, newest first. It
// dates the shows of NextUp, whose episodes were never played.
func (c *Client) PlayedEpisodes(ctx context.Context, userID string, limit int) ([]Playable, error) {
	return c.playables(ctx, "/Items", url.Values{
		"userId": {userID}, "Recursive": {"true"}, "IncludeItemTypes": {"Episode"}, "Filters": {"IsPlayed"},
		"SortBy": {"DatePlayed"}, "SortOrder": {"Descending"}, "Limit": {strconv.Itoa(limit)},
		"enableImages": {"false"}, "EnableUserData": {"true"},
	})
}

// Episodes lists every episode of a show. Without a userID there is no played
// state.
func (c *Client) Episodes(ctx context.Context, seriesID, userID string) ([]Playable, error) {
	query := url.Values{"enableImages": {"false"}}
	if userID != "" {
		query.Set("userId", userID)
	}
	return c.playables(ctx, "/Shows/"+url.PathEscape(seriesID)+"/Episodes", query)
}
