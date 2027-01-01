package api

import (
	"context"
	"net/http"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	maxTripOptions = 300
	// maxTripMinutes is the longest duration of a journey or a visit.
	maxTripMinutes = 100_000
)

type tripOptionRequest struct {
	Kind            *string  `json:"kind"`
	StopID          *string  `json:"stopId"`
	FromStopID      *string  `json:"fromStopId"`
	ToStopID        *string  `json:"toStopId"`
	Name            *string  `json:"name"`
	Mode            *string  `json:"mode"`
	Status          *string  `json:"status"`
	PriceCents      *int64   `json:"priceCents"`
	DurationMinutes *int     `json:"durationMinutes"`
	DepartTime      *string  `json:"departTime"`
	ArriveTime      *string  `json:"arriveTime"`
	Area            *string  `json:"area"`
	Breakfast       *string  `json:"breakfast"`
	Address         *string  `json:"address"`
	Phone           *string  `json:"phone"`
	URL             *string  `json:"url"`
	ImageURL        *string  `json:"imageUrl"`
	Note            *string  `json:"note"`
	CancelBy        *string  `json:"cancelBy"`
	Reference       *string  `json:"reference"`
	Lat             *float64 `json:"lat"`
	Lon             *float64 `json:"lon"`
	Interested      *bool    `json:"interested"`
	Clear           []string `json:"clear"`
}

// fields validates everything but the immutable kind and slot. kind is the
// kind of the option.
func (request tripOptionRequest) fields(creating bool, kind string) (*tripFields, error) {
	f := newTripFields(creating)
	f.text("name", request.Name, true, 120)
	f.choice("status", request.Status, store.TripOptionOpen, store.TripOptionStatuses)
	if kind == store.TripOptionTransport {
		f.choice("mode", request.Mode, "other", store.TripModes)
	} else if deref(request.Mode) != "" {
		f.fail(badRequest("a stay has no mode"))
	} else if creating {
		f.set["mode"] = ""
	}
	number(f, "priceCents", request.PriceCents, 0, maxTripCents)
	number(f, "durationMinutes", request.DurationMinutes, 0, maxTripMinutes)
	f.clock("departTime", request.DepartTime)
	f.clock("arriveTime", request.ArriveTime)
	f.text("area", request.Area, false, 120)
	f.text("breakfast", request.Breakfast, false, 80)
	f.text("address", request.Address, false, 300)
	f.text("phone", request.Phone, false, 40)
	f.link("url", request.URL)
	f.link("imageUrl", request.ImageURL)
	f.text("note", request.Note, false, 1000)
	f.day("cancelBy", request.CancelBy)
	f.text("reference", request.Reference, false, 80)
	f.coordinates(request.Lat, request.Lon)
	f.clear(request.Clear, "priceCents", "durationMinutes", "lat", "lon")
	return f, f.err
}

// requireStopID checks that an id is a stop of the trip.
func (s *Server) requireStopID(ctx context.Context, trip *store.Trip, field, hex string) error {
	invalid := badRequest("%s must be a stop of this trip", field)
	id, err := bson.ObjectIDFromHex(hex)
	if err != nil {
		return invalid
	}
	_, err = s.store.TripStops().ByID(ctx, trip.HouseholdID, trip.ID, id)
	if err == store.ErrNotFound {
		return invalid
	}
	return err
}

// checkOptionSlot checks the slot of a new option: a stop for a stay, two
// different places for a journey ("" is home).
func (s *Server) checkOptionSlot(ctx context.Context, trip *store.Trip, option store.TripOption) error {
	if option.Kind == store.TripOptionStay {
		if option.FromStopID != "" || option.ToStopID != "" {
			return badRequest("a stay has no fromStopId or toStopId")
		}
		return s.requireStopID(ctx, trip, "stopId", option.StopID)
	}
	if option.StopID != "" {
		return badRequest("a transport has no stopId")
	}
	if option.FromStopID == option.ToStopID {
		return badRequest("fromStopId and toStopId must differ")
	}
	for field, hex := range map[string]string{"fromStopId": option.FromStopID, "toStopId": option.ToStopID} {
		if hex != "" {
			if err := s.requireStopID(ctx, trip, field, hex); err != nil {
				return err
			}
		}
	}
	return nil
}

// selectOption keeps one chosen or booked option per slot: the other chosen
// ones go back to "option". A booked one is never replaced (409 slot_booked).
func (s *Server) selectOption(ctx context.Context, trip *store.Trip, selected store.TripOption) error {
	options, err := s.store.TripOptions().OfTrip(ctx, trip.HouseholdID, trip.ID)
	if err != nil {
		return err
	}
	var others []bson.ObjectID
	for _, option := range options {
		if option.ID == selected.ID || option.Kind != selected.Kind || slotKey(option) != slotKey(selected) {
			continue
		}
		switch option.Status {
		case store.TripOptionBooked:
			return &apiError{Status: http.StatusConflict, Code: "slot_booked", Message: "another option is already booked"}
		case store.TripOptionChosen:
			others = append(others, option.ID)
		}
	}
	if len(others) == 0 {
		return nil
	}
	return s.store.TripOptions().UpdateMany(ctx, trip.HouseholdID, trip.ID,
		bson.M{"_id": bson.M{"$in": others}}, bson.M{"$set": bson.M{"status": store.TripOptionOpen}})
}

func (s *Server) createTripOption(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripOptionRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	kind := deref(request.Kind)
	if err := oneOf("kind", kind, store.TripOptionStay, store.TripOptionTransport); err != nil {
		return err
	}
	fields, err := request.fields(true, kind)
	if err != nil {
		return err
	}
	var option store.TripOption
	if err := fields.into(&option); err != nil {
		return err
	}
	option.Kind = kind
	option.StopID, option.FromStopID, option.ToStopID = deref(request.StopID), deref(request.FromStopID), deref(request.ToStopID)
	option.CreatedBy = caller.User.ID
	option.InterestedUserIDs = []bson.ObjectID{}
	if deref(request.Interested) {
		option.InterestedUserIDs = []bson.ObjectID{caller.User.ID}
	}
	return s.changeTrip(w, r, caller, http.StatusCreated, func(trip *store.Trip) error {
		if err := s.checkOptionSlot(r.Context(), trip, option); err != nil {
			return err
		}
		count, err := s.store.TripOptions().Count(r.Context(), caller.HouseholdID, trip.ID)
		if err != nil {
			return err
		}
		if count >= maxTripOptions {
			return badRequest("a trip can have at most %d options", maxTripOptions)
		}
		if option.Status != store.TripOptionOpen {
			if err := s.selectOption(r.Context(), trip, option); err != nil {
				return err
			}
		}
		return s.store.TripOptions().Create(r.Context(), caller.HouseholdID, trip.ID, &option)
	})
}

func (s *Server) updateTripOption(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripOptionRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		current, id, err := requireTripPart(r, s.store.TripOptions(), trip, "optionId")
		if err != nil {
			return err
		}
		for _, immutable := range []struct {
			name  string
			sent  *string
			value string
		}{
			{"kind", request.Kind, current.Kind},
			{"stopId", request.StopID, current.StopID},
			{"fromStopId", request.FromStopID, current.FromStopID},
			{"toStopId", request.ToStopID, current.ToStopID},
		} {
			if immutable.sent != nil && *immutable.sent != immutable.value {
				return badRequest("%s cannot be changed", immutable.name)
			}
		}
		fields, err := request.fields(false, current.Kind)
		if err != nil {
			return err
		}
		if status, ok := fields.set["status"].(string); ok && status != store.TripOptionOpen {
			if err := s.selectOption(r.Context(), trip, *current); err != nil {
				return err
			}
		}
		return updateTripPart(r.Context(), s.store.TripOptions(), trip, id, fields, request.Interested, caller.User.ID)
	})
}

func (s *Server) deleteTripOption(w http.ResponseWriter, r *http.Request, caller principal) error {
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		id, err := pathID(r, "optionId")
		if err != nil {
			return err
		}
		if err := s.detachFiles(r.Context(), trip, "optionId", id.Hex()); err != nil {
			return err
		}
		return s.store.TripOptions().Delete(r.Context(), caller.HouseholdID, trip.ID, id)
	})
}
