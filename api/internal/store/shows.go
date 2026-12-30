package store

// The next episode of the watchlist shows (read from TMDB in the background).

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// NextEpisode is the next episode of a show to air. Date is a calendar day
// (YYYY-MM-DD): no time zone.
type NextEpisode struct {
	Date    string `bson:"date" json:"date"`
	Season  int    `bson:"season" json:"season"`
	Episode int    `bson:"episode" json:"episode"`
	Name    string `bson:"name,omitempty" json:"name,omitempty"`
	// NameFR is the French name; the answer puts it in Name for French.
	NameFR string `bson:"nameFr,omitempty" json:"-"`
}

// MediaTV is what TMDB said about a show at CheckedAt.
type MediaTV struct {
	// TMDBID is the title it was read for: a changed match makes it stale.
	TMDBID    int          `bson:"tmdbId"`
	Status    string       `bson:"status"`
	Next      *NextEpisode `bson:"next,omitempty"`
	CheckedAt time.Time    `bson:"checkedAt"`
}

// ShowsWithTMDB returns the shows of every household that are linked to TMDB.
func (s *Store) ShowsWithTMDB(ctx context.Context) ([]Media, error) {
	return findAll[Media](ctx, s.media, bson.M{"kind": MediaKindShow, "externalIds.tmdb": bson.M{"$gt": 0}})
}

// SetMediaTV stores what TMDB says about a show.
func (s *Store) SetMediaTV(ctx context.Context, id bson.ObjectID, tv MediaTV) error {
	_, err := s.media.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"tv": tv}})
	return err
}
