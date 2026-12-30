package api

import (
	"slices"
	"sync"
	"testing"
	"time"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func testDay(t *testing.T, value string) time.Time {
	t.Helper()
	day, err := time.Parse(dayLayout, value)
	if err != nil {
		t.Fatal(err)
	}
	return day
}

func TestChoreDates(t *testing.T) {
	daily := func(count int) store.ChoreEvery { return store.ChoreEvery{Unit: store.ChoreUnitDay, Count: count} }
	weekly := func(count, weekday int) store.ChoreEvery {
		return store.ChoreEvery{Unit: store.ChoreUnitWeek, Count: count, Weekday: weekday}
	}
	monthly := func(count, day int) store.ChoreEvery {
		return store.ChoreEvery{Unit: store.ChoreUnitMonth, Count: count, MonthDay: day}
	}
	// 2026-12-29 is a Tuesday.
	for _, test := range []struct {
		name             string
		every            store.ChoreEvery
		due, today, want string
	}{
		{"day on time", daily(1), "2026-12-29", "2026-12-29", "2026-12-30"},
		{"day late", daily(3), "2026-12-20", "2026-12-29", "2027-01-01"},
		{"day early", daily(7), "2027-01-02", "2026-12-29", "2027-01-05"},
		{"week on time", weekly(1, 2), "2026-12-29", "2026-12-29", "2027-01-05"},
		{"week late, same week", weekly(1, 2), "2026-12-29", "2026-12-31", "2027-01-05"},
		{"week 6 days late, keeps the rhythm", weekly(1, 2), "2026-12-22", "2026-12-28", "2026-12-29"},
		{"week very late, no pile up", weekly(1, 2), "2026-11-03", "2026-12-29", "2027-01-05"},
		{"week early, same week", weekly(1, 5), "2027-01-01", "2026-12-29", "2027-01-08"},
		{"week early, the week before", weekly(1, 2), "2027-01-05", "2027-01-03", "2027-01-12"},
		{"two weeks, sunday", weekly(2, 7), "2027-01-03", "2027-01-03", "2027-01-17"},
		{"week, date moved off the weekday", weekly(1, 2), "2026-12-31", "2026-12-31", "2027-01-05"},
		{"month 31 to February", monthly(1, 31), "2027-01-31", "2027-01-31", "2027-02-28"},
		{"month 31 back after February", monthly(1, 31), "2027-02-28", "2027-02-28", "2027-03-31"},
		{"month 31 to April", monthly(1, 31), "2027-03-31", "2027-03-31", "2027-04-30"},
		{"month leap year", monthly(1, 30), "2028-01-30", "2028-01-30", "2028-02-29"},
		{"month late", monthly(1, 1), "2027-02-01", "2027-03-03", "2027-04-01"},
		{"month early", monthly(1, 1), "2027-02-01", "2027-01-28", "2027-03-01"},
		{"Sunday chore done on Monday", weekly(1, 7), "2026-12-27", "2026-12-28", "2027-01-03"},
		{"every two weeks, one day late", weekly(2, 7), "2026-12-27", "2026-12-28", "2027-01-10"},
		{"end of month done on the 1st", monthly(1, 31), "2027-01-31", "2027-02-01", "2027-02-28"},
		{"two years", monthly(24, 29), "2028-02-29", "2028-02-29", "2030-02-28"},
	} {
		got := nextDue(test.every, testDay(t, test.due), testDay(t, test.today)).Format(dayLayout)
		if got != test.want {
			t.Errorf("%s: want %s, got %s", test.name, test.want, got)
		}
	}
	for _, test := range []struct {
		every       store.ChoreEvery
		today, want string
	}{
		{daily(5), "2026-12-29", "2026-12-29"},
		{weekly(3, 2), "2026-12-29", "2026-12-29"},
		{weekly(1, 1), "2026-12-29", "2027-01-04"},
		{monthly(1, 31), "2027-02-10", "2027-02-28"},
		{monthly(2, 5), "2026-12-29", "2027-01-05"},
	} {
		if got := firstDue(test.every, testDay(t, test.today)).Format(dayLayout); got != test.want {
			t.Errorf("first date of %+v from %s: want %s, got %s", test.every, test.today, test.want, got)
		}
	}
}

func TestSetRotation(t *testing.T) {
	a, b, c := bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()
	for _, test := range []struct {
		name     string
		current  bson.ObjectID
		rotation []bson.ObjectID
		want     bson.ObjectID
	}{
		{"kept", b, []bson.ObjectID{c, b, a}, b},
		{"next one when removed", b, []bson.ObjectID{a, c}, c},
		{"wraps around", c, []bson.ObjectID{b, a}, a},
	} {
		current := test.current
		chore := store.Chore{Rotation: []bson.ObjectID{a, b, c}, AssigneeID: &current}
		chore.SetRotation(test.rotation)
		if *chore.AssigneeID != test.want {
			t.Errorf("%s: wrong assignee", test.name)
		}
	}
}

func assignee(chore store.Chore) string {
	if chore.AssigneeID == nil {
		return ""
	}
	return chore.AssigneeID.Hex()
}

func TestChores(t *testing.T) {
	server, httpServer := newTestServer(t)
	// 23:30 UTC on Monday is already Tuesday 29 December in Paris.
	server.now = func() time.Time { return time.Date(2026, 12, 28, 23, 30, 0, 0, time.UTC) }
	alex := signUp(t, server, httpServer.URL)
	var me meResponse
	alex.call("GET", "/api/v1/me", nil, 200, &me)
	if me.Household.Timezone != store.DefaultTimezone {
		t.Fatalf("default time zone: %q", me.Household.Timezone)
	}
	alexID := me.User.ID.Hex()
	sam := joinHousehold(t, alex, "sam", "Sam")
	samID := meOf(sam).User.ID.Hex()
	kimID := meOf(joinHousehold(t, alex, "kim", "Kim")).User.ID.Hex()

	var list choresResponse
	alex.call("GET", "/api/v1/chores", nil, 200, &list)
	if list.Today != "2026-12-29" || list.Chores == nil || len(list.Chores) != 0 {
		t.Fatalf("empty list, today in the household zone: %+v", list)
	}

	// --- Validation. ---
	week := map[string]any{"unit": "week", "count": 1}
	valid := func(change map[string]any) map[string]any {
		body := map[string]any{"name": "Trash", "every": week, "rotation": []string{alexID, samID, kimID}}
		for key, value := range change {
			body[key] = value
		}
		return body
	}
	stranger := strangerClient(t, server, httpServer.URL)
	var strangerMe meResponse
	stranger.call("GET", "/api/v1/me", nil, 200, &strangerMe)
	for _, change := range []map[string]any{
		{"name": " "},
		{"every": nil},
		{"every": map[string]any{"unit": "year", "count": 1}},
		{"every": map[string]any{"unit": "day", "count": 0}},
		{"every": map[string]any{"unit": "day", "count": 366}},
		{"every": map[string]any{"unit": "week", "count": 53}},
		{"every": map[string]any{"unit": "month", "count": 25}},
		{"every": map[string]any{"unit": "week", "count": 1, "weekday": 8}},
		{"every": map[string]any{"unit": "day", "count": 1, "weekday": 1}},
		{"every": map[string]any{"unit": "month", "count": 1, "monthDay": 32}},
		{"rotation": []string{}},
		{"rotation": []string{alexID, alexID}},
		{"rotation": []string{strangerMe.User.ID.Hex()}},
		{"rotation": []string{"nope"}},
		{"dueDate": "29/12/2026"},
		{"dueDate": "1999-01-01"},
	} {
		alex.call("POST", "/api/v1/chores", valid(change), 400, nil)
	}

	// --- Create: the first matching day from today. ---
	var trash store.Chore
	alex.call("POST", "/api/v1/chores", valid(map[string]any{"emoji": "🗑️"}), 201, &trash)
	if trash.DueDate != "2026-12-29" || trash.Every.Weekday != 2 || assignee(trash) != alexID || trash.LastDoneAt != nil {
		t.Fatalf("created: %+v", trash)
	}
	var rent store.Chore
	alex.call("POST", "/api/v1/chores", valid(map[string]any{
		"name": "Filters", "every": map[string]any{"unit": "month", "count": 1, "monthDay": 31},
	}), 201, &rent)
	if rent.DueDate != "2026-12-31" {
		t.Fatalf("month day: %+v", rent)
	}
	var plants store.Chore
	alex.call("POST", "/api/v1/chores", valid(map[string]any{
		"name": "Plants", "every": map[string]any{"unit": "day", "count": 3}, "dueDate": "2026-12-20",
	}), 201, &plants)
	alex.call("GET", "/api/v1/chores", nil, 200, &list)
	if len(list.Chores) != 3 || list.Chores[0].Name != "Plants" || list.Chores[1].Name != "Trash" || list.Chores[2].Name != "Filters" {
		t.Fatalf("sorted by due date: %+v", list.Chores)
	}

	// --- Done: anyone may press it; the turn goes after the one on turn. ---
	path := "/api/v1/chores/" + trash.ID.Hex()
	seen := map[string]any{"version": trash.Version}
	alex.call("POST", path+"/done", map[string]any{}, 400, nil)
	var done store.Chore
	sam.call("POST", path+"/done", seen, 200, &done)
	if assignee(done) != samID || done.DueDate != "2027-01-05" || done.LastDoneBy.Hex() != samID || done.LastDoneAt == nil {
		t.Fatalf("done by sam on alex's turn: %+v", done)
	}
	var stale map[string]string
	alex.call("POST", path+"/done", seen, 409, &stale)
	alex.call("POST", path+"/skip", seen, 409, nil)
	if stale["code"] != "stale_chore" {
		t.Fatalf("stale code: %v", stale)
	}

	// --- Skip and assign keep the date; done continues from the assigned one. ---
	var skipped, assigned store.Chore
	alex.call("POST", path+"/skip", map[string]any{"version": done.Version}, 200, &skipped)
	if assignee(skipped) != kimID || skipped.DueDate != "2027-01-05" {
		t.Fatalf("skip: %+v", skipped)
	}
	alex.call("POST", path+"/assign", map[string]any{"userId": strangerMe.User.ID.Hex()}, 400, nil)
	alex.call("POST", path+"/assign", map[string]any{"userId": samID}, 200, &assigned)
	if assignee(assigned) != samID || assigned.DueDate != "2027-01-05" {
		t.Fatalf("assign: %+v", assigned)
	}
	alex.call("POST", path+"/done", map[string]any{"version": assigned.Version}, 200, &done)
	// Done early (the week before): the next date is one week after the due one.
	if assignee(done) != kimID || done.DueDate != "2027-01-12" {
		t.Fatalf("done after assign: %+v", done)
	}
	alex.call("POST", path+"/skip", map[string]any{"version": done.Version}, 200, &skipped)
	if assignee(skipped) != alexID {
		t.Fatalf("the rotation wraps: %+v", skipped)
	}

	// --- Two "done" at the same moment: only one passes. ---
	statuses := make([]int, 8)
	var group sync.WaitGroup
	for i := range statuses {
		group.Add(1)
		go func() {
			defer group.Done()
			_, err := server.store.ChangeChore(t.Context(), me.Household.ID, trash.ID, func(chore *store.Chore) error {
				if chore.Version != skipped.Version {
					return errStaleChore
				}
				chore.PassTurn()
				return nil
			})
			if err == nil {
				statuses[i] = 200
			}
		}()
	}
	group.Wait()
	if passed := len(slices.DeleteFunc(statuses, func(status int) bool { return status == 0 })); passed != 1 {
		t.Fatalf("exactly one concurrent done must pass, got %d", passed)
	}

	// --- Edit. ---
	var edited store.Chore
	alex.call("PATCH", path, map[string]any{"name": "Bins", "every": map[string]any{"unit": "month", "count": 2}, "dueDate": "2027-01-15"}, 200, &edited)
	if edited.Name != "Bins" || edited.Emoji != "🗑️" || edited.Every.MonthDay != 15 || edited.Every.Weekday != 0 {
		t.Fatalf("edited: %+v", edited)
	}
	alex.call("PATCH", path, map[string]any{"rotation": []string{}}, 400, nil)

	// --- Another household sees and changes nothing. ---
	var other choresResponse
	stranger.call("GET", "/api/v1/chores", nil, 200, &other)
	if len(other.Chores) != 0 {
		t.Fatalf("isolation: %+v", other)
	}
	stranger.call("PATCH", path, map[string]any{"name": "Mine"}, 404, nil)
	stranger.call("DELETE", path, nil, 404, nil)
	stranger.call("POST", path+"/done", map[string]any{"version": edited.Version}, 404, nil)
	stranger.call("POST", path+"/skip", map[string]any{"version": edited.Version}, 404, nil)
	stranger.call("POST", path+"/assign", map[string]any{"userId": alexID}, 404, nil)

	// --- A deleted member leaves every rotation. ---
	alex.call("POST", path+"/assign", map[string]any{"userId": samID}, 200, nil)
	var solo store.Chore
	alex.call("POST", "/api/v1/chores", valid(map[string]any{"name": "Kim only", "rotation": []string{kimID}}), 201, &solo)
	alex.call("DELETE", "/api/v1/admin/users/"+samID, nil, 204, nil)
	alex.call("DELETE", "/api/v1/admin/users/"+kimID, nil, 204, nil)
	alex.call("GET", "/api/v1/chores", nil, 200, &list)
	for _, chore := range list.Chores {
		switch {
		case chore.ID == solo.ID:
			if len(chore.Rotation) != 0 || chore.AssigneeID != nil {
				t.Fatalf("empty rotation: %+v", chore)
			}
			solo = chore
		case len(chore.Rotation) != 1 || assignee(chore) != alexID:
			t.Fatalf("removed member: %+v", chore)
		}
	}
	// A chore without anyone can still be done and edited.
	alex.call("POST", "/api/v1/chores/"+solo.ID.Hex()+"/done", map[string]any{"version": solo.Version}, 200, &solo)
	if solo.AssigneeID != nil {
		t.Fatalf("nobody to assign: %+v", solo)
	}
	alex.call("PATCH", "/api/v1/chores/"+solo.ID.Hex(), map[string]any{"rotation": []string{alexID}}, 200, &solo)
	if assignee(solo) != alexID {
		t.Fatalf("edit gives a turn again: %+v", solo)
	}
	alex.call("DELETE", "/api/v1/chores/"+solo.ID.Hex(), nil, 204, nil)
	alex.call("DELETE", "/api/v1/chores/"+solo.ID.Hex(), nil, 404, nil)
}

func TestHouseholdTimezone(t *testing.T) {
	server, httpServer := newTestServer(t)
	server.now = func() time.Time { return time.Date(2026, 12, 28, 23, 30, 0, 0, time.UTC) }
	alex := signUp(t, server, httpServer.URL)
	for _, bad := range []string{"", "Local", "Mars/Olympus"} {
		alex.call("PATCH", "/api/v1/household", map[string]any{"timezone": bad}, 400, nil)
	}
	alex.call("PATCH", "/api/v1/household", map[string]any{}, 400, nil)
	var household store.Household
	alex.call("PATCH", "/api/v1/household", map[string]any{"timezone": "America/Montreal"}, 200, &household)
	if household.Timezone != "America/Montreal" || household.Name != "Home" {
		t.Fatalf("household: %+v", household)
	}
	var list choresResponse
	alex.call("GET", "/api/v1/chores", nil, 200, &list)
	if list.Today != "2026-12-28" {
		t.Fatalf("today in Montreal: %s", list.Today)
	}
}
