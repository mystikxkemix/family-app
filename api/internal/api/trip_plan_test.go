package api

import (
	"fmt"
	"testing"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func testStop(name string, nights int) store.TripStop {
	return store.TripStop{TripPart: store.TripPart{ID: bson.NewObjectID()}, Name: name, Nights: nights}
}

func cents(value int64) *int64 { return &value }

func TestTripDates(t *testing.T) {
	// Over a leap day and a daylight saving change.
	trip := store.Trip{StartDate: "2028-02-28"}
	stops := []store.TripStop{testStop("A", 2), testStop("B", 0), testStop("C", 30)}
	computeDates(&trip, stops)
	if trip.Nights != 32 || trip.EndDate != "2028-03-31" || stops[0].LeaveDate != "2028-03-01" ||
		stops[1].ArriveDate != "2028-03-01" || stops[1].LeaveDate != "2028-03-01" {
		t.Fatalf("%+v %+v", trip, stops)
	}
	if days, ok := daysBetween("2030-03-01", "2030-02-27"); !ok || days != -2 {
		t.Fatalf("days: %d", days)
	}
	if _, ok := daysBetween("", "2030-01-01"); ok || addDays("", 2) != "" {
		t.Fatal("no date stays no date")
	}
	if legs := tripLegs(trip, nil, nil); len(legs) != 0 || legs == nil {
		t.Fatalf("no stop, no leg: %v", legs)
	}
}

func TestTripBudget(t *testing.T) {
	trip := store.Trip{Status: store.TripStatusPlanned, StartDate: "2030-01-01", MealsPerDayCents: cents(5000), BudgetCents: cents(100)}
	stops := []store.TripStop{testStop("A", 2), testStop("B", 0)}
	computeDates(&trip, stops)
	a, b := stops[0].ID.Hex(), stops[1].ID.Hex()
	option := func(kind, stop, from, to, status string, price *int64) store.TripOption {
		return store.TripOption{TripPart: store.TripPart{ID: bson.NewObjectID()}, Kind: kind, StopID: stop,
			FromStopID: from, ToStopID: to, Name: status, Status: status, PriceCents: price}
	}
	options := []store.TripOption{
		option("transport", "", "", a, "booked", cents(100)),
		option("transport", "", a, b, "option", cents(70)),
		option("transport", "", a, b, "option", cents(50)),
		option("transport", "", b, "", "option", nil),
		option("stay", a, "", "", "chosen", cents(900)),
		option("stay", a, "", "", "option", cents(1)),
		// Not a leg: counts only when selected.
		option("transport", "", b, a, "option", cents(999)),
	}
	sights := []store.TripSight{
		{Date: "2030-01-01", Booked: true, PriceCents: cents(10)},
		{Date: "2030-01-02", PriceCents: cents(20)},
		{PriceCents: cents(400)},
	}
	legs := tripLegs(trip, stops, options)
	budget := computeTripBudget(trip, stops, legs, options, sights, nil, nil)
	got := ""
	for _, line := range budget.Lines {
		got += fmt.Sprintf("%s:%s:%d ", line.Kind, line.State, line.AmountCents)
	}
	want := "transport:booked:100 transport:estimated:50 stay:chosen:900 sights:booked:10 sights:chosen:20 meals:estimated:15000 "
	if got != want || budget.BookedCents != 110 || budget.ChosenCents != 920 || budget.EstimatedCents != 15050 ||
		budget.TotalCents != 16080 || *budget.LimitCents != 100 {
		t.Fatalf("%s\n%+v", got, budget)
	}

	// Missing: B has no night, so no stay; the unplaced sight needs nothing.
	gaps := tripMissing(trip, stops, legs, options, sights)
	if gapKinds(gaps) != "transport transport" || gaps[0].OptionCount != 2 || gaps[0].Name != "A → B" || gaps[1].Name != "B →" {
		t.Fatalf("%+v", gaps)
	}
	trip.Status = store.TripStatusDone
	if gaps := tripMissing(trip, stops, legs, options, sights); len(gaps) != 0 {
		t.Fatalf("done trips miss nothing: %+v", gaps)
	}
}

func TestTripSettlement(t *testing.T) {
	members := []bson.ObjectID{bson.NewObjectID(), bson.NewObjectID(), bson.NewObjectID()}
	former := bson.NewObjectID()
	expense := func(by bson.ObjectID, amount int64, rate float64) store.TripExpense {
		return store.TripExpense{PaidBy: by, AmountCents: amount, Rate: rate}
	}
	// 100 for three: the first member owes the extra cent.
	spent, transfers := settle([]store.TripExpense{expense(members[2], 100, 1), expense(former, 500, 1)}, members)
	if len(spent) != 4 || spent[3].Cents != 500 {
		t.Fatalf("spent: %+v", spent)
	}
	want := []tripTransfer{{members[0], members[2], 34}, {members[1], members[2], 33}}
	if fmt.Sprint(transfers) != fmt.Sprint(want) {
		t.Fatalf("transfers: %+v", transfers)
	}
	// Rounded to the cent.
	if got := amountInEur(expense(former, 333, 0.015)); got != 5 {
		t.Fatalf("rounding: %d", got)
	}
	if _, transfers := settle(nil, members); len(transfers) != 0 || transfers == nil {
		t.Fatalf("nothing spent: %+v", transfers)
	}
}
