package api

import (
	"context"
	"errors"
	"strings"
	"time"

	"familyapp/internal/store"
	"familyapp/internal/tmdb"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// The next episode of each show comes from TMDB (Sonarr ignores the shows it
// does not monitor). It is saved on the watchlist title and refreshed in the
// background: once a day, or every 30 days for an ended show.

const (
	showRefreshAge  = 24 * time.Hour
	endedRefreshAge = 30 * 24 * time.Hour
	// maxShowFailures stops a run when TMDB keeps failing.
	maxShowFailures = 3
)

// showCheckInterval is how often the background work looks for shows to
// refresh, also those added by a sync.
var showCheckInterval = 5 * time.Minute

// showAutoRefresh turns the background refresh on. Tests turn it off and call
// refreshShows themselves.
var showAutoRefresh = true

// showDue reports whether a show must be read from TMDB again.
func showDue(media store.Media, now time.Time) bool {
	tv := media.TV
	if tv == nil || tv.TMDBID != media.ExternalIDs.TMDB {
		return true
	}
	age := showRefreshAge
	if tv.Status == tmdb.ShowEnded {
		age = endedRefreshAge
	}
	return now.Sub(tv.CheckedAt) >= age
}

// refreshShows runs in the matching goroutine (details.go).
func (s *Server) refreshShows() {
	if showAutoRefresh {
		s.refreshDueShows()
	}
}

// refreshDueShows reads the due shows from TMDB, one call at a time. A
// failure keeps the old value.
func (s *Server) refreshDueShows() {
	client := s.tmdbClient()
	if client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	shows, err := s.store.ShowsWithTMDB(ctx)
	cancel()
	if err != nil {
		s.log.Warn("next episodes: load shows", "error", err)
		return
	}
	now := s.now()
	// Households share the answer of one title.
	read := map[int]store.MediaTV{}
	failures := 0
	for _, media := range shows {
		if !showDue(media, now) {
			continue
		}
		select {
		case <-s.matchStop:
			return
		default:
		}
		id := media.ExternalIDs.TMDB
		tv, known := read[id]
		if !known {
			tv, err = s.readShow(client, id)
			switch {
			case err == nil:
				failures = 0
			case errors.Is(err, tmdb.ErrUpstream) && strings.Contains(err.Error(), "answered 404"):
				// Unknown at TMDB: ask again later, keep what we had.
				tv = store.MediaTV{TMDBID: id, Status: tmdb.ShowUnknown, CheckedAt: now}
				if media.TV != nil && media.TV.TMDBID == id {
					tv.Status, tv.Next = media.TV.Status, media.TV.Next
				}
			default:
				s.log.Warn("next episodes: TMDB", "title", media.Title, "error", err)
				if failures++; failures >= maxShowFailures {
					return
				}
				time.Sleep(matchDelay)
				continue
			}
			read[id] = tv
			time.Sleep(matchDelay)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err = s.store.SetMediaTV(ctx, media.ID, tv)
		cancel()
		if err != nil {
			s.log.Warn("next episodes: save", "error", err)
			return
		}
	}
}

// readShow reads the status and next episode of a show, with its name in
// English and French.
func (s *Server) readShow(client *tmdb.Client, id int) (store.MediaTV, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	schedule, err := client.Schedule(ctx, id, "en-US")
	if err != nil {
		return store.MediaTV{}, err
	}
	tv := store.MediaTV{TMDBID: id, Status: schedule.Status, CheckedAt: s.now()}
	next := schedule.Next
	if next == nil || next.AirDate == "" {
		return tv, nil
	}
	tv.Next = &store.NextEpisode{Date: next.AirDate, Season: next.Season, Episode: next.Episode, Name: next.Name}
	time.Sleep(matchDelay)
	// The French name is a bonus: without it the English one is shown.
	if french, err := client.Schedule(ctx, id, "fr-FR"); err == nil && french.Next != nil {
		tv.Next.NameFR = french.Next.Name
	}
	return tv, nil
}

// fillShowFields fills "nextEpisode" and "showStatus" of the shows. "Today" is
// the day of the household's time zone.
func (s *Server) fillShowFields(ctx context.Context, householdID bson.ObjectID, language string, titles []store.Media) error {
	today := ""
	for i := range titles {
		media := &titles[i]
		tv := media.TV
		if media.Kind != store.MediaKindShow || tv == nil || tv.TMDBID != media.ExternalIDs.TMDB {
			continue
		}
		media.ShowStatus = tv.Status
		if tv.Next == nil {
			continue
		}
		if today == "" {
			day, err := s.householdToday(ctx, householdID)
			if err != nil {
				return err
			}
			today = day.Format(dayLayout)
		}
		// Days written YYYY-MM-DD compare as text.
		if tv.Next.Date < today {
			continue
		}
		next := *tv.Next
		if language == "fr-FR" && next.NameFR != "" {
			next.Name = next.NameFR
		}
		media.NextEpisode = &next
	}
	return nil
}
