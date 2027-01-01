package api

import (
	"testing"
	"time"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestTripCountryCodes(t *testing.T) {
	tt := newTripTest(t)
	trip := tt.detail("POST", "", object{"name": "Portugal", "countryCode": "pt"}, 201).Trip
	path := "/" + trip.ID.Hex()
	stop := tt.detail("POST", path+"/stops", object{"name": "Vigo", "countryCode": "Es"}, 201).Stops[0]
	if trip.CountryCode != "PT" || stop.CountryCode != "ES" {
		t.Fatalf("codes: %q %q", trip.CountryCode, stop.CountryCode)
	}
	stopPath := path + "/stops/" + stop.ID.Hex()
	for _, code := range []string{"P", "PRT", "1A", "é"} {
		tt.refused("PATCH", path, object{"countryCode": code}, 400, "bad_request")
		tt.refused("PATCH", stopPath, object{"countryCode": code}, 400, "bad_request")
	}
	// Not sent keeps it, "" clears it.
	detail := tt.detail("PATCH", path, object{"name": "Iberia"}, 200)
	if detail.Trip.CountryCode != "PT" {
		t.Fatalf("kept: %+v", detail.Trip)
	}
	detail = tt.detail("PATCH", path, object{"countryCode": ""}, 200)
	detail = tt.detail("PATCH", stopPath, object{"countryCode": ""}, 200)
	if detail.Trip.CountryCode != "" || detail.Stops[0].CountryCode != "" {
		t.Fatalf("cleared: %+v", detail)
	}
}

func TestTripWorld(t *testing.T) {
	tt := newTripTest(t)
	tt.server.now = func() time.Time { return time.Date(2030, 6, 10, 12, 0, 0, 0, time.UTC) }
	world := func(method, path string) worldMap {
		var result worldMap
		tt.alex.call(method, "/api/v1/trips/world"+path, nil, 200, &result)
		return result
	}
	if empty := world("GET", ""); empty.Countries == nil || empty.Places == nil || empty.WithoutCountry == nil {
		t.Fatalf("lists must never be null: %+v", empty)
	}
	add := func(body object) bson.ObjectID { return tt.detail("POST", "", body, 201).Trip.ID }
	// Over on the 9th: visited, even if still "planned".
	add(object{"name": "Past", "status": "planned", "startDate": "2030-06-09", "countryCode": "PT"})
	// Ends today: still planned.
	add(object{"name": "Now", "status": "planned", "startDate": "2030-06-10", "countryCode": "ES"})
	done := add(object{"name": "Done", "status": "done", "countryCode": "IT"})
	dream := add(object{"name": "Dream", "countryCode": "PT"})
	nowhere := add(object{"name": "Nowhere"})
	// The countries of the stops count too; ES is planned and dreamed of.
	stop := tt.detail("POST", "/"+dream.Hex()+"/stops", object{"name": "Vigo", "countryCode": "ES", "lat": 42.2, "lon": -8.7}, 201).Stops[0]
	tt.detail("POST", "/"+dream.Hex()+"/stops", object{"name": "Tokyo", "countryCode": "JP"}, 201)

	result := world("GET", "")
	got := map[string]worldCountry{}
	order := ""
	for _, country := range result.Countries {
		got[country.Code] = country
		order += country.Code + ":" + country.Status + " "
	}
	if order != "ES:planned IT:visited JP:dream PT:visited " {
		t.Fatalf("countries: %s", order)
	}
	if len(got["PT"].TripIDs) != 2 || len(got["ES"].TripIDs) != 2 || got["IT"].TripIDs[0] != done || got["PT"].Manual {
		t.Fatalf("trips: %+v", got)
	}
	if len(result.Places) != 1 || result.Places[0].StopID != stop.ID || result.Places[0].TripID != dream ||
		result.Places[0].Status != worldDream || result.Places[0].CountryCode != "ES" || result.Places[0].Lat != 42.2 {
		t.Fatalf("places: %+v", result.Places)
	}
	if len(result.WithoutCountry) != 1 || result.WithoutCountry[0] != nowhere {
		t.Fatalf("without country: %+v", result.WithoutCountry)
	}

	// Ticked by hand, twice.
	world("PUT", "/jp")
	world("PUT", "/JP")
	world("PUT", "/BR")
	result = world("GET", "")
	order = ""
	for _, country := range result.Countries {
		got[country.Code] = country
		order += country.Code + ":" + country.Status + " "
	}
	if order != "BR:visited ES:planned IT:visited JP:visited PT:visited " || !got["JP"].Manual || len(got["JP"].TripIDs) != 1 ||
		got["BR"].TripIDs == nil || len(got["BR"].TripIDs) != 0 {
		t.Fatalf("manual: %s %+v", order, got)
	}
	// It is not shown with the household.
	var me object
	tt.alex.call("GET", "/api/v1/me", nil, 200, &me)
	if _, there := me["household"].(map[string]any)["visitedCountries"]; there {
		t.Fatalf("leaked: %v", me)
	}
	// Untick: a dream again; a country visited through a trip stays.
	world("DELETE", "/BR")
	world("DELETE", "/IT")
	result = world("DELETE", "/jp")
	order = ""
	for _, country := range result.Countries {
		order += country.Code + ":" + country.Status + " "
	}
	if order != "ES:planned IT:visited JP:dream PT:visited " {
		t.Fatalf("unticked: %s", order)
	}
	var refused object
	tt.alex.call("PUT", "/api/v1/trips/world/FRA", nil, 400, &refused)
	tt.alex.call("DELETE", "/api/v1/trips/world/1", nil, 400, &refused)
	tt.alex.call("PUT", "/api/v1/trips/world/%20", nil, 400, &refused)
}

func TestTripWorldStatus(t *testing.T) {
	for _, test := range []struct{ status, end, want string }{
		{store.TripStatusIdea, "", worldDream},
		{store.TripStatusDone, "", worldVisited},
		{store.TripStatusPlanned, "2030-06-09", worldVisited},
		{store.TripStatusPlanned, "2030-06-10", worldPlanned},
		{store.TripStatusPlanned, "", worldPlanned},
	} {
		got := tripWorldStatus(store.Trip{Status: test.status, EndDate: test.end}, "2030-06-10")
		if got != test.want {
			t.Errorf("%+v: %s", test, got)
		}
	}
}

// Another household sees nothing of the new routes.
func TestTripExtrasIsolation(t *testing.T) {
	tt := newTripTest(t)
	path, _, _, _, _ := fileTrip(tt)
	tt.detail("PATCH", path, object{"countryCode": "PT"}, 200)
	file := tt.uploaded(path, "", testPDF).Files[0]
	var ticked worldMap
	tt.alex.call("PUT", "/api/v1/trips/world/JP", nil, 200, &ticked)

	stranger := strangerClient(t, tt.server, tt.base)
	filePath := "/api/v1/trips" + path + "/files/" + file.ID.Hex()
	stranger.call("GET", "/api/v1/trips"+path+"/weather", nil, 404, nil)
	stranger.call("GET", filePath, nil, 404, nil)
	stranger.call("PATCH", filePath, object{"name": "mine"}, 404, nil)
	stranger.call("DELETE", filePath, nil, 404, nil)
	if response, data := upload(t, stranger, path+"/files", pdfType, nil); response.StatusCode != 404 {
		t.Fatalf("upload: %d %s", response.StatusCode, data)
	}
	// Their own trip cannot reach the file or the stay either.
	var own tripDetail
	stranger.call("POST", "/api/v1/trips", object{"name": "Theirs"}, 201, &own)
	ownPath := "/api/v1/trips/" + own.Trip.ID.Hex()
	stranger.call("GET", ownPath+"/files/"+file.ID.Hex(), nil, 404, nil)
	var world worldMap
	stranger.call("GET", "/api/v1/trips/world", nil, 200, &world)
	if len(world.Countries) != 0 || len(world.Places) != 0 || len(world.WithoutCountry) != 1 {
		t.Fatalf("their world: %+v", world)
	}
	stranger.call("DELETE", "/api/v1/trips/world/JP", nil, 200, &world)
	tt.alex.call("GET", "/api/v1/trips/world", nil, 200, &world)
	if len(world.Countries) != 2 {
		t.Fatalf("mine: %+v", world.Countries)
	}
	if detail := tt.detail("GET", path, nil, 200); len(detail.Files) != 1 || detail.Files[0].Name != "Ticket" {
		t.Fatalf("untouched: %+v", detail.Files)
	}
	// Nor without a login.
	anonymous := &client{t: t, base: tt.base}
	anonymous.call("GET", filePath, nil, 401, nil)
	anonymous.call("GET", "/api/v1/trips/world", nil, 401, nil)
	anonymous.call("GET", "/api/v1/trips"+path+"/weather", nil, 401, nil)
}
