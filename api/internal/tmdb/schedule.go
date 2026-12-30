package tmdb

// Seasons and episodes of a show: what is out and what comes next.

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// Show statuses, as the apps see them.
const (
	ShowReturning = "returning"
	ShowEnded     = "ended"
	ShowUnknown   = "unknown"
)

// Episode is one episode as TMDB knows it. AirDate is a calendar day
// (YYYY-MM-DD), "" when not announced.
type Episode struct {
	Season  int    `json:"season_number"`
	Episode int    `json:"episode_number"`
	Name    string `json:"name"`
	AirDate string `json:"air_date"`
}

// Season is one season of a show.
type Season struct {
	Number   int `json:"season_number"`
	Episodes int `json:"episode_count"`
}

// Schedule is where a show stands.
type Schedule struct {
	// Status is ShowReturning, ShowEnded or ShowUnknown.
	Status  string
	Next    *Episode
	Last    *Episode
	Seasons []Season
}

func showPath(id int) string {
	return "/tv/" + strconv.Itoa(id)
}

// Schedule reads the seasons, last and next episode of a show.
func (c *Client) Schedule(ctx context.Context, id int, language string) (*Schedule, error) {
	var raw struct {
		Status  string   `json:"status"`
		Next    *Episode `json:"next_episode_to_air"`
		Last    *Episode `json:"last_episode_to_air"`
		Seasons []Season `json:"seasons"`
	}
	if err := c.get(ctx, showPath(id), url.Values{"language": {language}}, &raw); err != nil {
		return nil, err
	}
	schedule := &Schedule{Status: ShowUnknown, Next: raw.Next, Last: raw.Last, Seasons: raw.Seasons}
	switch strings.ToLower(raw.Status) {
	case "returning series", "in production", "planned":
		schedule.Status = ShowReturning
	case "ended", "canceled", "cancelled":
		schedule.Status = ShowEnded
	}
	return schedule, nil
}

// SeasonEpisodes reads the episodes of one season.
func (c *Client) SeasonEpisodes(ctx context.Context, id, season int, language string) ([]Episode, error) {
	var raw struct {
		Episodes []Episode `json:"episodes"`
	}
	if err := c.get(ctx, showPath(id)+"/season/"+strconv.Itoa(season), url.Values{"language": {language}}, &raw); err != nil {
		return nil, err
	}
	return raw.Episodes, nil
}
