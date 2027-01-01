package api

// The computed parts of a trip: dates, legs, what is missing and the budget.
// Pure functions: no database, no clock.

import (
	"slices"
	"time"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// tripData is a trip with the parts the computations read.
type tripData struct {
	trip    store.Trip
	stops   []store.TripStop
	options []store.TripOption
	sights  []store.TripSight
}

// addDays moves a day "YYYY-MM-DD"; "" stays "".
func addDays(day string, days int) string {
	parsed, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	return parsed.AddDate(0, 0, days).Format(time.DateOnly)
}

// daysBetween counts the days from one day to another.
func daysBetween(from, to string) (int, bool) {
	start, errStart := time.Parse(time.DateOnly, from)
	end, errEnd := time.Parse(time.DateOnly, to)
	if errStart != nil || errEnd != nil {
		return 0, false
	}
	// Both are midnight UTC: no daylight saving.
	return int(end.Sub(start) / (24 * time.Hour)), true
}

// computeDates fills the nights and end date of the trip, and the dates of its
// stops (in travel order).
func computeDates(trip *store.Trip, stops []store.TripStop) {
	nights := 0
	for i := range stops {
		stops[i].ArriveDate = addDays(trip.StartDate, nights)
		nights += stops[i].Nights
		stops[i].LeaveDate = addDays(trip.StartDate, nights)
	}
	trip.Nights = nights
	trip.EndDate = addDays(trip.StartDate, nights)
}

// --- Legs ---------------------------------------------------------------------

// tripLeg is a journey between two consecutive places. "" is home.
type tripLeg struct {
	Key              string         `json:"key"`
	FromStopID       string         `json:"fromStopId"`
	ToStopID         string         `json:"toStopId"`
	FromName         string         `json:"fromName"`
	ToName           string         `json:"toName"`
	Date             string         `json:"date"`
	SelectedOptionID *bson.ObjectID `json:"selectedOptionId"`
	OptionCount      int            `json:"optionCount"`
}

func legKey(from, to string) string {
	if from == "" {
		from = "home"
	}
	if to == "" {
		to = "home"
	}
	return from + "_" + to
}

// slotKey names what an option competes for: one stay per stop, one transport
// per from+to pair.
func slotKey(option store.TripOption) string {
	if option.Kind == store.TripOptionStay {
		return option.StopID
	}
	return legKey(option.FromStopID, option.ToStopID)
}

// tripSlot sums up the options of one slot.
type tripSlot struct {
	count int
	// selected is the chosen or booked option, cheapest the cheapest priced one.
	selected *store.TripOption
	cheapest *store.TripOption
}

func tripSlots(options []store.TripOption) map[string]tripSlot {
	slots := map[string]tripSlot{}
	for i := range options {
		option := &options[i]
		key := slotKey(*option)
		slot := slots[key]
		slot.count++
		if option.Status != store.TripOptionOpen {
			slot.selected = option
		}
		if option.PriceCents != nil && (slot.cheapest == nil || *option.PriceCents < *slot.cheapest.PriceCents) {
			slot.cheapest = option
		}
		slots[key] = slot
	}
	return slots
}

// tripLegs goes home -> first stop -> ... -> last stop -> home.
func tripLegs(trip store.Trip, stops []store.TripStop, options []store.TripOption) []tripLeg {
	legs := []tripLeg{}
	if len(stops) == 0 {
		return legs
	}
	slots := tripSlots(options)
	add := func(fromID, fromName, toID, toName, date string) {
		key := legKey(fromID, toID)
		leg := tripLeg{Key: key, FromStopID: fromID, ToStopID: toID, FromName: fromName, ToName: toName, Date: date, OptionCount: slots[key].count}
		if selected := slots[key].selected; selected != nil {
			leg.SelectedOptionID = &selected.ID
		}
		legs = append(legs, leg)
	}
	fromID, fromName, date := "", trip.HomeCity, trip.StartDate
	for _, stop := range stops {
		add(fromID, fromName, stop.ID.Hex(), stop.Name, date)
		fromID, fromName, date = stop.ID.Hex(), stop.Name, stop.LeaveDate
	}
	add(fromID, fromName, "", trip.HomeCity, trip.EndDate)
	return legs
}

// --- Missing ------------------------------------------------------------------

// Kinds of a tripGap.
const (
	gapStay      = "stay"
	gapTransport = "transport"
	gapBooking   = "booking"
	gapSightDate = "sightDate"
)

// tripGap is something still to do before a planned trip.
type tripGap struct {
	Kind        string `json:"kind"`
	StopID      string `json:"stopId"`
	LegKey      string `json:"legKey"`
	SightID     string `json:"sightId"`
	Name        string `json:"name"`
	OptionCount int    `json:"optionCount"`
}

// tripMissing lists the gaps of a planned trip, in travel order: journeys and
// nights first, then the sights. Ideas and done trips have none.
func tripMissing(trip store.Trip, stops []store.TripStop, legs []tripLeg, options []store.TripOption, sights []store.TripSight) []tripGap {
	gaps := []tripGap{}
	if trip.Status != store.TripStatusPlanned {
		return gaps
	}
	slots := tripSlots(options)
	for i, leg := range legs {
		if leg.SelectedOptionID == nil {
			gaps = append(gaps, tripGap{Kind: gapTransport, LegKey: leg.Key, Name: legName(leg), OptionCount: leg.OptionCount})
		}
		// Leg i arrives at stop i; the last leg goes home.
		if i >= len(stops) {
			continue
		}
		stop := stops[i]
		if slot := slots[stop.ID.Hex()]; stop.Nights > 0 && slot.selected == nil {
			gaps = append(gaps, tripGap{Kind: gapStay, StopID: stop.ID.Hex(), Name: stop.Name, OptionCount: slot.count})
		}
	}
	for _, sight := range sights {
		if sight.Date != "" && sight.NeedsBooking && !sight.Booked {
			gaps = append(gaps, tripGap{Kind: gapBooking, StopID: sight.StopID, SightID: sight.ID.Hex(), Name: sight.Name})
		}
	}
	for _, sight := range sights {
		if sight.Date != "" && !sightDateFits(trip, stops, sight) {
			gaps = append(gaps, tripGap{Kind: gapSightDate, StopID: sight.StopID, SightID: sight.ID.Hex(), Name: sight.Name})
		}
	}
	return gaps
}

// legName is "Porto → Lisbon". Home without a city gives the other end only.
func legName(leg tripLeg) string {
	switch {
	case leg.FromName == "":
		return "→ " + leg.ToName
	case leg.ToName == "":
		return leg.FromName + " →"
	}
	return leg.FromName + " → " + leg.ToName
}

// sightDateFits: a placed sight is during its stop, or during the trip when it
// has no stop.
func sightDateFits(trip store.Trip, stops []store.TripStop, sight store.TripSight) bool {
	from, to := trip.StartDate, trip.EndDate
	for _, stop := range stops {
		if stop.ID.Hex() == sight.StopID {
			from, to = stop.ArriveDate, stop.LeaveDate
		}
	}
	return from == "" || (sight.Date >= from && sight.Date <= to)
}

// --- Budget -------------------------------------------------------------------

// States of a budget line.
const (
	budgetBooked    = "booked"
	budgetChosen    = "chosen"
	budgetEstimated = "estimated"
)

// Kinds of a budget line.
const (
	budgetTransport = "transport"
	budgetStay      = "stay"
	budgetSights    = "sights"
	budgetMeals     = "meals"
)

type budgetLine struct {
	Kind        string `json:"kind"`
	RefID       string `json:"refId"`
	Name        string `json:"name"`
	State       string `json:"state"`
	AmountCents int64  `json:"amountCents"`
}

type userSpending struct {
	UserID bson.ObjectID `json:"userId"`
	Cents  int64         `json:"cents"`
}

type tripTransfer struct {
	FromUserID bson.ObjectID `json:"fromUserId"`
	ToUserID   bson.ObjectID `json:"toUserId"`
	Cents      int64         `json:"cents"`
}

// tripBudget is what the trip should cost and what was spent, in EUR cents.
type tripBudget struct {
	Lines          []budgetLine   `json:"lines"`
	BookedCents    int64          `json:"bookedCents"`
	ChosenCents    int64          `json:"chosenCents"`
	EstimatedCents int64          `json:"estimatedCents"`
	TotalCents     int64          `json:"totalCents"`
	LimitCents     *int64         `json:"limitCents"`
	SpentCents     int64          `json:"spentCents"`
	SpentByUser    []userSpending `json:"spentByUser"`
	Settlement     []tripTransfer `json:"settlement"`
}

func (b *tripBudget) add(kind, refID, name, state string, cents int64) {
	b.Lines = append(b.Lines, budgetLine{Kind: kind, RefID: refID, Name: name, State: state, AmountCents: cents})
	switch state {
	case budgetBooked:
		b.BookedCents += cents
	case budgetChosen:
		b.ChosenCents += cents
	default:
		b.EstimatedCents += cents
	}
	b.TotalCents += cents
}

// addSlot adds the line of one slot: the selected price, else the cheapest one
// as an estimate, else nothing.
func (b *tripBudget) addSlot(kind, refID string, slot tripSlot) {
	option, state := slot.selected, budgetChosen
	switch {
	case option == nil:
		option, state = slot.cheapest, budgetEstimated
	case option.Status == store.TripOptionBooked:
		state = budgetBooked
	}
	if option != nil && option.PriceCents != nil {
		b.add(kind, refID, option.Name, state, *option.PriceCents)
	}
}

func computeTripBudget(trip store.Trip, stops []store.TripStop, legs []tripLeg, options []store.TripOption,
	sights []store.TripSight, expenses []store.TripExpense, members []bson.ObjectID) tripBudget {
	budget := tripBudget{Lines: []budgetLine{}, LimitCents: trip.BudgetCents}
	slots := tripSlots(options)
	inLegs := map[string]bool{}
	for _, leg := range legs {
		inLegs[leg.Key] = true
		budget.addSlot(budgetTransport, leg.Key, slots[leg.Key])
	}
	// A journey that is no longer a leg still costs money once it is selected.
	for _, option := range options {
		if key := slotKey(option); option.Kind == store.TripOptionTransport && option.Status != store.TripOptionOpen && !inLegs[key] {
			budget.addSlot(budgetTransport, key, slots[key])
		}
	}
	for _, stop := range stops {
		budget.addSlot(budgetStay, stop.ID.Hex(), slots[stop.ID.Hex()])
	}

	var booked, other int64
	for _, sight := range sights {
		if sight.Date == "" || sight.PriceCents == nil {
			continue
		}
		if sight.Booked {
			booked += *sight.PriceCents
		} else {
			other += *sight.PriceCents
		}
	}
	if booked > 0 {
		budget.add(budgetSights, "", "", budgetBooked, booked)
	}
	if other > 0 {
		budget.add(budgetSights, "", "", budgetChosen, other)
	}
	if trip.MealsPerDayCents != nil && *trip.MealsPerDayCents > 0 {
		budget.add(budgetMeals, "", "", budgetEstimated, *trip.MealsPerDayCents*int64(trip.Nights+1))
	}

	budget.SpentByUser, budget.Settlement = settle(expenses, members)
	for _, expense := range expenses {
		budget.SpentCents += amountInEur(expense)
	}
	return budget
}

// amountInEur is an expense in EUR cents.
func amountInEur(expense store.TripExpense) int64 {
	return roundCents(float64(expense.AmountCents) * expense.Rate)
}

// settle splits what the current members paid equally between them (leftover
// cents go to the first members) and gives the transfers that even it out.
// spent also lists former members who paid.
func settle(expenses []store.TripExpense, members []bson.ObjectID) (spent []userSpending, transfers []tripTransfer) {
	spent, transfers = []userSpending{}, []tripTransfer{}
	paid := map[bson.ObjectID]int64{}
	var former []bson.ObjectID
	for _, expense := range expenses {
		if _, seen := paid[expense.PaidBy]; !seen && !slices.Contains(members, expense.PaidBy) {
			former = append(former, expense.PaidBy)
		}
		paid[expense.PaidBy] += amountInEur(expense)
	}
	var total int64
	for _, member := range members {
		spent = append(spent, userSpending{member, paid[member]})
		total += paid[member]
	}
	for _, id := range former {
		spent = append(spent, userSpending{id, paid[id]})
	}
	if len(members) == 0 {
		return spent, transfers
	}

	// balance > 0: the others owe this member.
	balance := make([]int64, len(members))
	count := int64(len(members))
	for i, member := range members {
		share := total / count
		if int64(i) < total%count {
			share++
		}
		balance[i] = paid[member] - share
	}
	// The largest debt pays the largest credit: at most count-1 transfers.
	for {
		debtor := slices.Index(balance, slices.Min(balance))
		creditor := slices.Index(balance, slices.Max(balance))
		cents := min(-balance[debtor], balance[creditor])
		if cents <= 0 {
			return spent, transfers
		}
		balance[debtor] += cents
		balance[creditor] -= cents
		transfers = append(transfers, tripTransfer{members[debtor], members[creditor], cents})
	}
}
