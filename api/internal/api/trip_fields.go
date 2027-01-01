package api

import (
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// maxTripCents is the highest amount accepted (10 million in cents).
const maxTripCents = 1_000_000_000

// maxTripURL is long: booking pages carry their search in the address.
const maxTripURL = 2000

// countryCodePattern is checked after upper casing.
var countryCodePattern = regexp.MustCompile(`^[A-Z]{2}$`)

// tripFields builds the document fields of a trip request (POST and PATCH).
// When creating, every field is set (to its default if not sent), else only
// the sent ones. The first error is kept.
type tripFields struct {
	set      bson.M
	creating bool
	err      error
}

func newTripFields(creating bool) *tripFields {
	return &tripFields{set: bson.M{}, creating: creating}
}

func (f *tripFields) fail(err error) {
	if f.err == nil {
		f.err = err
	}
}

// text is a trimmed text field. "" clears it (unless it is required).
func (f *tripFields) text(name string, value *string, required bool, maxLength int) {
	if value == nil && !f.creating {
		return
	}
	clean, err := cleanText(name, deref(value), required, maxLength)
	if err != nil {
		f.fail(err)
		return
	}
	f.set[name] = clean
}

// choice is a text among a few values; fallback replaces a missing value.
func (f *tripFields) choice(name string, value *string, fallback string, allowed []string) {
	if value == nil && !f.creating {
		return
	}
	chosen := deref(value)
	if chosen == "" {
		chosen = fallback
	}
	if err := oneOf(name, chosen, allowed...); err != nil {
		f.fail(err)
		return
	}
	f.set[name] = chosen
}

// link is an optional web address.
func (f *tripFields) link(name string, value *string) {
	if value == nil && !f.creating {
		return
	}
	clean, err := cleanTripURL(name, deref(value))
	if err != nil {
		f.fail(err)
		return
	}
	f.set[name] = clean
}

// country is an optional ISO 3166-1 alpha-2 code, stored in upper case.
func (f *tripFields) country(name string, value *string) {
	if value == nil && !f.creating {
		return
	}
	code, err := cleanCountryCode(name, deref(value))
	if err != nil {
		f.fail(err)
		return
	}
	f.set[name] = code
}

// cleanCountryCode returns "" or two upper case letters.
func cleanCountryCode(field, value string) (string, error) {
	code := strings.ToUpper(strings.TrimSpace(value))
	if code != "" && !countryCodePattern.MatchString(code) {
		return "", badRequest("%s must be a 2-letter country code like PT", field)
	}
	return code, nil
}

// day is an optional calendar day "YYYY-MM-DD".
func (f *tripFields) day(name string, value *string) {
	f.layout(name, value, time.DateOnly, "a day like 2026-05-31")
}

// clock is an optional local time "HH:MM".
func (f *tripFields) clock(name string, value *string) {
	f.layout(name, value, "15:04", "a time like 09:30")
}

func (f *tripFields) layout(name string, value *string, layout, example string) {
	if value == nil && !f.creating {
		return
	}
	clean := strings.TrimSpace(deref(value))
	if clean != "" {
		// Parse accepts "9:30": the length keeps the fixed format.
		if _, err := time.Parse(layout, clean); err != nil || len(clean) != len(layout) {
			f.fail(badRequest("%s must be %s", name, example))
			return
		}
	}
	f.set[name] = clean
}

// flag is a boolean, false when creating without it.
func (f *tripFields) flag(name string, value *bool) {
	if value != nil || f.creating {
		f.set[name] = deref(value)
	}
}

// number sets a sent number that must be between low and high. Nothing is set
// for a missing one: nullable fields stay null.
func number[T int | int64 | float64](f *tripFields, name string, value *T, low, high T) {
	if value == nil {
		return
	}
	// The negated form also refuses NaN.
	if !(*value >= low && *value <= high) {
		f.fail(badRequest("%s must be between %v and %v", name, low, high))
		return
	}
	f.set[name] = *value
}

// coordinates are the optional lat and lon fields.
func (f *tripFields) coordinates(lat, lon *float64) {
	number(f, "lat", lat, -90, 90)
	number(f, "lon", lon, -180, 180)
}

// clear empties nullable numeric fields ("clear": ["priceCents"]).
func (f *tripFields) clear(names []string, allowed ...string) {
	for _, name := range names {
		if !slices.Contains(allowed, name) {
			f.fail(badRequest("clear accepts only: %s", strings.Join(allowed, ", ")))
			return
		}
		if _, set := f.set[name]; set {
			f.fail(badRequest("%s cannot be both set and cleared", name))
			return
		}
		f.set[name] = nil
	}
}

// cleanTripURL checks an optional web address (http or https only).
func cleanTripURL(field, value string) (string, error) {
	link, err := cleanText(field, value, false, maxTripURL)
	if err != nil || link == "" {
		return link, err
	}
	parsed, err := url.Parse(link)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", badRequest("%s must be a web address", field)
	}
	return link, nil
}

// into fills a new document from the fields, through their bson names.
func (f *tripFields) into(document any) error {
	data, err := bson.Marshal(f.set)
	if err != nil {
		return err
	}
	return bson.Unmarshal(data, document)
}

// after returns a copy of a document with the fields applied, to check rules on
// the result of a PATCH.
func after[T any](current T, f *tripFields) (T, error) {
	var result T
	data, err := bson.Marshal(current)
	if err != nil {
		return result, err
	}
	var merged bson.M
	if err := bson.Unmarshal(data, &merged); err != nil {
		return result, err
	}
	for name, value := range f.set {
		merged[name] = value
	}
	if data, err = bson.Marshal(merged); err != nil {
		return result, err
	}
	return result, bson.Unmarshal(data, &result)
}

// roundCents rounds an amount in cents to a whole number of cents.
func roundCents(value float64) int64 {
	return int64(math.Round(value))
}
