package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Trips ("Voyages"). Every change below a trip answers the whole trip
// (tripDetail). The computed parts (dates, legs, missing, budget) are in
// trip_plan.go. No push.

const (
	maxTripsPerHousehold = 200
	maxTripLinks         = 30
)

type tripRequest struct {
	Name             *string           `json:"name"`
	Emoji            *string           `json:"emoji"`
	Status           *string           `json:"status"`
	Duration         *string           `json:"duration"`
	BudgetCents      *int64            `json:"budgetCents"`
	Travellers       *int              `json:"travellers"`
	Months           *[]int            `json:"months"`
	Note             *string           `json:"note"`
	Links            *[]store.TripLink `json:"links"`
	ImageURL         *string           `json:"imageUrl"`
	HomeCity         *string           `json:"homeCity"`
	CountryCode      *string           `json:"countryCode"`
	StartDate        *string           `json:"startDate"`
	MealsPerDayCents *int64            `json:"mealsPerDayCents"`
	Currency         *string           `json:"currency"`
	ExchangeRate     *float64          `json:"exchangeRate"`
	Interested       *bool             `json:"interested"`
	Clear            []string          `json:"clear"`
}

func (request tripRequest) fields(creating bool) (*tripFields, error) {
	f := newTripFields(creating)
	f.text("name", request.Name, true, 80)
	f.text("emoji", request.Emoji, false, 8)
	f.choice("status", request.Status, store.TripStatusIdea, store.TripStatuses)
	f.text("duration", request.Duration, false, 60)
	f.text("note", request.Note, false, 2000)
	f.link("imageUrl", request.ImageURL)
	f.text("homeCity", request.HomeCity, false, 80)
	f.country("countryCode", request.CountryCode)
	f.day("startDate", request.StartDate)
	number(f, "budgetCents", request.BudgetCents, 0, maxTripCents)
	number(f, "mealsPerDayCents", request.MealsPerDayCents, 0, maxTripCents)
	number(f, "travellers", request.Travellers, 1, 20)
	number(f, "exchangeRate", request.ExchangeRate, 1e-9, 1e9)
	if creating && request.Travellers == nil {
		f.set["travellers"] = 2
	}
	if creating && request.ExchangeRate == nil {
		f.set["exchangeRate"] = 1.0
	}
	if request.Currency != nil || creating {
		currency := strings.ToUpper(strings.TrimSpace(deref(request.Currency)))
		if currency == "" {
			currency = "EUR"
		}
		if !currencyCode.MatchString(currency) {
			f.fail(badRequest("currency must be a 3-letter code like EUR"))
		}
		f.set["currency"] = currency
	}
	if request.Months != nil || creating {
		months := append([]int{}, deref(request.Months)...)
		slices.Sort(months)
		months = slices.Compact(months)
		if len(months) > 0 && (months[0] < 1 || months[len(months)-1] > 12) {
			f.fail(badRequest("months must be between 1 and 12"))
		}
		f.set["months"] = months
	}
	if request.Links != nil || creating {
		links, err := cleanTripLinks(deref(request.Links))
		if err != nil {
			f.fail(err)
		}
		f.set["links"] = links
	}
	f.clear(request.Clear, "budgetCents", "mealsPerDayCents")
	return f, f.err
}

func cleanTripLinks(links []store.TripLink) ([]store.TripLink, error) {
	if len(links) > maxTripLinks {
		return nil, badRequest("a trip can have at most %d links", maxTripLinks)
	}
	result := []store.TripLink{}
	for _, link := range links {
		label, err := cleanText("label", link.Label, false, 80)
		if err != nil {
			return nil, err
		}
		address, err := cleanTripURL("url", link.URL)
		if err != nil {
			return nil, err
		}
		if address == "" {
			return nil, badRequest("a link needs a url")
		}
		result = append(result, store.TripLink{Label: label, URL: address})
	}
	return result, nil
}

// requireStartDate: a planned trip has a start date.
func requireStartDate(trip store.Trip) error {
	if trip.Status == store.TripStatusPlanned && trip.StartDate == "" {
		return &apiError{Status: http.StatusBadRequest, Code: "start_date_required", Message: "a planned trip needs a start date"}
	}
	return nil
}

// tripListItem is a trip in GET /trips.
type tripListItem struct {
	store.Trip
	StopCount    int      `json:"stopCount"`
	MissingCount int      `json:"missingCount"`
	StopNames    []string `json:"stopNames"`
}

// householdTrips loads every trip of the household with its stops, options and
// sights, dates computed.
func (s *Server) householdTrips(ctx context.Context, householdID bson.ObjectID) ([]tripData, error) {
	trips, err := s.store.Trips(ctx, householdID)
	if err != nil {
		return nil, err
	}
	stops, err := s.store.TripStops().OfHousehold(ctx, householdID)
	if err != nil {
		return nil, err
	}
	options, err := s.store.TripOptions().OfHousehold(ctx, householdID)
	if err != nil {
		return nil, err
	}
	sights, err := s.store.TripSights().OfHousehold(ctx, householdID)
	if err != nil {
		return nil, err
	}
	result := make([]tripData, len(trips))
	byID := make(map[bson.ObjectID]*tripData, len(trips))
	for i, trip := range trips {
		result[i] = tripData{trip: trip, stops: []store.TripStop{}}
		byID[trip.ID] = &result[i]
	}
	for _, stop := range stops {
		if data := byID[stop.TripID]; data != nil {
			data.stops = append(data.stops, stop)
		}
	}
	for _, option := range options {
		if data := byID[option.TripID]; data != nil {
			data.options = append(data.options, option)
		}
	}
	for _, sight := range sights {
		if data := byID[sight.TripID]; data != nil {
			data.sights = append(data.sights, sight)
		}
	}
	for i := range result {
		computeDates(&result[i].trip, result[i].stops)
	}
	return result, nil
}

// listTrips: planned trips by start date, then ideas by last change, then done
// trips, the latest first.
func (s *Server) listTrips(w http.ResponseWriter, r *http.Request, caller principal) error {
	trips, err := s.householdTrips(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	rank := map[string]int{store.TripStatusPlanned: 0, store.TripStatusIdea: 1, store.TripStatusDone: 2}
	// The store gives the trips by last change: a stable sort keeps it for ideas.
	slices.SortStableFunc(trips, func(a, b tripData) int {
		if order := cmp.Compare(rank[a.trip.Status], rank[b.trip.Status]); order != 0 {
			return order
		}
		switch a.trip.Status {
		case store.TripStatusPlanned:
			return cmp.Compare(a.trip.StartDate, b.trip.StartDate)
		case store.TripStatusDone:
			return cmp.Compare(b.trip.StartDate, a.trip.StartDate)
		}
		return 0
	})
	result := []tripListItem{}
	for _, data := range trips {
		names := []string{}
		for _, stop := range data.stops {
			names = append(names, stop.Name)
		}
		legs := tripLegs(data.trip, data.stops, data.options)
		result = append(result, tripListItem{
			Trip:         data.trip,
			StopCount:    len(data.stops),
			MissingCount: len(tripMissing(data.trip, data.stops, legs, data.options, data.sights)),
			StopNames:    names,
		})
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}

// calendarEntry is a trip date shown on the Events screen.
type calendarEntry struct {
	TripID    bson.ObjectID `json:"tripId"`
	Kind      string        `json:"kind"`
	Title     string        `json:"title"`
	StartDate string        `json:"startDate"`
	EndDate   string        `json:"endDate"`
}

func (s *Server) tripCalendar(w http.ResponseWriter, r *http.Request, caller principal) error {
	trips, err := s.householdTrips(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	entries := []calendarEntry{}
	for _, data := range trips {
		trip := data.trip
		if trip.Status != store.TripStatusPlanned {
			continue
		}
		entries = append(entries, calendarEntry{trip.ID, "trip", trip.Name, trip.StartDate, trip.EndDate})
		for _, option := range data.options {
			if option.CancelBy != "" && option.Status != store.TripOptionOpen {
				entries = append(entries, calendarEntry{trip.ID, "cancelBy", option.Name, option.CancelBy, option.CancelBy})
			}
		}
	}
	slices.SortStableFunc(entries, func(a, b calendarEntry) int { return cmp.Compare(a.StartDate, b.StartDate) })
	writeJSON(w, http.StatusOK, entries)
	return nil
}

// --- The whole trip -----------------------------------------------------------

// tripDetail is the answer of GET /trips/{tripId} and of every change.
type tripDetail struct {
	Trip     store.Trip          `json:"trip"`
	Stops    []store.TripStop    `json:"stops"`
	Legs     []tripLeg           `json:"legs"`
	Options  []store.TripOption  `json:"options"`
	Sights   []store.TripSight   `json:"sights"`
	Tasks    []store.TripTask    `json:"tasks"`
	Expenses []store.TripExpense `json:"expenses"`
	Files    []store.TripFile    `json:"files"`
	Missing  []tripGap           `json:"missing"`
	Budget   tripBudget          `json:"budget"`
}

// requireTrip loads the trip of the path, checking it is in the household.
func (s *Server) requireTrip(r *http.Request, caller principal) (*store.Trip, error) {
	tripID, err := pathID(r, "tripId")
	if err != nil {
		return nil, err
	}
	return s.store.TripByID(r.Context(), caller.HouseholdID, tripID)
}

// writeTrip answers with the whole trip.
func (s *Server) writeTrip(w http.ResponseWriter, ctx context.Context, caller principal, tripID bson.ObjectID, status int) error {
	household := caller.HouseholdID
	trip, err := s.store.TripByID(ctx, household, tripID)
	if err != nil {
		return err
	}
	detail := tripDetail{Trip: *trip}
	if detail.Stops, err = s.store.TripStops().OfTrip(ctx, household, tripID); err != nil {
		return err
	}
	if detail.Options, err = s.store.TripOptions().OfTrip(ctx, household, tripID); err != nil {
		return err
	}
	if detail.Sights, err = s.store.TripSights().OfTrip(ctx, household, tripID); err != nil {
		return err
	}
	if detail.Tasks, err = s.store.TripTasks().OfTrip(ctx, household, tripID); err != nil {
		return err
	}
	if detail.Expenses, err = s.store.TripExpenses().OfTrip(ctx, household, tripID); err != nil {
		return err
	}
	if detail.Files, err = s.store.TripFiles().OfTrip(ctx, household, tripID); err != nil {
		return err
	}
	members, err := s.store.HouseholdMembers(ctx, household)
	if err != nil {
		return err
	}
	memberIDs := make([]bson.ObjectID, len(members))
	for i, member := range members {
		memberIDs[i] = member.ID
	}
	computeDates(&detail.Trip, detail.Stops)
	for i := range detail.Expenses {
		detail.Expenses[i].AmountEurCents = amountInEur(detail.Expenses[i])
	}
	detail.Legs = tripLegs(detail.Trip, detail.Stops, detail.Options)
	detail.Missing = tripMissing(detail.Trip, detail.Stops, detail.Legs, detail.Options, detail.Sights)
	detail.Budget = computeTripBudget(detail.Trip, detail.Stops, detail.Legs, detail.Options, detail.Sights, detail.Expenses, memberIDs)
	writeJSON(w, status, detail)
	return nil
}

// changeTrip runs a change of the trip of the path, then answers with the
// whole trip. Changes run one at a time (tripsMu): the rules that look at
// other documents (one choice per slot, limits, order) stay true. The request
// body must be read before: a slow client must not hold the lock.
func (s *Server) changeTrip(w http.ResponseWriter, r *http.Request, caller principal, status int, change func(trip *store.Trip) error) error {
	tripID, err := func() (bson.ObjectID, error) {
		s.tripsMu.Lock()
		defer s.tripsMu.Unlock()
		trip, err := s.requireTrip(r, caller)
		if err != nil {
			return bson.ObjectID{}, err
		}
		if err := change(trip); err != nil {
			return bson.ObjectID{}, err
		}
		return trip.ID, s.store.TouchTrip(r.Context(), caller.HouseholdID, trip.ID)
	}()
	if err != nil {
		return err
	}
	return s.writeTrip(w, r.Context(), caller, tripID, status)
}

// --- Trip handlers ------------------------------------------------------------

func (s *Server) getTrip(w http.ResponseWriter, r *http.Request, caller principal) error {
	tripID, err := pathID(r, "tripId")
	if err != nil {
		return err
	}
	return s.writeTrip(w, r.Context(), caller, tripID, http.StatusOK)
}

func (s *Server) createTrip(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(true)
	if err != nil {
		return err
	}
	var trip store.Trip
	if err := fields.into(&trip); err != nil {
		return err
	}
	if err := requireStartDate(trip); err != nil {
		return err
	}
	count, err := s.store.CountTrips(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	if count >= maxTripsPerHousehold {
		return badRequest("a household can have at most %d trips", maxTripsPerHousehold)
	}
	trip.HouseholdID, trip.CreatedBy = caller.HouseholdID, caller.User.ID
	// Whoever adds a trip wants to go, unless they say otherwise.
	trip.InterestedUserIDs = []bson.ObjectID{caller.User.ID}
	if request.Interested != nil && !*request.Interested {
		trip.InterestedUserIDs = []bson.ObjectID{}
	}
	if err := s.store.CreateTrip(r.Context(), &trip); err != nil {
		return err
	}
	return s.writeTrip(w, r.Context(), caller, trip.ID, http.StatusCreated)
}

func (s *Server) updateTrip(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(false)
	if err != nil {
		return err
	}
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		result, err := after(*trip, fields)
		if err != nil {
			return err
		}
		if err := requireStartDate(result); err != nil {
			return err
		}
		update := bson.M{"$set": fields.set}
		addInterest(update, request.Interested, caller.User.ID)
		if err := s.store.UpdateTrip(r.Context(), caller.HouseholdID, trip.ID, update); err != nil {
			return err
		}
		return s.shiftSights(r.Context(), caller.HouseholdID, trip.ID, trip.StartDate, result.StartDate)
	})
}

// shiftSights moves the placed sights with the start date of the trip.
func (s *Server) shiftSights(ctx context.Context, householdID, tripID bson.ObjectID, before, now string) error {
	days, ok := daysBetween(before, now)
	if !ok || days == 0 {
		return nil
	}
	sights, err := s.store.TripSights().OfTrip(ctx, householdID, tripID)
	if err != nil {
		return err
	}
	for _, sight := range sights {
		if sight.Date == "" {
			continue
		}
		update := bson.M{"$set": bson.M{"date": addDays(sight.Date, days)}}
		if err := s.store.TripSights().Update(ctx, householdID, tripID, sight.ID, update); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) deleteTrip(w http.ResponseWriter, r *http.Request, caller principal) error {
	tripID, err := pathID(r, "tripId")
	if err != nil {
		return err
	}
	s.tripsMu.Lock()
	defer s.tripsMu.Unlock()
	if err := s.store.DeleteTrip(r.Context(), caller.HouseholdID, tripID); err != nil {
		return err
	}
	noContent(w)
	return nil
}
