package api

import (
	"testing"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func listNames(lists []store.List) []string {
	names := make([]string, len(lists))
	for i, list := range lists {
		names[i] = list.Name
	}
	return names
}

func itemTexts(items []store.ListItem) []string {
	texts := make([]string, len(items))
	for i, item := range items {
		texts[i] = item.Text
	}
	return texts
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestReorderLists(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	lists := make([]store.List, 3)
	for i, name := range []string{"A", "B", "C"} {
		alex.call("POST", "/api/v1/lists", map[string]string{"name": name}, 201, &lists[i])
	}
	var got []store.List
	alex.call("GET", "/api/v1/lists", nil, 200, &got)
	if !sameStrings(listNames(got), []string{"A", "B", "C"}) {
		t.Fatalf("new lists go to the end: %v", listNames(got))
	}

	ids := func(order ...int) map[string]any {
		out := make([]string, len(order))
		for i, n := range order {
			out[i] = lists[n].ID.Hex()
		}
		return map[string]any{"ids": out}
	}
	alex.call("PUT", "/api/v1/lists/order", ids(2, 0, 1), 200, &got)
	if !sameStrings(listNames(got), []string{"C", "A", "B"}) {
		t.Fatalf("answer: %v", listNames(got))
	}
	alex.call("GET", "/api/v1/lists", nil, 200, &got)
	if !sameStrings(listNames(got), []string{"C", "A", "B"}) {
		t.Fatalf("GET must return the manual order: %v", listNames(got))
	}

	// A new list goes after the reordered ones.
	var fresh store.List
	alex.call("POST", "/api/v1/lists", map[string]string{"name": "D"}, 201, &fresh)
	alex.call("GET", "/api/v1/lists", nil, 200, &got)
	if !sameStrings(listNames(got), []string{"C", "A", "B", "D"}) {
		t.Fatalf("new list at the end: %v", listNames(got))
	}

	// A subset swaps the places of the lists named, the others stay.
	alex.call("PUT", "/api/v1/lists/order", ids(1, 2), 200, &got)
	if !sameStrings(listNames(got), []string{"B", "A", "C", "D"}) {
		t.Fatalf("subset: %v", listNames(got))
	}

	// Validation.
	alex.call("PUT", "/api/v1/lists/order", map[string]any{"ids": []string{lists[0].ID.Hex(), lists[0].ID.Hex()}}, 400, nil)
	alex.call("PUT", "/api/v1/lists/order", map[string]any{"ids": []string{"nope"}}, 400, nil)
	alex.call("PUT", "/api/v1/lists/order", map[string]any{"ids": []string{bson.NewObjectID().Hex()}}, 400, nil)
	alex.call("PUT", "/api/v1/lists/order", map[string]any{"ids": []string{}, "extra": 1}, 400, nil)

	// Household isolation: the stranger cannot order our lists, nor see them.
	stranger := strangerClient(t, server, httpServer.URL)
	stranger.call("PUT", "/api/v1/lists/order", ids(0, 1), 400, nil)
	stranger.call("GET", "/api/v1/lists", nil, 200, &got)
	if len(got) != 0 {
		t.Fatalf("stranger sees lists: %v", listNames(got))
	}
	alex.call("GET", "/api/v1/lists", nil, 200, &got)
	if !sameStrings(listNames(got), []string{"B", "A", "C", "D"}) {
		t.Fatalf("order changed by a stranger: %v", listNames(got))
	}
}

func TestReorderListItems(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	var list, other store.List
	alex.call("POST", "/api/v1/lists", map[string]string{"name": "Groceries"}, 201, &list)
	alex.call("POST", "/api/v1/lists", map[string]string{"name": "Other"}, 201, &other)
	path := "/api/v1/lists/" + list.ID.Hex() + "/items"
	items := make([]store.ListItem, 3)
	for i, text := range []string{"a", "b", "c"} {
		alex.call("POST", path, map[string]string{"text": text}, 201, &items[i])
	}
	// Bulk items go to the end too, in the order of the request.
	alex.call("POST", path+"/bulk", map[string]any{"texts": []string{"d", "e"}}, 201, nil)
	var got []store.ListItem
	alex.call("GET", path, nil, 200, &got)
	if !sameStrings(itemTexts(got), []string{"a", "b", "c", "d", "e"}) {
		t.Fatalf("new items go to the end: %v", itemTexts(got))
	}

	alex.call("PUT", path+"/order", map[string]any{"ids": []string{items[2].ID.Hex(), items[0].ID.Hex(), items[1].ID.Hex()}}, 200, &got)
	if !sameStrings(itemTexts(got), []string{"c", "a", "b", "d", "e"}) {
		t.Fatalf("answer: %v", itemTexts(got))
	}
	alex.call("GET", path, nil, 200, &got)
	if !sameStrings(itemTexts(got), []string{"c", "a", "b", "d", "e"}) {
		t.Fatalf("GET must return the manual order: %v", itemTexts(got))
	}
	var added store.ListItem
	alex.call("POST", path, map[string]string{"text": "f"}, 201, &added)
	if added.Position <= got[4].Position {
		t.Fatalf("new item position %d must be after %d", added.Position, got[4].Position)
	}

	// Validation.
	alex.call("PUT", path+"/order", map[string]any{"ids": []string{items[0].ID.Hex(), items[0].ID.Hex()}}, 400, nil)
	alex.call("PUT", path+"/order", map[string]any{"ids": []string{"nope"}}, 400, nil)
	alex.call("PUT", path+"/order", map[string]any{"ids": []string{bson.NewObjectID().Hex()}}, 400, nil)
	// An item of another list is unknown here.
	var elsewhere store.ListItem
	alex.call("POST", "/api/v1/lists/"+other.ID.Hex()+"/items", map[string]string{"text": "x"}, 201, &elsewhere)
	alex.call("PUT", path+"/order", map[string]any{"ids": []string{elsewhere.ID.Hex()}}, 400, nil)
	alex.call("PUT", "/api/v1/lists/"+bson.NewObjectID().Hex()+"/items/order", map[string]any{"ids": []string{}}, 404, nil)

	// Household isolation.
	stranger := strangerClient(t, server, httpServer.URL)
	stranger.call("PUT", path+"/order", map[string]any{"ids": []string{items[0].ID.Hex()}}, 404, nil)
}

func TestMoveListItem(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	var from, to store.List
	alex.call("POST", "/api/v1/lists", map[string]string{"name": "From"}, 201, &from)
	alex.call("POST", "/api/v1/lists", map[string]string{"name": "To"}, 201, &to)
	fromPath := "/api/v1/lists/" + from.ID.Hex() + "/items"
	toPath := "/api/v1/lists/" + to.ID.Hex() + "/items"
	var first, second, existing store.ListItem
	alex.call("POST", fromPath, map[string]string{"text": "first", "note": "a note"}, 201, &first)
	alex.call("POST", fromPath, map[string]string{"text": "second"}, 201, &second)
	alex.call("POST", toPath, map[string]string{"text": "existing"}, 201, &existing)
	alex.call("PATCH", fromPath+"/"+first.ID.Hex(), map[string]bool{"checked": true}, 200, nil)

	var moved store.ListItem
	alex.call("POST", fromPath+"/"+first.ID.Hex()+"/move", map[string]string{"listId": to.ID.Hex()}, 200, &moved)
	if moved.ListID != to.ID || moved.Text != "first" || moved.Note != "a note" || !moved.Checked || moved.Position <= existing.Position {
		t.Fatalf("moved item: %+v", moved)
	}
	var items []store.ListItem
	alex.call("GET", fromPath, nil, 200, &items)
	if !sameStrings(itemTexts(items), []string{"second"}) {
		t.Fatalf("source list: %v", itemTexts(items))
	}
	alex.call("GET", toPath, nil, 200, &items)
	if !sameStrings(itemTexts(items), []string{"existing", "first"}) {
		t.Fatalf("target list: %v", itemTexts(items))
	}
	// The counts follow the item.
	var lists []store.List
	alex.call("GET", "/api/v1/lists", nil, 200, &lists)
	if lists[0].TotalCount != 1 || lists[1].TotalCount != 2 || lists[1].OpenCount != 1 {
		t.Fatalf("counts: %+v", lists)
	}

	// Errors: the same list, no or unknown target, a missing item.
	alex.call("POST", fromPath+"/"+second.ID.Hex()+"/move", map[string]string{"listId": from.ID.Hex()}, 400, nil)
	alex.call("POST", fromPath+"/"+second.ID.Hex()+"/move", map[string]string{}, 400, nil)
	alex.call("POST", fromPath+"/"+second.ID.Hex()+"/move", map[string]string{"listId": bson.NewObjectID().Hex()}, 404, nil)
	alex.call("POST", fromPath+"/"+first.ID.Hex()+"/move", map[string]string{"listId": to.ID.Hex()}, 404, nil)

	// Household isolation: another household's list is not a valid target,
	// and our list is not visible to the stranger.
	stranger := strangerClient(t, server, httpServer.URL)
	var foreign store.List
	stranger.call("POST", "/api/v1/lists", map[string]string{"name": "Theirs"}, 201, &foreign)
	alex.call("POST", fromPath+"/"+second.ID.Hex()+"/move", map[string]string{"listId": foreign.ID.Hex()}, 404, nil)
	stranger.call("POST", fromPath+"/"+second.ID.Hex()+"/move", map[string]string{"listId": foreign.ID.Hex()}, 404, nil)
	alex.call("GET", fromPath, nil, 200, &items)
	if !sameStrings(itemTexts(items), []string{"second"}) {
		t.Fatalf("source list after attacks: %v", itemTexts(items))
	}
}
