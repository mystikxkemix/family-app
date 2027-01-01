package api

import (
	"context"
	"net/http"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const maxTripStops = 30

type tripStopRequest struct {
	Name        *string  `json:"name"`
	Nights      *int     `json:"nights"`
	Note        *string  `json:"note"`
	Lat         *float64 `json:"lat"`
	Lon         *float64 `json:"lon"`
	CountryCode *string  `json:"countryCode"`
	Clear       []string `json:"clear"`
}

func (request tripStopRequest) fields(creating bool) (*tripFields, error) {
	f := newTripFields(creating)
	f.text("name", request.Name, true, 80)
	f.text("note", request.Note, false, 1000)
	number(f, "nights", request.Nights, 0, 60)
	f.coordinates(request.Lat, request.Lon)
	f.country("countryCode", request.CountryCode)
	f.clear(request.Clear, "lat", "lon")
	return f, f.err
}

func (s *Server) createTripStop(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripStopRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(true)
	if err != nil {
		return err
	}
	var stop store.TripStop
	if err := fields.into(&stop); err != nil {
		return err
	}
	return s.changeTrip(w, r, caller, http.StatusCreated, func(trip *store.Trip) error {
		stops, err := s.store.TripStops().OfTrip(r.Context(), caller.HouseholdID, trip.ID)
		if err != nil {
			return err
		}
		if len(stops) >= maxTripStops {
			return badRequest("a trip can have at most %d stops", maxTripStops)
		}
		stop.Position = 1
		if len(stops) > 0 {
			stop.Position = stops[len(stops)-1].Position + 1
		}
		return s.store.TripStops().Create(r.Context(), caller.HouseholdID, trip.ID, &stop)
	})
}

// requireTripPart reads the id of a part of the trip from the path and loads it.
func requireTripPart[T any, P interface {
	*T
	Part() *store.TripPart
}](r *http.Request, parts store.TripParts[T, P], trip *store.Trip, name string) (*T, bson.ObjectID, error) {
	id, err := pathID(r, name)
	if err != nil {
		return nil, id, err
	}
	part, err := parts.ByID(r.Context(), trip.HouseholdID, trip.ID, id)
	return part, id, err
}

// updateTripPart applies fields (and a heart, when interested is set) to a part.
func updateTripPart[T any, P interface {
	*T
	Part() *store.TripPart
}](ctx context.Context, parts store.TripParts[T, P], trip *store.Trip, id bson.ObjectID, fields *tripFields, interested *bool, userID bson.ObjectID) error {
	update := bson.M{}
	if len(fields.set) > 0 {
		update["$set"] = fields.set
	}
	addInterest(update, interested, userID)
	if len(update) == 0 {
		return nil
	}
	return parts.Update(ctx, trip.HouseholdID, trip.ID, id, update)
}

func (s *Server) updateTripStop(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripStopRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(false)
	if err != nil {
		return err
	}
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		_, id, err := requireTripPart(r, s.store.TripStops(), trip, "stopId")
		if err != nil {
			return err
		}
		return updateTripPart(r.Context(), s.store.TripStops(), trip, id, fields, nil, caller.User.ID)
	})
}

// deleteTripStop also deletes its stays and the journeys from or to it; its
// sights stay, without a stop.
func (s *Server) deleteTripStop(w http.ResponseWriter, r *http.Request, caller principal) error {
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		_, id, err := requireTripPart(r, s.store.TripStops(), trip, "stopId")
		if err != nil {
			return err
		}
		ctx, household, hex := r.Context(), caller.HouseholdID, id.Hex()
		ofStop := bson.M{"$or": bson.A{bson.M{"stopId": hex}, bson.M{"fromStopId": hex}, bson.M{"toStopId": hex}}}
		if err := s.detachStopFiles(ctx, trip, hex); err != nil {
			return err
		}
		if err := s.store.TripOptions().DeleteMany(ctx, household, trip.ID, ofStop); err != nil {
			return err
		}
		if err := s.store.TripSights().UpdateMany(ctx, household, trip.ID, bson.M{"stopId": hex}, bson.M{"$set": bson.M{"stopId": ""}}); err != nil {
			return err
		}
		if err := s.store.TripStops().Delete(ctx, household, trip.ID, id); err != nil {
			return err
		}
		stops, err := s.store.TripStops().OfTrip(ctx, household, trip.ID)
		if err != nil {
			return err
		}
		ids := make([]bson.ObjectID, len(stops))
		for i, stop := range stops {
			ids[i] = stop.ID
		}
		return s.positionStops(ctx, trip, ids)
	})
}

// positionStops writes the positions 1..n in the order of ids.
func (s *Server) positionStops(ctx context.Context, trip *store.Trip, ids []bson.ObjectID) error {
	for i, id := range ids {
		update := bson.M{"$set": bson.M{"position": i + 1}}
		if err := s.store.TripStops().Update(ctx, trip.HouseholdID, trip.ID, id, update); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) orderTripStops(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request struct {
		IDs []string `json:"ids"`
	}
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		stops, err := s.store.TripStops().OfTrip(r.Context(), caller.HouseholdID, trip.ID)
		if err != nil {
			return err
		}
		left := make(map[string]bson.ObjectID, len(stops))
		for _, stop := range stops {
			left[stop.ID.Hex()] = stop.ID
		}
		invalid := badRequest("ids must list every stop of the trip exactly once")
		if len(request.IDs) != len(stops) {
			return invalid
		}
		ids := make([]bson.ObjectID, 0, len(stops))
		for _, hex := range request.IDs {
			id, ok := left[hex]
			if !ok {
				return invalid
			}
			delete(left, hex)
			ids = append(ids, id)
		}
		return s.positionStops(r.Context(), trip, ids)
	})
}
