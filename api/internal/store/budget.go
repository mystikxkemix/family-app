package store

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// BudgetMonths returns the budget months of a household, newest first.
func (s *Store) BudgetMonths(ctx context.Context, householdID bson.ObjectID) ([]BudgetMonth, error) {
	return findAll[BudgetMonth](ctx, s.budgetMonths, bson.M{"householdId": householdID}, options.Find().SetSort(bson.D{{Key: "month", Value: -1}}))
}

// BudgetMonth returns one month ("YYYY-MM"). ErrNotFound when it does not exist.
func (s *Store) BudgetMonth(ctx context.Context, householdID bson.ObjectID, month string) (*BudgetMonth, error) {
	return findOne[BudgetMonth](ctx, s.budgetMonths, bson.M{"householdId": householdID, "month": month})
}

// CreateBudgetMonth inserts a month and fills its ID and dates. ErrConflict
// when the household already has this month.
func (s *Store) CreateBudgetMonth(ctx context.Context, month *BudgetMonth) error {
	now := Now()
	month.ID = bson.NewObjectID()
	month.CreatedAt = now
	month.UpdatedAt = now
	return insertOne(ctx, s.budgetMonths, month)
}

// ReplaceBudgetMonth saves the editable part of a month, only when it was not
// changed since lastUpdate (the updatedAt the client read). ErrConflict when
// someone else saved it in between, ErrNotFound when it does not exist.
func (s *Store) ReplaceBudgetMonth(ctx context.Context, householdID bson.ObjectID, month string, lastUpdate time.Time, change BudgetMonth) (*BudgetMonth, error) {
	set := bson.M{
		"members":   change.Members,
		"lines":     change.Lines,
		"note":      change.Note,
		"updatedBy": change.UpdatedBy,
		"updatedAt": Now(),
	}
	filter := bson.M{"householdId": householdID, "month": month, "updatedAt": lastUpdate}
	updated, err := updateOne[BudgetMonth](ctx, s.budgetMonths, filter, bson.M{"$set": set})
	if errors.Is(err, ErrNotFound) {
		if _, findErr := s.BudgetMonth(ctx, householdID, month); findErr == nil {
			return nil, ErrConflict
		}
	}
	return updated, err
}

// DeleteBudgetMonth deletes a month.
func (s *Store) DeleteBudgetMonth(ctx context.Context, householdID bson.ObjectID, month string) error {
	return deleteOne(ctx, s.budgetMonths, bson.M{"householdId": householdID, "month": month})
}
