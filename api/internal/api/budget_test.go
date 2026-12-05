package api

import (
	"testing"
	"time"

	"familyapp/internal/store"
)

// All amounts here are made up.

func TestComputeBudget(t *testing.T) {
	month := store.BudgetMonth{
		Members: []store.BudgetMember{
			{Percent: 70, Salary: 300000, Extra: 5000},
			{Percent: 30, Salary: 200000},
		},
		Lines: []store.BudgetLine{
			{ID: "rent", Amount: 100000, Every: 1, Split: store.SplitRatio, Payment: store.PaymentTransfer},
			// 1001 cents split 50/50: the odd cent goes to the first member.
			{ID: "food", Amount: 1001, Every: 1, Split: store.SplitEqual, Payment: store.PaymentCard},
			// Paid once a year: 12000 / 12 = 1000 a month.
			{ID: "insurance", Amount: 12000, Every: 12, Split: store.SplitRatio, Payment: store.PaymentSavings},
			// Paid every 3 months: 1000 / 3 = 333.33, rounded to 333.
			{ID: "water", Amount: 1000, Every: 3, Split: store.SplitRatio, Payment: store.PaymentTransfer},
		},
	}
	results := computeBudget(month)
	if results.Monthly["insurance"] != 1000 || results.Monthly["water"] != 333 || results.Monthly["food"] != 1001 {
		t.Fatalf("monthly parts: %+v", results.Monthly)
	}
	if results.Total != 102334 || results.Card != 1001 || results.Savings != 1000 || results.Transfer != 100333 {
		t.Fatalf("totals: %+v", results)
	}
	first, second := results.Members[0], results.Members[1]
	if first.Lines["food"] != 501 || second.Lines["food"] != 500 {
		t.Fatalf("equal split: %+v %+v", first.Lines, second.Lines)
	}
	if first.Lines["rent"] != 70000 || second.Lines["rent"] != 30000 {
		t.Fatalf("ratio split: %+v %+v", first.Lines, second.Lines)
	}
	if first.Share+second.Share != results.Total {
		t.Fatalf("shares %d + %d must add up to %d", first.Share, second.Share, results.Total)
	}
	// 333 * 70% = 233.1 → 233, 333 * 30% = 99.9 → 99, the cent left goes to the first.
	if first.Lines["water"] != 234 || second.Lines["water"] != 99 {
		t.Fatalf("water: %+v %+v", first.Lines, second.Lines)
	}
	// Share 70000+501+700+234 = 71435 → rounded up to 72000, plus the 50 € extra.
	if first.Share != 71435 || first.Transfer != 77000 || first.Left != 223000 {
		t.Fatalf("first member: %+v", first)
	}
	// Share 30000+500+300+99 = 30899 → 31000.
	if second.Share != 30899 || second.Transfer != 31000 || second.Left != 169000 {
		t.Fatalf("second member: %+v", second)
	}
	if empty := computeBudget(store.BudgetMonth{}); empty.Total != 0 || len(empty.Members) != 0 {
		t.Fatalf("empty month: %+v", empty)
	}
}

func TestSplitAmountAndRounding(t *testing.T) {
	parts := splitAmount(100, []int64{1, 1, 1})
	if parts[0] != 34 || parts[1] != 33 || parts[2] != 33 {
		t.Fatalf("thirds: %v", parts)
	}
	// A member at 0% gets nothing, even the cents left.
	parts = splitAmount(7, []int64{0, 1, 1})
	if parts[0] != 0 || parts[1] != 4 || parts[2] != 3 {
		t.Fatalf("zero weight: %v", parts)
	}
	if parts := splitAmount(5, []int64{0, 0}); parts[0] != 0 || parts[1] != 0 {
		t.Fatalf("no weight: %v", parts)
	}
	if roundUp(0, 1000) != 0 || roundUp(1, 1000) != 1000 || roundUp(1000, 1000) != 1000 || roundUp(1001, 1000) != 2000 {
		t.Fatal("roundUp")
	}
}

func TestBudgetAPI(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	var invite inviteResponse
	alex.call("POST", "/api/v1/household/invites", nil, 201, &invite)
	var samAuth authResponse
	(&client{t: t, base: httpServer.URL}).call("POST", "/api/v1/auth/register", map[string]string{"username": "sam", "password": "password-2", "displayName": "Sam", "inviteCode": invite.Code}, 201, &samAuth)
	sam := &client{t: t, base: httpServer.URL, token: samAuth.Token}
	alex.call("POST", "/api/v1/household/invites", nil, 201, &invite)
	var kidAuth authResponse
	(&client{t: t, base: httpServer.URL}).call("POST", "/api/v1/auth/register", map[string]string{"username": "kid", "password": "password-3", "displayName": "Kid", "inviteCode": invite.Code}, 201, &kidAuth)
	kid := &client{t: t, base: httpServer.URL, token: kidAuth.Token}

	// --- Nobody sees the budget until an admin allows it. ---
	alex.call("GET", "/api/v1/budget/months", nil, 403, nil)
	var me meResponse
	alex.call("GET", "/api/v1/me", nil, 200, &me)
	alexID := me.User.ID.Hex()
	samID := samAuth.User.ID.Hex()
	sam.call("PATCH", "/api/v1/admin/users/"+alexID, map[string]bool{"canSeeBudget": true}, 403, nil)
	alex.call("PATCH", "/api/v1/admin/users/"+alexID, map[string]any{}, 400, nil)
	var updated store.User
	alex.call("PATCH", "/api/v1/admin/users/"+alexID, map[string]bool{"canSeeBudget": true}, 200, &updated)
	if !updated.CanSeeBudget || !updated.IsAdmin {
		t.Fatalf("budget flag: %+v", updated)
	}
	alex.call("PATCH", "/api/v1/admin/users/"+samID, map[string]bool{"canSeeBudget": true}, 200, nil)
	sam.call("GET", "/api/v1/me", nil, 200, &me)
	if !me.User.CanSeeBudget {
		t.Fatal("me must show canSeeBudget")
	}
	kid.call("GET", "/api/v1/budget/months", nil, 403, nil)

	// --- First month: the two budget users, 50/50, no lines. ---
	var list []budgetSummary
	alex.call("GET", "/api/v1/budget/months", nil, 200, &list)
	if len(list) != 0 {
		t.Fatalf("no months yet: %+v", list)
	}
	var first budgetMonthView
	alex.call("POST", "/api/v1/budget/months", map[string]string{"month": "2026-03"}, 201, &first)
	if first.Month != "2026-03" || len(first.Members) != 2 || first.Members[0].Percent+first.Members[1].Percent != 100 || len(first.Lines) != 0 {
		t.Fatalf("first month: %+v", first)
	}
	if first.Members[0].DisplayName == "" {
		t.Fatalf("names: %+v", first.Members)
	}
	alex.call("POST", "/api/v1/budget/months", map[string]string{"month": "2026-03"}, 409, nil)
	alex.call("POST", "/api/v1/budget/months", map[string]string{"month": "2026-13"}, 400, nil)
	alex.call("POST", "/api/v1/budget/months", map[string]string{"copyFrom": "2025-01"}, 404, nil)

	// --- Fill it. ---
	members := []map[string]any{
		{"userId": first.Members[0].UserID, "percent": 60, "salary": 250000, "extra": 2000},
		{"userId": first.Members[1].UserID, "percent": 40, "salary": 180000},
	}
	lines := []map[string]any{
		{"name": "Rent", "amount": 90000, "payment": "transfer"},
		{"name": "Groceries", "amount": 40000, "split": "equal", "payment": "card"},
		{"name": "Insurance", "amount": 24000, "every": 12, "payment": "savings"},
	}
	update := map[string]any{"members": members, "lines": lines, "note": "made-up month", "updatedAt": first.UpdatedAt}
	var saved budgetMonthView
	sam.call("PUT", "/api/v1/budget/months/2026-03", update, 200, &saved)
	if len(saved.Lines) != 3 || saved.Lines[0].ID == "" || saved.Lines[0].Every != 1 || saved.Lines[0].Split != store.SplitRatio {
		t.Fatalf("defaults: %+v", saved.Lines)
	}
	// Rent 90000 + groceries 40000 + insurance 2000 a month.
	if saved.Results.Total != 132000 || saved.Results.Card != 40000 || saved.Results.Savings != 2000 {
		t.Fatalf("totals: %+v", saved.Results)
	}
	// First: 54000 + 20000 + 1200 = 75200 → 76000 + 2000 extra.
	if result := saved.Results.Members[0]; result.Share != 75200 || result.Transfer != 78000 || result.Left != 172000 {
		t.Fatalf("first member: %+v", result)
	}
	if saved.UpdatedBy != samAuth.User.ID {
		t.Fatalf("updatedBy: %v", saved.UpdatedBy)
	}

	// A save based on the old version is refused.
	alex.call("PUT", "/api/v1/budget/months/2026-03", update, 409, nil)

	// --- Validation. ---
	bad := func(change func(body map[string]any)) {
		t.Helper()
		body := map[string]any{"members": members, "lines": lines, "updatedAt": saved.UpdatedAt}
		change(body)
		alex.call("PUT", "/api/v1/budget/months/2026-03", body, 400, nil)
	}
	bad(func(body map[string]any) {
		body["members"] = []map[string]any{{"userId": first.Members[0].UserID, "percent": 60}, {"userId": first.Members[1].UserID, "percent": 30}}
	})
	bad(func(body map[string]any) {
		body["members"] = []map[string]any{{"userId": kidAuth.User.ID, "percent": 100}}
	})
	bad(func(body map[string]any) {
		body["members"] = []map[string]any{{"userId": first.Members[0].UserID, "percent": 50}, {"userId": first.Members[0].UserID, "percent": 50}}
	})
	bad(func(body map[string]any) { body["lines"] = []map[string]any{{"name": "", "amount": 1}} })
	bad(func(body map[string]any) { body["lines"] = []map[string]any{{"name": "X", "amount": -1}} })
	bad(func(body map[string]any) { body["lines"] = []map[string]any{{"name": "X", "amount": 1, "every": 25}} })
	bad(func(body map[string]any) {
		body["lines"] = []map[string]any{{"name": "X", "amount": 1, "split": "half"}}
	})
	bad(func(body map[string]any) {
		body["lines"] = []map[string]any{{"name": "X", "amount": 1, "payment": "cash"}}
	})
	bad(func(body map[string]any) {
		body["lines"] = []map[string]any{{"id": "a", "name": "X"}, {"id": "a", "name": "Y"}}
	})
	alex.call("PUT", "/api/v1/budget/months/2026-04", map[string]any{"updatedAt": time.Now()}, 404, nil)

	// --- Next month: a copy, with the extras back to 0. ---
	var next budgetMonthView
	alex.call("POST", "/api/v1/budget/months", map[string]string{}, 201, &next)
	if next.Month != "2026-04" || len(next.Lines) != 3 || next.Lines[0].ID != saved.Lines[0].ID || next.Members[0].Percent != 60 ||
		next.Members[0].Salary != 250000 || next.Members[0].Extra != 0 || next.Note != "" {
		t.Fatalf("copied month: %+v", next)
	}
	alex.call("GET", "/api/v1/budget/months", nil, 200, &list)
	if len(list) != 2 || list[0].Month != "2026-04" || list[1].Members[0].Transfer != 78000 || list[0].Members[0].Transfer != 76000 {
		t.Fatalf("history: %+v", list)
	}
	var fetched budgetMonthView
	sam.call("GET", "/api/v1/budget/months/2026-03", nil, 200, &fetched)
	if fetched.Note != "made-up month" {
		t.Fatalf("fetched: %+v", fetched)
	}
	sam.call("GET", "/api/v1/budget/months/bad", nil, 404, nil)

	// --- Delete. ---
	alex.call("DELETE", "/api/v1/budget/months/2026-04", nil, 204, nil)
	alex.call("DELETE", "/api/v1/budget/months/2026-04", nil, 404, nil)
	alex.call("GET", "/api/v1/budget/months/2026-04", nil, 404, nil)

	// --- The flag can be removed again. ---
	alex.call("PATCH", "/api/v1/admin/users/"+samID, map[string]bool{"canSeeBudget": false}, 200, nil)
	sam.call("GET", "/api/v1/budget/months", nil, 403, nil)
}
