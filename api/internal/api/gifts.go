package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Gift ideas (issue #1). A gift for a member is never sent to that member:
// the store filters it out of every query (store.visibleGifts), so a hidden
// gift answers 404 like a gift that does not exist. Gifts send no push: any
// notice would tell the person that something is planned.

// maxGiftPriceCents is the highest price accepted (10 million in cents).
const maxGiftPriceCents = 1_000_000_000

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

type giftRequest struct {
	// ForUserID is a member of the household; ForName is a free name for
	// someone outside it. A gift has exactly one of them.
	ForUserID *string `json:"forUserId"`
	ForName   *string `json:"forName"`
	Title     *string `json:"title"`
	Note      *string `json:"note"`
	URL       *string `json:"url"`
	// PriceCents 0 removes the price.
	PriceCents *int64  `json:"priceCents"`
	Currency   *string `json:"currency"`
	Occasion   *string `json:"occasion"`
	Status     *string `json:"status"`
}

// giftUpdate is a validated request: the fields to set and to remove.
type giftUpdate struct {
	set   bson.M
	unset bson.M
}

// fields validates the request and returns the fields it sets and removes.
// It checks that forUserId is another member of the caller's household.
func (s *Server) giftFields(ctx context.Context, request giftRequest, caller principal, creating bool) (giftUpdate, error) {
	update := giftUpdate{set: bson.M{}, unset: bson.M{}}
	if err := s.giftRecipient(ctx, request, caller, creating, update); err != nil {
		return update, err
	}
	var err error
	if request.Title != nil || creating {
		if update.set["title"], err = cleanText("title", deref(request.Title), true, 120); err != nil {
			return update, err
		}
	}
	if request.Note != nil || creating {
		if update.set["note"], err = cleanText("note", deref(request.Note), false, 1000); err != nil {
			return update, err
		}
	}
	if request.URL != nil || creating {
		link, err := cleanLink(deref(request.URL))
		if err != nil {
			return update, err
		}
		update.set["url"] = link
	}
	if request.PriceCents != nil {
		switch price := *request.PriceCents; {
		case price < 0 || price > maxGiftPriceCents:
			return update, badRequest("priceCents must be between 0 and %d", maxGiftPriceCents)
		case price == 0:
			update.unset["priceCents"] = ""
		default:
			update.set["priceCents"] = price
		}
	}
	if request.Currency != nil || creating {
		currency := strings.ToUpper(strings.TrimSpace(deref(request.Currency)))
		if currency == "" {
			currency = "EUR"
		}
		if !currencyCode.MatchString(currency) {
			return update, badRequest("currency must be a 3-letter code like EUR")
		}
		update.set["currency"] = currency
	}
	if request.Occasion != nil || creating {
		if update.set["occasion"], err = cleanText("occasion", deref(request.Occasion), false, 80); err != nil {
			return update, err
		}
	}
	if request.Status != nil || creating {
		status := deref(request.Status)
		if status == "" {
			status = store.GiftStatusIdea
		}
		if err := oneOf("status", status, store.GiftStatuses...); err != nil {
			return update, err
		}
		update.set["status"] = status
	}
	return update, nil
}

// giftRecipient validates forUserId / forName: exactly one when creating, or
// when a request changes who the gift is for. Setting one removes the other.
func (s *Server) giftRecipient(ctx context.Context, request giftRequest, caller principal, creating bool, update giftUpdate) error {
	if request.ForUserID == nil && request.ForName == nil && !creating {
		return nil
	}
	userID := strings.TrimSpace(deref(request.ForUserID))
	name, err := cleanText("forName", deref(request.ForName), false, 40)
	if err != nil {
		return err
	}
	if (userID == "") == (name == "") {
		return badRequest("give exactly one of forUserId and forName")
	}
	if name != "" {
		update.set["forName"] = name
		update.unset["forUserId"] = ""
		return nil
	}
	id, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return badRequest("forUserId must be a member of your household")
	}
	if id == caller.User.ID {
		// The caller could never see it again.
		return badRequest("you cannot add a gift for yourself")
	}
	member, err := s.store.UserByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && member.HouseholdID != caller.HouseholdID) {
		return badRequest("forUserId must be a member of your household")
	}
	if err != nil {
		return err
	}
	update.set["forUserId"] = id
	update.unset["forName"] = ""
	return nil
}

// cleanLink checks an optional web address (http or https only).
func cleanLink(value string) (string, error) {
	link, err := cleanText("url", value, false, 1000)
	if err != nil || link == "" {
		return link, err
	}
	parsed, err := url.Parse(link)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", badRequest("url must be a web address")
	}
	return link, nil
}

func (s *Server) listGifts(w http.ResponseWriter, r *http.Request, caller principal) error {
	status := r.URL.Query().Get("status")
	if status != "" {
		if err := oneOf("status", status, store.GiftStatuses...); err != nil {
			return err
		}
	}
	gifts, err := s.store.Gifts(r.Context(), caller.HouseholdID, caller.User.ID, status)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, gifts)
	return nil
}

func (s *Server) createGift(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request giftRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	fields, err := s.giftFields(r.Context(), request, caller, true)
	if err != nil {
		return err
	}
	gift := &store.Gift{
		HouseholdID: caller.HouseholdID,
		Title:       fields.set["title"].(string),
		Note:        fields.set["note"].(string),
		URL:         fields.set["url"].(string),
		Currency:    fields.set["currency"].(string),
		Occasion:    fields.set["occasion"].(string),
		Status:      fields.set["status"].(string),
		CreatedBy:   caller.User.ID,
	}
	if id, ok := fields.set["forUserId"].(bson.ObjectID); ok {
		gift.ForUserID = &id
	}
	if name, ok := fields.set["forName"].(string); ok {
		gift.ForName = name
	}
	if price, ok := fields.set["priceCents"].(int64); ok {
		gift.PriceCents = &price
	}
	if gift.Status != store.GiftStatusIdea {
		now := store.Now()
		gift.BoughtBy, gift.BoughtAt = &caller.User.ID, &now
	}
	if err := s.store.CreateGift(r.Context(), gift); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, gift)
	return nil
}

func (s *Server) updateGift(w http.ResponseWriter, r *http.Request, caller principal) error {
	giftID, err := pathID(r, "giftId")
	if err != nil {
		return err
	}
	var request giftRequest
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	// Read first: a hidden gift answers 404 before any validation can tell
	// that it exists, and the status change needs to know who bought it.
	current, err := s.store.GiftByID(r.Context(), caller.HouseholdID, caller.User.ID, giftID)
	if err != nil {
		return err
	}
	fields, err := s.giftFields(r.Context(), request, caller, false)
	if err != nil {
		return err
	}
	if status, ok := fields.set["status"].(string); ok {
		switch {
		case status == store.GiftStatusIdea:
			fields.unset["boughtBy"], fields.unset["boughtAt"] = "", ""
		case current.BoughtBy == nil:
			// Bought (or given) for the first time: whoever marks it bought it.
			fields.set["boughtBy"], fields.set["boughtAt"] = caller.User.ID, store.Now()
		}
	}
	update := bson.M{"$set": fields.set}
	if len(fields.unset) > 0 {
		update["$unset"] = fields.unset
	}
	gift, err := s.store.UpdateGift(r.Context(), caller.HouseholdID, caller.User.ID, giftID, update)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, gift)
	return nil
}

func (s *Server) deleteGift(w http.ResponseWriter, r *http.Request, caller principal) error {
	giftID, err := pathID(r, "giftId")
	if err != nil {
		return err
	}
	if err := s.store.DeleteGift(r.Context(), caller.HouseholdID, caller.User.ID, giftID); err != nil {
		return err
	}
	noContent(w)
	return nil
}
