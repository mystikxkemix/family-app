package api

import (
	"fmt"
	"testing"

	"familyapp/internal/store"
)

func TestRecipes(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)

	var curry store.Recipe
	alex.call("POST", "/api/v1/recipes", map[string]any{
		"name":        "Curry",
		"ingredients": []string{" 2 onions ", "", "Sauce:", "1 can of coconut milk"},
		"url":         "https://example.com/curry",
	}, 201, &curry)
	if len(curry.Ingredients) != 3 || curry.Ingredients[0] != "2 onions" || curry.Ingredients[1] != "Sauce:" {
		t.Fatalf("ingredients must be trimmed, empty lines dropped: %q", curry.Ingredients)
	}
	alex.call("POST", "/api/v1/recipes", map[string]any{"name": " "}, 400, nil)
	alex.call("POST", "/api/v1/recipes", map[string]any{"name": "Bad link", "url": "javascript:alert(1)"}, 400, nil)
	tooMany := make([]string, maxIngredients+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("ingredient %d", i)
	}
	alex.call("POST", "/api/v1/recipes", map[string]any{"name": "Huge", "ingredients": tooMany}, 400, nil)

	var empty store.Recipe
	alex.call("POST", "/api/v1/recipes", map[string]any{"name": "Pasta"}, 201, &empty)
	if empty.Ingredients == nil {
		t.Fatal("ingredients must be [] in JSON, not null")
	}
	var recipes []store.Recipe
	alex.call("GET", "/api/v1/recipes", nil, 200, &recipes)
	if len(recipes) != 2 || recipes[0].Name != "Curry" || recipes[1].Name != "Pasta" {
		t.Fatalf("recipes sorted by name: %+v", recipes)
	}

	var renamed store.Recipe
	alex.call("PATCH", "/api/v1/recipes/"+curry.ID.Hex(), map[string]any{"note": "spicy"}, 200, &renamed)
	if renamed.Name != "Curry" || renamed.Note != "spicy" || len(renamed.Ingredients) != 3 {
		t.Fatalf("PATCH must keep the other fields: %+v", renamed)
	}

	stranger := strangerClient(t, server, httpServer.URL)
	stranger.call("GET", "/api/v1/recipes", nil, 200, &recipes)
	if len(recipes) != 0 {
		t.Fatalf("another household must not see the recipes: %+v", recipes)
	}
	stranger.call("PATCH", "/api/v1/recipes/"+curry.ID.Hex(), map[string]any{"name": "Mine"}, 404, nil)
	stranger.call("DELETE", "/api/v1/recipes/"+curry.ID.Hex(), nil, 404, nil)
	alex.call("DELETE", "/api/v1/recipes/"+empty.ID.Hex(), nil, 204, nil)
	alex.call("DELETE", "/api/v1/recipes/"+empty.ID.Hex(), nil, 404, nil)
}

func TestMeals(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	var me meResponse
	alex.call("GET", "/api/v1/me", nil, 200, &me)

	var curry store.Recipe
	alex.call("POST", "/api/v1/recipes", map[string]any{"name": "Curry", "ingredients": []string{"Onions"}}, 201, &curry)

	// --- PUT creates, then replaces: one document per slot. ---
	var meal store.Meal
	alex.call("PUT", "/api/v1/meals/2026-03-10/dinner", map[string]any{"title": "Leftovers", "note": "fridge"}, 200, &meal)
	if meal.Title != "Leftovers" || meal.Note != "fridge" || meal.RecipeID != nil || meal.Date != "2026-03-10" || meal.Slot != "dinner" {
		t.Fatalf("free meal: %+v", meal)
	}
	alex.call("PUT", "/api/v1/meals/2026-03-10/dinner", map[string]any{"recipeId": curry.ID.Hex(), "cookId": me.User.ID.Hex()}, 200, &meal)
	if meal.RecipeID == nil || *meal.RecipeID != curry.ID || meal.RecipeName != "Curry" || meal.Title != "Curry" || meal.Note != "" {
		t.Fatalf("recipe meal must replace the slot: %+v", meal)
	}
	if meal.CookID == nil || *meal.CookID != me.User.ID || meal.UpdatedBy != me.User.ID {
		t.Fatalf("cook and author: %+v", meal)
	}
	alex.call("PUT", "/api/v1/meals/2026-03-10/lunch", map[string]any{"title": "Restaurant"}, 200, nil)
	alex.call("PUT", "/api/v1/meals/2026-03-16/dinner", map[string]any{"title": "Next week"}, 200, nil)
	alex.call("PUT", "/api/v1/meals/2026-03-09/dinner", map[string]any{"title": "Monday"}, 200, nil)

	// --- Validation. ---
	alex.call("PUT", "/api/v1/meals/2026-03-10/dinner", map[string]any{}, 400, nil)
	alex.call("PUT", "/api/v1/meals/2026-03-10/dinner", map[string]any{"recipeId": "nope"}, 400, nil)
	alex.call("PUT", "/api/v1/meals/2026-03-10/dinner", map[string]any{"recipeId": me.User.ID.Hex()}, 400, nil)
	alex.call("PUT", "/api/v1/meals/2026-03-10/dinner", map[string]any{"title": "x", "cookId": curry.ID.Hex()}, 400, nil)
	alex.call("PUT", "/api/v1/meals/2026-03-10/breakfast", map[string]any{"title": "x"}, 404, nil)
	alex.call("PUT", "/api/v1/meals/2026-02-30/dinner", map[string]any{"title": "x"}, 404, nil)
	alex.call("GET", "/api/v1/meals?from=2026-03-09", nil, 400, nil)
	alex.call("GET", "/api/v1/meals?from=2026-03-15&to=2026-03-09", nil, 400, nil)
	alex.call("GET", "/api/v1/meals?from=2026-01-01&to=2026-06-01", nil, 400, nil)

	// --- The week range: Monday to Sunday, both included. ---
	// week is reset before each read: json.Unmarshal keeps the old fields of
	// reused elements.
	var week []store.Meal
	alex.call("GET", "/api/v1/meals?from=2026-03-09&to=2026-03-15", nil, 200, &week)
	if len(week) != 3 || week[0].Date != "2026-03-09" || week[1].Slot != "lunch" || week[2].Slot != "dinner" {
		t.Fatalf("week range, sorted by date then lunch before dinner: %+v", week)
	}
	if week[2].RecipeName != "Curry" {
		t.Fatalf("recipe name must be filled: %+v", week[2])
	}

	// --- Renaming the recipe renames its meals; deleting it keeps them as text. ---
	alex.call("PATCH", "/api/v1/recipes/"+curry.ID.Hex(), map[string]any{"name": "Thai curry"}, 200, nil)
	week = nil
	alex.call("GET", "/api/v1/meals?from=2026-03-10&to=2026-03-10", nil, 200, &week)
	if week[1].Title != "Thai curry" || week[1].RecipeName != "Thai curry" {
		t.Fatalf("rename: %+v", week[1])
	}
	alex.call("DELETE", "/api/v1/recipes/"+curry.ID.Hex(), nil, 204, nil)
	week = nil
	alex.call("GET", "/api/v1/meals?from=2026-03-10&to=2026-03-10", nil, 200, &week)
	if week[1].Title != "Thai curry" || week[1].RecipeID != nil || week[1].RecipeName != "" {
		t.Fatalf("a deleted recipe leaves a free text meal: %+v", week[1])
	}

	// --- Household isolation. ---
	stranger := strangerClient(t, server, httpServer.URL)
	week = nil
	stranger.call("GET", "/api/v1/meals?from=2026-03-09&to=2026-03-15", nil, 200, &week)
	if len(week) != 0 {
		t.Fatalf("another household must not see the meals: %+v", week)
	}
	stranger.call("PUT", "/api/v1/meals/2026-03-10/lunch", map[string]any{"title": "Mine"}, 200, nil)
	week = nil
	alex.call("GET", "/api/v1/meals?from=2026-03-10&to=2026-03-10", nil, 200, &week)
	if week[0].Title != "Restaurant" {
		t.Fatalf("another household must not replace our slot: %+v", week[0])
	}
	var other store.Recipe
	stranger.call("POST", "/api/v1/recipes", map[string]any{"name": "Secret"}, 201, &other)
	alex.call("PUT", "/api/v1/meals/2026-03-11/dinner", map[string]any{"recipeId": other.ID.Hex()}, 400, nil)
	stranger.call("PUT", "/api/v1/meals/2026-03-11/dinner", map[string]any{"title": "x", "cookId": me.User.ID.Hex()}, 400, nil)

	// --- DELETE empties the slot, and is fine on an empty slot. ---
	alex.call("DELETE", "/api/v1/meals/2026-03-10/lunch", nil, 204, nil)
	alex.call("DELETE", "/api/v1/meals/2026-03-10/lunch", nil, 204, nil)
	week = nil
	alex.call("GET", "/api/v1/meals?from=2026-03-10&to=2026-03-10", nil, 200, &week)
	if len(week) != 1 || week[0].Slot != "dinner" {
		t.Fatalf("delete: %+v", week)
	}
	week = nil
	stranger.call("GET", "/api/v1/meals?from=2026-03-10&to=2026-03-10", nil, 200, &week)
	if len(week) != 1 || week[0].Title != "Mine" {
		t.Fatalf("our delete must not touch another household: %+v", week)
	}
}

func TestBulkListItems(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	var list store.List
	alex.call("POST", "/api/v1/lists", map[string]string{"name": "Groceries", "kind": "grocery"}, 201, &list)
	itemsPath := "/api/v1/lists/" + list.ID.Hex() + "/items"
	var open, done store.ListItem
	alex.call("POST", itemsPath, map[string]string{"text": "Crème fraîche"}, 201, &open)
	alex.call("POST", itemsPath, map[string]string{"text": "Eggs"}, 201, &done)
	alex.call("PATCH", itemsPath+"/"+done.ID.Hex(), map[string]bool{"checked": true}, 200, nil)

	var answer bulkItemsResponse
	alex.call("POST", itemsPath+"/bulk", map[string]any{
		"texts": []string{"CREME  FRAICHE", "eggs", "2 onions", " 2 Onions ", "", "Sauce:"},
	}, 201, &answer)
	// Checked "Eggs" is not open: added again. The cream is open: skipped.
	// "2 Onions" repeats a text of the same request: skipped.
	if len(answer.Added) != 3 || answer.Added[0].Text != "eggs" || answer.Added[1].Text != "2 onions" || answer.Added[2].Text != "Sauce:" {
		t.Fatalf("added: %+v", answer.Added)
	}
	if len(answer.Skipped) != 2 || answer.Skipped[0] != "CREME  FRAICHE" || answer.Skipped[1] != "2 Onions" {
		t.Fatalf("skipped: %q", answer.Skipped)
	}
	var items []store.ListItem
	alex.call("GET", itemsPath, nil, 200, &items)
	if len(items) != 5 || items[2].Text != "eggs" || items[4].Text != "Sauce:" {
		t.Fatalf("items must keep the order of the request: %+v", items)
	}

	// The 100-item limit.
	texts := make([]string, maxBulkItems+1)
	for i := range texts {
		texts[i] = fmt.Sprintf("item %d", i)
	}
	alex.call("POST", itemsPath+"/bulk", map[string]any{"texts": texts}, 400, nil)
	alex.call("POST", itemsPath+"/bulk", map[string]any{"texts": texts[:maxBulkItems]}, 201, &answer)
	if len(answer.Added) != maxBulkItems || len(answer.Skipped) != 0 {
		t.Fatalf("100 items: %d added, %d skipped", len(answer.Added), len(answer.Skipped))
	}
	alex.call("POST", itemsPath+"/bulk", map[string]any{"texts": []string{"x", "y"}, "unknown": 1}, 400, nil)

	// Household isolation.
	stranger := strangerClient(t, server, httpServer.URL)
	stranger.call("POST", itemsPath+"/bulk", map[string]any{"texts": []string{"Intruder"}}, 404, nil)
}

func TestFoldText(t *testing.T) {
	for _, pair := range [][2]string{
		{"Crème Fraîche", "creme fraiche"},
		{"  ŒUF  dur ", "œuf dur"},
		{"Jalapeño", "jalapeno"},
	} {
		if got := foldText(pair[0]); got != pair[1] {
			t.Errorf("foldText(%q) = %q, want %q", pair[0], got, pair[1])
		}
	}
}
