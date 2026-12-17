package store

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// visibleGifts is the filter of the household gifts a member may see: never
// the ones for that member. Every gift query goes through it, so no endpoint
// can send a gift to the person it is for.
func visibleGifts(householdID, viewerID bson.ObjectID) bson.M {
	return bson.M{"householdId": householdID, "forUserId": bson.M{"$ne": viewerID}}
}

// visibleGift is visibleGifts for one gift. A hidden gift is "not found".
func visibleGift(householdID, viewerID, id bson.ObjectID) bson.M {
	filter := visibleGifts(householdID, viewerID)
	filter["_id"] = id
	return filter
}

// Gifts returns the gifts the viewer may see, newest first. An empty status
// returns all.
func (s *Store) Gifts(ctx context.Context, householdID, viewerID bson.ObjectID, status string) ([]Gift, error) {
	filter := visibleGifts(householdID, viewerID)
	if status != "" {
		filter["status"] = status
	}
	return findAll[Gift](ctx, s.gifts, filter, options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}}))
}

// GiftByID returns one gift the viewer may see.
func (s *Store) GiftByID(ctx context.Context, householdID, viewerID, id bson.ObjectID) (*Gift, error) {
	return findOne[Gift](ctx, s.gifts, visibleGift(householdID, viewerID, id))
}

// CreateGift inserts a gift and fills its ID and dates.
func (s *Store) CreateGift(ctx context.Context, gift *Gift) error {
	now := Now()
	gift.ID = bson.NewObjectID()
	gift.CreatedAt = now
	gift.UpdatedAt = now
	return insertOne(ctx, s.gifts, gift)
}

// UpdateGift applies an update to a gift the viewer may see and returns it.
func (s *Store) UpdateGift(ctx context.Context, householdID, viewerID, id bson.ObjectID, update bson.M) (*Gift, error) {
	return updateOne[Gift](ctx, s.gifts, visibleGift(householdID, viewerID, id), withUpdatedAt(update))
}

// DeleteGift deletes a gift the viewer may see.
func (s *Store) DeleteGift(ctx context.Context, householdID, viewerID, id bson.ObjectID) error {
	return deleteOne(ctx, s.gifts, visibleGift(householdID, viewerID, id))
}
