package api

// PDF tickets of a trip. The bytes live in MongoDB with their metadata; they
// are never part of a trip answer. Neither bytes nor names are logged.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"familyapp/internal/store"

	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	uploadPattern = "POST /api/v1/trips/{tripId}/files"
	// downloadPattern accepts the cookie without the CSRF header (account.go).
	downloadPattern = "GET /api/v1/trips/{tripId}/files/{fileId}"

	maxTripFileBytes  = 10 << 20
	maxTripFiles      = 50
	maxTripFileName   = 120
	maxUploadsPerUser = 2
	// fileTransferTimeout replaces the server timeouts for the upload and the
	// download: 10 MB on a slow phone takes more than 30 s.
	fileTransferTimeout = 3 * time.Minute

	pdfType         = "application/pdf"
	defaultFileName = "Ticket"
	// No "sandbox": browsers do not show a PDF in a sandboxed document.
	fileCSP = "default-src 'none'; frame-ancestors 'none'"
)

// maxHouseholdFileBytes is a variable for the tests.
var maxHouseholdFileBytes int64 = 500 << 20

var (
	errUnsupportedFile = &apiError{Status: http.StatusUnsupportedMediaType, Code: "unsupported_file", Message: "only PDF files are accepted"}
	errFileTooLarge    = &apiError{Status: http.StatusRequestEntityTooLarge, Code: "file_too_large", Message: "the file is over 10 MB"}
)

// uploadSlots limits the uploads running at once for one user.
type uploadSlots struct {
	mu      sync.Mutex
	running map[bson.ObjectID]int
}

func (u *uploadSlots) acquire(userID bson.ObjectID) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.running[userID] >= maxUploadsPerUser {
		return false
	}
	if u.running == nil {
		u.running = map[bson.ObjectID]int{}
	}
	u.running[userID]++
	return true
}

func (u *uploadSlots) release(userID bson.ObjectID) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.running[userID]--; u.running[userID] <= 0 {
		delete(u.running, userID)
	}
}

// cleanFileName removes control characters and a ".pdf" ending. The result may
// be empty and is not checked for its length.
func cleanFileName(name string) string {
	name = strings.Map(func(char rune) rune {
		// Bidi controls can make a name read as something else.
		if unicode.IsControl(char) || unicode.Is(unicode.Bidi_Control, char) {
			return -1
		}
		return char
	}, strings.ToValidUTF8(name, ""))
	name = strings.TrimSpace(name)
	if cut := len(name) - len(".pdf"); cut >= 0 && strings.EqualFold(name[cut:], ".pdf") {
		name = strings.TrimSpace(name[:cut])
	}
	return name
}

// checkFileTarget: a file is for an option or a sight of the trip, or for the
// whole trip.
func (s *Server) checkFileTarget(ctx context.Context, trip *store.Trip, optionID, sightID string) error {
	if optionID != "" && sightID != "" {
		return badRequest("a file is for an option or a sight, not both")
	}
	if optionID != "" {
		return requirePartID(ctx, s.store.TripOptions(), trip, "optionId", optionID)
	}
	if sightID != "" {
		return requirePartID(ctx, s.store.TripSights(), trip, "sightId", sightID)
	}
	return nil
}

// requirePartID checks that an id is a part of the trip.
func requirePartID[T any, P interface {
	*T
	Part() *store.TripPart
}](ctx context.Context, parts store.TripParts[T, P], trip *store.Trip, field, hex string) error {
	invalid := badRequest("%s is not part of this trip", field)
	id, err := bson.ObjectIDFromHex(hex)
	if err != nil {
		return invalid
	}
	_, err = parts.ByID(ctx, trip.HouseholdID, trip.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return invalid
	}
	return err
}

// detachFiles gives the files of a deleted option or sight back to the trip.
func (s *Server) detachFiles(ctx context.Context, trip *store.Trip, field, hex string) error {
	return s.store.TripFiles().UpdateMany(ctx, trip.HouseholdID, trip.ID, bson.M{field: hex}, bson.M{"$set": bson.M{field: ""}})
}

// detachStopFiles detaches the files of the options deleted with a stop. Call
// it before deleting them.
func (s *Server) detachStopFiles(ctx context.Context, trip *store.Trip, stopHex string) error {
	options, err := s.store.TripOptions().OfTrip(ctx, trip.HouseholdID, trip.ID)
	if err != nil {
		return err
	}
	for _, option := range options {
		if option.StopID != stopHex && option.FromStopID != stopHex && option.ToStopID != stopHex {
			continue
		}
		if err := s.detachFiles(ctx, trip, "optionId", option.ID.Hex()); err != nil {
			return err
		}
	}
	return nil
}

// readUpload reads the PDF of an upload, with a long read deadline.
func readUpload(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != pdfType {
		return nil, errUnsupportedFile
	}
	if r.ContentLength > maxTripFileBytes {
		return nil, errFileTooLarge
	}
	// The write deadline started with the request: move it too, or the answer of
	// a slow upload is lost.
	controller := http.NewResponseController(w)
	deadline := time.Now().Add(fileTransferTimeout)
	if err := errors.Join(controller.SetReadDeadline(deadline), controller.SetWriteDeadline(deadline)); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, errFileTooLarge
		}
		return nil, badRequest("the upload was interrupted")
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return nil, errUnsupportedFile
	}
	return data, nil
}

func (s *Server) uploadTripFile(w http.ResponseWriter, r *http.Request, caller principal) error {
	// Checked before reading: no upload for a trip of someone else.
	if _, err := s.requireTrip(r, caller); err != nil {
		return err
	}
	if !s.uploads.acquire(caller.User.ID) {
		return errRateLimited
	}
	defer s.uploads.release(caller.User.ID)
	data, err := readUpload(w, r)
	if err != nil {
		return err
	}
	query := r.URL.Query()
	name := cleanFileName(query.Get("name"))
	if utf8.RuneCountInString(name) > maxTripFileName {
		name = strings.TrimSpace(string([]rune(name)[:maxTripFileName]))
	}
	if name == "" {
		name = defaultFileName
	}
	file := store.TripFile{
		Name:      name,
		Size:      int64(len(data)),
		OptionID:  query.Get("optionId"),
		SightID:   query.Get("sightId"),
		CreatedBy: caller.User.ID,
	}
	return s.changeTrip(w, r, caller, http.StatusCreated, func(trip *store.Trip) error {
		ctx, household := r.Context(), caller.HouseholdID
		if err := s.checkFileTarget(ctx, trip, file.OptionID, file.SightID); err != nil {
			return err
		}
		count, err := s.store.TripFiles().Count(ctx, household, trip.ID)
		if err != nil {
			return err
		}
		if count >= maxTripFiles {
			return &apiError{Status: http.StatusBadRequest, Code: "too_many_files",
				Message: fmt.Sprintf("a trip can have at most %d files", maxTripFiles)}
		}
		// tripsMu is held: two uploads cannot both take the last room.
		used, err := s.store.TripFilesSize(ctx, household)
		if err != nil {
			return err
		}
		if used+file.Size > maxHouseholdFileBytes {
			return &apiError{Status: http.StatusBadRequest, Code: "storage_full", Message: "no room left for files"}
		}
		return s.store.CreateTripFile(ctx, household, trip.ID, &file, data)
	})
}

// contentDisposition shows the file in the browser under its name (RFC 6266):
// an ASCII fallback and the exact name in filename*.
func contentDisposition(name string) string {
	var fallback, encoded strings.Builder
	for _, char := range name + ".pdf" {
		if char < ' ' || char > '~' || char == '"' || char == '\\' || char == '/' {
			fallback.WriteByte('_')
		} else {
			fallback.WriteRune(char)
		}
	}
	for _, value := range []byte(name + ".pdf") {
		// attr-char of RFC 5987.
		if value < utf8.RuneSelf && (unicode.IsLetter(rune(value)) || unicode.IsDigit(rune(value)) || strings.IndexByte("!#$&+-.^_`|~", value) >= 0) {
			encoded.WriteByte(value)
		} else {
			fmt.Fprintf(&encoded, "%%%02X", value)
		}
	}
	return `inline; filename="` + fallback.String() + `"; filename*=UTF-8''` + encoded.String()
}

func (s *Server) downloadTripFile(w http.ResponseWriter, r *http.Request, caller principal) error {
	trip, err := s.requireTrip(r, caller)
	if err != nil {
		return err
	}
	id, err := pathID(r, "fileId")
	if err != nil {
		return err
	}
	file, data, err := s.store.TripFileData(r.Context(), caller.HouseholdID, trip.ID, id)
	if err != nil {
		return err
	}
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(fileTransferTimeout)); err != nil {
		return err
	}
	header := w.Header()
	header.Set("Content-Type", pdfType)
	header.Set("Content-Length", strconv.Itoa(len(data)))
	header.Set("Content-Disposition", contentDisposition(file.Name))
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Cache-Control", "private, no-store")
	header.Set("Content-Security-Policy", fileCSP)
	// A write error means the client left: nothing to answer.
	_, _ = w.Write(data)
	return nil
}

func (s *Server) updateTripFile(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request struct {
		Name     *string `json:"name"`
		OptionID *string `json:"optionId"`
		SightID  *string `json:"sightId"`
	}
	if err := decodeJSON(r, &request); err != nil {
		return err
	}
	set := bson.M{}
	if request.Name != nil {
		name, err := cleanText("name", cleanFileName(*request.Name), true, maxTripFileName)
		if err != nil {
			return err
		}
		set["name"] = name
	}
	optionID, sightID := deref(request.OptionID), deref(request.SightID)
	if request.OptionID != nil {
		set["optionId"] = optionID
	}
	if request.SightID != nil {
		set["sightId"] = sightID
	}
	// Moving a file to an option takes it from its sight, and the reverse.
	if optionID != "" && request.SightID == nil {
		set["sightId"] = ""
	}
	if sightID != "" && request.OptionID == nil {
		set["optionId"] = ""
	}
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		_, id, err := requireTripPart(r, s.store.TripFiles(), trip, "fileId")
		if err != nil {
			return err
		}
		if err := s.checkFileTarget(r.Context(), trip, optionID, sightID); err != nil {
			return err
		}
		if len(set) == 0 {
			return nil
		}
		return s.store.TripFiles().Update(r.Context(), caller.HouseholdID, trip.ID, id, bson.M{"$set": set})
	})
}

func (s *Server) deleteTripFile(w http.ResponseWriter, r *http.Request, caller principal) error {
	return s.changeTrip(w, r, caller, http.StatusOK, func(trip *store.Trip) error {
		id, err := pathID(r, "fileId")
		if err != nil {
			return err
		}
		return s.store.TripFiles().Delete(r.Context(), caller.HouseholdID, trip.ID, id)
	})
}
