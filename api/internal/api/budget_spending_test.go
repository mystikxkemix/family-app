package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// All amounts and labels here are made up.

func TestComputeSpending(t *testing.T) {
	month := store.BudgetMonth{Lines: []store.BudgetLine{
		{ID: "food", Amount: 60000, Every: 1, Payment: store.PaymentCard},
		// Paid every 6 months: compared with the monthly part (10000).
		{ID: "clothes", Amount: 60000, Every: 6, Payment: store.PaymentCard},
		{ID: "rent", Amount: 90000, Every: 1, Payment: store.PaymentTransfer},
	}}
	results := computeBudget(month)
	sums := store.BudgetSpending{ByLine: map[string]int64{"food": 41000, "rent": 500, "": 2500, "gone": 100}, Count: 7}
	spending := computeSpending(month, results, sums)
	if spending.Lines["food"] != 41000 || spending.Lines["clothes"] != 0 || len(spending.Lines) != 2 {
		t.Fatalf("lines: %+v", spending.Lines)
	}
	// Rent (not tracked), no line and a deleted line all count in "Other".
	if spending.Other != 3100 || spending.Total != 44100 || spending.Planned != 70000 || spending.Count != 7 {
		t.Fatalf("spending: %+v", spending)
	}
}

func TestBudgetSpendingAPI(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex := signUp(t, server, httpServer.URL)
	var me meResponse
	alex.call("GET", "/api/v1/me", nil, 200, &me)
	alex.call("PATCH", "/api/v1/admin/users/"+me.User.ID.Hex(), map[string]bool{"canSeeBudget": true}, 200, nil)
	var invite inviteResponse
	alex.call("POST", "/api/v1/household/invites", nil, 201, &invite)
	var kidAuth authResponse
	(&client{t: t, base: httpServer.URL}).call("POST", "/api/v1/auth/register", map[string]string{"username": "kid", "password": "password-3", "displayName": "Kid", "inviteCode": invite.Code}, 201, &kidAuth)
	kid := &client{t: t, base: httpServer.URL, token: kidAuth.Token}

	const base = "/api/v1/budget/months/2027-01"
	alex.call("POST", base+"/expenses", map[string]any{"amount": 100, "date": "2027-01-02"}, 404, nil)
	var month budgetMonthView
	alex.call("POST", "/api/v1/budget/months", map[string]string{"month": "2027-01"}, 201, &month)
	lines := []map[string]any{
		{"name": "Food", "amount": 60000, "payment": "card"},
		{"name": "Fuel", "amount": 20000, "payment": "card"},
		{"name": "Loan", "amount": 90000, "payment": "transfer"},
	}
	members := []map[string]any{{"userId": me.User.ID, "percent": 100}}
	alex.call("PUT", base, map[string]any{"members": members, "lines": lines, "updatedAt": month.UpdatedAt}, 200, &month)
	food, fuel, loan := month.Lines[0].ID, month.Lines[1].ID, month.Lines[2].ID
	if spending := month.Results.Spending; spending.Planned != 80000 || len(spending.Lines) != 2 || spending.Total != 0 || spending.Count != 0 {
		t.Fatalf("empty spending: %+v", spending)
	}

	// --- Add. ---
	add := func(body map[string]any) budgetExpenseView {
		t.Helper()
		var expense budgetExpenseView
		alex.call("POST", base+"/expenses", body, 201, &expense)
		return expense
	}
	market := add(map[string]any{"lineId": food, "amount": 41000, "date": "2027-01-14", "label": "  Market  "})
	if market.Label != "Market" || market.CreatedByName == "" || market.CreatedBy != me.User.ID || market.Month != "2027-01" {
		t.Fatalf("created: %+v", market)
	}
	add(map[string]any{"lineId": food, "amount": 25000, "date": "2027-01-20"})
	add(map[string]any{"lineId": fuel, "amount": 5000, "date": "2027-01-03"})
	add(map[string]any{"lineId": "", "amount": 2500, "date": "2027-01-31", "label": "Gift"})
	add(map[string]any{"lineId": loan, "amount": 700, "date": "2027-01-01"})

	// --- Validation. ---
	for _, body := range []map[string]any{
		{"lineId": food, "amount": 0, "date": "2027-01-14"},
		{"lineId": food, "amount": -5, "date": "2027-01-14"},
		{"lineId": food, "amount": maxAmount + 1, "date": "2027-01-14"},
		{"lineId": food, "amount": 100, "date": "2027-02-01"},
		{"lineId": food, "amount": 100, "date": "2027-01-32"},
		{"lineId": food, "amount": 100, "date": "14/01/2027"},
		{"lineId": food, "amount": 100},
		{"lineId": "nope", "amount": 100, "date": "2027-01-14"},
		{"lineId": food, "amount": 100, "date": "2027-01-14", "label": strings.Repeat("x", 101)},
		{"lineId": food, "amount": 100, "date": "2027-01-14", "extra": true},
	} {
		alex.call("POST", base+"/expenses", body, 400, nil)
	}
	var february budgetMonthView
	alex.call("POST", "/api/v1/budget/months", map[string]string{"month": "2027-02"}, 201, &february)
	alex.call("POST", "/api/v1/budget/months/2027-02/expenses", map[string]any{"amount": 100, "date": "2027-02-30"}, 400, nil)

	// --- List: newest date first, with filters. ---
	var list []budgetExpenseView
	alex.call("GET", base+"/expenses", nil, 200, &list)
	if len(list) != 5 || list[0].Date != "2027-01-31" || list[4].Date != "2027-01-01" {
		t.Fatalf("list: %+v", list)
	}
	alex.call("GET", base+"/expenses?line="+food, nil, 200, &list)
	if len(list) != 2 || list[0].Amount != 25000 || list[1].ID != market.ID {
		t.Fatalf("food: %+v", list)
	}
	// "Other": no line, and the loan line (transfer lines do not track spending).
	alex.call("GET", base+"/expenses?line=other", nil, 200, &list)
	if len(list) != 2 || list[0].Amount != 2500 || list[1].Amount != 700 {
		t.Fatalf("other: %+v", list)
	}

	// --- Sums in the month. ---
	alex.call("GET", base, nil, 200, &month)
	spending := month.Results.Spending
	if spending.Lines[food] != 66000 || spending.Lines[fuel] != 5000 || spending.Other != 3200 || spending.Total != 74200 ||
		spending.Planned != 80000 || spending.Count != 5 {
		t.Fatalf("spending: %+v", spending)
	}

	// --- Edit, then delete. ---
	var edited budgetExpenseView
	alex.call("PATCH", base+"/expenses/"+market.ID.Hex(), map[string]any{"amount": 40000, "label": "Big market"}, 200, &edited)
	if edited.Amount != 40000 || edited.Label != "Big market" || edited.Date != "2027-01-14" || edited.LineID != food || !edited.UpdatedAt.After(market.CreatedAt.Add(-1)) {
		t.Fatalf("edited: %+v", edited)
	}
	alex.call("PATCH", base+"/expenses/"+market.ID.Hex(), map[string]any{"date": "2027-03-01"}, 400, nil)
	alex.call("PATCH", base+"/expenses/"+market.ID.Hex(), map[string]any{"lineId": "nope"}, 400, nil)
	alex.call("PATCH", "/api/v1/budget/months/2027-02/expenses/"+market.ID.Hex(), map[string]any{"amount": 1}, 404, nil)
	alex.call("PATCH", base+"/expenses/bad", map[string]any{"amount": 1}, 404, nil)
	alex.call("DELETE", base+"/expenses/"+market.ID.Hex(), nil, 204, nil)
	alex.call("DELETE", base+"/expenses/"+market.ID.Hex(), nil, 404, nil)

	// --- A deleted line, or a line no longer paid by card, goes to "Other". ---
	var changed budgetMonthView // a new value: decoding into month would keep its old map keys
	newLines := []map[string]any{
		{"id": food, "name": "Food", "amount": 60000, "payment": "transfer"},
		{"id": loan, "name": "Loan", "amount": 90000, "payment": "transfer"},
	}
	alex.call("PUT", base, map[string]any{"members": members, "lines": newLines, "updatedAt": month.UpdatedAt}, 200, &changed)
	if spending := changed.Results.Spending; len(spending.Lines) != 0 || spending.Other != 33200 || spending.Planned != 0 || spending.Count != 4 {
		t.Fatalf("spending after line changes: %+v", spending)
	}

	// --- History list, new month, delete month. ---
	var summaries []budgetSummary
	alex.call("GET", "/api/v1/budget/months", nil, 200, &summaries)
	if len(summaries) != 2 || summaries[0].Month != "2027-02" || summaries[0].Spent != 0 || summaries[1].Spent != 33200 {
		t.Fatalf("summaries: %+v", summaries)
	}
	var march budgetMonthView
	alex.call("POST", "/api/v1/budget/months", map[string]string{"month": "2027-03", "copyFrom": "2027-01"}, 201, &march)
	if march.Results.Spending.Count != 0 {
		t.Fatalf("a new month copies no entries: %+v", march.Results.Spending)
	}
	alex.call("DELETE", base, nil, 204, nil)
	alex.call("POST", "/api/v1/budget/months", map[string]string{"month": "2027-01"}, 201, nil)
	alex.call("GET", base+"/expenses", nil, 200, &list)
	if len(list) != 0 {
		t.Fatalf("deleting a month deletes its entries: %+v", list)
	}

	// --- Access: no flag, other household. ---
	entry := add(map[string]any{"amount": 100, "date": "2027-01-05"})
	kid.call("GET", base+"/expenses", nil, 403, nil)
	kid.call("POST", base+"/expenses", map[string]any{"amount": 100, "date": "2027-01-05"}, 403, nil)
	stranger, _ := budgetStranger(t, server, httpServer.URL)
	stranger.call("GET", base+"/expenses", nil, 404, nil)
	stranger.call("POST", "/api/v1/budget/months", map[string]string{"month": "2027-01"}, 201, nil)
	stranger.call("GET", base+"/expenses", nil, 200, &list)
	if len(list) != 0 {
		t.Fatalf("stranger sees entries: %+v", list)
	}
	stranger.call("PATCH", base+"/expenses/"+entry.ID.Hex(), map[string]any{"amount": 1}, 404, nil)
	stranger.call("DELETE", base+"/expenses/"+entry.ID.Hex(), nil, 404, nil)
	alex.call("GET", base+"/expenses", nil, 200, &list)
	if len(list) != 1 || list[0].Amount != 100 {
		t.Fatalf("entry after stranger: %+v", list)
	}
}

func TestBudgetExpenseLimit(t *testing.T) {
	server, httpServer := newTestServer(t)
	alex, householdID := budgetStranger(t, server, httpServer.URL)
	alex.call("POST", "/api/v1/budget/months", map[string]string{"month": "2027-01"}, 201, nil)
	ctx := context.Background()
	for range maxExpensesPerMonth {
		expense := &store.BudgetExpense{HouseholdID: householdID, Month: "2027-01", Amount: 1, Date: "2027-01-01"}
		if err := server.store.CreateBudgetExpense(ctx, expense); err != nil {
			t.Fatal(err)
		}
	}
	alex.call("POST", "/api/v1/budget/months/2027-01/expenses", map[string]any{"amount": 1, "date": "2027-01-01"}, 400, nil)
}

// budgetStranger is a user of another household who can see its budget.
func budgetStranger(t *testing.T, server *Server, base string) (*client, bson.ObjectID) {
	t.Helper()
	ctx := context.Background()
	household := &store.Household{Name: "Other"}
	if err := server.store.CreateHousehold(ctx, household); err != nil {
		t.Fatal(err)
	}
	user := &store.User{Username: "budget-stranger", DisplayName: "Stranger", HouseholdID: household.ID, PasswordHash: "x", CanSeeBudget: true}
	if err := server.store.CreateUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	if err := server.startSession(recorder, httptest.NewRequest("POST", "/api/v1/auth/login", nil), user, 200); err != nil {
		t.Fatal(err)
	}
	var answer authResponse
	_ = json.Unmarshal(recorder.Body.Bytes(), &answer)
	return &client{t: t, base: base, token: answer.Token}, household.ID
}
