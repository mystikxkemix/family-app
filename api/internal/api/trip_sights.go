package api

import (
	"net/http"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const maxTripSights = 500

type tripSightRequest struct {
	StopID          *string  `json:"stopId"`
	Name            *string  `json:"name"`
	Category        *string  `json:"category"`
	DurationMinutes *int     `json:"durationMinutes"`
	PriceCents      *int64   `json:"priceCents"`
	URL             *string  `json:"url"`
	ImageURL        *string  `json:"imageUrl"`
	Address         *string  `json:"address"`
	Note            *string  `json:"note"`
	NeedsBooking    *bool    `json:"needsBooking"`
	Booked          *bool    `json:"booked"`
	Reference       *string  `json:"reference"`
	Lat             *float64 `json:"lat"`
	Lon             *float64 `json:"lon"`
	Date            *string  `json:"date"`
	Time            *string  `json:"time"`
	Done            *bool    `json:"done"`
	Interested      *bool    `json:"interested"`
	Clear           []string `json:"clear"`
}

func (request tripSightRequest) fields(creating bool) (*tripFields, error) {
	f := newTripFields(creating)
	f.text("stopId", request.StopID, false, 24)
	f.text("name", request.Name, true, 120)
	f.choice("category", request.Category, "sight", store.TripSightKinds)
	number(f, "durationMinutes", request.DurationMinutes, 0, maxTripMinutes)
	number(f, "priceCents", request.PriceCents, 0, maxTripCents)
	f.link("url", request.URL)
	f.link("imageUrl", request.ImageURL)
	f.text("address", request.Address, false, 300)
	f.text("note", request.Note, false, 1000)
	f.flag("needsBooking", request.NeedsBooking)
	f.flag("booked", request.Booked)
	f.text("reference", request.Reference, false, 80)
	f.coordinates(request.Lat, request.Lon)
	f.day("date", request.Date)
	f.clock("time", request.Time)
	f.flag("done", request.Done)
	f.clear(request.Clear, "durationMinutes", "priceCents", "lat", "lon")
	return f, f.err
}

// checkTripDate: a sight is placed during the trip, when the trip has dates.
func (s *Server) checkTripDate(r *http.Request, trip *store.Trip, date string) error {
	if date == "" || trip.StartDate == "" {
		return nil
	}
	stops, err := s.store.TripStops().OfTrip(r.Context(), trip.HouseholdID, trip.ID)
	if err != nil {
		return err
	}
	computed := *trip
	computeDates(&computed, stops)
	if date < computed.StartDate || date > computed.EndDate {
		return &apiError{Status: http.StatusBadRequest, Code: "date_outside_trip", Message: "the date is outside the trip"}
	}
	return nil
}

func (s *Server) createTripSight(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripSightRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(true)
	if err != nil {
		return err
	}
	var sight store.TripSight
	if err := fields.into(&sight); err != nil {
		return err
	}
	sight.CreatedBy = caller.User.ID
	sight.InterestedUserIDs = []bson.ObjectID{}
	if deref(request.Interested) {
		sight.InterestedUserIDs = []bson.ObjectID{caller.User.ID}
	}
	return s.changeTrip(w, r, caller, http.StatusCreated, func(trip *store.Trip) error {
		if sight.StopID != "" {
			if err := s.requireStopID(r.Context(), trip, "stopId", sight.StopID); err != nil {
				return err
			}
		}
		if err := s.checkTripDate(r, trip, sight.Date); err != nil {
			return err
		}
		count, err := s.store.TripSights().Count(r.Context(), caller.HouseholdID, trip.ID)
		if err != nil {
			return err
		}
		if count >= maxTripSights {
			return badRequest("a trip can have at most %d sights", maxTripSights)
		}
		return s.store.TripSights().Create(r.Context(), caller.HouseholdID, trip.ID, &sight)
	})
}

func (s *Server) updateTripSight(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripSightRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(false)
	if err != nil {
		return err
	}
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		current, id, err := requireTripPart(r, s.store.TripSights(), trip, "sightId")
		if err != nil {
			return err
		}
		// Only what changes is checked: a form sends the old values back, and a
		// sight left outside the trip must stay editable.
		if stopID, ok := fields.set["stopId"].(string); ok && stopID != "" && stopID != current.StopID {
			if err := s.requireStopID(r.Context(), trip, "stopId", stopID); err != nil {
				return err
			}
		}
		if date, ok := fields.set["date"].(string); ok && date != current.Date {
			if err := s.checkTripDate(r, trip, date); err != nil {
				return err
			}
		}
		return updateTripPart(r.Context(), s.store.TripSights(), trip, id, fields, request.Interested, caller.User.ID)
	})
}

func (s *Server) deleteTripSight(w http.ResponseWriter, r *http.Request, caller principal) error {
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		id, err := pathID(r, "sightId")
		if err != nil {
			return err
		}
		if err := s.detachFiles(r.Context(), trip, "sightId", id.Hex()); err != nil {
			return err
		}
		return s.store.TripSights().Delete(r.Context(), caller.HouseholdID, trip.ID, id)
	})
}
