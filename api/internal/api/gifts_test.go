package api

import (
	"testing"

	"familyapp/internal/store"
)

// joinHousehold invites a new member into the household of inviter and
// returns their client.
func joinHousehold(t *testing.T, inviter *client, username, displayName string) *client {
	t.Helper()
	var invite inviteResponse
	inviter.call("POST", "/api/v1/household/invites", nil, 201, &invite)
	anonymous := &client{t: t, base: inviter.base}
	var answer authResponse
	anonymous.call("POST", "/api/v1/auth/register", map[string]string{"username": username, "password": "password-2", "displayName": displayName, "inviteCode": invite.Code}, 201, &answer)
	return &client{t: t, base: inviter.base, token: answer.Token}
}

func meOf(c *client) meResponse {
	var me meResponse
	c.call("GET", "/api/v1/me", nil, 200, &me)
	return me
}

func TestGiftsAreHiddenFromTheirRecipient(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	sam := joinHousehold(t, alex, "sam", "Sam")
	alexID, samID := meOf(alex).User.ID.Hex(), meOf(sam).User.ID.Hex()

	// Alex adds a gift for Sam: Sam can never see or change it.
	var forSam store.Gift
	alex.call("POST", "/api/v1/gifts", map[string]any{"forUserId": samID, "title": "Scarf", "priceCents": 2500, "occasion": "Birthday"}, 201, &forSam)
	if forSam.Status != store.GiftStatusIdea || forSam.Currency != "EUR" || forSam.PriceCents == nil || *forSam.PriceCents != 2500 || forSam.BoughtBy != nil {
		t.Fatalf("new gift defaults: %+v", forSam)
	}
	var samSees []store.Gift
	sam.call("GET", "/api/v1/gifts", nil, 200, &samSees)
	if len(samSees) != 0 {
		t.Fatalf("Sam must not see the gift for Sam: %+v", samSees)
	}
	sam.call("PATCH", "/api/v1/gifts/"+forSam.ID.Hex(), map[string]any{"title": "x"}, 404, nil)
	// Even an invalid change answers 404 first: no hint that the gift exists.
	sam.call("PATCH", "/api/v1/gifts/"+forSam.ID.Hex(), map[string]any{"status": "lost"}, 404, nil)
	sam.call("DELETE", "/api/v1/gifts/"+forSam.ID.Hex(), nil, 404, nil)

	// Sam's gift for Alex is hidden from Alex; a gift for "Mum" is seen by both.
	var forAlex, forMum store.Gift
	sam.call("POST", "/api/v1/gifts", map[string]any{"forUserId": alexID, "title": "Book"}, 201, &forAlex)
	sam.call("POST", "/api/v1/gifts", map[string]any{"forName": " Mum ", "title": "Flowers", "url": "https://flowers.example"}, 201, &forMum)
	if forMum.ForName != "Mum" || forMum.ForUserID != nil {
		t.Fatalf("gift for Mum: %+v", forMum)
	}
	var alexSees []store.Gift
	alex.call("GET", "/api/v1/gifts", nil, 200, &alexSees)
	if len(alexSees) != 2 || alexSees[0].ID != forMum.ID || alexSees[1].ID != forSam.ID {
		t.Fatalf("Alex sees: %+v", alexSees)
	}
	sam.call("GET", "/api/v1/gifts", nil, 200, &samSees)
	if len(samSees) != 2 {
		t.Fatalf("Sam sees: %+v", samSees)
	}
	alex.call("PATCH", "/api/v1/gifts/"+forAlex.ID.Hex(), map[string]any{"status": "bought"}, 404, nil)

	// Another household sees nothing.
	stranger := strangerClient(t, server, httpServer.URL)
	var strangerSees []store.Gift
	stranger.call("GET", "/api/v1/gifts", nil, 200, &strangerSees)
	if len(strangerSees) != 0 {
		t.Fatalf("another household sees: %+v", strangerSees)
	}
	stranger.call("DELETE", "/api/v1/gifts/"+forMum.ID.Hex(), nil, 404, nil)
	// ...and cannot add a gift for a member of this household.
	stranger.call("POST", "/api/v1/gifts", map[string]any{"forUserId": samID, "title": "x"}, 400, nil)

	// Moving a gift to Alex hides it from Alex at once.
	var moved store.Gift
	sam.call("PATCH", "/api/v1/gifts/"+forMum.ID.Hex(), map[string]any{"forUserId": alexID}, 200, &moved)
	if moved.ForName != "" || moved.ForUserID == nil || moved.ForUserID.Hex() != alexID {
		t.Fatalf("moved gift: %+v", moved)
	}
	alex.call("GET", "/api/v1/gifts", nil, 200, &alexSees)
	if len(alexSees) != 1 {
		t.Fatalf("Alex sees after the move: %+v", alexSees)
	}
}

func TestGiftValidation(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	sam := joinHousehold(t, alex, "sam", "Sam")
	alexID, samID := meOf(alex).User.ID.Hex(), meOf(sam).User.ID.Hex()

	bad := []map[string]any{
		{"title": "No one"},
		{"forUserId": samID, "forName": "Mum", "title": "Both"},
		{"forUserId": alexID, "title": "For myself"},
		{"forUserId": "not-an-id", "title": "x"},
		{"forUserId": "0123456789abcdef01234567", "title": "Unknown user"},
		{"forName": "Mum"},
		{"forName": "A name that is much longer than forty characters", "title": "x"},
		{"forName": "Mum", "title": "x", "url": "javascript:alert(1)"},
		{"forName": "Mum", "title": "x", "priceCents": -1},
		{"forName": "Mum", "title": "x", "currency": "euro"},
		{"forName": "Mum", "title": "x", "status": "lost"},
		{"forName": "Mum", "title": "x", "price": 10},
	}
	for _, body := range bad {
		alex.call("POST", "/api/v1/gifts", body, 400, nil)
	}
	alex.call("GET", "/api/v1/gifts?status=lost", nil, 400, nil)

	var gift store.Gift
	alex.call("POST", "/api/v1/gifts", map[string]any{"forName": "Mum", "title": "Tea", "priceCents": 1200, "currency": "usd"}, 201, &gift)
	if gift.Currency != "USD" {
		t.Fatalf("currency: %+v", gift)
	}
	var changed store.Gift
	alex.call("PATCH", "/api/v1/gifts/"+gift.ID.Hex(), map[string]any{"priceCents": 0, "forName": "Léa"}, 200, &changed)
	if changed.PriceCents != nil || changed.ForName != "Léa" || changed.Title != "Tea" {
		t.Fatalf("price removed: %+v", changed)
	}
	alex.call("PATCH", "/api/v1/gifts/"+gift.ID.Hex(), map[string]any{"forName": ""}, 400, nil)
	alex.call("PATCH", "/api/v1/gifts/"+gift.ID.Hex(), map[string]any{"forUserId": alexID}, 400, nil)
	alex.call("PATCH", "/api/v1/gifts/nope", map[string]any{"title": "x"}, 404, nil)
}

func TestGiftStatusFlow(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	sam := joinHousehold(t, alex, "sam", "Sam")
	alexID := meOf(alex).User.ID.Hex()

	var gift store.Gift
	alex.call("POST", "/api/v1/gifts", map[string]any{"forName": "Mum", "title": "Flowers"}, 201, &gift)
	path := "/api/v1/gifts/" + gift.ID.Hex()

	// Sam buys it: "bought by Sam" stays when Alex marks it given.
	var bought, given, idea store.Gift
	sam.call("PATCH", path, map[string]any{"status": "bought"}, 200, &bought)
	samID := meOf(sam).User.ID
	if bought.BoughtBy == nil || *bought.BoughtBy != samID || bought.BoughtAt == nil {
		t.Fatalf("bought: %+v", bought)
	}
	alex.call("PATCH", path, map[string]any{"status": "given"}, 200, &given)
	if given.Status != store.GiftStatusGiven || given.BoughtBy == nil || *given.BoughtBy != samID {
		t.Fatalf("given: %+v", given)
	}
	var byStatus []store.Gift
	alex.call("GET", "/api/v1/gifts?status=given", nil, 200, &byStatus)
	if len(byStatus) != 1 {
		t.Fatalf("given filter: %+v", byStatus)
	}
	alex.call("GET", "/api/v1/gifts?status=idea", nil, 200, &byStatus)
	if len(byStatus) != 0 {
		t.Fatalf("idea filter: %+v", byStatus)
	}
	alex.call("PATCH", path, map[string]any{"status": "idea"}, 200, &idea)
	if idea.BoughtBy != nil || idea.BoughtAt != nil {
		t.Fatalf("back to idea: %+v", idea)
	}

	// A gift added as bought is bought by its author.
	var already store.Gift
	alex.call("POST", "/api/v1/gifts", map[string]any{"forName": "Dad", "title": "Pen", "status": "bought"}, 201, &already)
	if already.BoughtBy == nil || already.BoughtBy.Hex() != alexID {
		t.Fatalf("added as bought: %+v", already)
	}
	alex.call("DELETE", path, nil, 204, nil)
	alex.call("DELETE", path, nil, 404, nil)
}

func TestDeletedMemberLosesTheGiftsForThem(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	sam := joinHousehold(t, alex, "sam", "Sam")
	joinHousehold(t, alex, "kim", "Kim")
	members := meOf(alex).Members
	samID, kimID := members[1].ID.Hex(), members[2].ID.Hex()

	alex.call("POST", "/api/v1/gifts", map[string]any{"forUserId": samID, "title": "For Sam"}, 201, nil)
	sam.call("POST", "/api/v1/gifts", map[string]any{"forUserId": kimID, "title": "From Sam"}, 201, nil)
	alex.call("DELETE", "/api/v1/admin/users/"+samID, nil, 204, nil)

	// The gift for Sam is gone; the one Sam added for Kim stays.
	var gifts []store.Gift
	alex.call("GET", "/api/v1/gifts", nil, 200, &gifts)
	if len(gifts) != 1 || gifts[0].Title != "From Sam" {
		t.Fatalf("after deleting Sam: %+v", gifts)
	}
}
