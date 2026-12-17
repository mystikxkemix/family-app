package api

import (
	"errors"
	"net/http"
	"time"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Limits of the meal planner.
const (
	// maxIngredients is the number of ingredient lines of one recipe.
	maxIngredients = 100
	// maxMealRange is the longest range of days GET /meals answers.
	maxMealRange = 62
)

// --- Recipes ------------------------------------------------------------------

type recipeRequest struct {
	Name        *string   `json:"name"`
	Ingredients *[]string `json:"ingredients"`
	URL         *string   `json:"url"`
	Note        *string   `json:"note"`
}

// fields validates the request and returns the fields it sets.
func (request recipeRequest) fields(creating bool) (bson.M, error) {
	set := bson.M{}
	var err error
	if request.Name != nil || creating {
		if set["name"], err = cleanText("name", deref(request.Name), true, 120); err != nil {
			return nil, err
		}
	}
	if request.Ingredients != nil || creating {
		if set["ingredients"], err = cleanIngredients(deref(request.Ingredients)); err != nil {
			return nil, err
		}
	}
	if request.URL != nil || creating {
		if set["url"], err = cleanLink(deref(request.URL)); err != nil {
			return nil, err
		}
	}
	if request.Note != nil || creating {
		if set["note"], err = cleanText("note", deref(request.Note), false, 1000); err != nil {
			return nil, err
		}
	}
	return set, nil
}

// cleanIngredients trims the ingredient lines and drops the empty ones. A line
// is free text: "Sauce:" is kept like "2 onions".
func cleanIngredients(lines []string) ([]string, error) {
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		text, err := cleanText("ingredient", line, false, 200)
		if err != nil {
			return nil, err
		}
		if text != "" {
			cleaned = append(cleaned, text)
		}
	}
	if len(cleaned) > maxIngredients {
		return nil, badRequest("a recipe has at most %d ingredients", maxIngredients)
	}
	return cleaned, nil
}

func (s *Server) listRecipes(w http.ResponseWriter, r *http.Request, caller principal) error {
	recipes, err := s.store.Recipes(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, recipes)
	return nil
}

func (s *Server) createRecipe(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request recipeRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(true)
	if err != nil {
		return err
	}
	recipe := &store.Recipe{
		HouseholdID: caller.HouseholdID,
		Name:        fields["name"].(string),
		Ingredients: fields["ingredients"].([]string),
		URL:         fields["url"].(string),
		Note:        fields["note"].(string),
		CreatedBy:   caller.User.ID,
	}
	if err := s.store.CreateRecipe(r.Context(), recipe); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, recipe)
	return nil
}

func (s *Server) updateRecipe(w http.ResponseWriter, r *http.Request, caller principal) error {
	recipeID, err := pathID(r, "recipeId")
	if err != nil {
		return err
	}
	var request recipeRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(false)
	if err != nil {
		return err
	}
	recipe, err := s.store.UpdateRecipe(r.Context(), caller.HouseholdID, recipeID, fields)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, recipe)
	return nil
}

func (s *Server) deleteRecipe(w http.ResponseWriter, r *http.Request, caller principal) error {
	recipeID, err := pathID(r, "recipeId")
	if err != nil {
		return err
	}
	if err := s.store.DeleteRecipe(r.Context(), caller.HouseholdID, recipeID); err != nil {
		return err
	}
	noContent(w)
	return nil
}

// --- Meals --------------------------------------------------------------------

type mealRequest struct {
	RecipeID *string `json:"recipeId"`
	Title    *string `json:"title"`
	Note     *string `json:"note"`
	CookID   *string `json:"cookId"`
}

// parseDay checks a calendar day ("YYYY-MM-DD").
func parseDay(field, value string) (time.Time, error) {
	day, err := time.Parse(dayLayout, value)
	if err != nil {
		return time.Time{}, badRequest("%s must be a day (YYYY-MM-DD)", field)
	}
	return day, nil
}

// mealSlot reads the date and slot of the path. A wrong value is a 404, like
// a wrong id.
func mealSlot(r *http.Request) (date, slot string, err error) {
	date, slot = r.PathValue("date"), r.PathValue("slot")
	if _, err := time.Parse(dayLayout, date); err != nil {
		return "", "", errNotFound
	}
	if slot != store.MealSlotLunch && slot != store.MealSlotDinner {
		return "", "", errNotFound
	}
	return date, slot, nil
}

// optionalID reads an optional ObjectID field of a body ("" or absent = none).
func optionalID(field string, value *string) (*bson.ObjectID, error) {
	if value == nil || *value == "" {
		return nil, nil
	}
	id, err := bson.ObjectIDFromHex(*value)
	if err != nil {
		return nil, badRequest("%s is not a valid id", field)
	}
	return &id, nil
}

func (s *Server) listMeals(w http.ResponseWriter, r *http.Request, caller principal) error {
	query := r.URL.Query()
	from, err := parseDay("from", query.Get("from"))
	if err != nil {
		return err
	}
	to, err := parseDay("to", query.Get("to"))
	if err != nil {
		return err
	}
	if to.Before(from) {
		return badRequest("to must not be before from")
	}
	if to.Sub(from) >= maxMealRange*24*time.Hour {
		return badRequest("the range is at most %d days", maxMealRange)
	}
	meals, err := s.store.Meals(r.Context(), caller.HouseholdID, from.Format(dayLayout), to.Format(dayLayout))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, meals)
	return nil
}

// setMeal creates or replaces the meal of one slot. The meal is a recipe of
// the book (recipeId) or a free text (title).
func (s *Server) setMeal(w http.ResponseWriter, r *http.Request, caller principal) error {
	date, slot, err := mealSlot(r)
	if err != nil {
		return err
	}
	var request mealRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	meal := &store.Meal{HouseholdID: caller.HouseholdID, Date: date, Slot: slot, UpdatedBy: caller.User.ID}
	if meal.Note, err = cleanText("note", deref(request.Note), false, 500); err != nil {
		return err
	}
	if meal.RecipeID, err = optionalID("recipeId", request.RecipeID); err != nil {
		return err
	}
	if meal.RecipeID != nil {
		recipe, err := s.store.RecipeByID(r.Context(), caller.HouseholdID, *meal.RecipeID)
		if errors.Is(err, store.ErrNotFound) {
			return badRequest("recipeId: unknown recipe")
		}
		if err != nil {
			return err
		}
		meal.Title = recipe.Name
	} else if meal.Title, err = cleanText("title", deref(request.Title), true, 120); err != nil {
		return err
	}
	if meal.CookID, err = optionalID("cookId", request.CookID); err != nil {
		return err
	}
	if meal.CookID != nil {
		if err := s.requireMember(r, caller, *meal.CookID); err != nil {
			return err
		}
	}
	saved, err := s.store.SetMeal(r.Context(), meal)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, saved)
	return nil
}

func (s *Server) deleteMeal(w http.ResponseWriter, r *http.Request, caller principal) error {
	date, slot, err := mealSlot(r)
	if err != nil {
		return err
	}
	// An empty slot is already what the caller wants (the other person may
	// have cleared it first).
	if err := s.store.DeleteMeal(r.Context(), caller.HouseholdID, date, slot); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	noContent(w)
	return nil
}

// requireMember checks that a user is a member of the caller's household.
func (s *Server) requireMember(r *http.Request, caller principal, userID bson.ObjectID) error {
	members, err := s.store.HouseholdMembers(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	for _, member := range members {
		if member.ID == userID {
			return nil
		}
	}
	return badRequest("cookId: not a member of the household")
}
