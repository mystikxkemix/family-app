package store

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// --- Recipes ------------------------------------------------------------------

// Recipes returns the household recipe book, sorted by name.
func (s *Store) Recipes(ctx context.Context, householdID bson.ObjectID) ([]Recipe, error) {
	opts := options.Find().
		SetSort(bson.D{{Key: "name", Value: 1}}).
		// Case and accents ignored when sorting ("é" next to "e").
		SetCollation(&options.Collation{Locale: "fr", Strength: 1})
	return findAll[Recipe](ctx, s.recipes, bson.M{"householdId": householdID}, opts)
}

// RecipeByID returns one recipe of a household.
func (s *Store) RecipeByID(ctx context.Context, householdID, id bson.ObjectID) (*Recipe, error) {
	return findOne[Recipe](ctx, s.recipes, scoped(householdID, id))
}

// CreateRecipe inserts a recipe and fills its ID and dates.
func (s *Store) CreateRecipe(ctx context.Context, recipe *Recipe) error {
	now := Now()
	recipe.ID = bson.NewObjectID()
	recipe.CreatedAt = now
	recipe.UpdatedAt = now
	if recipe.Ingredients == nil {
		recipe.Ingredients = []string{}
	}
	return insertOne(ctx, s.recipes, recipe)
}

// UpdateRecipe sets fields on a recipe and returns it. A new name is copied to
// the meals planned with the recipe, so their title stays right.
func (s *Store) UpdateRecipe(ctx context.Context, householdID, id bson.ObjectID, set bson.M) (*Recipe, error) {
	set["updatedAt"] = Now()
	recipe, err := updateOne[Recipe](ctx, s.recipes, scoped(householdID, id), bson.M{"$set": set})
	if err != nil {
		return nil, err
	}
	if _, renamed := set["name"]; renamed {
		_, err = s.meals.UpdateMany(ctx, bson.M{"householdId": householdID, "recipeId": id},
			bson.M{"$set": bson.M{"title": recipe.Name}})
	}
	return recipe, err
}

// DeleteRecipe deletes a recipe. Its meals stay, as free text meals with the
// recipe name as title.
func (s *Store) DeleteRecipe(ctx context.Context, householdID, id bson.ObjectID) error {
	recipe, err := s.RecipeByID(ctx, householdID, id)
	if err != nil {
		return err
	}
	if err := deleteOne(ctx, s.recipes, scoped(householdID, id)); err != nil {
		return err
	}
	_, err = s.meals.UpdateMany(ctx, bson.M{"householdId": householdID, "recipeId": id},
		bson.M{"$set": bson.M{"title": recipe.Name}, "$unset": bson.M{"recipeId": ""}})
	return err
}

// --- Meals --------------------------------------------------------------------

// Meals returns the meals planned from one day to another (both included),
// by date then slot. Meals of a recipe get the current recipe name.
func (s *Store) Meals(ctx context.Context, householdID bson.ObjectID, from, to string) ([]Meal, error) {
	filter := bson.M{"householdId": householdID, "date": bson.M{"$gte": from, "$lte": to}}
	meals, err := findAll[Meal](ctx, s.meals, filter,
		options.Find().SetSort(bson.D{{Key: "date", Value: 1}, {Key: "slot", Value: -1}}))
	if err != nil {
		return nil, err
	}
	return meals, s.fillRecipeNames(ctx, householdID, meals)
}

// SetMeal creates or replaces the meal of one slot (last write wins) and
// returns it.
func (s *Store) SetMeal(ctx context.Context, meal *Meal) (*Meal, error) {
	meal.UpdatedAt = Now()
	filter := bson.M{"householdId": meal.HouseholdID, "date": meal.Date, "slot": meal.Slot}
	set := bson.M{
		"title":     meal.Title,
		"note":      meal.Note,
		"updatedBy": meal.UpdatedBy,
		"updatedAt": meal.UpdatedAt,
	}
	unset := bson.M{}
	if meal.RecipeID != nil {
		set["recipeId"] = *meal.RecipeID
	} else {
		unset["recipeId"] = ""
	}
	if meal.CookID != nil {
		set["cookId"] = *meal.CookID
	} else {
		unset["cookId"] = ""
	}
	update := bson.M{"$set": set, "$setOnInsert": bson.M{"_id": bson.NewObjectID()}}
	if len(unset) > 0 {
		update["$unset"] = unset
	}
	var saved Meal
	opts := options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)
	if err := s.meals.FindOneAndUpdate(ctx, filter, update, opts).Decode(&saved); err != nil {
		return nil, err
	}
	meals := []Meal{saved}
	if err := s.fillRecipeNames(ctx, meal.HouseholdID, meals); err != nil {
		return nil, err
	}
	return &meals[0], nil
}

// DeleteMeal empties one slot.
func (s *Store) DeleteMeal(ctx context.Context, householdID bson.ObjectID, date, slot string) error {
	return deleteOne(ctx, s.meals, bson.M{"householdId": householdID, "date": date, "slot": slot})
}

// fillRecipeNames sets RecipeName on the meals planned with a recipe.
func (s *Store) fillRecipeNames(ctx context.Context, householdID bson.ObjectID, meals []Meal) error {
	ids := []bson.ObjectID{}
	for _, meal := range meals {
		if meal.RecipeID != nil {
			ids = append(ids, *meal.RecipeID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	recipes, err := findAll[Recipe](ctx, s.recipes, bson.M{"householdId": householdID, "_id": bson.M{"$in": ids}},
		options.Find().SetProjection(bson.M{"name": 1}))
	if err != nil {
		return err
	}
	names := make(map[bson.ObjectID]string, len(recipes))
	for _, recipe := range recipes {
		names[recipe.ID] = recipe.Name
	}
	for i := range meals {
		if meals[i].RecipeID != nil {
			meals[i].RecipeName = names[*meals[i].RecipeID]
		}
	}
	return nil
}
