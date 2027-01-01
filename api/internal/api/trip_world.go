package api

// GET /trips/world colours the world map from the trips of the household, plus
// the countries ticked by hand.

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	worldVisited = "visited"
	worldPlanned = "planned"
	worldDream   = "dream"
)

// worldRank orders the statuses: the strongest of a country wins.
var worldRank = map[string]int{worldDream: 1, worldPlanned: 2, worldVisited: 3}

type worldCountry struct {
	Code   string `json:"code"`
	Status string `json:"status"`
	// Manual: the country was ticked by hand.
	Manual  bool            `json:"manual"`
	TripIDs []bson.ObjectID `json:"tripIds"`
}

type worldPlace struct {
	TripID      bson.ObjectID `json:"tripId"`
	StopID      bson.ObjectID `json:"stopId"`
	Name        string        `json:"name"`
	Lat         float64       `json:"lat"`
	Lon         float64       `json:"lon"`
	CountryCode string        `json:"countryCode"`
	Status      string        `json:"status"`
}

type worldMap struct {
	Countries      []worldCountry  `json:"countries"`
	Places         []worldPlace    `json:"places"`
	WithoutCountry []bson.ObjectID `json:"withoutCountry"`
}

// tripWorldStatus: a done trip, or a planned one that is over, was visited.
func tripWorldStatus(trip store.Trip, today string) string {
	switch {
	case trip.Status == store.TripStatusDone:
		return worldVisited
	case trip.Status != store.TripStatusPlanned:
		return worldDream
	case trip.EndDate != "" && trip.EndDate < today:
		return worldVisited
	}
	return worldPlanned
}

// buildWorld needs trips with their dates computed.
func buildWorld(trips []tripData, manual []string, today string) worldMap {
	result := worldMap{Countries: []worldCountry{}, Places: []worldPlace{}, WithoutCountry: []bson.ObjectID{}}
	countries := map[string]*worldCountry{}
	country := func(code, status string) *worldCountry {
		found := countries[code]
		if found == nil {
			found = &worldCountry{Code: code, Status: status, TripIDs: []bson.ObjectID{}}
			countries[code] = found
		}
		if worldRank[status] > worldRank[found.Status] {
			found.Status = status
		}
		return found
	}
	for _, data := range trips {
		status := tripWorldStatus(data.trip, today)
		codes := []string{data.trip.CountryCode}
		for _, stop := range data.stops {
			codes = append(codes, stop.CountryCode)
			if stop.Lat != nil && stop.Lon != nil {
				result.Places = append(result.Places, worldPlace{data.trip.ID, stop.ID, stop.Name, *stop.Lat, *stop.Lon, stop.CountryCode, status})
			}
		}
		slices.Sort(codes)
		codes = slices.DeleteFunc(slices.Compact(codes), func(code string) bool { return code == "" })
		if len(codes) == 0 {
			result.WithoutCountry = append(result.WithoutCountry, data.trip.ID)
		}
		for _, code := range codes {
			found := country(code, status)
			found.TripIDs = append(found.TripIDs, data.trip.ID)
		}
	}
	for _, code := range manual {
		country(code, worldVisited).Manual = true
	}
	for _, code := range slices.Sorted(maps.Keys(countries)) {
		result.Countries = append(result.Countries, *countries[code])
	}
	return result
}

// writeWorld answers the world map of the household.
func (s *Server) writeWorld(w http.ResponseWriter, ctx context.Context, caller principal) error {
	household, err := s.store.HouseholdByID(ctx, caller.HouseholdID)
	if err != nil {
		return err
	}
	zone, err := loadTimezone(household.TimezoneName())
	if err != nil {
		return err
	}
	trips, err := s.householdTrips(ctx, caller.HouseholdID)
	if err != nil {
		return err
	}
	today := s.now().In(zone).Format(time.DateOnly)
	writeJSON(w, http.StatusOK, buildWorld(trips, household.VisitedCountries, today))
	return nil
}

func (s *Server) tripWorld(w http.ResponseWriter, r *http.Request, caller principal) error {
	return s.writeWorld(w, r.Context(), caller)
}

func (s *Server) tickCountry(w http.ResponseWriter, r *http.Request, caller principal) error {
	return s.setCountry(w, r, caller, true)
}

func (s *Server) untickCountry(w http.ResponseWriter, r *http.Request, caller principal) error {
	return s.setCountry(w, r, caller, false)
}

func (s *Server) setCountry(w http.ResponseWriter, r *http.Request, caller principal, visited bool) error {
	code, err := cleanCountryCode("code", r.PathValue("code"))
	if err != nil {
		return err
	}
	if code == "" {
		return badRequest("code is required")
	}
	if err := s.store.SetVisitedCountry(r.Context(), caller.HouseholdID, code, visited); err != nil {
		return err
	}
	return s.writeWorld(w, r.Context(), caller)
}
