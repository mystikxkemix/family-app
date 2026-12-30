package api

import (
	"context"
	"net/http"
	"slices"
	"time"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Limits of the chores (issue #3).
const maxChoresPerHousehold = 200

// maxEveryCount is the longest interval of each unit.
var maxEveryCount = map[string]int{store.ChoreUnitDay: 365, store.ChoreUnitWeek: 52, store.ChoreUnitMonth: 24}

// errStaleChore answers "done" or "skip" on a chore that changed since the
// client read it (double tap, or someone else was first): reload.
var errStaleChore = &apiError{Status: http.StatusConflict, Code: "stale_chore", Message: "the chore changed, reload it"}

type choreRequest struct {
	Name     *string           `json:"name"`
	Emoji    *string           `json:"emoji"`
	Every    *store.ChoreEvery `json:"every"`
	Rotation *[]string         `json:"rotation"`
	DueDate  *string           `json:"dueDate"`
}

// choreChanges is a validated request: only the fields that are not nil change.
type choreChanges struct {
	name, emoji *string
	every       *store.ChoreEvery
	rotation    []bson.ObjectID
	due         *time.Time
}

// choreChanges validates a request. Creating needs name, every and rotation.
func (s *Server) choreChanges(ctx context.Context, caller principal, request choreRequest, creating bool) (choreChanges, error) {
	changes := choreChanges{}
	if request.Name != nil || creating {
		name, err := cleanText("name", deref(request.Name), true, 60)
		if err != nil {
			return changes, err
		}
		changes.name = &name
	}
	if request.Emoji != nil || creating {
		emoji, err := cleanText("emoji", deref(request.Emoji), false, 8)
		if err != nil {
			return changes, err
		}
		changes.emoji = &emoji
	}
	if request.DueDate != nil {
		due, err := parseDay("dueDate", *request.DueDate)
		if err != nil {
			return changes, err
		}
		if due.Year() < 2000 || due.Year() > 2100 {
			return changes, badRequest("dueDate is out of range")
		}
		changes.due = &due
	}
	if request.Every != nil {
		if err := checkEvery(*request.Every); err != nil {
			return changes, err
		}
		changes.every = request.Every
	} else if creating {
		return changes, badRequest("every is required")
	}
	if request.Rotation != nil || creating {
		rotation, err := s.choreRotation(ctx, caller.HouseholdID, deref(request.Rotation))
		if err != nil {
			return changes, err
		}
		changes.rotation = rotation
	}
	return changes, nil
}

// checkEvery validates a frequency. weekday and monthDay may be left out: they
// are then taken from the due date (see completeEvery).
func checkEvery(every store.ChoreEvery) error {
	if err := oneOf("every.unit", every.Unit, store.ChoreUnitDay, store.ChoreUnitWeek, store.ChoreUnitMonth); err != nil {
		return err
	}
	if every.Count < 1 || every.Count > maxEveryCount[every.Unit] {
		return badRequest("every.count must be 1 to %d for %s", maxEveryCount[every.Unit], every.Unit)
	}
	if every.Weekday != 0 && (every.Unit != store.ChoreUnitWeek || every.Weekday < 1 || every.Weekday > 7) {
		return badRequest("every.weekday must be 1 (Monday) to 7, for weeks only")
	}
	if every.MonthDay != 0 && (every.Unit != store.ChoreUnitMonth || every.MonthDay < 1 || every.MonthDay > 31) {
		return badRequest("every.monthDay must be 1 to 31, for months only")
	}
	return nil
}

// completeEvery fills a missing weekday or month day from a day.
func completeEvery(every store.ChoreEvery, day time.Time) store.ChoreEvery {
	if every.Unit == store.ChoreUnitWeek && every.Weekday == 0 {
		every.Weekday = isoWeekday(day)
	}
	if every.Unit == store.ChoreUnitMonth && every.MonthDay == 0 {
		every.MonthDay = day.Day()
	}
	return every
}

// choreRotation checks a turn order: at least one member of the household,
// each only once.
func (s *Server) choreRotation(ctx context.Context, householdID bson.ObjectID, ids []string) ([]bson.ObjectID, error) {
	if len(ids) == 0 {
		return nil, badRequest("rotation needs at least one member")
	}
	members, err := s.store.HouseholdMembers(ctx, householdID)
	if err != nil {
		return nil, err
	}
	rotation := make([]bson.ObjectID, 0, len(ids))
	for _, text := range ids {
		id, err := bson.ObjectIDFromHex(text)
		if err != nil || !slices.ContainsFunc(members, func(member store.User) bool { return member.ID == id }) {
			return nil, badRequest("rotation: not a member of the household")
		}
		if slices.Contains(rotation, id) {
			return nil, badRequest("rotation: each member only once")
		}
		rotation = append(rotation, id)
	}
	return rotation, nil
}

// householdToday returns today's day in the household time zone.
func (s *Server) householdToday(ctx context.Context, householdID bson.ObjectID) (time.Time, error) {
	household, err := s.store.HouseholdByID(ctx, householdID)
	if err != nil {
		return time.Time{}, err
	}
	zone, err := loadTimezone(household.TimezoneName())
	if err != nil {
		// A stored name this server does not know (never expected).
		s.log.Warn("unknown household time zone", "timezone", household.Timezone)
		zone = time.UTC
	}
	return dayOf(s.now(), zone), nil
}

type choresResponse struct {
	// Today is the current day in the household time zone, so every phone and
	// browser agrees on what is late.
	Today  string        `json:"today"`
	Chores []store.Chore `json:"chores"`
}

func (s *Server) listChores(w http.ResponseWriter, r *http.Request, caller principal) error {
	today, err := s.householdToday(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	chores, err := s.store.Chores(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, choresResponse{Today: today.Format(dayLayout), Chores: chores})
	return nil
}

func (s *Server) createChore(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request choreRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	changes, err := s.choreChanges(r.Context(), caller, request, true)
	if err != nil {
		return err
	}
	count, err := s.store.CountChores(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	if count >= maxChoresPerHousehold {
		return badRequest("a household can have at most %d chores", maxChoresPerHousehold)
	}
	today, err := s.householdToday(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	chore := &store.Chore{
		HouseholdID: caller.HouseholdID,
		Name:        *changes.name,
		Emoji:       *changes.emoji,
		CreatedBy:   caller.User.ID,
	}
	if changes.due != nil {
		chore.Every = completeEvery(*changes.every, *changes.due)
		chore.DueDate = changes.due.Format(dayLayout)
	} else {
		chore.Every = completeEvery(*changes.every, today)
		chore.DueDate = firstDue(chore.Every, today).Format(dayLayout)
	}
	chore.SetRotation(changes.rotation)
	if err := s.store.CreateChore(r.Context(), chore); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, chore)
	return nil
}

// changeChore applies a change to the chore of the path and answers with it.
func (s *Server) changeChore(w http.ResponseWriter, r *http.Request, caller principal, change func(*store.Chore) error) error {
	choreID, err := pathID(r, "choreId")
	if err != nil {
		return err
	}
	chore, err := s.store.ChangeChore(r.Context(), caller.HouseholdID, choreID, change)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, chore)
	return nil
}

func (s *Server) updateChore(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request choreRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	changes, err := s.choreChanges(r.Context(), caller, request, false)
	if err != nil {
		return err
	}
	return s.changeChore(w, r, caller, func(chore *store.Chore) error {
		if changes.name != nil {
			chore.Name = *changes.name
		}
		if changes.emoji != nil {
			chore.Emoji = *changes.emoji
		}
		if changes.due != nil {
			chore.DueDate = changes.due.Format(dayLayout)
		}
		if changes.every != nil {
			due, err := parseDay("dueDate", chore.DueDate)
			if err != nil {
				return err
			}
			chore.Every = completeEvery(*changes.every, due)
		}
		if changes.rotation != nil {
			chore.SetRotation(changes.rotation)
		}
		return nil
	})
}

func (s *Server) deleteChore(w http.ResponseWriter, r *http.Request, caller principal) error {
	choreID, err := pathID(r, "choreId")
	if err != nil {
		return err
	}
	if err := s.store.DeleteChore(r.Context(), caller.HouseholdID, choreID); err != nil {
		return err
	}
	noContent(w)
	return nil
}

// seenChoreRequest is what "done" and "skip" send: the version the client saw.
type seenChoreRequest struct {
	Version *int64 `json:"version"`
}

// decodeSeenVersion reads the version of a "done" or "skip" request.
func decodeSeenVersion(r *http.Request) (int64, error) {
	var request seenChoreRequest
	if err := decodeJSON(r, &request); err != nil {
		return 0, err
	}
	if request.Version == nil {
		return 0, badRequest("version is required")
	}
	return *request.Version, nil
}

// doneChore records that the chore was done (anyone may say so), passes the
// turn to the person after the one who was on turn and sets the next date.
func (s *Server) doneChore(w http.ResponseWriter, r *http.Request, caller principal) error {
	version, err := decodeSeenVersion(r)
	if err != nil {
		return err
	}
	today, err := s.householdToday(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	return s.changeChore(w, r, caller, func(chore *store.Chore) error {
		if chore.Version != version {
			return errStaleChore
		}
		due, err := parseDay("dueDate", chore.DueDate)
		if err != nil {
			return err
		}
		chore.DueDate = nextDue(chore.Every, due, today).Format(dayLayout)
		now, by := s.now().UTC().Truncate(time.Millisecond), caller.User.ID
		chore.LastDoneAt, chore.LastDoneBy = &now, &by
		chore.PassTurn()
		return nil
	})
}

// skipChore passes the turn to the next person; the date stays.
func (s *Server) skipChore(w http.ResponseWriter, r *http.Request, caller principal) error {
	version, err := decodeSeenVersion(r)
	if err != nil {
		return err
	}
	return s.changeChore(w, r, caller, func(chore *store.Chore) error {
		if chore.Version != version {
			return errStaleChore
		}
		chore.PassTurn()
		return nil
	})
}

type assignChoreRequest struct {
	UserID string `json:"userId"`
}

// assignChore gives the current turn to a member of the rotation. The order
// then continues from that person.
func (s *Server) assignChore(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request assignChoreRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	userID, err := bson.ObjectIDFromHex(request.UserID)
	if err != nil {
		return badRequest("userId is not a valid id")
	}
	return s.changeChore(w, r, caller, func(chore *store.Chore) error {
		if !slices.Contains(chore.Rotation, userID) {
			return badRequest("userId: not in the rotation of this chore")
		}
		chore.AssigneeID = &userID
		return nil
	})
}
