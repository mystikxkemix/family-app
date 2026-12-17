package api

import (
	"net/http"
	"strings"
	"time"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Real spending of a budget month (issue #20). Each entry is its own document
// (collection budget_expenses), saved at once, so it never touches the month
// draft and two people adding spending at the same time never conflict.
//
// Only "card" lines track spending: they are the variable ones (food, fuel).
// An entry of a line that is not tracked (deleted, or not paid by card) counts
// in "Other". Labels and amounts are private like the salaries: never in logs
// or push.

const (
	// maxExpensesPerMonth limits the entries of one month.
	maxExpensesPerMonth = 2000
	maxExpenseLabel     = 100
	dayLayout           = "2006-01-02"
	// otherLine is the ?line= filter of the entries that fit no tracked line.
	otherLine = "other"
)

// budgetSpending is what was spent in a month, compared with the plan.
type budgetSpending struct {
	// Lines is the sum spent on each tracked line, by line id (0 when nothing).
	Lines map[string]int64 `json:"lines"`
	// Other is the sum of the entries that fit no tracked line.
	Other int64 `json:"other"`
	// Total of all entries, "Other" included.
	Total int64 `json:"total"`
	// Planned is the sum of the monthly parts of the tracked lines.
	Planned int64 `json:"planned"`
	// Count is the number of entries.
	Count int64 `json:"count"`
}

// tracksSpending tells if the spending of a line is compared with its plan.
func tracksSpending(line store.BudgetLine) bool {
	return line.Payment == store.PaymentCard
}

// trackedLines returns the ids of the lines of a month that track spending.
func trackedLines(month store.BudgetMonth) map[string]bool {
	tracked := make(map[string]bool, len(month.Lines))
	for _, line := range month.Lines {
		if tracksSpending(line) {
			tracked[line.ID] = true
		}
	}
	return tracked
}

// computeSpending compares the sums spent by line with the monthly parts of
// the tracked lines.
func computeSpending(month store.BudgetMonth, results budgetResults, sums store.BudgetSpending) budgetSpending {
	spending := budgetSpending{Lines: make(map[string]int64, len(month.Lines)), Count: sums.Count}
	tracked := trackedLines(month)
	for id := range tracked {
		spending.Lines[id] = 0
		spending.Planned += results.Monthly[id]
	}
	for id, sum := range sums.ByLine {
		spending.Total += sum
		if tracked[id] {
			spending.Lines[id] = sum
		} else {
			spending.Other += sum
		}
	}
	return spending
}

// budgetExpenseView is an entry as the clients see it.
type budgetExpenseView struct {
	store.BudgetExpense
	// CreatedByName is empty when the author left the household.
	CreatedByName string `json:"createdByName"`
}

func expenseView(expense store.BudgetExpense, names map[bson.ObjectID]string) budgetExpenseView {
	return budgetExpenseView{BudgetExpense: expense, CreatedByName: names[expense.CreatedBy]}
}

type budgetExpenseRequest struct {
	LineID *string `json:"lineId"`
	Amount *int64  `json:"amount"`
	Date   *string `json:"date"`
	Label  *string `json:"label"`
}

// fields validates the request against its month and returns the fields it sets.
func (request budgetExpenseRequest) fields(creating bool, month store.BudgetMonth) (bson.M, error) {
	set := bson.M{}
	if request.LineID != nil || creating {
		lineID := deref(request.LineID)
		if lineID != "" && !hasLine(month, lineID) {
			return nil, badRequest("lineId %q is not a line of this month", lineID)
		}
		set["lineId"] = lineID
	}
	if request.Amount != nil || creating {
		amount := deref(request.Amount)
		if amount <= 0 || amount > maxAmount {
			return nil, badRequest("amount must be between 1 and %d cents", int64(maxAmount))
		}
		set["amount"] = amount
	}
	if request.Date != nil || creating {
		date := deref(request.Date)
		day, err := time.Parse(dayLayout, date)
		if err != nil || day.Format(dayLayout) != date || day.Format(monthLayout) != month.Month {
			return nil, badRequest("date must be a day of %s (YYYY-MM-DD)", month.Month)
		}
		set["date"] = date
	}
	if request.Label != nil || creating {
		label, err := cleanText("label", deref(request.Label), false, maxExpenseLabel)
		if err != nil {
			return nil, err
		}
		set["label"] = label
	}
	return set, nil
}

func hasLine(month store.BudgetMonth, id string) bool {
	for _, line := range month.Lines {
		if line.ID == id {
			return true
		}
	}
	return false
}

// expenseMonth reads the month of the path. 404 when it is not valid or does
// not exist.
func (s *Server) expenseMonth(r *http.Request, caller principal) (*store.BudgetMonth, error) {
	name := r.PathValue("month")
	if _, err := parseMonth(name); err != nil {
		return nil, errNotFound
	}
	return s.store.BudgetMonth(r.Context(), caller.HouseholdID, name)
}

// listBudgetExpenses answers the entries of a month, newest first. ?line=<id>
// keeps one line, ?line=other the entries that fit no tracked line.
func (s *Server) listBudgetExpenses(w http.ResponseWriter, r *http.Request, caller principal) error {
	month, err := s.expenseMonth(r, caller)
	if err != nil {
		return err
	}
	expenses, err := s.store.BudgetExpenses(r.Context(), caller.HouseholdID, month.Month)
	if err != nil {
		return err
	}
	names, err := s.householdNames(r, caller.HouseholdID)
	if err != nil {
		return err
	}
	line := strings.TrimSpace(r.URL.Query().Get("line"))
	tracked := trackedLines(*month)
	views := make([]budgetExpenseView, 0, len(expenses))
	for _, expense := range expenses {
		switch {
		case line == "":
		case line == otherLine && tracked[expense.LineID]:
			continue
		case line != otherLine && expense.LineID != line:
			continue
		}
		views = append(views, expenseView(expense, names))
	}
	writeJSON(w, http.StatusOK, views)
	return nil
}

func (s *Server) createBudgetExpense(w http.ResponseWriter, r *http.Request, caller principal) error {
	month, err := s.expenseMonth(r, caller)
	if err != nil {
		return err
	}
	var request budgetExpenseRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := request.fields(true, *month)
	if err != nil {
		return err
	}
	count, err := s.store.CountBudgetExpenses(r.Context(), caller.HouseholdID, month.Month)
	if err != nil {
		return err
	}
	if count >= maxExpensesPerMonth {
		return badRequest("at most %d spending entries in a month", maxExpensesPerMonth)
	}
	expense := &store.BudgetExpense{
		HouseholdID: caller.HouseholdID,
		Month:       month.Month,
		LineID:      fields["lineId"].(string),
		Amount:      fields["amount"].(int64),
		Date:        fields["date"].(string),
		Label:       fields["label"].(string),
		CreatedBy:   caller.User.ID,
	}
	if err := s.store.CreateBudgetExpense(r.Context(), expense); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, expenseView(*expense, map[bson.ObjectID]string{caller.User.ID: caller.User.DisplayName}))
	return nil
}

func (s *Server) updateBudgetExpense(w http.ResponseWriter, r *http.Request, caller principal) error {
	month, err := s.expenseMonth(r, caller)
	if err != nil {
		return err
	}
	expenseID, err := pathID(r, "expenseId")
	if err != nil {
		return err
	}
	var request budgetExpenseRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	set, err := request.fields(false, *month)
	if err != nil {
		return err
	}
	expense, err := s.store.UpdateBudgetExpense(r.Context(), caller.HouseholdID, month.Month, expenseID, set)
	if err != nil {
		return err
	}
	names, err := s.householdNames(r, caller.HouseholdID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, expenseView(*expense, names))
	return nil
}

func (s *Server) deleteBudgetExpense(w http.ResponseWriter, r *http.Request, caller principal) error {
	month, err := s.expenseMonth(r, caller)
	if err != nil {
		return err
	}
	expenseID, err := pathID(r, "expenseId")
	if err != nil {
		return err
	}
	if err := s.store.DeleteBudgetExpense(r.Context(), caller.HouseholdID, month.Month, expenseID); err != nil {
		return err
	}
	noContent(w)
	return nil
}
