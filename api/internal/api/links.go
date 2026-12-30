package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"familyapp/internal/arr"
	"familyapp/internal/jellyfin"
	"familyapp/internal/store"
	"familyapp/internal/tmdb"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Wrong titles in Jellyfin. Radarr (movies) and Sonarr (shows) are the
// reference: Jellyfin must say the same, and a fix changes the identification
// of the Jellyfin item. It never touches a video file, never deletes a
// Jellyfin item and never changes Radarr or Sonarr.
//
// A Jellyfin item is matched to its Radarr/Sonarr title by file and folder
// names only: the ids are what may be wrong, and the tools mount the disk at
// different paths.

// fixLimit stops a fix that never ends (it may first wait for a sync).
const fixLimit = 5 * time.Minute

// Statuses of a titleLink.
const (
	linkSame          = "same"
	linkDifferent     = "different"
	linkUnrecognized  = "unrecognized"
	linkNoReference   = "noReference"
	linkNotInJellyfin = "notInJellyfin"
)

var (
	errNoReference   = &apiError{Status: http.StatusConflict, Code: "no_reference", Message: "Radarr/Sonarr does not have this file: choose the title"}
	errNotKept       = &apiError{Status: http.StatusConflict, Code: "not_kept", Message: "Jellyfin still says the old title: check the NFO file or the id in the folder name"}
	errAlreadyListed = &apiError{Status: http.StatusConflict, Code: "already_listed", Message: "this title is already on your watchlist: remove one of the two entries first"}
	errNoExactResult = &apiError{Status: http.StatusBadGateway, Code: "upstream", Message: "Jellyfin found no title with this exact id (an item locked by its NFO file finds nothing)"}
)

// linkTitle is what one side says about a title.
type linkTitle struct {
	Title       string            `json:"title"`
	Year        int               `json:"year,omitempty"`
	ExternalIDs store.ExternalIDs `json:"externalIds"`
	PosterURL   string            `json:"posterUrl,omitempty"`
}

// titleLink compares a title in Radarr/Sonarr, Jellyfin and the watchlist.
type titleLink struct {
	JellyfinItemID string     `json:"jellyfinItemId,omitempty"`
	Kind           string     `json:"kind"`
	MediaID        string     `json:"mediaId,omitempty"`
	FileName       string     `json:"fileName,omitempty"`
	Tool           string     `json:"tool,omitempty"`
	Reference      *linkTitle `json:"reference,omitempty"`
	Jellyfin       *linkTitle `json:"jellyfin,omitempty"`
	App            *linkTitle `json:"app,omitempty"`
	Status         string     `json:"status"`
}

// --- Comparing ids ----------------------------------------------------------------

// compareIDs compares two sets of ids of the same kind on the first id both
// have: TMDB then IMDb for a movie, TVDB, TMDB then IMDb for a show. rank is
// the position of that id (lower is stronger), known is false without one.
func compareIDs(kind string, a, b store.ExternalIDs) (rank int, same, known bool) {
	type pair struct{ both, same bool }
	tmdbPair := pair{a.TMDB > 0 && b.TMDB > 0, a.TMDB == b.TMDB}
	tvdbPair := pair{a.TVDB > 0 && b.TVDB > 0, a.TVDB == b.TVDB}
	imdbPair := pair{a.IMDB != "" && b.IMDB != "", a.IMDB == b.IMDB}
	order := [3]pair{tmdbPair, imdbPair, tvdbPair}
	if kind == store.MediaKindShow {
		order = [3]pair{tvdbPair, tmdbPair, imdbPair}
	}
	for i, ids := range order {
		if ids.both {
			return i, ids.same, true
		}
	}
	return 0, false, false
}

// sameIDs is true when the ids prove it is the same title.
func sameIDs(kind string, a, b store.ExternalIDs) bool {
	_, same, known := compareIDs(kind, a, b)
	return known && same
}

func hasIDs(ids store.ExternalIDs) bool {
	return ids.TMDB > 0 || ids.TVDB > 0 || ids.IMDB != ""
}

// mergeIDs returns ids, completed with the ids of other.
func mergeIDs(ids, other store.ExternalIDs) store.ExternalIDs {
	if ids.TMDB == 0 {
		ids.TMDB = other.TMDB
	}
	if ids.TVDB == 0 {
		ids.TVDB = other.TVDB
	}
	if ids.IMDB == "" {
		ids.IMDB = other.IMDB
	}
	return ids
}

func externalIDs(ids jellyfin.IDs) store.ExternalIDs {
	return store.ExternalIDs{TMDB: ids.TMDB, TVDB: ids.TVDB, IMDB: ids.IMDB}
}

// sameTitle compares a title and year, for two sides without a common id.
func sameTitle(a string, aYear int, b string, bYear int) bool {
	normalized := tmdb.Normalize(a)
	return normalized != "" && normalized == tmdb.Normalize(b) && (aYear == 0 || bYear == 0 || abs(aYear-bYear) <= 1)
}

// linkStatus is the status of an item (nil: not in Jellyfin) against its
// reference (nil: not in Radarr/Sonarr).
func linkStatus(item *jellyfin.LinkItem, ref *arr.LibraryTitle) string {
	switch {
	case item == nil:
		return linkNotInJellyfin
	case !hasIDs(externalIDs(item.IDs)):
		return linkUnrecognized
	case ref == nil:
		return linkNoReference
	}
	_, same, known := compareIDs(item.Kind, externalIDs(item.IDs), ref.ExternalIDs)
	if !known {
		same = sameTitle(item.Title, item.Year, ref.Title, ref.Year)
	}
	if same {
		return linkSame
	}
	return linkDifferent
}

// --- Matching by file names ---------------------------------------------------------

// matchReferences returns the Radarr/Sonarr title of each Jellyfin item, by
// item id. A movie matches on the name of its video file, else on the name of
// its folder; a show on the name of its folder. A name is used only when one
// item and one title have it.
func matchReferences(items []jellyfin.LinkItem, titles []arr.LibraryTitle) map[string]*arr.LibraryTitle {
	key := func(kind, name string) string {
		if name == "" {
			return ""
		}
		return kind + "/" + strings.ToLower(name)
	}
	itemCount := map[string]int{}
	for _, item := range items {
		itemCount["file:"+key(item.Kind, item.File)]++
		itemCount["folder:"+key(item.Kind, item.Folder)]++
	}
	byName := map[string][]*arr.LibraryTitle{}
	for i := range titles {
		title := &titles[i]
		if name := key(title.Kind, title.FileName); name != "" && title.Kind == store.MediaKindMovie {
			byName["file:"+name] = append(byName["file:"+name], title)
		}
		if name := key(title.Kind, title.Folder); name != "" {
			byName["folder:"+name] = append(byName["folder:"+name], title)
		}
	}
	matches := make(map[string]*arr.LibraryTitle, len(items))
	for _, item := range items {
		for _, name := range []string{"file:" + key(item.Kind, item.File), "folder:" + key(item.Kind, item.Folder)} {
			if found := byName[name]; len(found) == 1 && itemCount[name] == 1 {
				matches[item.ID] = found[0]
				break
			}
		}
	}
	return matches
}

// linkData is what a link is computed from.
type linkData struct {
	items []jellyfin.LinkItem
	// refs is the Radarr/Sonarr title of an item, by item id.
	refs map[string]*arr.LibraryTitle
	// index finds the Radarr/Sonarr title of a watchlist title.
	index titleIndex[arr.LibraryTitle]
}

func (d *linkData) item(id string) *jellyfin.LinkItem {
	for i := range d.items {
		if d.items[i].ID == id {
			return &d.items[i]
		}
	}
	return nil
}

// linkData matches Jellyfin items with the titles of Radarr and Sonarr. kinds
// says which tools are needed. fresh reads their titles again; a tool that
// then fails keeps its last titles.
func (s *Server) linkData(ctx context.Context, items []jellyfin.LinkItem, fresh bool, kinds ...string) (*linkData, error) {
	libraries := s.libraries()
	var titles []arr.LibraryTitle
	for _, kind := range kinds {
		tool := toolFor(kind)
		library := libraries[tool]
		if library == nil {
			continue
		}
		if data := s.library.get(tool); fresh || !data.loaded {
			if err := s.readTitles(ctx, tool, library); err != nil && !s.library.get(tool).loaded {
				return nil, arrError(err)
			}
		}
		titles = append(titles, s.library.get(tool).titles...)
	}
	return &linkData{items: items, refs: matchReferences(items, titles), index: newArrIndex(titles)}, nil
}

// knownAsOther is true when Radarr/Sonarr has this watchlist title as another
// title than ref: it is then a real title of its own, never renamed.
func (d *linkData) knownAsOther(media *store.Media, ref *arr.LibraryTitle) bool {
	found := d.index.find(*media)
	return found != nil && found != ref
}

// linkedTitle returns the watchlist title of an item, nil when there is none:
// the one linked to the item, else the one of its reference, else the one
// Jellyfin names.
func (d *linkData) linkedTitle(titles []store.Media, item *jellyfin.LinkItem, ref *arr.LibraryTitle) *store.Media {
	tiers := []func(*store.Media) bool{
		func(m *store.Media) bool { return m.Jellyfin != nil && m.Jellyfin.ItemID == item.ID },
		func(m *store.Media) bool { return ref != nil && sameIDs(m.Kind, m.ExternalIDs, ref.ExternalIDs) },
		func(m *store.Media) bool { return sameIDs(m.Kind, m.ExternalIDs, externalIDs(item.IDs)) },
		func(m *store.Media) bool {
			return !hasIDs(m.ExternalIDs) && (sameTitle(m.Title, m.Year, item.Title, item.Year) ||
				ref != nil && sameTitle(m.Title, m.Year, ref.Title, ref.Year))
		},
	}
	for _, matches := range tiers {
		for i := range titles {
			media := &titles[i]
			if media.Kind == item.Kind && matches(media) && !d.knownAsOther(media, ref) {
				return media
			}
		}
	}
	return nil
}

// itemOf returns the Jellyfin item of a watchlist title, nil when there is none.
func (d *linkData) itemOf(media *store.Media) *jellyfin.LinkItem {
	linkedID := ""
	if media.Jellyfin != nil {
		linkedID = media.Jellyfin.ItemID
	}
	ref := d.index.find(*media)
	// The item with the file of the reference, the linked one first.
	var found *jellyfin.LinkItem
	if ref != nil {
		for i := range d.items {
			item := &d.items[i]
			if d.refs[item.ID] == ref && (found == nil || item.ID == linkedID) {
				found = item
			}
		}
	}
	if found != nil {
		return found
	}
	linked := d.item(linkedID)
	if linked == nil {
		index := newTitleIndex(d.items, func(item *jellyfin.LinkItem) indexKeys {
			return indexKeys{Kind: item.Kind, Title: item.Title, Year: item.Year, TMDB: item.IDs.TMDB, TVDB: item.IDs.TVDB}
		})
		linked = index.find(*media)
	}
	// An item whose file is another Radarr/Sonarr title is not this one.
	if linked != nil && ref != nil && d.refs[linked.ID] != nil {
		return nil
	}
	return linked
}

// link builds the answer. item, ref and media may be nil (not all of them).
func (s *Server) link(kind string, item *jellyfin.LinkItem, ref *arr.LibraryTitle, media *store.Media) *titleLink {
	link := &titleLink{Kind: kind, Status: linkStatus(item, ref)}
	if ref != nil {
		link.Tool = toolFor(kind)
		link.Reference = &linkTitle{Title: ref.Title, Year: ref.Year, ExternalIDs: ref.ExternalIDs, PosterURL: ref.PosterURL}
		link.FileName = ref.FileName
		if kind == store.MediaKindShow || link.FileName == "" {
			link.FileName = ref.Folder
		}
	}
	if item != nil {
		link.JellyfinItemID = item.ID
		link.Jellyfin = &linkTitle{Title: item.Title, Year: item.Year, ExternalIDs: externalIDs(item.IDs), PosterURL: s.jellyfinPoster(item)}
		link.FileName = item.File
		if kind == store.MediaKindShow || link.FileName == "" {
			link.FileName = item.Folder
		}
	}
	if media != nil {
		link.MediaID = media.ID.Hex()
		link.App = &linkTitle{Title: media.Title, Year: media.Year, ExternalIDs: media.ExternalIDs, PosterURL: media.PosterURL}
	}
	return link
}

// jellyfinPoster is the poster of an item, "" when the apps cannot load it
// (they only show https images).
func (s *Server) jellyfinPoster(item *jellyfin.LinkItem) string {
	base := strings.TrimRight(s.currentSettings().Jellyfin.OpenURL(), "/")
	if item.ImageTag == "" || !strings.HasPrefix(base, "https://") {
		return ""
	}
	return base + "/Items/" + url.PathEscape(item.ID) + "/Images/Primary?tag=" + url.QueryEscape(item.ImageTag)
}

// linkHousehold returns the Jellyfin client and the household; the client is
// nil when the household is not linked to Jellyfin.
func (s *Server) linkHousehold(ctx context.Context, householdID bson.ObjectID) (*jellyfin.Client, *store.Household, error) {
	household, err := s.store.HouseholdByID(ctx, householdID)
	if err != nil {
		return nil, nil, err
	}
	if household.JellyfinUserID == "" {
		return nil, household, nil
	}
	return s.jellyfinClient(), household, nil
}

// --- Routes ---------------------------------------------------------------------

// mediaLink answers GET /watchlist/{mediaId}/link.
func (s *Server) mediaLink(w http.ResponseWriter, r *http.Request, caller principal) error {
	media, err := s.mediaFromPath(r, caller)
	if err != nil {
		return err
	}
	ctx := r.Context()
	client, household, err := s.linkHousehold(ctx, caller.HouseholdID)
	if err != nil {
		return err
	}
	if client == nil || media.Kind != store.MediaKindMovie && media.Kind != store.MediaKindShow {
		return errNotFound
	}
	items, err := client.LinkItems(ctx, household.JellyfinUserID)
	if err != nil {
		return jellyfinError(err)
	}
	data, err := s.linkData(ctx, items, false, media.Kind)
	if err != nil {
		return err
	}
	item := data.itemOf(media)
	ref := data.index.find(*media)
	if item != nil {
		ref = data.refs[item.ID]
	}
	writeJSON(w, http.StatusOK, s.link(media.Kind, item, ref, media))
	return nil
}

// linkProblems answers GET /links/problems: the items Jellyfin got wrong, or
// does not recognise while Radarr/Sonarr has them, movies then shows, by file
// name.
func (s *Server) linkProblems(w http.ResponseWriter, r *http.Request, caller principal) error {
	ctx := r.Context()
	problems := []*titleLink{}
	client, household, err := s.linkHousehold(ctx, caller.HouseholdID)
	if err != nil {
		return err
	}
	if client == nil {
		writeJSON(w, http.StatusOK, problems)
		return nil
	}
	items, err := client.LinkItems(ctx, household.JellyfinUserID)
	if err != nil {
		return jellyfinError(err)
	}
	data, err := s.linkData(ctx, items, false, store.MediaKindMovie, store.MediaKindShow)
	if err != nil {
		return err
	}
	titles, err := s.store.MediaItems(ctx, household.ID, "")
	if err != nil {
		return err
	}
	for i := range data.items {
		item := &data.items[i]
		ref := data.refs[item.ID]
		// Without a reference, an unrecognized item is a YouTube or home video.
		status := linkStatus(item, ref)
		if status != linkDifferent && (status != linkUnrecognized || ref == nil) {
			continue
		}
		problems = append(problems, s.link(item.Kind, item, ref, data.linkedTitle(titles, item, ref)))
	}
	slices.SortFunc(problems, func(a, b *titleLink) int {
		// "movie" sorts before "show".
		if order := strings.Compare(a.Kind, b.Kind); order != 0 {
			return order
		}
		return strings.Compare(strings.ToLower(a.FileName), strings.ToLower(b.FileName))
	})
	writeJSON(w, http.StatusOK, problems)
	return nil
}

type fixRequest struct {
	// ExternalIDs is a title chosen by the user; nil uses the reference.
	ExternalIDs *struct {
		TMDB int `json:"tmdb"`
		TVDB int `json:"tvdb"`
	} `json:"externalIds"`
}

// fixKey is one fix: requests with the same key share it. The ids are 0 to use
// the reference.
type fixKey struct {
	household  bson.ObjectID
	item       string
	tmdb, tvdb int
}

// fixLink answers POST /links/{jellyfinItemId}/fix. The fix runs in the
// background: after searchWait the answer is 202 and the client sends the same
// request again.
func (s *Server) fixLink(w http.ResponseWriter, r *http.Request, caller principal) error {
	var request fixRequest
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return badRequest("invalid body")
	}
	if len(bytes.TrimSpace(body)) > 0 {
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := decodeJSON(r, &request); err != nil {
			return err
		}
	}
	key := fixKey{household: caller.HouseholdID, item: r.PathValue("jellyfinItemId")}
	var chosen *store.ExternalIDs
	if ids := request.ExternalIDs; ids != nil {
		if ids.TMDB < 0 || ids.TVDB < 0 || ids.TMDB == 0 && ids.TVDB == 0 {
			return badRequest("externalIds needs a tmdb or tvdb id")
		}
		chosen = &store.ExternalIDs{TMDB: ids.TMDB, TVDB: ids.TVDB}
		key.tmdb, key.tvdb = ids.TMDB, ids.TVDB
	}
	client, _, err := s.linkHousehold(r.Context(), caller.HouseholdID)
	if err != nil {
		return err
	}
	if client == nil {
		return errNotFound
	}
	username := caller.User.Username
	task := s.fixes.join(key, func(ctx context.Context) (*titleLink, error) {
		return s.fix(ctx, key, chosen, username)
	})
	if !s.fixes.wait(w, r, key, task, map[string]bool{"working": true}) {
		return nil
	}
	if task.err != nil {
		return task.err
	}
	writeJSON(w, http.StatusOK, task.value)
	return nil
}

// --- The fix ----------------------------------------------------------------------

// fix makes Jellyfin, and the watchlist title of the item, say the reference
// (chosen nil) or the chosen title. Every check that can refuse it comes
// before the first change.
func (s *Server) fix(ctx context.Context, key fixKey, chosen *store.ExternalIDs, username string) (*titleLink, error) {
	s.jellyfinMu.Lock()
	defer s.jellyfinMu.Unlock()

	client, household, err := s.linkHousehold(ctx, key.household)
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, errNotFound
	}
	items, err := client.LinkItems(ctx, household.JellyfinUserID)
	if err != nil {
		return nil, jellyfinError(err)
	}
	found := (&linkData{items: items}).item(key.item)
	if found == nil {
		return nil, errNotFound
	}
	kind := found.Kind
	data, err := s.linkData(ctx, items, true, kind)
	if err != nil {
		return nil, err
	}
	item := data.item(key.item)
	ref := data.refs[item.ID]

	var target store.ExternalIDs
	var name string
	var year int
	switch {
	case chosen != nil:
		target = *chosen
	case ref != nil && hasIDs(ref.ExternalIDs):
		target, name, year = ref.ExternalIDs, ref.Title, ref.Year
	default:
		return nil, errNoReference
	}

	titles, err := s.store.MediaItems(ctx, household.ID, "")
	if err != nil {
		return nil, err
	}
	media := data.linkedTitle(titles, item, ref)
	// A title linked to the item that is not the target comes first: it is the
	// one to correct (and, after a merge that stopped half way, to remove).
	for i := range titles {
		title := &titles[i]
		if title.Kind == kind && title.Jellyfin != nil && title.Jellyfin.ItemID == item.ID &&
			!sameIDs(kind, title.ExternalIDs, target) && !data.knownAsOther(title, ref) {
			media = title
			break
		}
	}
	// other is a watchlist title that already is the target.
	var other *store.Media
	for i := range titles {
		title := &titles[i]
		if title.Kind == kind && (media == nil || title.ID != media.ID) && sameIDs(kind, title.ExternalIDs, target) {
			other = title
			break
		}
	}
	rename := media != nil && !sameIDs(kind, media.ExternalIDs, target)
	// The wrong entry is merged into the right one when nobody touched it.
	var trace *store.Media
	if rename && other != nil {
		if !madeByImport(media) {
			return nil, errAlreadyListed
		}
		trace, media, rename = media, other, false
	}

	// Jellyfin.
	updated := item
	var picked *jellyfin.SearchResult
	done := sameIDs(kind, externalIDs(item.IDs), target)
	if chosen == nil {
		done = linkStatus(item, ref) == linkSame
	}
	if !done {
		ids := jellyfin.IDs{TMDB: target.TMDB, TVDB: target.TVDB, IMDB: target.IMDB}
		results, err := client.RemoteSearch(ctx, kind, item.ID, name, year, ids)
		if err != nil {
			return nil, jellyfinError(err)
		}
		if picked = exactResult(kind, results, target); picked == nil {
			return nil, errNoExactResult
		}
		if err := client.Apply(ctx, item.ID, *picked); err != nil {
			return nil, jellyfinError(err)
		}
		if updated, err = client.LinkItem(ctx, household.JellyfinUserID, item.ID); err != nil {
			return nil, jellyfinError(err)
		}
		if updated == nil || !sameIDs(kind, externalIDs(updated.IDs), target) {
			return nil, errNotKept
		}
		s.log.Info("Jellyfin title fixed", "user", username, "item", item.ID,
			"oldTmdb", item.IDs.TMDB, "oldTvdb", item.IDs.TVDB, "oldImdb", item.IDs.IMDB,
			"newTmdb", updated.IDs.TMDB, "newTvdb", updated.IDs.TVDB, "newImdb", updated.IDs.IMDB)
	}
	newIDs := mergeIDs(target, externalIDs(updated.IDs))

	// The watchlist.
	if rename {
		set := bson.M{"externalIds": newIDs, "matchCheckedAt": store.Now()}
		if chosen == nil {
			set["title"], set["year"], set["posterUrl"], set["overview"] = ref.Title, ref.Year, ref.PosterURL, ref.Overview
		} else {
			poster, overview := "", ""
			if picked != nil {
				overview = picked.Overview
				if strings.HasPrefix(picked.ImageURL, "https://") {
					poster = picked.ImageURL
				}
			}
			set["title"], set["year"], set["posterUrl"], set["overview"] = updated.Title, updated.Year, poster, overview
			// Radarr/Sonarr still say the old title: without this, the next
			// sync would add it to the watchlist again.
			if ref != nil && !slices.ContainsFunc(titles, func(title store.Media) bool {
				return title.ID != media.ID && title.Kind == kind && sameIDs(kind, title.ExternalIDs, ref.ExternalIDs)
			}) {
				if key := arrKey(kind, ref.ExternalIDs); key != "" {
					if err := s.store.IgnoreArrItem(ctx, household.ID, key); err != nil {
						return nil, err
					}
				}
			}
		}
		s.log.Info("watchlist title fixed", "user", username, "media", media.ID.Hex(), "item", item.ID,
			"oldTmdb", media.ExternalIDs.TMDB, "oldTvdb", media.ExternalIDs.TVDB, "newTmdb", newIDs.TMDB, "newTvdb", newIDs.TVDB)
		if media, err = s.store.UpdateMedia(ctx, household.ID, media.ID, bson.M{"$set": set}); err != nil {
			return nil, err
		}
	}
	if media == nil {
		media = other
	}
	var keep bson.ObjectID
	if trace != nil {
		keep = trace.ID
	}
	if media, err = s.relink(ctx, household.ID, titles, media, keep, updated, data.index); err != nil {
		return nil, err
	}
	if trace != nil {
		if media, err = s.takeOver(ctx, household.ID, trace, media, updated); err != nil {
			return nil, err
		}
	}
	if err := s.store.RelabelJellyfinItem(ctx, updated.ID, updated.Title, updated.Year, externalIDs(updated.IDs)); err != nil {
		return nil, err
	}
	// Last, so that a failure before never loses a title.
	if trace != nil {
		if err := s.removeTrace(ctx, household.ID, trace.ID); err != nil {
			return nil, err
		}
		s.log.Info("watchlist titles merged", "user", username, "removed", trace.ID.Hex(), "kept", media.ID.Hex(), "item", item.ID)
	}
	s.triggerLibrary()
	return s.link(kind, updated, ref, media), nil
}

// madeByImport is true for a title the Jellyfin sync added and nobody touched
// since: no note, no status chosen by a user, nobody interested, not sent to
// Radarr/Sonarr. Such a title under a wrong name is only a trace of the wrong
// identification.
func madeByImport(media *store.Media) bool {
	return media.Source == store.SourceJellyfin && media.AddedBy.IsZero() && media.Note == "" &&
		media.StatusSetBy != store.StatusSetByUser && len(media.InterestedUserIDs) == 0 && media.DownloadRequestedAt == nil
}

// takeOver gives the title what the wrong one knows: the played state of the
// item (with the rules of the sync) and the downloads.
func (s *Server) takeOver(ctx context.Context, householdID bson.ObjectID, trace, media *store.Media, item *jellyfin.LinkItem) (*store.Media, error) {
	if played := trace.Jellyfin; played != nil && played.ItemID == item.ID && played.State != store.JellyfinStateNone {
		set := jellyfinChanges(*media, jellyfin.Item{ID: item.ID, PlayedAt: played.PlayedAt,
			Played: played.State == store.JellyfinStateWatched, Partly: played.State == store.JellyfinStateWatching}, store.Now())
		if len(set) > 0 {
			var err error
			if media, err = s.store.UpdateMedia(ctx, householdID, media.ID, bson.M{"$set": set}); err != nil {
				return nil, err
			}
		}
	}
	s.downloadsMu.Lock()
	defer s.downloadsMu.Unlock()
	return media, s.store.MoveDownloads(ctx, householdID, trace.ID, media.ID)
}

// removeTrace deletes a merged title. Unlike a delete by a user, nothing is
// added to the ignored lists. It stays when someone touched it meanwhile.
func (s *Server) removeTrace(ctx context.Context, householdID, id bson.ObjectID) error {
	trace, err := s.store.MediaByID(ctx, householdID, id)
	if err != nil || !madeByImport(trace) {
		return err
	}
	// A download linked since takeOver.
	s.downloadsMu.Lock()
	defer s.downloadsMu.Unlock()
	if err := s.store.UnlinkDownloads(ctx, householdID, id); err != nil {
		return err
	}
	return s.store.DeleteMedia(ctx, householdID, id)
}

// relink links the item to its watchlist title (nil: none) and to no other
// (but keep, a title about to be deleted), and updates the library state at
// once. Status, interested people and dates do not change.
func (s *Server) relink(ctx context.Context, householdID bson.ObjectID, titles []store.Media, media *store.Media, keep bson.ObjectID, item *jellyfin.LinkItem, index titleIndex[arr.LibraryTitle]) (*store.Media, error) {
	for _, title := range titles {
		if title.Jellyfin == nil || title.Jellyfin.ItemID != item.ID || title.ID == keep || media != nil && title.ID == media.ID {
			continue
		}
		if _, err := s.store.UpdateMedia(ctx, householdID, title.ID, bson.M{"$unset": bson.M{"jellyfin": ""}}); err != nil {
			return nil, err
		}
	}
	if media == nil {
		return nil, nil
	}
	now := store.Now()
	link := store.MediaJellyfin{ItemID: item.ID, State: store.JellyfinStateNone}
	// The played state of another item says nothing about this one: keeping it
	// would hide a change from the next sync.
	if media.Jellyfin != nil && media.Jellyfin.ItemID == item.ID {
		link = *media.Jellyfin
	}
	link.ItemID, link.Available, link.SyncedAt = item.ID, true, now
	media, err := s.store.UpdateMedia(ctx, householdID, media.ID, bson.M{"$set": bson.M{"jellyfin": link}})
	if err != nil {
		return nil, err
	}
	tool := toolFor(media.Kind)
	match := index.find(*media)
	var queue []arr.QueueItem
	if match != nil {
		queue = s.library.get(tool).queue[match.ID]
	}
	state := libraryState(*media, tool, match, queue, now)
	if err := s.store.SetMediaLibrary(ctx, media.ID, state); err != nil {
		return nil, err
	}
	media.Library = &state
	return media, nil
}

// exactResult returns the search result that has the target's id (the
// strongest one first), nil when none has it.
func exactResult(kind string, results []jellyfin.SearchResult, target store.ExternalIDs) *jellyfin.SearchResult {
	var best *jellyfin.SearchResult
	bestRank := 0
	for i := range results {
		rank, same, known := compareIDs(kind, externalIDs(results[i].IDs), target)
		if known && same && (best == nil || rank < bestRank) {
			best, bestRank = &results[i], rank
		}
	}
	return best
}
