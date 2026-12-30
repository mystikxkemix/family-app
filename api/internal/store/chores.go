package store

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Chores returns the chores of a household, the most urgent first.
func (s *Store) Chores(ctx context.Context, householdID bson.ObjectID) ([]Chore, error) {
	return findAll[Chore](ctx, s.chores, bson.M{"householdId": householdID},
		options.Find().SetSort(bson.D{{Key: "dueDate", Value: 1}, {Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}))
}

// CountChores returns how many chores a household has.
func (s *Store) CountChores(ctx context.Context, householdID bson.ObjectID) (int64, error) {
	return s.chores.CountDocuments(ctx, bson.M{"householdId": householdID})
}

// CreateChore inserts a chore and fills its ID, version and dates.
func (s *Store) CreateChore(ctx context.Context, chore *Chore) error {
	chore.ID = bson.NewObjectID()
	chore.Version = 1
	chore.CreatedAt = Now()
	chore.UpdatedAt = chore.CreatedAt
	return insertOne(ctx, s.chores, chore)
}

// DeleteChore deletes one chore.
func (s *Store) DeleteChore(ctx context.Context, householdID, id bson.ObjectID) error {
	return deleteOne(ctx, s.chores, scoped(householdID, id))
}

// ChangeChore reads a chore, applies change and saves the result only if the
// chore was not written in between (same version). Else it starts again from
// the new state, so change always decides on what is really stored: two
// "done" at the same time can never both pass. An error of change is returned
// as is, and nothing is written.
func (s *Store) ChangeChore(ctx context.Context, householdID, id bson.ObjectID, change func(*Chore) error) (*Chore, error) {
	// Each retry means another write won; this is far more than a household can do.
	for range 10 {
		chore, err := findOne[Chore](ctx, s.chores, scoped(householdID, id))
		if err != nil {
			return nil, err
		}
		version := chore.Version
		if err := change(chore); err != nil {
			return nil, err
		}
		chore.Version = version + 1
		chore.UpdatedAt = Now()
		filter := scoped(householdID, id)
		filter["version"] = version
		result, err := s.chores.ReplaceOne(ctx, filter, chore)
		if err != nil {
			return nil, err
		}
		if result.MatchedCount == 1 {
			return chore, nil
		}
	}
	return nil, errors.New("chore changed too often")
}

// removeFromRotations takes a deleted user out of every chore.
func (s *Store) removeFromRotations(ctx context.Context, userID bson.ObjectID) error {
	chores, err := findAll[Chore](ctx, s.chores, bson.M{"rotation": userID})
	if err != nil {
		return err
	}
	for _, chore := range chores {
		_, err := s.ChangeChore(ctx, chore.HouseholdID, chore.ID, func(chore *Chore) error {
			rotation := []bson.ObjectID{}
			for _, id := range chore.Rotation {
				if id != userID {
					rotation = append(rotation, id)
				}
			}
			chore.SetRotation(rotation)
			return nil
		})
		// Deleted meanwhile: nothing left to clean.
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}
