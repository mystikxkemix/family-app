package api

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"familyapp/internal/auth"
	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type tripTest struct {
	t      *testing.T
	server *Server
	base   string
	alex   *client
}

func newTripTest(t *testing.T) tripTest {
	t.Helper()
	server, httpServer := newTestServer(t)
	// The scenarios make more calls than the per IP limit allows.
	server.requestLimiter = auth.NewLimiter(100000, 100000)
	return tripTest{t, server, httpServer.URL, signUp(t, server, httpServer.URL)}
}

// partner adds a second member to the household.
func (tt tripTest) partner() (*client, bson.ObjectID) {
	var invite inviteResponse
	tt.alex.call("POST", "/api/v1/household/invites", nil, 201, &invite)
	var answer authResponse
	(&client{t: tt.t, base: tt.base}).call("POST", "/api/v1/auth/register",
		map[string]string{"username": "sam", "password": "password-2", "displayName": "Sam", "inviteCode": invite.Code}, 201, &answer)
	return &client{t: tt.t, base: tt.base, token: answer.Token}, answer.User.ID
}

// detail makes a call that answers the whole trip.
func (tt tripTest) detail(method, path string, body any, status int) tripDetail {
	tt.t.Helper()
	var result tripDetail
	tt.alex.call(method, "/api/v1/trips"+path, body, status, &result)
	return result
}

// refused makes a call that must fail with an error code.
func (tt tripTest) refused(method, path string, body any, status int, code string) {
	tt.t.Helper()
	var result map[string]any
	tt.alex.call(method, "/api/v1/trips"+path, body, status, &result)
	if result["code"] != code {
		tt.t.Fatalf("%s %s %v: want code %s, got %v", method, path, body, code, result)
	}
}

type object = map[string]any

func gapKinds(gaps []tripGap) string {
	kinds := []string{}
	for _, gap := range gaps {
		kinds = append(kinds, gap.Kind)
	}
	return strings.Join(kinds, " ")
}

func TestTripLifecycle(t *testing.T) {
	tt := newTripTest(t)
	me := func() bson.ObjectID {
		var answer meResponse
		tt.alex.call("GET", "/api/v1/me", nil, 200, &answer)
		return answer.User.ID
	}()

	idea := tt.detail("POST", "", object{"name": " Portugal ", "emoji": "🇵🇹", "duration": "10 days", "months": []int{9, 5, 9},
		"links": []object{{"label": "Guide", "url": "https://example.com/guide"}}}, 201)
	trip := idea.Trip
	if trip.Name != "Portugal" || trip.Status != store.TripStatusIdea || trip.Travellers != 2 || trip.Currency != "EUR" ||
		trip.ExchangeRate != 1 || len(trip.Months) != 2 || trip.Months[0] != 5 || trip.CreatedBy != me ||
		len(trip.InterestedUserIDs) != 1 || trip.BudgetCents != nil || trip.EndDate != "" {
		t.Fatalf("new trip: %+v", trip)
	}
	if idea.Stops == nil || idea.Legs == nil || idea.Options == nil || idea.Sights == nil || idea.Tasks == nil ||
		idea.Expenses == nil || idea.Missing == nil || idea.Budget.Lines == nil || idea.Budget.Settlement == nil {
		t.Fatalf("lists must never be null: %+v", idea)
	}
	path := "/" + trip.ID.Hex()

	tt.refused("PATCH", path, object{"status": "planned"}, 400, "start_date_required")
	tt.refused("POST", "", object{"name": "X", "status": "planned"}, 400, "start_date_required")

	porto := tt.detail("POST", path+"/stops", object{"name": "Porto", "nights": 3}, 201).Stops[0]
	two := tt.detail("POST", path+"/stops", object{"name": "Lisbon", "nights": 4, "lat": 38.7, "lon": -9.1}, 201)
	lisbon := two.Stops[1]
	portoID, lisbonID := porto.ID.Hex(), lisbon.ID.Hex()
	if porto.Lat != nil || lisbon.Position != 2 || two.Trip.Nights != 7 || porto.ArriveDate != "" || len(two.Legs) != 3 || len(two.Missing) != 0 {
		t.Fatalf("idea with stops: %+v", two)
	}

	planned := tt.detail("PATCH", path, object{"status": "planned", "startDate": "2030-05-30", "homeCity": "Lyon"}, 200)
	if planned.Trip.EndDate != "2030-06-06" || planned.Stops[1].ArriveDate != "2030-06-02" || planned.Stops[1].LeaveDate != "2030-06-06" {
		t.Fatalf("dates: %+v %+v", planned.Trip, planned.Stops)
	}
	first := planned.Legs[0]
	if first.Key != "home_"+portoID || first.FromStopID != "" || first.FromName != "Lyon" || first.Date != "2030-05-30" ||
		planned.Legs[1].Date != "2030-06-02" || planned.Legs[2].Key != lisbonID+"_home" || planned.Legs[2].Date != "2030-06-06" {
		t.Fatalf("legs: %+v", planned.Legs)
	}
	if got := gapKinds(planned.Missing); got != "transport stay transport stay transport" {
		t.Fatalf("missing: %s", got)
	}

	// Transport and stays, one choice per slot.
	flight := tt.detail("POST", path+"/options", object{"kind": "transport", "fromStopId": "", "toStopId": portoID,
		"name": "Flight", "mode": "plane", "priceCents": 20000, "departTime": "09:30"}, 201).Options[0]
	hotelA := object{"kind": "stay", "stopId": portoID, "name": "Hotel A", "priceCents": 30000}
	hotelB := object{"kind": "stay", "stopId": portoID, "name": "Hotel B", "priceCents": 24000, "cancelBy": "2030-05-20"}
	tt.detail("POST", path+"/options", hotelA, 201)
	detail := tt.detail("POST", path+"/options", hotelB, 201)
	a, b := detail.Options[1], detail.Options[2]
	if a.Status != store.TripOptionOpen || a.Mode != "" || len(a.InterestedUserIDs) != 0 {
		t.Fatalf("stay defaults: %+v", a)
	}
	optionPath := func(id bson.ObjectID) string { return path + "/options/" + id.Hex() }
	tt.detail("PATCH", optionPath(a.ID), object{"status": "chosen", "interested": true}, 200)
	detail = tt.detail("PATCH", optionPath(b.ID), object{"status": "chosen"}, 200)
	if detail.Options[1].Status != store.TripOptionOpen || detail.Options[2].Status != store.TripOptionChosen || len(detail.Options[1].InterestedUserIDs) != 1 {
		t.Fatalf("one choice per stay: %+v", detail.Options)
	}
	tt.detail("PATCH", optionPath(b.ID), object{"status": "booked", "reference": "ABC"}, 200)
	tt.refused("PATCH", optionPath(a.ID), object{"status": "chosen"}, 409, "slot_booked")
	tt.refused("POST", path+"/options", object{"kind": "stay", "stopId": portoID, "name": "C", "status": "booked"}, 409, "slot_booked")
	// The booked one can still be edited, and a refusal created nothing.
	detail = tt.detail("PATCH", optionPath(b.ID), object{"status": "booked", "kind": "stay", "stopId": portoID}, 200)
	if len(detail.Options) != 3 {
		t.Fatalf("options: %+v", detail.Options)
	}
	detail = tt.detail("PATCH", optionPath(flight.ID), object{"status": "booked"}, 200)
	if detail.Legs[0].SelectedOptionID == nil || *detail.Legs[0].SelectedOptionID != flight.ID || detail.Legs[0].OptionCount != 1 {
		t.Fatalf("selected leg: %+v", detail.Legs[0])
	}
	detail = tt.detail("PATCH", optionPath(flight.ID), object{"clear": []string{"priceCents"}}, 200)
	if detail.Options[0].PriceCents != nil || detail.Options[0].DepartTime != "09:30" {
		t.Fatalf("clear: %+v", detail.Options[0])
	}
	tt.detail("PATCH", optionPath(flight.ID), object{"priceCents": 20000, "departTime": ""}, 200)

	// Sights.
	sight := object{"name": "Tower", "stopId": portoID, "date": "2030-05-31", "time": "10:00", "needsBooking": true, "priceCents": 3000}
	detail = tt.detail("POST", path+"/sights", sight, 201)
	tower := detail.Sights[0]
	if tower.Category != "sight" || !strings.Contains(gapKinds(detail.Missing), "booking") {
		t.Fatalf("sight: %+v %+v", tower, detail.Missing)
	}
	tt.refused("POST", path+"/sights", object{"name": "Late", "date": "2030-06-07"}, 400, "date_outside_trip")
	tt.refused("PATCH", path+"/sights/"+tower.ID.Hex(), object{"date": "2030-05-29"}, 400, "date_outside_trip")

	// Moving the start date moves the sights.
	detail = tt.detail("PATCH", path, object{"startDate": "2030-07-01"}, 200)
	if detail.Sights[0].Date != "2030-07-02" || strings.Contains(gapKinds(detail.Missing), "sightDate") {
		t.Fatalf("shift: %+v %+v", detail.Sights, detail.Missing)
	}

	// A new order keeps the dates of the sights, and orphans the flight.
	order := path + "/stops/order"
	tt.refused("PUT", order, object{"ids": []string{portoID}}, 400, "bad_request")
	tt.refused("PUT", order, object{"ids": []string{portoID, portoID}}, 400, "bad_request")
	detail = tt.detail("PUT", order, object{"ids": []string{lisbonID, portoID}}, 200)
	if detail.Stops[0].ID != lisbon.ID || detail.Stops[1].ArriveDate != "2030-07-05" || detail.Sights[0].Date != "2030-07-02" {
		t.Fatalf("order: %+v", detail.Stops)
	}
	if !strings.Contains(gapKinds(detail.Missing), "sightDate") || detail.Legs[0].SelectedOptionID != nil || len(detail.Options) != 3 {
		t.Fatalf("after order: %+v %+v", detail.Missing, detail.Legs)
	}
	// The booked flight is in no leg but still counts.
	if detail.Budget.BookedCents != 44000 {
		t.Fatalf("orphan booked option: %+v", detail.Budget)
	}
	// A sight left outside its stop stays editable.
	tt.detail("PATCH", path+"/sights/"+tower.ID.Hex(), object{"date": "2030-07-02", "done": true}, 200)
	tt.detail("PATCH", path+"/stops/"+portoID, object{"nights": 1}, 200)

	// Deleting a stop.
	detail = tt.detail("DELETE", path+"/stops/"+portoID, nil, 200)
	if len(detail.Stops) != 1 || detail.Stops[0].Position != 1 || len(detail.Options) != 0 || len(detail.Sights) != 1 || detail.Sights[0].StopID != "" {
		t.Fatalf("delete stop: %+v", detail)
	}

	// The list and the calendar.
	tt.detail("POST", path+"/options", object{"kind": "stay", "stopId": lisbonID, "name": "Flat", "status": "chosen", "cancelBy": "2030-06-15"}, 201)
	tt.detail("POST", "", object{"name": "Japan"}, 201)
	tt.detail("POST", "", object{"name": "Rome", "status": "done", "startDate": "2020-01-01"}, 201)
	var list []tripListItem
	tt.alex.call("GET", "/api/v1/trips", nil, 200, &list)
	if len(list) != 3 || list[0].Name != "Portugal" || list[1].Name != "Japan" || list[2].Name != "Rome" ||
		list[0].StopCount != 1 || list[0].StopNames[0] != "Lisbon" || list[0].MissingCount != 3 || list[0].EndDate != "2030-07-05" ||
		list[1].MissingCount != 0 || list[1].StopNames == nil {
		t.Fatalf("list: %+v", list)
	}
	var calendar []calendarEntry
	tt.alex.call("GET", "/api/v1/trips/calendar", nil, 200, &calendar)
	if len(calendar) != 2 || calendar[0].Kind != "cancelBy" || calendar[0].Title != "Flat" || calendar[1].Kind != "trip" ||
		calendar[1].StartDate != "2030-07-01" || calendar[1].EndDate != "2030-07-05" {
		t.Fatalf("calendar: %+v", calendar)
	}

	detail = tt.detail("PATCH", path, object{"interested": false, "budgetCents": 100000}, 200)
	if len(detail.Trip.InterestedUserIDs) != 0 || *detail.Budget.LimitCents != 100000 {
		t.Fatalf("interest and budget: %+v", detail.Trip)
	}
	detail = tt.detail("PATCH", path, object{"clear": []string{"budgetCents"}}, 200)
	if detail.Trip.BudgetCents != nil {
		t.Fatalf("clear budget: %+v", detail.Trip)
	}

	tt.alex.call("DELETE", "/api/v1/trips"+path, nil, 204, nil)
	tt.alex.call("GET", "/api/v1/trips"+path, nil, 404, nil)
	left, err := tt.server.store.TripStops().OfTrip(t.Context(), tt.householdID(), trip.ID)
	if err != nil || len(left) != 0 {
		t.Fatalf("cascade: %v %v", left, err)
	}
}

func (tt tripTest) householdID() bson.ObjectID {
	user, err := tt.server.store.UserByUsername(tt.t.Context(), "alex")
	if err != nil {
		tt.t.Fatal(err)
	}
	return user.HouseholdID
}

func TestTripTasksExpensesAndMembers(t *testing.T) {
	tt := newTripTest(t)
	sam, samID := tt.partner()
	path := "/" + tt.detail("POST", "", object{"name": "Japan", "currency": "jpy", "exchangeRate": 0.006}, 201).Trip.ID.Hex()
	other := "/" + tt.detail("POST", "", object{"name": "Italy"}, 201).Trip.ID.Hex()

	detail := tt.detail("POST", path+"/tasks", object{"section": "papers", "text": "Passports", "assigneeId": samID.Hex()}, 201)
	passport := detail.Tasks[0]
	tt.refused("POST", path+"/tasks", object{"text": "x"}, 400, "bad_request")
	tt.refused("POST", path+"/tasks", object{"section": "papers", "text": "x", "assigneeId": bson.NewObjectID().Hex()}, 400, "bad_request")
	detail = tt.detail("PATCH", path+"/tasks/"+passport.ID.Hex(), object{"checked": true}, 200)
	if !detail.Tasks[0].Checked || detail.Tasks[0].AssigneeID != samID.Hex() || detail.Tasks[0].Position != 1 {
		t.Fatalf("task: %+v", detail.Tasks)
	}

	// Copy: folded compare, by section, unchecked and for nobody.
	tt.detail("POST", path+"/tasks", object{"section": "luggage", "text": "Adaptor"}, 201)
	tt.detail("POST", path+"/tasks", object{"section": "home", "text": "Water the plants"}, 201)
	tt.detail("POST", other+"/tasks", object{"section": "papers", "text": "  PASSPORTS "}, 201)
	copied := tt.detail("POST", other+"/tasks/copy", object{"fromTripId": path[1:], "sections": []string{"papers", "luggage"}}, 201)
	if len(copied.Tasks) != 2 || copied.Tasks[1].Text != "Adaptor" || copied.Tasks[1].Checked || copied.Tasks[1].Position != 2 {
		t.Fatalf("copy: %+v", copied.Tasks)
	}
	tt.refused("POST", other+"/tasks/copy", object{"fromTripId": path[1:]}, 400, "bad_request")

	// Expenses and settlement.
	detail = tt.detail("POST", path+"/expenses", object{"label": "Dinner", "category": "food", "amountCents": 1000000, "currency": "JPY", "date": "2030-01-02"}, 201)
	dinner := detail.Expenses[0]
	if dinner.Rate != 0.006 || dinner.AmountEurCents != 6000 || dinner.PaidBy.IsZero() {
		t.Fatalf("expense: %+v", dinner)
	}
	detail = tt.detail("POST", path+"/expenses", object{"amountCents": 1001, "paidBy": samID.Hex()}, 201)
	budget := detail.Budget
	if budget.SpentCents != 7001 || len(budget.SpentByUser) != 2 || len(budget.Settlement) != 1 ||
		budget.Settlement[0].FromUserID != samID || budget.Settlement[0].Cents != 2499 {
		t.Fatalf("settlement: %+v", budget)
	}
	tt.refused("POST", path+"/expenses", object{"amountCents": 5, "currency": "USD"}, 400, "bad_request")
	tt.refused("POST", path+"/expenses", object{"amountCents": 0}, 400, "bad_request")
	tt.refused("POST", path+"/expenses", object{"label": "x"}, 400, "bad_request")
	tt.refused("POST", path+"/expenses", object{"amountCents": 5, "paidBy": bson.NewObjectID().Hex()}, 400, "bad_request")
	// The rate stays when the trip rate changes and the currency does not.
	tt.detail("PATCH", path, object{"exchangeRate": 0.007}, 200)
	expense := path + "/expenses/" + dinner.ID.Hex()
	detail = tt.detail("PATCH", expense, object{"currency": "JPY", "amountCents": 2000000}, 200)
	if detail.Expenses[1].AmountEurCents != 12000 && detail.Expenses[0].AmountEurCents != 12000 {
		t.Fatalf("stored rate: %+v", detail.Expenses)
	}
	tt.detail("PATCH", expense, object{"currency": "EUR"}, 200)

	// Hearts, then the partner leaves.
	detail = tt.detail("POST", path+"/sights", object{"name": "Temple"}, 201)
	temple := detail.Sights[0]
	sam.call("PATCH", "/api/v1/trips"+path+"/sights/"+temple.ID.Hex(), object{"interested": true}, 200, nil)
	sam.call("PATCH", "/api/v1/trips"+path, object{"interested": true}, 200, nil)
	sam.call("POST", "/api/v1/trips"+path+"/options", object{"kind": "transport", "name": "x"}, 400, nil)
	stop := tt.detail("POST", path+"/stops", object{"name": "Kyoto"}, 201).Stops[0]
	sam.call("POST", "/api/v1/trips"+path+"/options", object{"kind": "stay", "stopId": stop.ID.Hex(), "name": "Inn", "interested": true}, 201, nil)

	if err := tt.server.store.DeleteUser(t.Context(), samID); err != nil {
		t.Fatal(err)
	}
	detail = tt.detail("GET", path, nil, 200)
	if len(detail.Trip.InterestedUserIDs) != 1 || len(detail.Sights[0].InterestedUserIDs) != 0 ||
		len(detail.Options[0].InterestedUserIDs) != 0 || detail.Tasks[0].AssigneeID != "" {
		t.Fatalf("after delete user: %+v", detail)
	}
	paidBySam := false
	for _, entry := range detail.Expenses {
		paidBySam = paidBySam || entry.PaidBy == samID
		if entry.PaidBy == samID {
			// A former member stays the payer when the entry is edited.
			tt.detail("PATCH", path+"/expenses/"+entry.ID.Hex(), object{"label": "Old", "paidBy": samID.Hex()}, 200)
		}
	}
	if !paidBySam || len(detail.Budget.Settlement) != 0 {
		t.Fatalf("expenses keep paidBy: %+v", detail.Expenses)
	}
}

func TestTripHouseholdIsolation(t *testing.T) {
	tt := newTripTest(t)
	detail := tt.detail("POST", "", object{"name": "Secret", "status": "planned", "startDate": "2030-01-01"}, 201)
	path := "/" + detail.Trip.ID.Hex()
	stop := tt.detail("POST", path+"/stops", object{"name": "Nice", "nights": 1}, 201).Stops[0]
	option := tt.detail("POST", path+"/options", object{"kind": "stay", "stopId": stop.ID.Hex(), "name": "Inn"}, 201).Options[0]
	sight := tt.detail("POST", path+"/sights", object{"name": "Beach"}, 201).Sights[0]
	task := tt.detail("POST", path+"/tasks", object{"section": "home", "text": "Keys"}, 201).Tasks[0]
	expense := tt.detail("POST", path+"/expenses", object{"amountCents": 100}, 201).Expenses[0]

	stranger := strangerClient(t, tt.server, tt.base)
	calls := []struct {
		method, path string
		body         any
	}{
		{"GET", "", nil}, {"PATCH", "", object{"name": "x"}}, {"DELETE", "", nil},
		{"POST", "/stops", object{"name": "x"}}, {"PUT", "/stops/order", object{"ids": []string{stop.ID.Hex()}}},
		{"PATCH", "/stops/" + stop.ID.Hex(), object{"name": "x"}}, {"DELETE", "/stops/" + stop.ID.Hex(), nil},
		{"POST", "/options", object{"kind": "stay", "stopId": stop.ID.Hex(), "name": "x"}},
		{"PATCH", "/options/" + option.ID.Hex(), object{"name": "x"}}, {"DELETE", "/options/" + option.ID.Hex(), nil},
		{"POST", "/sights", object{"name": "x"}},
		{"PATCH", "/sights/" + sight.ID.Hex(), object{"name": "x"}}, {"DELETE", "/sights/" + sight.ID.Hex(), nil},
		{"POST", "/tasks", object{"section": "home", "text": "x"}},
		{"POST", "/tasks/copy", object{"fromTripId": detail.Trip.ID.Hex(), "sections": []string{"home"}}},
		{"PATCH", "/tasks/" + task.ID.Hex(), object{"text": "x"}}, {"DELETE", "/tasks/" + task.ID.Hex(), nil},
		{"POST", "/expenses", object{"amountCents": 1}},
		{"PATCH", "/expenses/" + expense.ID.Hex(), object{"label": "x"}}, {"DELETE", "/expenses/" + expense.ID.Hex(), nil},
	}
	for _, call := range calls {
		stranger.call(call.method, "/api/v1/trips"+path+call.path, call.body, 404, nil)
	}
	for _, path := range []string{"/api/v1/trips", "/api/v1/trips/calendar"} {
		var entries []any
		stranger.call("GET", path, nil, 200, &entries)
		if len(entries) != 0 {
			t.Fatalf("%s leaks: %v", path, entries)
		}
	}
	// A stranger cannot use our trip or our stop from their own trip.
	var theirs tripDetail
	stranger.call("POST", "/api/v1/trips", object{"name": "Theirs"}, 201, &theirs)
	own := "/api/v1/trips/" + theirs.Trip.ID.Hex()
	stranger.call("POST", own+"/tasks/copy", object{"fromTripId": detail.Trip.ID.Hex(), "sections": []string{"home"}}, 404, nil)
	stranger.call("POST", own+"/options", object{"kind": "stay", "stopId": stop.ID.Hex(), "name": "x"}, 400, nil)
	stranger.call("POST", own+"/sights", object{"stopId": stop.ID.Hex(), "name": "x"}, 400, nil)
	stranger.call("DELETE", own+"/sights/"+sight.ID.Hex(), nil, 404, nil)

	after := tt.detail("GET", path, nil, 200)
	if len(after.Stops) != 1 || len(after.Options) != 1 || len(after.Sights) != 1 || len(after.Tasks) != 1 || len(after.Expenses) != 1 || after.Trip.Name != "Secret" {
		t.Fatalf("changed by a stranger: %+v", after)
	}
	(&client{t: t, base: tt.base}).call("GET", "/api/v1/trips", nil, 401, nil)
}

func TestTripValidation(t *testing.T) {
	tt := newTripTest(t)
	path := "/" + tt.detail("POST", "", object{"name": "Trip"}, 201).Trip.ID.Hex()
	stop := tt.detail("POST", path+"/stops", object{"name": "Nice"}, 201).Stops[0]
	id := stop.ID.Hex()
	for _, body := range []object{
		{}, {"name": strings.Repeat("x", 81)}, {"name": "x", "travellers": 0}, {"name": "x", "travellers": 21},
		{"name": "x", "months": []int{13}}, {"name": "x", "startDate": "2030-2-1"}, {"name": "x", "startDate": "2030-02-30"},
		{"name": "x", "currency": "euros"}, {"name": "x", "exchangeRate": 0}, {"name": "x", "budgetCents": -1},
		{"name": "x", "status": "maybe"}, {"name": "x", "imageUrl": "javascript:alert(1)"},
		{"name": "x", "links": []object{{"label": "no url"}}}, {"name": "x", "clear": []string{"name"}},
		{"name": "x", "nights": 3}, {"name": "x", "endDate": "2030-01-01"},
	} {
		tt.refused("POST", "", body, 400, "bad_request")
	}
	for _, check := range []struct {
		path string
		body object
	}{
		{"/stops", object{"name": "x", "nights": 61}},
		{"/stops", object{"name": "x", "lat": 91}},
		{"/options", object{"name": "x"}},
		{"/options", object{"kind": "stay", "name": "x"}},
		{"/options", object{"kind": "stay", "stopId": id, "name": "x", "mode": "plane"}},
		{"/options", object{"kind": "stay", "stopId": id, "toStopId": id, "name": "x"}},
		{"/options", object{"kind": "transport", "name": "x"}},
		{"/options", object{"kind": "transport", "toStopId": bson.NewObjectID().Hex(), "name": "x"}},
		{"/options", object{"kind": "transport", "toStopId": id, "stopId": id, "name": "x"}},
		{"/options", object{"kind": "transport", "toStopId": id, "name": "x", "departTime": "9:30"}},
		{"/sights", object{"name": "x", "category": "bar"}},
		{"/sights", object{"name": "x", "time": "25:00"}},
		{"/sights", object{"name": "x", "clear": []string{"date"}}},
		{"/sights", object{"name": "x", "priceCents": 1, "clear": []string{"priceCents"}}},
		{"/tasks", object{"section": "other", "text": "x"}},
	} {
		tt.refused("POST", path+check.path, check.body, 400, "bad_request")
	}
	option := tt.detail("POST", path+"/options", object{"kind": "transport", "toStopId": id, "name": "Train"}, 201).Options[0]
	if option.Mode != "other" {
		t.Fatalf("default mode: %+v", option)
	}
	for _, body := range []object{{"kind": "stay"}, {"toStopId": ""}, {"name": ""}} {
		tt.refused("PATCH", path+"/options/"+option.ID.Hex(), body, 400, "bad_request")
	}
	tt.refused("PATCH", path+"/stops/nope", object{"name": "x"}, 404, "not_found")
	tt.refused("DELETE", path+"/options/"+bson.NewObjectID().Hex(), nil, 404, "not_found")

	// A change below the trip moves its "updated" date.
	before := tt.detail("GET", path, nil, 200).Trip.UpdatedAt
	time.Sleep(5 * time.Millisecond)
	if after := tt.detail("DELETE", path+"/options/"+option.ID.Hex(), nil, 200).Trip.UpdatedAt; !after.After(before) {
		t.Fatalf("updatedAt: %v %v", before, after)
	}

	for i := 1; i < maxTripStops; i++ {
		tt.detail("POST", path+"/stops", object{"name": "Stop"}, 201)
	}
	tt.refused("POST", path+"/stops", object{"name": "One too many"}, 400, "bad_request")

	// Same answer for a cookie client without the CSRF header.
	request, _ := http.NewRequest("POST", tt.base+"/api/v1/trips", bytes.NewReader([]byte(`{"name":"x"}`)))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	if response.StatusCode != 401 {
		t.Fatalf("no login: %d", response.StatusCode)
	}
}
