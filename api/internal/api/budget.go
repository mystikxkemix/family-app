package api

import (
	"errors"
	"net/http"
	"time"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Household budget (issue #18): one page per month with the salaries, the
// split ratio and the budget lines of the shared expenses. The server computes
// each member's share, monthly transfer (rounded up to the next €10) and what
// they keep, so every client shows the same numbers. Amounts are in cents.
//
// Only users with canSeeBudget (set by an admin) can read or change it:
// salaries are private, kid accounts never see them.

const (
	// transferStep rounds the monthly transfer up: €10.
	transferStep = 1000
	// maxAmount is the largest amount accepted (€100,000,000).
	maxAmount        = 10_000_000_000
	maxBudgetLines   = 100
	maxBudgetMembers = 6
	maxEvery         = 24
	monthLayout      = "2006-01"
)

var (
	errBudgetForbidden = &apiError{Status: http.StatusForbidden, Code: "forbidden", Message: "you cannot see the budget"}
	errBudgetStale     = &apiError{Status: http.StatusConflict, Code: "conflict", Message: "someone else changed this month: load it again"}
	errMonthExists     = &apiError{Status: http.StatusConflict, Code: "conflict", Message: "this month already exists"}
)

// budgetOnly runs the handler only for users who can see the budget.
func (s *Server) budgetOnly(handler authedFunc) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request, caller principal) error {
		if !caller.User.CanSeeBudget {
			return errBudgetForbidden
		}
		return handler(w, r, caller)
	})
}

// --- Computing -----------------------------------------------------------------------

// budgetMemberView is a member as the clients see it.
type budgetMemberView struct {
	store.BudgetMember
	DisplayName string `json:"displayName"`
	// Former is true when the user is no longer in the household.
	Former bool `json:"former,omitempty"`
}

// budgetMemberResult is what one member pays and keeps.
type budgetMemberResult struct {
	UserID bson.ObjectID `json:"userId"`
	// Share is the member's part of all lines.
	Share int64 `json:"share"`
	// Transfer is the share rounded up to the next €10, plus the extra.
	Transfer int64 `json:"transfer"`
	// Left is the salary minus the transfer.
	Left int64 `json:"left"`
	// Lines is the member's part of each line, by line id.
	Lines map[string]int64 `json:"lines"`
}

// budgetResults are the computed numbers of a month.
type budgetResults struct {
	Members []budgetMemberResult `json:"members"`
	// Monthly is the monthly part of each line, by line id.
	Monthly map[string]int64 `json:"monthly"`
	// Total of all lines, then by payment type.
	Total    int64 `json:"total"`
	Card     int64 `json:"card"`
	Transfer int64 `json:"transfer"`
	Savings  int64 `json:"savings"`
	// Spending is what was really spent this month (issue #20).
	Spending budgetSpending `json:"spending"`
}

// budgetMonthView is the full month answered by the API.
type budgetMonthView struct {
	Month     string             `json:"month"`
	Members   []budgetMemberView `json:"members"`
	Lines     []store.BudgetLine `json:"lines"`
	Note      string             `json:"note"`
	Results   budgetResults      `json:"results"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedAt time.Time          `json:"updatedAt"`
	UpdatedBy bson.ObjectID      `json:"updatedBy"`
}

// monthlyPart is the monthly budget of a line: one payment divided by the
// number of months, rounded to the nearest cent.
func monthlyPart(line store.BudgetLine) int64 {
	every := int64(max(line.Every, 1))
	return (line.Amount + every/2) / every
}

// splitAmount splits an amount by weights. Each part is rounded down, and the
// cents left go to the first members, so the parts always add up to the amount.
func splitAmount(amount int64, weights []int64) []int64 {
	parts := make([]int64, len(weights))
	var totalWeight int64
	for _, weight := range weights {
		totalWeight += weight
	}
	if totalWeight == 0 {
		return parts
	}
	left := amount
	for i, weight := range weights {
		parts[i] = amount * weight / totalWeight
		left -= parts[i]
	}
	for i := 0; left > 0 && len(parts) > 0; i = (i + 1) % len(parts) {
		if weights[i] > 0 {
			parts[i]++
			left--
		}
	}
	return parts
}

// roundUp rounds a positive amount up to the next step.
func roundUp(amount, step int64) int64 {
	if amount <= 0 {
		return 0
	}
	return (amount + step - 1) / step * step
}

// computeBudget computes the shares, transfers and totals of a month.
func computeBudget(month store.BudgetMonth) budgetResults {
	results := budgetResults{
		Members: make([]budgetMemberResult, len(month.Members)),
		Monthly: make(map[string]int64, len(month.Lines)),
	}
	ratio := make([]int64, len(month.Members))
	equal := make([]int64, len(month.Members))
	for i, member := range month.Members {
		ratio[i] = int64(member.Percent)
		equal[i] = 1
		results.Members[i] = budgetMemberResult{UserID: member.UserID, Lines: make(map[string]int64, len(month.Lines))}
	}
	for _, line := range month.Lines {
		monthly := monthlyPart(line)
		results.Monthly[line.ID] = monthly
		results.Total += monthly
		switch line.Payment {
		case store.PaymentCard:
			results.Card += monthly
		case store.PaymentSavings:
			results.Savings += monthly
		default:
			results.Transfer += monthly
		}
		weights := ratio
		if line.Split == store.SplitEqual {
			weights = equal
		}
		for i, part := range splitAmount(monthly, weights) {
			results.Members[i].Lines[line.ID] = part
			results.Members[i].Share += part
		}
	}
	for i, member := range month.Members {
		result := &results.Members[i]
		result.Transfer = roundUp(result.Share, transferStep) + member.Extra
		result.Left = member.Salary - result.Transfer
	}
	return results
}

// householdNames returns the display name of each user of the household.
func (s *Server) householdNames(r *http.Request, householdID bson.ObjectID) (map[bson.ObjectID]string, error) {
	users, err := s.store.HouseholdMembers(r.Context(), householdID)
	if err != nil {
		return nil, err
	}
	names := make(map[bson.ObjectID]string, len(users))
	for _, user := range users {
		names[user.ID] = user.DisplayName
	}
	return names, nil
}

// budgetView adds the names, the results and the spending to a month.
func (s *Server) budgetView(r *http.Request, caller principal, month store.BudgetMonth) (budgetMonthView, error) {
	names, err := s.householdNames(r, caller.HouseholdID)
	if err != nil {
		return budgetMonthView{}, err
	}
	spending, err := s.store.BudgetSpending(r.Context(), caller.HouseholdID, month.Month)
	if err != nil {
		return budgetMonthView{}, err
	}
	view := newBudgetView(month, names)
	view.Results.Spending = computeSpending(month, view.Results, spending)
	return view, nil
}

// newBudgetView adds the names and the computed numbers (without the spending)
// to a month.
func newBudgetView(month store.BudgetMonth, names map[bson.ObjectID]string) budgetMonthView {
	view := budgetMonthView{
		Month:     month.Month,
		Members:   make([]budgetMemberView, 0, len(month.Members)),
		Lines:     month.Lines,
		Note:      month.Note,
		Results:   computeBudget(month),
		CreatedAt: month.CreatedAt,
		UpdatedAt: month.UpdatedAt,
		UpdatedBy: month.UpdatedBy,
	}
	if view.Lines == nil {
		view.Lines = []store.BudgetLine{}
	}
	for _, member := range month.Members {
		name, found := names[member.UserID]
		view.Members = append(view.Members, budgetMemberView{BudgetMember: member, DisplayName: name, Former: !found})
	}
	return view
}

// --- Validation ----------------------------------------------------------------------

// parseMonth checks a "YYYY-MM" month.
func parseMonth(value string) (time.Time, error) {
	month, err := time.Parse(monthLayout, value)
	if err != nil || month.Format(monthLayout) != value {
		return time.Time{}, badRequest("month must be YYYY-MM")
	}
	return month, nil
}

// budgetUsers returns the household users who can see the budget.
func (s *Server) budgetUsers(r *http.Request, householdID bson.ObjectID) ([]store.User, error) {
	users, err := s.store.HouseholdMembers(r.Context(), householdID)
	if err != nil {
		return nil, err
	}
	budgetUsers := make([]store.User, 0, len(users))
	for _, user := range users {
		if user.CanSeeBudget {
			budgetUsers = append(budgetUsers, user)
		}
	}
	return budgetUsers, nil
}

// validateBudget checks and cleans the editable part of a month. allowed are
// the user ids that can be members: budget users, and the members the month
// already has (a former member stays in old months).
func validateBudget(change *store.BudgetMonth, allowed map[bson.ObjectID]bool) error {
	if len(change.Members) > maxBudgetMembers {
		return badRequest("at most %d members", maxBudgetMembers)
	}
	seen := make(map[bson.ObjectID]bool, len(change.Members))
	percents := 0
	for _, member := range change.Members {
		if !allowed[member.UserID] || seen[member.UserID] {
			return badRequest("member %s cannot share this budget", member.UserID.Hex())
		}
		seen[member.UserID] = true
		if member.Percent < 0 || member.Percent > 100 {
			return badRequest("percent must be between 0 and 100")
		}
		percents += member.Percent
		if err := checkAmount("salary", member.Salary); err != nil {
			return err
		}
		if err := checkAmount("extra", member.Extra); err != nil {
			return err
		}
	}
	if len(change.Members) > 0 && percents != 100 {
		return badRequest("the percents must add up to 100 (now %d)", percents)
	}
	if len(change.Lines) > maxBudgetLines {
		return badRequest("at most %d lines", maxBudgetLines)
	}
	ids := make(map[string]bool, len(change.Lines))
	for i := range change.Lines {
		line := &change.Lines[i]
		name, err := cleanText("name", line.Name, true, 80)
		if err != nil {
			return err
		}
		line.Name = name
		if line.ID == "" {
			line.ID = bson.NewObjectID().Hex()
		}
		if len(line.ID) > 40 || ids[line.ID] {
			return badRequest("line id %q is not valid or used twice", line.ID)
		}
		ids[line.ID] = true
		if err := checkAmount("amount", line.Amount); err != nil {
			return err
		}
		if line.Every == 0 {
			line.Every = 1
		}
		if line.Every < 1 || line.Every > maxEvery {
			return badRequest("every must be between 1 and %d months", maxEvery)
		}
		if line.Split == "" {
			line.Split = store.SplitRatio
		}
		if line.Split != store.SplitRatio && line.Split != store.SplitEqual {
			return badRequest("split must be ratio or equal")
		}
		if line.Payment == "" {
			line.Payment = store.PaymentTransfer
		}
		if line.Payment != store.PaymentCard && line.Payment != store.PaymentTransfer && line.Payment != store.PaymentSavings {
			return badRequest("payment must be card, transfer or savings")
		}
	}
	note, err := cleanText("note", change.Note, false, 1000)
	if err != nil {
		return err
	}
	change.Note = note
	return nil
}

func checkAmount(field string, amount int64) error {
	if amount < 0 || amount > maxAmount {
		return badRequest("%s must be between 0 and %d cents", field, int64(maxAmount))
	}
	return nil
}

// --- Routes --------------------------------------------------------------------------

// budgetSummary is one row of the months list.
type budgetSummary struct {
	Month string `json:"month"`
	Total int64  `json:"total"`
	// Spent is the sum of the month's spending entries.
	Spent   int64                 `json:"spent"`
	Members []budgetSummaryMember `json:"members"`
}

type budgetSummaryMember struct {
	UserID      bson.ObjectID `json:"userId"`
	DisplayName string        `json:"displayName"`
	Transfer    int64         `json:"transfer"`
}

func (s *Server) listBudgetMonths(w http.ResponseWriter, r *http.Request, caller principal) error {
	months, err := s.store.BudgetMonths(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	names, err := s.householdNames(r, caller.HouseholdID)
	if err != nil {
		return err
	}
	spent, err := s.store.BudgetSpentByMonth(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	summaries := make([]budgetSummary, 0, len(months))
	for _, month := range months {
		view := newBudgetView(month, names)
		summary := budgetSummary{Month: month.Month, Total: view.Results.Total, Spent: spent[month.Month], Members: make([]budgetSummaryMember, 0, len(view.Members))}
		for i, member := range view.Members {
			summary.Members = append(summary.Members, budgetSummaryMember{UserID: member.UserID, DisplayName: member.DisplayName, Transfer: view.Results.Members[i].Transfer})
		}
		summaries = append(summaries, summary)
	}
	writeJSON(w, http.StatusOK, summaries)
	return nil
}

func (s *Server) getBudgetMonth(w http.ResponseWriter, r *http.Request, caller principal) error {
	if _, err := parseMonth(r.PathValue("month")); err != nil {
		return errNotFound
	}
	month, err := s.store.BudgetMonth(r.Context(), caller.HouseholdID, r.PathValue("month"))
	if err != nil {
		return err
	}
	view, err := s.budgetView(r, caller, *month)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

type createBudgetMonthRequest struct {
	// Month defaults to the month after the newest one (or this month).
	Month string `json:"month"`
	// CopyFrom defaults to the newest month.
	CopyFrom string `json:"copyFrom"`
}

// createBudgetMonth starts a month as a copy of another one (salaries,
// percents and lines; the extras start at 0). The first month starts empty,
// with the budget users sharing equally.
func (s *Server) createBudgetMonth(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request createBudgetMonthRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	months, err := s.store.BudgetMonths(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	var source *store.BudgetMonth
	if request.CopyFrom != "" {
		for i := range months {
			if months[i].Month == request.CopyFrom {
				source = &months[i]
			}
		}
		if source == nil {
			return &apiError{Status: http.StatusNotFound, Code: "not_found", Message: "the month to copy does not exist"}
		}
	} else if len(months) > 0 {
		source = &months[0]
	}

	monthName := request.Month
	if monthName == "" {
		next := time.Now().UTC()
		if len(months) > 0 {
			newest, _ := time.Parse(monthLayout, months[0].Month)
			next = newest.AddDate(0, 1, 0)
		}
		monthName = next.Format(monthLayout)
	}
	if _, err := parseMonth(monthName); err != nil {
		return err
	}

	month := &store.BudgetMonth{HouseholdID: caller.HouseholdID, Month: monthName, Lines: []store.BudgetLine{}, UpdatedBy: caller.User.ID}
	if source != nil {
		month.Members = make([]store.BudgetMember, 0, len(source.Members))
		for _, member := range source.Members {
			member.Extra = 0
			month.Members = append(month.Members, member)
		}
		month.Lines = append(month.Lines, source.Lines...)
	} else {
		users, err := s.budgetUsers(r, caller.HouseholdID)
		if err != nil {
			return err
		}
		weights := make([]int64, len(users))
		for i := range weights {
			weights[i] = 1
		}
		percents := splitAmount(100, weights)
		month.Members = make([]store.BudgetMember, 0, len(users))
		for i, user := range users {
			month.Members = append(month.Members, store.BudgetMember{UserID: user.ID, Percent: int(percents[i])})
		}
	}
	if err := s.store.CreateBudgetMonth(r.Context(), month); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return errMonthExists
		}
		return err
	}
	view, err := s.budgetView(r, caller, *month)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, view)
	return nil
}

type updateBudgetMonthRequest struct {
	Members []store.BudgetMember `json:"members"`
	Lines   []store.BudgetLine   `json:"lines"`
	Note    string               `json:"note"`
	// UpdatedAt is the updatedAt of the month the client changed: a save over
	// someone else's newer save is refused.
	UpdatedAt time.Time `json:"updatedAt"`
}

// updateBudgetMonth replaces the members, lines and note of a month.
func (s *Server) updateBudgetMonth(w http.ResponseWriter, r *http.Request, caller principal) error {
	monthName := r.PathValue("month")
	if _, err := parseMonth(monthName); err != nil {
		return errNotFound
	}
	var request updateBudgetMonthRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	current, err := s.store.BudgetMonth(r.Context(), caller.HouseholdID, monthName)
	if err != nil {
		return err
	}
	users, err := s.budgetUsers(r, caller.HouseholdID)
	if err != nil {
		return err
	}
	allowed := make(map[bson.ObjectID]bool, len(users)+len(current.Members))
	for _, user := range users {
		allowed[user.ID] = true
	}
	for _, member := range current.Members {
		allowed[member.UserID] = true
	}
	change := store.BudgetMonth{Members: request.Members, Lines: request.Lines, Note: request.Note, UpdatedBy: caller.User.ID}
	if change.Members == nil {
		change.Members = []store.BudgetMember{}
	}
	if change.Lines == nil {
		change.Lines = []store.BudgetLine{}
	}
	if err := validateBudget(&change, allowed); err != nil {
		return err
	}
	updated, err := s.store.ReplaceBudgetMonth(r.Context(), caller.HouseholdID, monthName, request.UpdatedAt.UTC(), change)
	if errors.Is(err, store.ErrConflict) {
		return errBudgetStale
	}
	if err != nil {
		return err
	}
	view, err := s.budgetView(r, caller, *updated)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *Server) deleteBudgetMonth(w http.ResponseWriter, r *http.Request, caller principal) error {
	if _, err := parseMonth(r.PathValue("month")); err != nil {
		return errNotFound
	}
	if err := s.store.DeleteBudgetMonth(r.Context(), caller.HouseholdID, r.PathValue("month")); err != nil {
		return err
	}
	noContent(w)
	return nil
}
