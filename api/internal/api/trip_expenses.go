package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const maxTripExpenses = 2000

type tripExpenseRequest struct {
	Label       *string `json:"label"`
	Category    *string `json:"category"`
	AmountCents *int64  `json:"amountCents"`
	Currency    *string `json:"currency"`
	Date        *string `json:"date"`
	PaidBy      *string `json:"paidBy"`
}

func (request tripExpenseRequest) fields(creating bool) (*tripFields, error) {
	f := newTripFields(creating)
	f.text("label", request.Label, false, 120)
	f.choice("category", request.Category, "other", store.TripExpenseKinds)
	f.day("date", request.Date)
	number(f, "amountCents", request.AmountCents, 1, maxTripCents)
	if creating && request.AmountCents == nil {
		f.fail(badRequest("amountCents is required"))
	}
	return f, f.err
}

// expenseRate sets the currency of an expense and its EUR value, kept as it was
// when the entry was saved: EUR, or the currency of the trip.
func expenseRate(f *tripFields, trip *store.Trip, value string) error {
	currency := strings.ToUpper(strings.TrimSpace(value))
	switch currency {
	case "", "EUR":
		f.set["currency"], f.set["rate"] = "EUR", 1.0
	case trip.Currency:
		f.set["currency"], f.set["rate"] = currency, trip.ExchangeRate
	default:
		return badRequest("currency must be EUR or the currency of the trip")
	}
	return nil
}

// expensePayer sets paidBy, a member of the household.
func (s *Server) expensePayer(ctx context.Context, f *tripFields, householdID bson.ObjectID, hex string) error {
	id, err := s.member(ctx, householdID, hex)
	if errors.Is(err, store.ErrNotFound) {
		return badRequest("paidBy must be a member of your household")
	}
	f.set["paidBy"] = id
	return err
}

func (s *Server) createTripExpense(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripExpenseRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(true)
	if err != nil {
		return err
	}
	return s.changeTrip(w, r, caller, http.StatusCreated, func(trip *store.Trip) error {
		if err := expenseRate(fields, trip, deref(request.Currency)); err != nil {
			return err
		}
		paidBy := deref(request.PaidBy)
		if paidBy == "" {
			paidBy = caller.User.ID.Hex()
		}
		if err := s.expensePayer(r.Context(), fields, caller.HouseholdID, paidBy); err != nil {
			return err
		}
		count, err := s.store.TripExpenses().Count(r.Context(), caller.HouseholdID, trip.ID)
		if err != nil {
			return err
		}
		if count >= maxTripExpenses {
			return badRequest("a trip can have at most %d expenses", maxTripExpenses)
		}
		var expense store.TripExpense
		if err := fields.into(&expense); err != nil {
			return err
		}
		expense.CreatedBy = caller.User.ID
		return s.store.TripExpenses().Create(r.Context(), caller.HouseholdID, trip.ID, &expense)
	})
}

func (s *Server) updateTripExpense(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripExpenseRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(false)
	if err != nil {
		return err
	}
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		current, id, err := requireTripPart(r, s.store.TripExpenses(), trip, "expenseId")
		if err != nil {
			return err
		}
		// The same currency keeps the stored rate.
		if request.Currency != nil && !strings.EqualFold(strings.TrimSpace(*request.Currency), current.Currency) {
			if err := expenseRate(fields, trip, *request.Currency); err != nil {
				return err
			}
		}
		// A former member stays the payer of their old entries.
		if paidBy := deref(request.PaidBy); paidBy != "" && paidBy != current.PaidBy.Hex() {
			if err := s.expensePayer(r.Context(), fields, caller.HouseholdID, paidBy); err != nil {
				return err
			}
		}
		return updateTripPart(r.Context(), s.store.TripExpenses(), trip, id, fields, nil, caller.User.ID)
	})
}

func (s *Server) deleteTripExpense(w http.ResponseWriter, r *http.Request, caller principal) error {
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		id, err := pathID(r, "expenseId")
		if err != nil {
			return err
		}
		return s.store.TripExpenses().Delete(r.Context(), caller.HouseholdID, trip.ID, id)
	})
}
