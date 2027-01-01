// Package api is the HTTP layer: routes, middlewares and handlers.
package api

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"familyapp/internal/arr"
	"familyapp/internal/auth"
	"familyapp/internal/config"
	"familyapp/internal/jellyfin"
	"familyapp/internal/push"
	"familyapp/internal/store"
	"familyapp/internal/tmdb"
)

// maxBodyBytes caps request bodies. The app only sends small JSON documents;
// the one exception is the PDF upload (see handle).
const maxBodyBytes = 64 << 10

// Options configures the server.
type Options struct {
	SessionTTL time.Duration
	// ClientIPHeader is the proxy header with the real client IP (see config).
	ClientIPHeader string
	Version        string
	// SettingsFile is where the admin page saves the settings ("" = read only).
	SettingsFile string
	// Settings are the APNs keys and media tools loaded at start.
	Settings config.Settings
	// Admin is the first account, created when the database has no user.
	Admin AdminAccount
	// TMDBBaseURL replaces the TMDB API address (tests only).
	TMDBBaseURL string
	// GeocoderURL is the Nominatim server of the trips place search; "" or
	// "off" turns it off.
	GeocoderURL string
	// WeatherURL and WeatherArchiveURL are the Open-Meteo servers of the trip
	// weather; "" or "off" turns the forecast (and all the weather) or the
	// usual weather off.
	WeatherURL        string
	WeatherArchiveURL string
}

// AdminAccount is the first account, from the ADMIN_* environment variables.
type AdminAccount struct {
	Username string
	Password string
}

// Server holds the dependencies of the handlers.
type Server struct {
	store    *store.Store
	notifier *push.Notifier
	log      *slog.Logger
	options  Options
	// startedAt is shown on the admin status page.
	startedAt time.Time

	// settingsMu guards settings and the clients built from them, which the
	// admin can change at run time.
	settingsMu sync.Mutex
	settings   config.Settings
	arr        atomic.Pointer[arr.Services]
	// tmdb is nil when no TMDB key is set.
	tmdb atomic.Pointer[tmdb.Client]
	// jellyfin is nil when Jellyfin is not set up.
	jellyfin atomic.Pointer[jellyfin.Client]

	// Automatic TMDB matching (details.go).
	matchTrigger chan struct{}
	matchStop    chan struct{}
	matchDone    chan struct{}

	// Library sync loop (library.go): Jellyfin, Radarr and Sonarr.
	libraryTrigger  chan struct{}
	libraryStop     chan struct{}
	libraryDone     chan struct{}
	libraryRunning  atomic.Bool
	lastLibrarySync atomic.Pointer[librarySyncResult]
	library         libraryCache
	// downloadsMu is held around each find + save of a download, and
	// releases remembers the search results (downloads.go).
	downloadsMu sync.Mutex
	releases    releaseCache
	// searches are the release searches in the background.
	searches *jobs[searchKey, []arr.MediaRelease]
	// fixes are the Jellyfin identifications in the background (links.go).
	fixes *jobs[fixKey, *titleLink]
	// jellyfinMu is held by the Jellyfin sync, the Radarr/Sonarr import and a
	// fix: they must not see each other's half-done changes.
	jellyfinMu sync.Mutex
	// libraryStateMu is held while library states are computed and stored.
	libraryStateMu sync.Mutex
	// Removal of titles with their files (removal.go).
	removalMu sync.Mutex
	removed   removedItems
	// refreshLimiter limits the live library refresh per user.
	refreshLimiter *auth.Limiter

	// jellyfinRunning is true while a Jellyfin sync runs (jellyfin.go).
	jellyfinRunning  atomic.Bool
	lastJellyfinSync atomic.Pointer[jellyfinSyncResult]
	// recommendations caches TMDB recommendations (suggestions.go).
	recommendations recommendationCache

	// watching keeps each person's Jellyfin progress for a short time
	// (tonight.go); shows the TMDB seasons (episodes.go).
	watching watchingCache
	shows    showCache

	// requestLimiter limits every request per client IP.
	requestLimiter *auth.Limiter
	// loginLimiter limits login and signup attempts per client IP.
	loginLimiter *auth.Limiter
	// accountLimiter limits login attempts per username, whatever the IP.
	accountLimiter *auth.Limiter
	// tripsMu is held while a trip or one of its parts changes (trips.go).
	tripsMu sync.Mutex
	// previewLimiter limits the link previews per user; previewDialCheck
	// refuses the addresses they must not connect to (tests replace it).
	previewLimiter   *auth.Limiter
	previewDialCheck func(address string) error
	geocoder         *geocoder
	weather          *weatherClient
	// uploads counts the file uploads running per user (trip_files.go).
	uploads uploadSlots

	// now is the clock of the login locks (loginguard.go) and of the chores
	// (chores.go); tests replace it.
	now func() time.Time
}

// New builds the server. When the database has no user yet, it creates the
// admin account (see createAdmin).
func New(ctx context.Context, st *store.Store, notifier *push.Notifier, log *slog.Logger, options Options) (*Server, error) {
	s := &Server{
		previewLimiter:   auth.NewLimiter(30, 5),
		previewDialCheck: publicWebAddress,
		geocoder:         newGeocoder(options.GeocoderURL),
		weather:          newWeatherClient(options.WeatherURL, options.WeatherArchiveURL),

		store:          st,
		notifier:       notifier,
		log:            log,
		options:        options,
		startedAt:      time.Now().UTC(),
		requestLimiter: auth.NewLimiter(600, 120),
		loginLimiter:   auth.NewLimiter(10, 10),
		accountLimiter: auth.NewLimiter(6, 10),
		refreshLimiter: auth.NewLimiter(12, 1),
		now:            store.Now,
		searches:       newJobs[searchKey, []arr.MediaRelease](searchLimit),
		fixes:          newJobs[fixKey, *titleLink](fixLimit),
	}
	sender, err := newSender(options.Settings.APNs)
	if err != nil {
		return nil, err
	}
	s.settingsMu.Lock()
	s.applySettingsLocked(options.Settings, sender)
	s.settingsMu.Unlock()

	count, err := st.CountUsers(ctx)
	if err != nil {
		return nil, err
	}
	if count == 0 {
		if err := s.createAdmin(ctx, options.Admin); err != nil {
			return nil, err
		}
	}
	if err := s.ensureAdmin(ctx, options.Admin); err != nil {
		return nil, err
	}
	s.startMatcher()
	s.startLibrarySync()
	return s, nil
}

// applySettingsLocked switches to new settings: media tool clients and the
// APNs client. The caller holds settingsMu.
func (s *Server) applySettingsLocked(settings config.Settings, sender push.Sender) {
	keyChanged := settings.TMDB.APIKey != s.settings.TMDB.APIKey
	arrChanged := settings.Radarr != s.settings.Radarr || settings.Sonarr != s.settings.Sonarr
	// A new Prowlarr is read at once: it only keeps 30 days of history.
	libraryChanged := arrChanged || settings.Jellyfin != s.settings.Jellyfin || settings.Prowlarr != s.settings.Prowlarr
	s.settings = settings
	s.arr.Store(arr.New(settings.Radarr, settings.Sonarr, settings.Prowlarr))
	s.notifier.SetSender(sender)
	if settings.Jellyfin.Enabled() {
		s.jellyfin.Store(jellyfin.New(settings.Jellyfin.URL, settings.Jellyfin.APIKey))
	} else {
		s.jellyfin.Store(nil)
	}
	if arrChanged {
		// Data read from the old Radarr/Sonarr is not valid any more.
		s.library.reset()
	}
	if libraryChanged {
		s.triggerLibrary()
	}
	if !settings.TMDB.Enabled() {
		s.tmdb.Store(nil)
		return
	}
	client := tmdb.New(settings.TMDB.APIKey)
	if s.options.TMDBBaseURL != "" {
		client.WithBaseURL(s.options.TMDBBaseURL)
	}
	s.tmdb.Store(client)
	if keyChanged {
		// A new key: try again to link the titles without details.
		s.triggerMatch()
	}
}

// currentSettings returns a copy of the settings in use.
func (s *Server) currentSettings() config.Settings {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	return s.settings
}

// arrServices returns the media tool clients in use.
func (s *Server) arrServices() *arr.Services {
	return s.arr.Load()
}

// Handler returns the root HTTP handler with all routes and middlewares.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.handle(s.health))

	// Public routes (rate limited per IP, see loginLimiter).
	mux.HandleFunc("POST /api/v1/auth/register", s.handle(s.register))
	mux.HandleFunc("POST /api/v1/auth/login", s.handle(s.login))

	// Account and household.
	// Open to an account that must still change its password.
	mux.HandleFunc("POST /api/v1/auth/logout", s.authedDuringPasswordChange(s.logout))
	mux.HandleFunc("GET /api/v1/me", s.authedDuringPasswordChange(s.me))
	mux.HandleFunc("POST /api/v1/me/password", s.authedDuringPasswordChange(s.changePassword))
	mux.HandleFunc("PUT /api/v1/devices/{token}", s.authedDuringPasswordChange(s.registerDevice))
	mux.HandleFunc("DELETE /api/v1/devices/{token}", s.authedDuringPasswordChange(s.unregisterDevice))
	mux.HandleFunc("PATCH /api/v1/me", s.authed(s.updateMe))
	mux.HandleFunc("PATCH /api/v1/household", s.authed(s.updateHousehold))
	mux.HandleFunc("POST /api/v1/household/invites", s.authed(s.createInvite))

	// Shared lists.
	mux.HandleFunc("GET /api/v1/lists", s.authed(s.listLists))
	mux.HandleFunc("POST /api/v1/lists", s.authed(s.createList))
	mux.HandleFunc("PUT /api/v1/lists/order", s.authed(s.reorderLists))
	mux.HandleFunc("PATCH /api/v1/lists/{listId}", s.authed(s.updateList))
	mux.HandleFunc("DELETE /api/v1/lists/{listId}", s.authed(s.deleteList))
	mux.HandleFunc("GET /api/v1/lists/{listId}/items", s.authed(s.listItems))
	mux.HandleFunc("POST /api/v1/lists/{listId}/items", s.authed(s.createListItem))
	mux.HandleFunc("PUT /api/v1/lists/{listId}/items/order", s.authed(s.reorderListItems))
	mux.HandleFunc("PATCH /api/v1/lists/{listId}/items/{itemId}", s.authed(s.updateListItem))
	mux.HandleFunc("POST /api/v1/lists/{listId}/items/{itemId}/move", s.authed(s.moveListItem))
	mux.HandleFunc("DELETE /api/v1/lists/{listId}/items/{itemId}", s.authed(s.deleteListItem))
	mux.HandleFunc("POST /api/v1/lists/{listId}/clear-checked", s.authed(s.clearCheckedItems))
	mux.HandleFunc("POST /api/v1/lists/{listId}/items/bulk", s.authed(s.createListItems))

	// Projects and their tasks.
	mux.HandleFunc("GET /api/v1/projects", s.authed(s.listProjects))
	mux.HandleFunc("POST /api/v1/projects", s.authed(s.createProject))
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}", s.authed(s.updateProject))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}", s.authed(s.deleteProject))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/tasks", s.authed(s.listProjectTasks))
	mux.HandleFunc("POST /api/v1/projects/{projectId}/tasks", s.authed(s.createProjectTask))
	mux.HandleFunc("PATCH /api/v1/projects/{projectId}/tasks/{taskId}", s.authed(s.updateProjectTask))
	mux.HandleFunc("DELETE /api/v1/projects/{projectId}/tasks/{taskId}", s.authed(s.deleteProjectTask))

	// Watchlist.
	mux.HandleFunc("GET /api/v1/watchlist", s.authed(s.listMedia))
	mux.HandleFunc("POST /api/v1/watchlist", s.authed(s.createMedia))
	mux.HandleFunc("PATCH /api/v1/watchlist/{mediaId}", s.authed(s.updateMedia))
	mux.HandleFunc("DELETE /api/v1/watchlist/{mediaId}", s.authed(s.deleteMedia))
	mux.HandleFunc("GET /api/v1/watchlist/{mediaId}/files/removal", s.adminOnly(s.previewRemoval))
	mux.HandleFunc("POST /api/v1/watchlist/{mediaId}/files/delete", s.adminOnly(s.removeFiles))
	mux.HandleFunc("GET /api/v1/tonight", s.authed(s.tonight))
	mux.HandleFunc("GET /api/v1/watchlist/{mediaId}/episodes", s.authed(s.listEpisodes))
	mux.HandleFunc("POST /api/v1/watchlist/{mediaId}/download", s.authed(s.downloadMedia))
	mux.HandleFunc("GET /api/v1/watchlist/{mediaId}/details", s.authed(s.mediaDetails))
	mux.HandleFunc("POST /api/v1/watchlist/{mediaId}/match", s.authed(s.matchMedia))
	mux.HandleFunc("POST /api/v1/watchlist/{mediaId}/library/refresh", s.authed(s.refreshLibrary))
	mux.HandleFunc("POST /api/v1/watchlist/{mediaId}/search", s.authed(s.searchAgain))

	// Media tools (Radarr, Sonarr, Prowlarr), when configured.
	mux.HandleFunc("GET /api/v1/search/media", s.authed(s.searchMedia))
	mux.HandleFunc("GET /api/v1/releases", s.authed(s.searchReleases))
	mux.HandleFunc("POST /api/v1/releases/grab", s.authed(s.grabRelease))

	// Releases and downloads of the titles (downloads.go).
	mux.HandleFunc("POST /api/v1/watchlist/{mediaId}/releases/search", s.authed(s.searchMediaReleases))
	mux.HandleFunc("POST /api/v1/watchlist/{mediaId}/releases/grab", s.authed(s.grabMediaRelease))
	mux.HandleFunc("GET /api/v1/watchlist/{mediaId}/downloads", s.authed(s.listMediaDownloads))
	mux.HandleFunc("GET /api/v1/downloads", s.authed(s.listDownloads))
	mux.HandleFunc("PUT /api/v1/downloads/{downloadId}/link", s.authed(s.linkDownloadByHand))

	// Wrong titles in Jellyfin (links.go).
	mux.HandleFunc("GET /api/v1/watchlist/{mediaId}/link", s.authed(s.mediaLink))
	mux.HandleFunc("GET /api/v1/links/problems", s.authed(s.linkProblems))
	mux.HandleFunc("POST /api/v1/links/{jellyfinItemId}/fix", s.authed(s.fixLink))

	// Jellyfin history and suggestions.
	mux.HandleFunc("GET /api/v1/history", s.authed(s.listHistory))
	mux.HandleFunc("GET /api/v1/suggestions", s.authed(s.listSuggestions))
	mux.HandleFunc("POST /api/v1/suggestions/{kind}/{tmdbId}/dismiss", s.authed(s.dismissSuggestion))

	// Places to try.
	mux.HandleFunc("GET /api/v1/places", s.authed(s.listPlaces))
	mux.HandleFunc("POST /api/v1/places", s.authed(s.createPlace))
	mux.HandleFunc("PATCH /api/v1/places/{placeId}", s.authed(s.updatePlace))
	mux.HandleFunc("DELETE /api/v1/places/{placeId}", s.authed(s.deletePlace))

	// Meal planner: recipe book and planned meals.
	mux.HandleFunc("GET /api/v1/recipes", s.authed(s.listRecipes))
	mux.HandleFunc("POST /api/v1/recipes", s.authed(s.createRecipe))
	mux.HandleFunc("PATCH /api/v1/recipes/{recipeId}", s.authed(s.updateRecipe))
	mux.HandleFunc("DELETE /api/v1/recipes/{recipeId}", s.authed(s.deleteRecipe))
	mux.HandleFunc("GET /api/v1/meals", s.authed(s.listMeals))
	mux.HandleFunc("PUT /api/v1/meals/{date}/{slot}", s.authed(s.setMeal))
	mux.HandleFunc("DELETE /api/v1/meals/{date}/{slot}", s.authed(s.deleteMeal))

	// Chores with rotating turns.
	mux.HandleFunc("GET /api/v1/chores", s.authed(s.listChores))
	mux.HandleFunc("POST /api/v1/chores", s.authed(s.createChore))
	mux.HandleFunc("PATCH /api/v1/chores/{choreId}", s.authed(s.updateChore))
	mux.HandleFunc("DELETE /api/v1/chores/{choreId}", s.authed(s.deleteChore))
	mux.HandleFunc("POST /api/v1/chores/{choreId}/done", s.authed(s.doneChore))
	mux.HandleFunc("POST /api/v1/chores/{choreId}/skip", s.authed(s.skipChore))
	mux.HandleFunc("POST /api/v1/chores/{choreId}/assign", s.authed(s.assignChore))

	// Events.
	mux.HandleFunc("GET /api/v1/events", s.authed(s.listEvents))
	mux.HandleFunc("POST /api/v1/events", s.authed(s.createEvent))
	mux.HandleFunc("PATCH /api/v1/events/{eventId}", s.authed(s.updateEvent))
	mux.HandleFunc("DELETE /api/v1/events/{eventId}", s.authed(s.deleteEvent))

	// Trips (trips.go). Changes below a trip answer the whole trip.
	mux.HandleFunc("GET /api/v1/trips", s.authed(s.listTrips))
	mux.HandleFunc("POST /api/v1/trips", s.authed(s.createTrip))
	mux.HandleFunc("GET /api/v1/trips/calendar", s.authed(s.tripCalendar))
	mux.HandleFunc("GET /api/v1/trips/geocode", s.authed(s.tripGeocode))
	mux.HandleFunc("GET /api/v1/trips/world", s.authed(s.tripWorld))
	mux.HandleFunc("PUT /api/v1/trips/world/{code}", s.authed(s.tickCountry))
	mux.HandleFunc("DELETE /api/v1/trips/world/{code}", s.authed(s.untickCountry))
	mux.HandleFunc("GET /api/v1/trips/{tripId}/weather", s.authed(s.tripWeather))
	mux.HandleFunc(uploadPattern, s.authed(s.uploadTripFile))
	mux.HandleFunc(downloadPattern, s.authed(s.downloadTripFile))
	mux.HandleFunc("PATCH /api/v1/trips/{tripId}/files/{fileId}", s.authed(s.updateTripFile))
	mux.HandleFunc("DELETE /api/v1/trips/{tripId}/files/{fileId}", s.authed(s.deleteTripFile))
	mux.HandleFunc("POST /api/v1/trips/link-preview", s.authed(s.tripLinkPreview))
	mux.HandleFunc("GET /api/v1/trips/{tripId}", s.authed(s.getTrip))
	mux.HandleFunc("PATCH /api/v1/trips/{tripId}", s.authed(s.updateTrip))
	mux.HandleFunc("DELETE /api/v1/trips/{tripId}", s.authed(s.deleteTrip))
	mux.HandleFunc("PUT /api/v1/trips/{tripId}/stops/order", s.authed(s.orderTripStops))
	mux.HandleFunc("POST /api/v1/trips/{tripId}/stops", s.authed(s.createTripStop))
	mux.HandleFunc("PATCH /api/v1/trips/{tripId}/stops/{stopId}", s.authed(s.updateTripStop))
	mux.HandleFunc("DELETE /api/v1/trips/{tripId}/stops/{stopId}", s.authed(s.deleteTripStop))
	mux.HandleFunc("POST /api/v1/trips/{tripId}/options", s.authed(s.createTripOption))
	mux.HandleFunc("PATCH /api/v1/trips/{tripId}/options/{optionId}", s.authed(s.updateTripOption))
	mux.HandleFunc("DELETE /api/v1/trips/{tripId}/options/{optionId}", s.authed(s.deleteTripOption))
	mux.HandleFunc("POST /api/v1/trips/{tripId}/sights", s.authed(s.createTripSight))
	mux.HandleFunc("PATCH /api/v1/trips/{tripId}/sights/{sightId}", s.authed(s.updateTripSight))
	mux.HandleFunc("DELETE /api/v1/trips/{tripId}/sights/{sightId}", s.authed(s.deleteTripSight))
	mux.HandleFunc("POST /api/v1/trips/{tripId}/tasks", s.authed(s.createTripTask))
	mux.HandleFunc("PATCH /api/v1/trips/{tripId}/tasks/{taskId}", s.authed(s.updateTripTask))
	mux.HandleFunc("DELETE /api/v1/trips/{tripId}/tasks/{taskId}", s.authed(s.deleteTripTask))
	mux.HandleFunc("POST /api/v1/trips/{tripId}/expenses", s.authed(s.createTripExpense))
	mux.HandleFunc("PATCH /api/v1/trips/{tripId}/expenses/{expenseId}", s.authed(s.updateTripExpense))
	mux.HandleFunc("DELETE /api/v1/trips/{tripId}/expenses/{expenseId}", s.authed(s.deleteTripExpense))
	mux.HandleFunc("POST /api/v1/trips/{tripId}/tasks/copy", s.authed(s.copyTripTasks))

	// Gift ideas: never listed for the person they are for (gifts.go).
	mux.HandleFunc("GET /api/v1/gifts", s.authed(s.listGifts))
	mux.HandleFunc("POST /api/v1/gifts", s.authed(s.createGift))
	mux.HandleFunc("PATCH /api/v1/gifts/{giftId}", s.authed(s.updateGift))
	mux.HandleFunc("DELETE /api/v1/gifts/{giftId}", s.authed(s.deleteGift))

	// Admin section of the website.
	mux.HandleFunc("GET /api/v1/admin/status", s.adminOnly(s.adminStatus))
	mux.HandleFunc("GET /api/v1/budget/months", s.budgetOnly(s.listBudgetMonths))
	mux.HandleFunc("POST /api/v1/budget/months", s.budgetOnly(s.createBudgetMonth))
	mux.HandleFunc("GET /api/v1/budget/months/{month}", s.budgetOnly(s.getBudgetMonth))
	mux.HandleFunc("PUT /api/v1/budget/months/{month}", s.budgetOnly(s.updateBudgetMonth))
	mux.HandleFunc("DELETE /api/v1/budget/months/{month}", s.budgetOnly(s.deleteBudgetMonth))
	mux.HandleFunc("GET /api/v1/budget/months/{month}/expenses", s.budgetOnly(s.listBudgetExpenses))
	mux.HandleFunc("POST /api/v1/budget/months/{month}/expenses", s.budgetOnly(s.createBudgetExpense))
	mux.HandleFunc("PATCH /api/v1/budget/months/{month}/expenses/{expenseId}", s.budgetOnly(s.updateBudgetExpense))
	mux.HandleFunc("DELETE /api/v1/budget/months/{month}/expenses/{expenseId}", s.budgetOnly(s.deleteBudgetExpense))

	mux.HandleFunc("GET /api/v1/admin/users", s.adminOnly(s.adminUsers))
	mux.HandleFunc("PATCH /api/v1/admin/users/{userId}", s.adminOnly(s.adminUpdateUser))
	mux.HandleFunc("POST /api/v1/admin/users/{userId}/reset-password", s.adminOnly(s.adminResetPassword))
	mux.HandleFunc("DELETE /api/v1/admin/users/{userId}", s.adminOnly(s.adminDeleteUser))
	mux.HandleFunc("GET /api/v1/admin/settings", s.adminOnly(s.adminGetSettings))
	mux.HandleFunc("PUT /api/v1/admin/settings", s.adminOnly(s.adminPutSettings))
	mux.HandleFunc("POST /api/v1/admin/settings/test", s.adminOnly(s.adminTestTool))
	mux.HandleFunc("GET /api/v1/admin/connections", s.adminOnly(s.adminConnections))
	mux.HandleFunc("GET /api/v1/admin/security", s.adminOnly(s.adminSecurity))
	mux.HandleFunc("DELETE /api/v1/admin/security/{kind}/{key}", s.adminOnly(s.adminClearSecurity))
	mux.HandleFunc("GET /api/v1/admin/library", s.adminOnly(s.adminLibrary))
	mux.HandleFunc("POST /api/v1/admin/library/sync", s.adminOnly(s.adminSyncLibrary))
	mux.HandleFunc("GET /api/v1/admin/jellyfin", s.adminOnly(s.adminJellyfin))
	mux.HandleFunc("GET /api/v1/admin/jellyfin/users", s.adminOnly(s.adminJellyfinUsers))
	mux.HandleFunc("PUT /api/v1/admin/jellyfin/household", s.adminOnly(s.adminSetJellyfinUser))
	mux.HandleFunc("POST /api/v1/admin/jellyfin/sync", s.adminOnly(s.adminSyncJellyfin))
	mux.HandleFunc("GET /api/v1/admin/jellyfin/members", s.adminOnly(s.adminJellyfinMembers))
	mux.HandleFunc("PUT /api/v1/admin/jellyfin/members", s.adminOnly(s.adminSetJellyfinMembers))

	// Unknown API paths answer JSON; everything else is the website.
	mux.HandleFunc("/api/", s.handle(func(w http.ResponseWriter, r *http.Request) error { return errNotFound }))
	mux.Handle("/", s.website())

	return s.recoverPanics(s.securityHeaders(s.limitRequests(s.logRequests(mux))))
}

// handle turns a handlerFunc into an http.HandlerFunc that writes its error.
func (s *Server) handle(handler handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit := int64(maxBodyBytes)
		// The upload of a ticket has its own limit. Nothing is read before the
		// handler has checked who is calling.
		if r.Pattern == uploadPattern {
			limit = maxTripFileBytes
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if err := handler(w, r); err != nil {
			if internal := writeError(w, err); internal {
				s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
			}
		}
	}
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		s.log.Error("health check: database unreachable", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database unreachable"})
		return nil
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "version": s.options.Version})
	return nil
}

// clientIP returns the caller's IP, from the trusted proxy header if set.
func (s *Server) clientIP(r *http.Request) string {
	if s.options.ClientIPHeader != "" {
		if value := r.Header.Get(s.options.ClientIPHeader); value != "" {
			// X-Forwarded-For is a list; the last entry is the one our own proxy
			// added, the others come from the client and can be faked.
			parts := strings.Split(value, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// --- Middlewares --------------------------------------------------------------

func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				s.log.Error("panic", "path", r.URL.Path, "panic", recovered, "stack", string(debug.Stack()))
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error", "code": "internal"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// Content-Security-Policy of the website: only its own files, images from
// https (posters), and API calls to itself.
const websiteCSP = "default-src 'self'; img-src 'self' https: data:; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Referrer-Policy", "no-referrer")
		if isAPIPath(r.URL.Path) {
			header.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			header.Set("Cache-Control", "no-store")
		} else {
			header.Set("Content-Security-Policy", websiteCSP)
		}
		next.ServeHTTP(w, r)
	})
}

func isAPIPath(path string) bool {
	return strings.HasPrefix(path, "/api/") || path == "/healthz"
}

func (s *Server) limitRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.requestLimiter.Allow(s.clientIP(r)) {
			writeError(w, errRateLimited)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// statusRecorder remembers the status code for the access log.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap lets http.ResponseController reach the connection (write deadline).
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(recorder, r)
		if r.URL.Path == "/healthz" {
			return
		}
		// The path never holds secrets (device tokens are not secret), and the
		// query string and headers are not logged.
		s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", recorder.status,
			"duration", time.Since(start).Round(time.Millisecond), "ip", s.clientIP(r))
	})
}
