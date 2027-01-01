package api

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const maxTripTasks = 300

type tripTaskRequest struct {
	Section    *string `json:"section"`
	Text       *string `json:"text"`
	AssigneeID *string `json:"assigneeId"`
	Checked    *bool   `json:"checked"`
	Position   *int    `json:"position"`
}

func (request tripTaskRequest) fields(creating bool) (*tripFields, error) {
	f := newTripFields(creating)
	f.choice("section", request.Section, "", store.TripTaskSections)
	f.text("text", request.Text, true, 200)
	f.text("assigneeId", request.AssigneeID, false, 24)
	f.flag("checked", request.Checked)
	number(f, "position", request.Position, 0, 1_000_000)
	return f, f.err
}

// checkAssignee: a task is for a member of the household, or for nobody.
func (s *Server) checkAssignee(ctx context.Context, householdID bson.ObjectID, hex string) error {
	if hex == "" {
		return nil
	}
	if _, err := s.member(ctx, householdID, hex); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return badRequest("assigneeId must be a member of your household")
		}
		return err
	}
	return nil
}

// member returns the id of a household member, or store.ErrNotFound.
func (s *Server) member(ctx context.Context, householdID bson.ObjectID, hex string) (bson.ObjectID, error) {
	id, err := bson.ObjectIDFromHex(hex)
	if err != nil {
		return id, store.ErrNotFound
	}
	user, err := s.store.UserByID(ctx, id)
	if err == nil && user.HouseholdID != householdID {
		err = store.ErrNotFound
	}
	return id, err
}

// nextTaskPosition is the position after the last task.
func nextTaskPosition(tasks []store.TripTask) int {
	position := 1
	for _, task := range tasks {
		position = max(position, task.Position+1)
	}
	return position
}

func (s *Server) createTripTask(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripTaskRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(true)
	if err != nil {
		return err
	}
	var task store.TripTask
	if err := fields.into(&task); err != nil {
		return err
	}
	return s.changeTrip(w, r, caller, http.StatusCreated, func(trip *store.Trip) error {
		if err := s.checkAssignee(r.Context(), caller.HouseholdID, task.AssigneeID); err != nil {
			return err
		}
		tasks, err := s.store.TripTasks().OfTrip(r.Context(), caller.HouseholdID, trip.ID)
		if err != nil {
			return err
		}
		if len(tasks) >= maxTripTasks {
			return badRequest("a trip can have at most %d tasks", maxTripTasks)
		}
		if request.Position == nil {
			task.Position = nextTaskPosition(tasks)
		}
		return s.store.TripTasks().Create(r.Context(), caller.HouseholdID, trip.ID, &task)
	})
}

func (s *Server) updateTripTask(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request tripTaskRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(false)
	if err != nil {
		return err
	}
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		current, id, err := requireTripPart(r, s.store.TripTasks(), trip, "taskId")
		if err != nil {
			return err
		}
		if hex, ok := fields.set["assigneeId"].(string); ok && hex != current.AssigneeID {
			if err := s.checkAssignee(r.Context(), caller.HouseholdID, hex); err != nil {
				return err
			}
		}
		return updateTripPart(r.Context(), s.store.TripTasks(), trip, id, fields, nil, caller.User.ID)
	})
}

func (s *Server) deleteTripTask(w http.ResponseWriter, r *http.Request, caller principal) error {
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		id, err := pathID(r, "taskId")
		if err != nil {
			return err
		}
		return s.store.TripTasks().Delete(r.Context(), caller.HouseholdID, trip.ID, id)
	})
}

// copyTripTasks copies the checklist lines of another trip that are not
// already in the same section, unchecked and for nobody.
func (s *Server) copyTripTasks(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request struct {
		FromTripID string   `json:"fromTripId"`
		Sections   []string `json:"sections"`
	}
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fromID, err := bson.ObjectIDFromHex(request.FromTripID)
	if err != nil {
		return badRequest("fromTripId is required")
	}
	if len(request.Sections) == 0 {
		return badRequest("sections is required")
	}
	for _, section := range request.Sections {
		if err := oneOf("sections", section, store.TripTaskSections...); err != nil {
			return err
		}
	}
	return s.changeTrip(w, r, caller, http.StatusCreated, func(trip *store.Trip) error {
		ctx, household := r.Context(), caller.HouseholdID
		if _, err := s.store.TripByID(ctx, household, fromID); err != nil {
			return err
		}
		source, err := s.store.TripTasks().OfTrip(ctx, household, fromID)
		if err != nil {
			return err
		}
		tasks, err := s.store.TripTasks().OfTrip(ctx, household, trip.ID)
		if err != nil {
			return err
		}
		key := func(task store.TripTask) string { return task.Section + "\x00" + foldText(task.Text) }
		present := map[string]bool{}
		for _, task := range tasks {
			present[key(task)] = true
		}
		position := nextTaskPosition(tasks)
		var added []store.TripTask
		for _, task := range source {
			if !slices.Contains(request.Sections, task.Section) || present[key(task)] {
				continue
			}
			present[key(task)] = true
			added = append(added, store.TripTask{Section: task.Section, Text: task.Text, Position: position})
			position++
		}
		if len(tasks)+len(added) > maxTripTasks {
			return badRequest("a trip can have at most %d tasks", maxTripTasks)
		}
		for i := range added {
			if err := s.store.TripTasks().Create(ctx, household, trip.ID, &added[i]); err != nil {
				return err
			}
		}
		return nil
	})
}
