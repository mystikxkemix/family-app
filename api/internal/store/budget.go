package store

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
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

// DeleteBudgetMonth deletes a month and its spending entries.
func (s *Store) DeleteBudgetMonth(ctx context.Context, householdID bson.ObjectID, month string) error {
	filter := bson.M{"householdId": householdID, "month": month}
	if err := deleteOne(ctx, s.budgetMonths, filter); err != nil {
		return err
	}
	_, err := s.budgetExpenses.DeleteMany(ctx, filter)
	return err
}

// --- Spending entries (issue #20) -------------------------------------------------------

// BudgetExpenses returns the spending entries of a month, newest date first
// (then newest entry first).
func (s *Store) BudgetExpenses(ctx context.Context, householdID bson.ObjectID, month string) ([]BudgetExpense, error) {
	return findAll[BudgetExpense](ctx, s.budgetExpenses, bson.M{"householdId": householdID, "month": month},
		options.Find().SetSort(bson.D{{Key: "date", Value: -1}, {Key: "createdAt", Value: -1}}))
}

// BudgetSpending is what was spent in a month: the sum by line id ("" for
// "Other") and the number of entries.
type BudgetSpending struct {
	ByLine map[string]int64
	Count  int64
}

// BudgetSpending adds up the spending entries of a month by line.
func (s *Store) BudgetSpending(ctx context.Context, householdID bson.ObjectID, month string) (BudgetSpending, error) {
	cursor, err := s.budgetExpenses.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"householdId": householdID, "month": month}}},
		{{Key: "$group", Value: bson.M{
			"_id":   "$lineId",
			"total": bson.M{"$sum": "$amount"},
			"count": bson.M{"$sum": 1},
		}}},
	})
	if err != nil {
		return BudgetSpending{}, err
	}
	var sums []struct {
		LineID string `bson:"_id"`
		Total  int64  `bson:"total"`
		Count  int64  `bson:"count"`
	}
	if err := cursor.All(ctx, &sums); err != nil {
		return BudgetSpending{}, err
	}
	spending := BudgetSpending{ByLine: make(map[string]int64, len(sums))}
	for _, sum := range sums {
		spending.ByLine[sum.LineID] = sum.Total
		spending.Count += sum.Count
	}
	return spending, nil
}

// BudgetSpentByMonth returns the total spent in each month of a household.
func (s *Store) BudgetSpentByMonth(ctx context.Context, householdID bson.ObjectID) (map[string]int64, error) {
	cursor, err := s.budgetExpenses.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"householdId": householdID}}},
		{{Key: "$group", Value: bson.M{"_id": "$month", "total": bson.M{"$sum": "$amount"}}}},
	})
	if err != nil {
		return nil, err
	}
	var sums []struct {
		Month string `bson:"_id"`
		Total int64  `bson:"total"`
	}
	if err := cursor.All(ctx, &sums); err != nil {
		return nil, err
	}
	spent := make(map[string]int64, len(sums))
	for _, sum := range sums {
		spent[sum.Month] = sum.Total
	}
	return spent, nil
}

// CountBudgetExpenses returns the number of spending entries of a month.
func (s *Store) CountBudgetExpenses(ctx context.Context, householdID bson.ObjectID, month string) (int64, error) {
	return s.budgetExpenses.CountDocuments(ctx, bson.M{"householdId": householdID, "month": month})
}

// CreateBudgetExpense inserts a spending entry and fills its ID and dates.
func (s *Store) CreateBudgetExpense(ctx context.Context, expense *BudgetExpense) error {
	now := Now()
	expense.ID = bson.NewObjectID()
	expense.CreatedAt = now
	expense.UpdatedAt = now
	return insertOne(ctx, s.budgetExpenses, expense)
}

// UpdateBudgetExpense changes a spending entry of a month (last save wins).
func (s *Store) UpdateBudgetExpense(ctx context.Context, householdID bson.ObjectID, month string, id bson.ObjectID, set bson.M) (*BudgetExpense, error) {
	filter := scoped(householdID, id)
	filter["month"] = month
	return updateOne[BudgetExpense](ctx, s.budgetExpenses, filter, withUpdatedAt(bson.M{"$set": set}))
}

// DeleteBudgetExpense deletes a spending entry of a month.
func (s *Store) DeleteBudgetExpense(ctx context.Context, householdID bson.ObjectID, month string, id bson.ObjectID) error {
	filter := scoped(householdID, id)
	filter["month"] = month
	return deleteOne(ctx, s.budgetExpenses, filter)
}
