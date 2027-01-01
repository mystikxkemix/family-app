package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const testPDF = "%PDF-1.4\nsecret-ticket-bytes\n%%EOF"

// upload posts a file and returns the response and its body.
func upload(t *testing.T, c *client, path, contentType string, body io.Reader) (*http.Response, []byte) {
	t.Helper()
	request, _ := http.NewRequest("POST", c.base+"/api/v1/trips"+path, body)
	request.Header.Set("Content-Type", contentType)
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response, data
}

// uploaded adds a PDF and returns the trip.
func (tt tripTest) uploaded(path, query, content string) tripDetail {
	tt.t.Helper()
	response, data := upload(tt.t, tt.alex, path+"/files?"+query, pdfType, strings.NewReader(content))
	if response.StatusCode != 201 {
		tt.t.Fatalf("upload %s: %d %s", query, response.StatusCode, data)
	}
	if bytes.Contains(data, []byte("secret-ticket-bytes")) || bytes.Contains(data, []byte(`"data"`)) {
		tt.t.Fatalf("the bytes are in the trip: %s", data)
	}
	var detail tripDetail
	if err := json.Unmarshal(data, &detail); err != nil {
		tt.t.Fatal(err)
	}
	return detail
}

func (tt tripTest) uploadRefused(path, contentType string, body io.Reader, status int, code string) {
	tt.t.Helper()
	response, data := upload(tt.t, tt.alex, path, contentType, body)
	var answer map[string]any
	_ = json.Unmarshal(data, &answer)
	if response.StatusCode != status || answer["code"] != code {
		tt.t.Fatalf("upload %s: want %d %s, got %d %s", path, status, code, response.StatusCode, data)
	}
}

// fileTrip makes a planned trip with a stop, a stay, a journey and a sight.
func fileTrip(tt tripTest) (path, stopID, stayID, journeyID, sightID string) {
	trip := tt.detail("POST", "", object{"name": "Portugal"}, 201).Trip
	path = "/" + trip.ID.Hex()
	stopID = tt.detail("POST", path+"/stops", object{"name": "Porto", "nights": 2}, 201).Stops[0].ID.Hex()
	stayID = tt.detail("POST", path+"/options", object{"kind": "stay", "stopId": stopID, "name": "Hotel"}, 201).Options[0].ID.Hex()
	journeyID = tt.detail("POST", path+"/options", object{"kind": "transport", "toStopId": stopID, "name": "Train"}, 201).Options[1].ID.Hex()
	sightID = tt.detail("POST", path+"/sights", object{"name": "Tower"}, 201).Sights[0].ID.Hex()
	return
}

func TestTripFiles(t *testing.T) {
	tt := newTripTest(t)
	path, stopID, stayID, journeyID, sightID := fileTrip(tt)
	if detail := tt.detail("GET", path, nil, 200); detail.Files == nil || len(detail.Files) != 0 {
		t.Fatalf("files must be []: %+v", detail.Files)
	}

	detail := tt.uploaded(path, url.Values{"name": {"  Vol é\"\x01 2.PDF"}}.Encode(), testPDF)
	file := detail.Files[0]
	if file.Name != "Vol é\" 2" || file.Size != int64(len(testPDF)) || file.OptionID != "" || file.SightID != "" ||
		file.CreatedBy != detail.Trip.CreatedBy || file.ID.IsZero() {
		t.Fatalf("file: %+v", file)
	}
	var raw struct {
		Files []map[string]any `json:"files"`
	}
	tt.alex.call("GET", "/api/v1/trips"+path, nil, 200, &raw)
	if len(raw.Files[0]) != 7 || raw.Files[0]["createdAt"] == nil || strings.HasPrefix(raw.Files[0]["createdAt"].(string), "0001") {
		t.Fatalf("json: %v", raw.Files[0])
	}

	// Download.
	address := tt.base + "/api/v1/trips" + path + "/files/" + file.ID.Hex()
	request, _ := http.NewRequest("GET", address, nil)
	request.Header.Set("Authorization", "Bearer "+tt.alex.token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(response.Body)
	response.Body.Close()
	want := map[string]string{
		"Content-Type":            "application/pdf",
		"Content-Disposition":     `inline; filename="Vol __ 2.pdf"; filename*=UTF-8''Vol%20%C3%A9%22%202.pdf`,
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "private, no-store",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
	}
	for name, value := range want {
		if got := response.Header.Get(name); got != value {
			t.Errorf("%s: %q, want %q", name, got, value)
		}
	}
	if response.StatusCode != 200 || string(data) != testPDF || response.ContentLength != int64(len(testPDF)) {
		t.Fatalf("download: %d %q", response.StatusCode, data)
	}

	// Targets.
	for _, query := range []string{"optionId=" + stayID, "optionId=" + journeyID, "sightId=" + sightID} {
		detail = tt.uploaded(path, query, testPDF)
	}
	if len(detail.Files) != 4 || detail.Files[1].Name != "Ticket" || detail.Files[1].OptionID != stayID || detail.Files[3].SightID != sightID {
		t.Fatalf("files: %+v", detail.Files)
	}
	long := tt.uploaded(path, "name="+strings.Repeat("a", 200), testPDF).Files[4]
	if len(long.Name) != maxTripFileName {
		t.Fatalf("name not cut: %d", len(long.Name))
	}

	// PATCH: rename and move.
	filePath := path + "/files/" + file.ID.Hex()
	moved := tt.detail("PATCH", filePath, object{"name": "Boarding.pdf", "optionId": stayID}, 200).Files[0]
	if moved.Name != "Boarding" || moved.OptionID != stayID || moved.Size != file.Size {
		t.Fatalf("patched: %+v", moved)
	}
	moved = tt.detail("PATCH", filePath, object{"sightId": sightID}, 200).Files[0]
	if moved.OptionID != "" || moved.SightID != sightID || moved.Name != "Boarding" {
		t.Fatalf("moved to a sight: %+v", moved)
	}
	moved = tt.detail("PATCH", filePath, object{"sightId": ""}, 200).Files[0]
	if moved.OptionID != "" || moved.SightID != "" {
		t.Fatalf("whole trip: %+v", moved)
	}
	tt.refused("PATCH", filePath, object{"name": " .pdf "}, 400, "bad_request")
	tt.refused("PATCH", filePath, object{"name": strings.Repeat("a", 121)}, 400, "bad_request")
	tt.refused("PATCH", filePath, object{"optionId": stayID, "sightId": sightID}, 400, "bad_request")
	tt.refused("PATCH", filePath, object{"optionId": sightID}, 400, "bad_request")
	tt.refused("PATCH", filePath, object{"sightId": "nope"}, 400, "bad_request")
	tt.refused("PATCH", filePath, object{"size": 1}, 400, "bad_request")

	// A deleted sight or option (also with its stop) leaves its files.
	tt.detail("PATCH", filePath, object{"optionId": journeyID}, 200)
	detail = tt.detail("DELETE", path+"/sights/"+sightID, nil, 200)
	if len(detail.Files) != 5 || detail.Files[3].SightID != "" {
		t.Fatalf("after the sight: %+v", detail.Files)
	}
	detail = tt.detail("DELETE", path+"/options/"+journeyID, nil, 200)
	if detail.Files[0].OptionID != "" || detail.Files[2].OptionID != "" || detail.Files[1].OptionID != stayID {
		t.Fatalf("after the option: %+v", detail.Files)
	}
	detail = tt.detail("DELETE", path+"/stops/"+stopID, nil, 200)
	if len(detail.Files) != 5 || detail.Files[1].OptionID != "" {
		t.Fatalf("after the stop: %+v", detail.Files)
	}

	detail = tt.detail("DELETE", filePath, nil, 200)
	if len(detail.Files) != 4 {
		t.Fatalf("deleted: %+v", detail.Files)
	}
	tt.refused("DELETE", filePath, nil, 404, "not_found")
	tt.refused("GET", filePath, nil, 404, "not_found")

	// Deleting the trip deletes its files.
	trip := detail.Trip
	tt.alex.call("DELETE", "/api/v1/trips"+path, nil, 204, nil)
	var me meResponse
	tt.alex.call("GET", "/api/v1/me", nil, 200, &me)
	if size, err := tt.server.store.TripFilesSize(t.Context(), me.Household.ID); err != nil || size != 0 {
		t.Fatalf("files of %s left: %d %v", trip.Name, size, err)
	}
}

func TestTripFileLimits(t *testing.T) {
	tt := newTripTest(t)
	path, _, stayID, _, sightID := fileTrip(tt)
	files := path + "/files"
	pdf := func(size int) io.Reader {
		return strings.NewReader("%PDF-" + strings.Repeat("x", size-5))
	}
	tt.uploadRefused(files, "image/png", pdf(20), 415, "unsupported_file")
	tt.uploadRefused(files, "", pdf(20), 415, "unsupported_file")
	tt.uploadRefused(files, pdfType, strings.NewReader("<html>"), 415, "unsupported_file")
	tt.uploadRefused(files, pdfType, strings.NewReader(""), 415, "unsupported_file")
	tt.uploadRefused(files, pdfType, pdf(maxTripFileBytes+1), 413, "file_too_large")
	// Without a Content-Length, the limit applies while reading.
	tt.uploadRefused(files, pdfType, io.MultiReader(pdf(maxTripFileBytes+1)), 413, "file_too_large")
	tt.uploadRefused(files+"?optionId="+sightID, pdfType, pdf(20), 400, "bad_request")
	tt.uploadRefused(files+"?optionId="+stayID+"&sightId="+sightID, pdfType, pdf(20), 400, "bad_request")
	tt.uploadRefused("/000000000000000000000000/files", pdfType, pdf(20), 404, "not_found")

	// No login: refused without reading, even for a large body.
	response, _ := upload(t, &client{t: t, base: tt.base}, files, pdfType, pdf(3<<20))
	if response.StatusCode != 401 {
		t.Fatalf("no auth: %d", response.StatusCode)
	}
	// The other routes keep their small limit.
	tt.refused("PATCH", path, object{"note": strings.Repeat("a", maxBodyBytes)}, 413, "too_large")

	if detail := tt.detail("GET", path, nil, 200); len(detail.Files) != 0 {
		t.Fatalf("a refusal stored a file: %+v", detail.Files)
	}
	// Exactly 10 MB is accepted.
	response, data := upload(t, tt.alex, files, pdfType, pdf(maxTripFileBytes))
	if response.StatusCode != 201 {
		t.Fatalf("10 MB: %d %.200s", response.StatusCode, data)
	}

	old := maxHouseholdFileBytes
	maxHouseholdFileBytes = maxTripFileBytes + 30
	defer func() { maxHouseholdFileBytes = old }()
	tt.uploadRefused(files, pdfType, pdf(40), 400, "storage_full")
	maxHouseholdFileBytes = old
	for range maxTripFiles - 1 {
		tt.uploaded(path, "", testPDF)
	}
	tt.uploadRefused(files, pdfType, pdf(20), 400, "too_many_files")

	// Two uploads at once per user.
	var me meResponse
	tt.alex.call("GET", "/api/v1/me", nil, 200, &me)
	for range maxUploadsPerUser {
		if !tt.server.uploads.acquire(me.User.ID) {
			t.Fatal("no slot")
		}
	}
	tt.uploadRefused(files, pdfType, pdf(20), 429, "rate_limited")
	tt.server.uploads.release(me.User.ID)
	tt.uploadRefused(files, pdfType, pdf(20), 400, "too_many_files")
}

// A slow upload outlives the read and write timeouts of the server.
func TestTripFileSlowUpload(t *testing.T) {
	tt := newTripTest(t)
	path, _, _, _, _ := fileTrip(tt)
	slow := httptest.NewUnstartedServer(tt.server.Handler())
	slow.Config.ReadTimeout = 300 * time.Millisecond
	slow.Config.WriteTimeout = 300 * time.Millisecond
	slow.Start()
	defer slow.Close()

	reader, writer := io.Pipe()
	go func() {
		_, _ = writer.Write([]byte("%PDF-1.4\n"))
		time.Sleep(700 * time.Millisecond)
		_, _ = writer.Write([]byte("end"))
		writer.Close()
	}()
	response, data := upload(t, &client{t: t, base: slow.URL, token: tt.alex.token}, path+"/files", pdfType, reader)
	if response.StatusCode != 201 {
		t.Fatalf("slow upload: %d %s", response.StatusCode, data)
	}
}

// A plain link of the website opens a ticket: cookie, no X-Requested-With.
func TestTripFileCookieDownload(t *testing.T) {
	tt := newTripTest(t)
	path, _, _, _, _ := fileTrip(tt)
	file := tt.uploaded(path, "", testPDF).Files[0]
	filePath := "/api/v1/trips" + path + "/files/" + file.ID.Hex()
	stranger := strangerClient(t, tt.server, tt.base)

	send := func(method, address, token string, headers map[string]string, status int) string {
		t.Helper()
		request, _ := http.NewRequest(method, tt.base+address, nil)
		if token != "" {
			request.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		for name, value := range headers {
			request.Header.Set(name, value)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		if response.StatusCode != status {
			t.Fatalf("%s %s %v: want %d, got %d %s", method, address, headers, status, response.StatusCode, data)
		}
		return string(data)
	}
	for _, site := range []string{"", "same-origin", "none"} {
		headers := map[string]string{}
		if site != "" {
			headers["Sec-Fetch-Site"] = site
		}
		if got := send("GET", filePath, tt.alex.token, headers, 200); got != testPDF {
			t.Fatalf("%q: %q", site, got)
		}
	}
	for _, site := range []string{"cross-site", "same-site"} {
		got := send("GET", filePath, tt.alex.token, map[string]string{"Sec-Fetch-Site": site}, 403)
		if !strings.Contains(got, `"csrf"`) {
			t.Fatalf("%s: %s", site, got)
		}
	}
	send("GET", filePath, "", nil, 401)
	send("GET", filePath, stranger.token, nil, 404)
	// Every other route still needs the header.
	same := map[string]string{"Sec-Fetch-Site": "same-origin"}
	for _, call := range []struct{ method, path string }{
		{"PATCH", filePath},
		{"DELETE", filePath},
		{"POST", "/api/v1/trips" + path + "/files"},
		{"GET", "/api/v1/trips" + path},
	} {
		if got := send(call.method, call.path, tt.alex.token, same, 403); !strings.Contains(got, `"csrf"`) {
			t.Fatalf("%v: %s", call, got)
		}
	}
}
