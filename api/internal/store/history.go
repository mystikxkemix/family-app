package store

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// --- Jellyfin accounts of the members --------------------------------------------

// JellyfinMembers returns the users linked to a Jellyfin account, of every
// household.
func (s *Store) JellyfinMembers(ctx context.Context) ([]User, error) {
	return findAll[User](ctx, s.users, bson.M{"jellyfinUserId": bson.M{"$exists": true, "$ne": ""}},
		options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}}))
}

// SetUserJellyfin links a member of a household to a Jellyfin account (""
// removes the link). A new account starts a new history: the old viewings of
// the member are deleted and the next sync reads everything again.
func (s *Store) SetUserJellyfin(ctx context.Context, householdID, userID bson.ObjectID, jellyfinUserID string) error {
	user, err := findOne[User](ctx, s.users, bson.M{"_id": userID, "householdId": householdID})
	if err != nil {
		return err
	}
	if user.JellyfinUserID == jellyfinUserID {
		return nil
	}
	update := bson.M{"$unset": bson.M{"jellyfinHistoryAt": ""}}
	if jellyfinUserID == "" {
		update["$unset"] = bson.M{"jellyfinHistoryAt": "", "jellyfinUserId": ""}
	} else {
		update["$set"] = bson.M{"jellyfinUserId": jellyfinUserID}
	}
	if _, err := s.users.UpdateOne(ctx, bson.M{"_id": userID}, update); err != nil {
		return err
	}
	_, err = s.viewings.DeleteMany(ctx, bson.M{"householdId": householdID, "userId": userID})
	return err
}

// SetJellyfinHistoryAt saves when a member's history was read.
func (s *Store) SetJellyfinHistoryAt(ctx context.Context, userID bson.ObjectID, at time.Time) error {
	_, err := s.users.UpdateOne(ctx, bson.M{"_id": userID}, bson.M{"$set": bson.M{"jellyfinHistoryAt": at}})
	return err
}

// --- Viewings ------------------------------------------------------------------------

// SaveViewings inserts or updates the viewings of one member (keyed by
// Jellyfin item). The poster and its check date are kept.
func (s *Store) SaveViewings(ctx context.Context, viewings []Viewing) error {
	if len(viewings) == 0 {
		return nil
	}
	models := make([]mongo.WriteModel, 0, len(viewings))
	for _, viewing := range viewings {
		filter := bson.M{"householdId": viewing.HouseholdID, "userId": viewing.UserID, "jellyfinItemId": viewing.JellyfinItemID}
		set := bson.M{
			"kind":         viewing.Kind,
			"externalIds":  viewing.ExternalIDs,
			"title":        viewing.Title,
			"year":         viewing.Year,
			"genres":       viewing.Genres,
			"played":       viewing.Played,
			"playCount":    viewing.PlayCount,
			"episodesSeen": viewing.EpisodesSeen,
			"syncedAt":     viewing.SyncedAt,
		}
		unset := bson.M{}
		if viewing.LastPlayedAt != nil {
			set["lastPlayedAt"] = *viewing.LastPlayedAt
		} else {
			unset["lastPlayedAt"] = ""
		}
		if viewing.FirstPlayedAt != nil {
			set["firstPlayedAt"] = *viewing.FirstPlayedAt
		} else {
			unset["firstPlayedAt"] = ""
		}
		update := bson.M{"$set": set, "$setOnInsert": bson.M{"_id": bson.NewObjectID()}}
		if len(unset) > 0 {
			update["$unset"] = unset
		}
		models = append(models, mongo.NewUpdateOneModel().SetFilter(filter).SetUpdate(update).SetUpsert(true))
	}
	_, err := s.viewings.BulkWrite(ctx, models, options.BulkWrite().SetOrdered(false))
	return err
}

// DeleteViewings removes viewings of a member: the given Jellyfin items, or
// (keep mode) every item except the given ones.
func (s *Store) DeleteViewings(ctx context.Context, householdID, userID bson.ObjectID, itemIDs []string, keep bool) (int64, error) {
	operator := "$in"
	if keep {
		operator = "$nin"
	} else if len(itemIDs) == 0 {
		return 0, nil
	}
	result, err := s.viewings.DeleteMany(ctx, bson.M{"householdId": householdID, "userId": userID, "jellyfinItemId": bson.M{operator: itemIDs}})
	if err != nil {
		return 0, err
	}
	return result.DeletedCount, nil
}

// DeleteViewingsOfOthers removes the viewings of people who are no longer
// linked to Jellyfin (or left the household). linked are the users still linked.
func (s *Store) DeleteViewingsOfOthers(ctx context.Context, householdID bson.ObjectID, linked []bson.ObjectID) error {
	_, err := s.viewings.DeleteMany(ctx, bson.M{"householdId": householdID, "userId": bson.M{"$nin": linked}})
	return err
}

// Viewings returns the viewings of a household, last played first.
func (s *Store) Viewings(ctx context.Context, householdID bson.ObjectID) ([]Viewing, error) {
	return findAll[Viewing](ctx, s.viewings, bson.M{"householdId": householdID},
		options.Find().SetSort(bson.D{{Key: "lastPlayedAt", Value: -1}, {Key: "_id", Value: 1}}))
}

// ViewingsWithoutPoster returns viewings with a TMDB id that never had their
// poster looked for, of every household.
func (s *Store) ViewingsWithoutPoster(ctx context.Context, limit int64) ([]Viewing, error) {
	filter := bson.M{"externalIds.tmdb": bson.M{"$gt": 0}, "posterCheckedAt": bson.M{"$exists": false}}
	return findAll[Viewing](ctx, s.viewings, filter, options.Find().SetLimit(limit))
}

// SetViewingPoster saves the poster of every viewing of a title (all
// households: posters are public data).
func (s *Store) SetViewingPoster(ctx context.Context, kind string, tmdbID int, poster string) error {
	set := bson.M{"posterCheckedAt": Now()}
	if poster != "" {
		set["posterUrl"] = poster
	}
	_, err := s.viewings.UpdateMany(ctx, bson.M{"kind": kind, "externalIds.tmdb": tmdbID}, bson.M{"$set": set})
	return err
}

// --- Library -------------------------------------------------------------------------

// ReplaceLibrary saves the household's Jellyfin library: new items are added
// (AddedAt = now), known ones updated, missing ones deleted.
func (s *Store) ReplaceLibrary(ctx context.Context, householdID bson.ObjectID, items []LibraryItem) error {
	now := Now()
	ids := make([]string, 0, len(items))
	models := make([]mongo.WriteModel, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.JellyfinItemID)
		models = append(models, mongo.NewUpdateOneModel().
			SetFilter(bson.M{"householdId": householdID, "jellyfinItemId": item.JellyfinItemID}).
			SetUpdate(bson.M{
				"$set": bson.M{
					"kind": item.Kind, "externalIds": item.ExternalIDs, "title": item.Title,
					"year": item.Year, "genres": item.Genres, "syncedAt": now,
				},
				"$setOnInsert": bson.M{"_id": bson.NewObjectID(), "addedAt": now},
			}).
			SetUpsert(true))
	}
	if len(models) > 0 {
		if _, err := s.library.BulkWrite(ctx, models, options.BulkWrite().SetOrdered(false)); err != nil {
			return err
		}
	}
	_, err := s.library.DeleteMany(ctx, bson.M{"householdId": householdID, "jellyfinItemId": bson.M{"$nin": ids}})
	return err
}

// Library returns the household's Jellyfin library, newest first.
func (s *Store) Library(ctx context.Context, householdID bson.ObjectID) ([]LibraryItem, error) {
	return findAll[LibraryItem](ctx, s.library, bson.M{"householdId": householdID},
		options.Find().SetSort(bson.D{{Key: "addedAt", Value: -1}, {Key: "_id", Value: 1}}))
}

// DeleteLibraryItems drops Jellyfin items from the library of every household.
func (s *Store) DeleteLibraryItems(ctx context.Context, itemIDs []string) error {
	_, err := s.library.DeleteMany(ctx, bson.M{"jellyfinItemId": bson.M{"$in": itemIDs}})
	return err
}

// --- Identification ------------------------------------------------------------------

// RelabelJellyfinItem gives the new title, year and ids of a Jellyfin item to
// its viewings and library entries (all households: the item is the same).
// Who watched it and when does not change.
func (s *Store) RelabelJellyfinItem(ctx context.Context, itemID, title string, year int, ids ExternalIDs) error {
	filter := bson.M{"jellyfinItemId": itemID}
	set := bson.M{"title": title, "year": year, "externalIds": ids}
	// The poster was the one of the old title.
	update := bson.M{"$set": set, "$unset": bson.M{"posterUrl": "", "posterCheckedAt": ""}}
	if _, err := s.viewings.UpdateMany(ctx, filter, update); err != nil {
		return err
	}
	_, err := s.library.UpdateMany(ctx, filter, bson.M{"$set": set})
	return err
}

// --- Suggestions ---------------------------------------------------------------------

// DismissSuggestion hides a suggestion for good (no error if already hidden).
func (s *Store) DismissSuggestion(ctx context.Context, householdID, userID bson.ObjectID, kind string, tmdbID int) error {
	_, err := s.dismissedSuggestions.UpdateOne(ctx,
		bson.M{"householdId": householdID, "kind": kind, "tmdbId": tmdbID},
		bson.M{"$setOnInsert": bson.M{"_id": bson.NewObjectID(), "dismissedBy": userID, "dismissedAt": Now()}},
		options.UpdateOne().SetUpsert(true))
	return err
}

// DismissedSuggestions returns the hidden suggestions of a household.
func (s *Store) DismissedSuggestions(ctx context.Context, householdID bson.ObjectID) ([]DismissedSuggestion, error) {
	return findAll[DismissedSuggestion](ctx, s.dismissedSuggestions, bson.M{"householdId": householdID})
}
