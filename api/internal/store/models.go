package store

import (
	"encoding/json"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Household is a group of people who share everything in the app.
type Household struct {
	ID        bson.ObjectID `bson:"_id" json:"id"`
	Name      string        `bson:"name" json:"name"`
	CreatedAt time.Time     `bson:"createdAt" json:"createdAt"`
	// JellyfinUserID is the Jellyfin account of the household (one account
	// for the whole household). Empty: no Jellyfin sync.
	JellyfinUserID string `bson:"jellyfinUserId,omitempty" json:"-"`
	// JellyfinIgnoredItems are Jellyfin items whose watchlist title was
	// deleted: the sync never imports them again.
	JellyfinIgnoredItems []string `bson:"jellyfinIgnoredItems,omitempty" json:"-"`
	// ArrIgnoredItems are Radarr/Sonarr titles ("movie:tmdb:<id>",
	// "show:tvdb:<id>") whose watchlist title was deleted: the library sync
	// never imports them again.
	ArrIgnoredItems []string `bson:"arrIgnoredItems,omitempty" json:"-"`
	// Timezone is the IANA name that says when a day starts for the household
	// (chores). Empty in old documents: read it with TimezoneName.
	Timezone string `bson:"timezone,omitempty" json:"timezone"`
	// VisitedCountries are the countries ticked by hand on the world map of the
	// trips (ISO codes). Only GET /trips/world shows them.
	VisitedCountries []string `bson:"visitedCountries,omitempty" json:"-"`
}

// DefaultTimezone is the time zone of a household that never chose one.
const DefaultTimezone = "Europe/Paris"

// TimezoneName returns the time zone of the household, never empty.
func (h Household) TimezoneName() string {
	if h.Timezone == "" {
		return DefaultTimezone
	}
	return h.Timezone
}

// MarshalJSON writes the default time zone for households that have none.
func (h Household) MarshalJSON() ([]byte, error) {
	type plain Household
	h.Timezone = h.TimezoneName()
	return json.Marshal(plain(h))
}

// User is an account. Every user belongs to exactly one household.
type User struct {
	ID           bson.ObjectID `bson:"_id" json:"id"`
	Username     string        `bson:"username" json:"username"`
	DisplayName  string        `bson:"displayName" json:"displayName"`
	PasswordHash string        `bson:"passwordHash" json:"-"`
	HouseholdID  bson.ObjectID `bson:"householdId" json:"-"`
	// MustChangePassword blocks the account until the user picks a new
	// password. Set on the admin account created from environment variables.
	MustChangePassword bool `bson:"mustChangePassword" json:"mustChangePassword"`
	// IsAdmin opens the admin section of the website (users, settings).
	IsAdmin bool `bson:"isAdmin" json:"isAdmin"`
	// CanSeeBudget opens the household budget (salaries are private). Set by
	// an admin; false for kid accounts.
	CanSeeBudget bool      `bson:"canSeeBudget" json:"canSeeBudget"`
	CreatedAt    time.Time `bson:"createdAt" json:"createdAt"`
	// JellyfinUserID is this person's own Jellyfin account, set by an admin.
	// The history sync reads what they watched there. Empty: no history.
	JellyfinUserID string `bson:"jellyfinUserId,omitempty" json:"-"`
	// JellyfinHistoryAt is when the history sync last read this person's
	// account: the next read only asks for what changed since then.
	JellyfinHistoryAt *time.Time `bson:"jellyfinHistoryAt,omitempty" json:"-"`
	// TaskPushOff turns off the "assigned you a task" push for this person.
	// Stored inverted so old accounts stay "on" without a migration; the JSON
	// shows it as pushTaskAssigned (see MarshalJSON).
	TaskPushOff bool `bson:"taskPushOff,omitempty" json:"-"`
}

// MarshalJSON adds pushTaskAssigned, the inverse of TaskPushOff.
func (u User) MarshalJSON() ([]byte, error) {
	type plain User // no methods: avoids calling MarshalJSON again
	return json.Marshal(struct {
		plain
		PushTaskAssigned bool `json:"pushTaskAssigned"`
	}{plain(u), !u.TaskPushOff})
}

// Session is a login. Only the SHA-256 hash of the bearer token is stored.
type Session struct {
	ID          bson.ObjectID `bson:"_id"`
	TokenHash   string        `bson:"tokenHash"`
	UserID      bson.ObjectID `bson:"userId"`
	HouseholdID bson.ObjectID `bson:"householdId"`
	CreatedAt   time.Time     `bson:"createdAt"`
	RefreshedAt time.Time     `bson:"refreshedAt"`
	// ExpiresAt has a TTL index: MongoDB deletes the session after this date.
	ExpiresAt time.Time `bson:"expiresAt"`
}

// LoginFailures counts the failed logins of one account or one client IP, so
// password guessing gets slower (see the api package, loginguard.go).
type LoginFailures struct {
	// Key is "account:<username>" or "ip:<address>".
	Key string `bson:"_id"`
	// Failures counts the failures since the counter last started again.
	Failures    int       `bson:"failures"`
	LastFailure time.Time `bson:"lastFailure"`
	// LockedUntil is set while logins are refused for this key.
	LockedUntil *time.Time `bson:"lockedUntil,omitempty"`
	// ExpiresAt has a TTL index: MongoDB deletes the counter after this date.
	ExpiresAt time.Time `bson:"expiresAt"`
}

// Invite is a one-time code that lets a new user join a household.
type Invite struct {
	ID          bson.ObjectID `bson:"_id"`
	CodeHash    string        `bson:"codeHash"`
	HouseholdID bson.ObjectID `bson:"householdId"`
	CreatedBy   bson.ObjectID `bson:"createdBy"`
	CreatedAt   time.Time     `bson:"createdAt"`
	ExpiresAt   time.Time     `bson:"expiresAt"`
	UsedAt      *time.Time    `bson:"usedAt,omitempty"`
}

// APNs environments a device token can belong to.
const (
	EnvironmentSandbox    = "sandbox"
	EnvironmentProduction = "production"
)

// Device is an iPhone that receives push notifications.
type Device struct {
	ID          bson.ObjectID `bson:"_id"`
	Token       string        `bson:"token"`
	UserID      bson.ObjectID `bson:"userId"`
	HouseholdID bson.ObjectID `bson:"householdId"`
	// Topic is the app bundle identifier. Each signing team uses its own one.
	Topic       string    `bson:"topic"`
	Environment string    `bson:"environment"`
	UpdatedAt   time.Time `bson:"updatedAt"`
}

// List kinds. They only change how the app shows a list.
const (
	ListKindGrocery = "grocery"
	ListKindTodo    = "todo"
	ListKindOther   = "other"
)

// List is a shared list: groceries, to-dos, packing list...
type List struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	Name        string        `bson:"name" json:"name"`
	Kind        string        `bson:"kind" json:"kind"`
	Emoji       string        `bson:"emoji" json:"emoji"`
	// Position is the manual order of the household lists (1 is first).
	// Old lists have no position (0): they come first, by creation date.
	Position  int64         `bson:"position" json:"position"`
	CreatedBy bson.ObjectID `bson:"createdBy" json:"createdBy"`
	CreatedAt time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt time.Time     `bson:"updatedAt" json:"updatedAt"`
	// Counts are computed when listing, never stored.
	OpenCount  int64 `bson:"-" json:"openCount"`
	TotalCount int64 `bson:"-" json:"totalCount"`
}

// ListItem is one line of a list.
type ListItem struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	ListID      bson.ObjectID `bson:"listId" json:"listId"`
	Text        string        `bson:"text" json:"text"`
	Note        string        `bson:"note" json:"note"`
	Checked     bool          `bson:"checked" json:"checked"`
	// Position is the manual order inside the list (1 is first). Old items
	// have no position (0): they come first, by creation date.
	Position  int64          `bson:"position" json:"position"`
	CheckedBy *bson.ObjectID `bson:"checkedBy,omitempty" json:"checkedBy,omitempty"`
	CheckedAt *time.Time     `bson:"checkedAt,omitempty" json:"checkedAt,omitempty"`
	CreatedBy bson.ObjectID  `bson:"createdBy" json:"createdBy"`
	CreatedAt time.Time      `bson:"createdAt" json:"createdAt"`
	UpdatedAt time.Time      `bson:"updatedAt" json:"updatedAt"`
}

// Task statuses.
const (
	TaskStatusTodo    = "todo"
	TaskStatusBlocked = "blocked"
	TaskStatusDone    = "done"
)

// Project groups the tasks of a family project (a repair, a trip, a party).
type Project struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	Name        string        `bson:"name" json:"name"`
	Emoji       string        `bson:"emoji" json:"emoji"`
	CreatedBy   bson.ObjectID `bson:"createdBy" json:"createdBy"`
	CreatedAt   time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt   time.Time     `bson:"updatedAt" json:"updatedAt"`
	// Counts per status are computed when listing, never stored.
	TodoCount    int64 `bson:"-" json:"todoCount"`
	BlockedCount int64 `bson:"-" json:"blockedCount"`
	DoneCount    int64 `bson:"-" json:"doneCount"`
}

// ProjectTask is one task of a project: who does it and where it stands.
type ProjectTask struct {
	ID          bson.ObjectID   `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID   `bson:"householdId" json:"-"`
	ProjectID   bson.ObjectID   `bson:"projectId" json:"projectId"`
	Title       string          `bson:"title" json:"title"`
	Note        string          `bson:"note" json:"note"`
	AssigneeIDs []bson.ObjectID `bson:"assigneeIds" json:"assigneeIds"`
	Status      string          `bson:"status" json:"status"`
	// BlockedReason is set only while the status is "blocked".
	BlockedReason   string         `bson:"blockedReason" json:"blockedReason"`
	StatusChangedBy *bson.ObjectID `bson:"statusChangedBy,omitempty" json:"statusChangedBy,omitempty"`
	StatusChangedAt *time.Time     `bson:"statusChangedAt,omitempty" json:"statusChangedAt,omitempty"`
	CreatedBy       bson.ObjectID  `bson:"createdBy" json:"createdBy"`
	CreatedAt       time.Time      `bson:"createdAt" json:"createdAt"`
	UpdatedAt       time.Time      `bson:"updatedAt" json:"updatedAt"`
}

// Media kinds.
const (
	MediaKindMovie = "movie"
	MediaKindShow  = "show"
)

// Media statuses, in watch order.
const (
	MediaStatusToWatch  = "toWatch"
	MediaStatusWatching = "watching"
	MediaStatusWatched  = "watched"
)

// ExternalIDs link a media to public databases. Sonarr uses TVDB, Radarr uses
// TMDB: keeping them lets the API send a media to those tools later.
type ExternalIDs struct {
	TMDB int    `bson:"tmdb,omitempty" json:"tmdb,omitempty"`
	TVDB int    `bson:"tvdb,omitempty" json:"tvdb,omitempty"`
	IMDB string `bson:"imdb,omitempty" json:"imdb,omitempty"`
}

// Media is a movie or a TV show on the shared watchlist.
type Media struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	Kind        string        `bson:"kind" json:"kind"`
	Title       string        `bson:"title" json:"title"`
	Year        int           `bson:"year,omitempty" json:"year,omitempty"`
	PosterURL   string        `bson:"posterUrl,omitempty" json:"posterUrl,omitempty"`
	Overview    string        `bson:"overview,omitempty" json:"overview,omitempty"`
	Note        string        `bson:"note" json:"note"`
	Status      string        `bson:"status" json:"status"`
	// InterestedUserIDs are the people who want to watch it.
	InterestedUserIDs []bson.ObjectID `bson:"interestedUserIds" json:"interestedUserIds"`
	ExternalIDs       ExternalIDs     `bson:"externalIds" json:"externalIds"`
	AddedBy           bson.ObjectID   `bson:"addedBy" json:"addedBy"`
	WatchedAt         *time.Time      `bson:"watchedAt,omitempty" json:"watchedAt,omitempty"`
	// MatchCheckedAt is when the automatic TMDB matching looked at this title
	// (matched or not), so it is not searched again and again.
	MatchCheckedAt *time.Time `bson:"matchCheckedAt,omitempty" json:"-"`
	// DownloadRequestedAt is when someone sent it to Radarr or Sonarr.
	DownloadRequestedAt *time.Time `bson:"downloadRequestedAt,omitempty" json:"downloadRequestedAt,omitempty"`
	// Source is "jellyfin" for a title the Jellyfin sync added, "" otherwise.
	Source string `bson:"source,omitempty" json:"source,omitempty"`
	// StatusSetBy is who set the status last: "user" or "jellyfin". A status
	// set by a user is kept until Jellyfin's played state changes. The apps
	// show a small "from Jellyfin" mark on titles Jellyfin moved to Watched.
	StatusSetBy string `bson:"statusSetBy,omitempty" json:"statusSetBy,omitempty"`
	// SeenByAllAt is when the history sync saw that every interested person
	// had watched it in Jellyfin (and moved it to Watched). It moves a title
	// once: a user who sets it back keeps their choice.
	SeenByAllAt *time.Time `bson:"seenByAllAt,omitempty" json:"-"`
	// Seen is who watched it in Jellyfin (history sync). Computed when the
	// watchlist is read, never stored.
	Seen []SeenBy `bson:"-" json:"seen,omitempty"`
	// JellyfinItemID is the Jellyfin item of the title, to open it in
	// Jellyfin. Computed when the watchlist is read, never stored.
	JellyfinItemID string `bson:"-" json:"jellyfinItemId,omitempty"`
	// Jellyfin is the matching Jellyfin item, when there is one.
	Jellyfin *MediaJellyfin `bson:"jellyfin,omitempty" json:"jellyfin,omitempty"`
	// Library is where the title is: in Jellyfin, downloading, wanted by
	// Radarr/Sonarr... Set by the library sync.
	Library *MediaLibrary `bson:"library,omitempty" json:"library,omitempty"`
	// TV is what TMDB says about a show (background refresh).
	TV *MediaTV `bson:"tv,omitempty" json:"-"`
	// NextEpisode and ShowStatus are computed from TV when the title is read:
	// a date in the past is never returned.
	NextEpisode *NextEpisode `bson:"-" json:"nextEpisode,omitempty"`
	ShowStatus  string       `bson:"-" json:"showStatus,omitempty"`
	CreatedAt   time.Time    `bson:"createdAt" json:"createdAt"`
	UpdatedAt   time.Time    `bson:"updatedAt" json:"updatedAt"`
}

// SeenBy is one person who watched a title in Jellyfin.
type SeenBy struct {
	UserID       bson.ObjectID `json:"userId"`
	PlayCount    int           `json:"playCount"`
	LastPlayedAt *time.Time    `json:"lastPlayedAt,omitempty"`
	// Played is false for a show with only some episodes watched.
	Played bool `json:"played"`
}

// Who changed a watchlist status last (Media.StatusSetBy).
const (
	StatusSetByUser     = "user"
	StatusSetByJellyfin = "jellyfin"
	// SourceJellyfin marks the titles the Jellyfin sync added.
	SourceJellyfin = "jellyfin"
	// SourceRadarr and SourceSonarr mark the titles the library sync added.
	SourceRadarr = "radarr"
	SourceSonarr = "sonarr"
)

// Who started a download (Download.Source), besides SourceRadarr/SourceSonarr.
const (
	SourceApp      = "app"
	SourceProwlarr = "prowlarr"
)

// Download states (Download.State).
const (
	DownloadDownloading = "downloading"
	DownloadImported    = "imported"
	DownloadFailed      = "failed"
	// DownloadUnknown: Prowlarr sent it, the result is not known.
	DownloadUnknown = "unknown"
)

// Download is the trace of one release sent to the download client. It never
// holds an indexer link, a download link or a server path.
type Download struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	// MediaID is nil when the download is not linked to a title.
	MediaID *bson.ObjectID `bson:"mediaId,omitempty" json:"mediaId,omitempty"`
	// MediaTitle and MediaPosterURL are computed when read, never stored.
	MediaTitle     string `bson:"-" json:"mediaTitle,omitempty"`
	MediaPosterURL string `bson:"-" json:"mediaPosterUrl,omitempty"`
	Kind           string `bson:"kind,omitempty" json:"kind,omitempty"`
	ReleaseTitle   string `bson:"releaseTitle" json:"releaseTitle"`
	// Season and Episode are for shows. No episode means a season pack.
	Season    *int     `bson:"season,omitempty" json:"season,omitempty"`
	Episode   *int     `bson:"episode,omitempty" json:"episode,omitempty"`
	Quality   string   `bson:"quality,omitempty" json:"quality,omitempty"`
	Languages []string `bson:"languages,omitempty" json:"languages,omitempty"`
	Size      int64    `bson:"size,omitempty" json:"size,omitempty"`
	Indexer   string   `bson:"indexer,omitempty" json:"indexer,omitempty"`
	Source    string   `bson:"source" json:"source"`
	// RequestedBy is set when it was sent from the app.
	RequestedBy *bson.ObjectID `bson:"requestedBy,omitempty" json:"requestedBy,omitempty"`
	GrabbedAt   time.Time      `bson:"grabbedAt" json:"grabbedAt"`
	FinishedAt  *time.Time     `bson:"finishedAt,omitempty" json:"finishedAt,omitempty"`
	State       string         `bson:"state" json:"state"`
	Message     string         `bson:"message,omitempty" json:"message,omitempty"`
	// Progress (0..1) and TimeLeft (seconds) come from the live queue.
	Progress *float64 `bson:"-" json:"progress,omitempty"`
	TimeLeft int64    `bson:"-" json:"timeLeft,omitempty"`

	// Tool is the tool that got the release: radarr, sonarr or prowlarr.
	Tool string `bson:"tool" json:"-"`
	// DownloadID is the download client's id, in lower case. It is empty
	// until the history of Radarr/Sonarr gives it.
	DownloadID string `bson:"downloadId,omitempty" json:"-"`
	// ProwlarrIDs are the Prowlarr history ids of this download.
	ProwlarrIDs []int `bson:"prowlarrIds,omitempty" json:"-"`
	// TitleKey is the normalized release title, to find the same download.
	TitleKey string `bson:"titleKey" json:"-"`
	// ArrID is the Radarr movie id or Sonarr series id, 0 when unknown.
	ArrID int `bson:"arrId,omitempty" json:"-"`
	// LinkedByHand: a user linked or unlinked it, the sync keeps the choice.
	LinkedByHand bool `bson:"linkedByHand,omitempty" json:"-"`
}

// Played states of a Jellyfin item (MediaJellyfin.State).
const (
	JellyfinStateNone     = ""
	JellyfinStateWatching = "watching"
	JellyfinStateWatched  = "watched"
)

// MediaJellyfin links a watchlist title to a Jellyfin item.
type MediaJellyfin struct {
	ItemID string `bson:"itemId" json:"-"`
	// Available is false once the item is no longer in Jellyfin.
	Available bool `bson:"available" json:"available"`
	// PlayedAt is the last time it was played in Jellyfin.
	PlayedAt *time.Time `bson:"playedAt,omitempty" json:"playedAt,omitempty"`
	// State is the played state seen at the last sync (JellyfinState*). A
	// change of state is what lets the sync move a status set by a user.
	State    string    `bson:"state" json:"-"`
	SyncedAt time.Time `bson:"syncedAt" json:"-"`
}

// Library states of a title (MediaLibrary.State), from the most useful to
// the least.
const (
	// LibraryInJellyfin: the title can be watched in Jellyfin.
	LibraryInJellyfin = "inJellyfin"
	// LibraryDownloading: Radarr/Sonarr is downloading it.
	LibraryDownloading = "downloading"
	// LibraryDownloadIssue: the download is stuck or failed.
	LibraryDownloadIssue = "downloadIssue"
	// LibraryDownloaded: the file is on disk, Jellyfin has not seen it yet.
	LibraryDownloaded = "downloaded"
	// LibraryWanted: monitored, no file yet (no release found so far).
	LibraryWanted = "wanted"
	// LibraryNotMonitored: in Radarr/Sonarr, but not monitored and no file.
	LibraryNotMonitored = "notMonitored"
	// LibraryNone: not in Jellyfin, not in Radarr/Sonarr.
	LibraryNone = "none"
)

// MediaLibrary is the library state of a title.
type MediaLibrary struct {
	State string `bson:"state" json:"state"`
	// Tool is "radarr" or "sonarr" when the title is in it, "" otherwise.
	Tool      string `bson:"tool,omitempty" json:"tool,omitempty"`
	Monitored bool   `bson:"monitored" json:"monitored"`
	// Episodes counts the episodes on disk (shows only).
	Episodes *LibraryEpisodes `bson:"episodes,omitempty" json:"episodes,omitempty"`
	// Download is the current download, when there is one.
	Download  *LibraryDownload `bson:"download,omitempty" json:"download,omitempty"`
	CheckedAt time.Time        `bson:"checkedAt" json:"checkedAt"`
	// ArrID is the title's id in Radarr/Sonarr (for the search command).
	ArrID int `bson:"arrId,omitempty" json:"-"`
	// ReadyNotifiedAt is when the "ready in Jellyfin" push was sent.
	ReadyNotifiedAt *time.Time `bson:"readyNotifiedAt,omitempty" json:"-"`
}

// LibraryEpisodes counts the episodes of a show.
type LibraryEpisodes struct {
	Downloaded int `bson:"downloaded" json:"downloaded"`
	Total      int `bson:"total" json:"total"`
}

// LibraryDownload is a download in progress (all episodes added up for a show).
type LibraryDownload struct {
	// Progress goes from 0 to 1.
	Progress float64 `bson:"progress" json:"progress"`
	// TimeLeft is in seconds, 0 when unknown.
	TimeLeft int64  `bson:"timeLeft,omitempty" json:"timeLeft,omitempty"`
	Size     int64  `bson:"size" json:"size"`
	Quality  string `bson:"quality,omitempty" json:"quality,omitempty"`
	Status   string `bson:"status,omitempty" json:"status,omitempty"`
	Message  string `bson:"message,omitempty" json:"message,omitempty"`
	// Items is how many downloads there are (episodes of a show).
	Items int `bson:"items" json:"items"`
}

// Viewing is what one person watched in Jellyfin: a movie or a show (all its
// episodes added up). One per person and Jellyfin item. Jellyfin keeps the
// play count and the last played date, not each viewing date.
type Viewing struct {
	ID             bson.ObjectID `bson:"_id" json:"-"`
	HouseholdID    bson.ObjectID `bson:"householdId" json:"-"`
	UserID         bson.ObjectID `bson:"userId" json:"userId"`
	Kind           string        `bson:"kind" json:"kind"`
	JellyfinItemID string        `bson:"jellyfinItemId" json:"jellyfinItemId"`
	// ExternalIDs are empty for home videos: they are never matched.
	ExternalIDs ExternalIDs `bson:"externalIds" json:"externalIds"`
	Title       string      `bson:"title" json:"title"`
	Year        int         `bson:"year,omitempty" json:"year,omitempty"`
	Genres      []string    `bson:"genres" json:"genres"`
	PosterURL   string      `bson:"posterUrl,omitempty" json:"posterUrl,omitempty"`
	// Played is true for a watched movie, or a show with every episode watched.
	Played    bool `bson:"played" json:"played"`
	PlayCount int  `bson:"playCount" json:"playCount"`
	// LastPlayedAt is the last time it was played (nil if Jellyfin does not know).
	LastPlayedAt *time.Time `bson:"lastPlayedAt,omitempty" json:"lastPlayedAt,omitempty"`
	// FirstPlayedAt and EpisodesSeen are for shows only.
	FirstPlayedAt *time.Time `bson:"firstPlayedAt,omitempty" json:"firstPlayedAt,omitempty"`
	EpisodesSeen  int        `bson:"episodesSeen,omitempty" json:"episodesSeen,omitempty"`
	// PosterCheckedAt is when TMDB was asked for the poster (found or not).
	PosterCheckedAt *time.Time `bson:"posterCheckedAt,omitempty" json:"-"`
	SyncedAt        time.Time  `bson:"syncedAt" json:"-"`
}

// LibraryItem is a movie or a show of the household's Jellyfin library. It
// gives the "On Jellyfin" badge and the "not seen yet" suggestions.
type LibraryItem struct {
	ID             bson.ObjectID `bson:"_id" json:"-"`
	HouseholdID    bson.ObjectID `bson:"householdId" json:"-"`
	Kind           string        `bson:"kind" json:"kind"`
	JellyfinItemID string        `bson:"jellyfinItemId" json:"jellyfinItemId"`
	ExternalIDs    ExternalIDs   `bson:"externalIds" json:"externalIds"`
	Title          string        `bson:"title" json:"title"`
	Year           int           `bson:"year,omitempty" json:"year,omitempty"`
	Genres         []string      `bson:"genres" json:"genres"`
	// AddedAt is when the sync first saw it.
	AddedAt  time.Time `bson:"addedAt" json:"addedAt"`
	SyncedAt time.Time `bson:"syncedAt" json:"-"`
}

// DismissedSuggestion is a suggestion someone hid with "Not interested".
type DismissedSuggestion struct {
	ID          bson.ObjectID `bson:"_id"`
	HouseholdID bson.ObjectID `bson:"householdId"`
	Kind        string        `bson:"kind"`
	TMDBID      int           `bson:"tmdbId"`
	DismissedBy bson.ObjectID `bson:"dismissedBy"`
	DismissedAt time.Time     `bson:"dismissedAt"`
}

// Event is a shared calendar entry.
type Event struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	Title       string        `bson:"title" json:"title"`
	StartsAt    time.Time     `bson:"startsAt" json:"startsAt"`
	EndsAt      *time.Time    `bson:"endsAt,omitempty" json:"endsAt,omitempty"`
	AllDay      bool          `bson:"allDay" json:"allDay"`
	Location    string        `bson:"location" json:"location"`
	Notes       string        `bson:"notes" json:"notes"`
	CreatedBy   bson.ObjectID `bson:"createdBy" json:"createdBy"`
	CreatedAt   time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt   time.Time     `bson:"updatedAt" json:"updatedAt"`
}

// Place categories.
const (
	PlaceCategoryRestaurant = "restaurant"
	PlaceCategoryBar        = "bar"
	PlaceCategoryCafe       = "cafe"
	PlaceCategoryActivity   = "activity"
	PlaceCategoryShop       = "shop"
	PlaceCategoryOther      = "other"
)

// PlaceCategories lists the allowed categories, for validation.
var PlaceCategories = []string{
	PlaceCategoryRestaurant, PlaceCategoryBar, PlaceCategoryCafe,
	PlaceCategoryActivity, PlaceCategoryShop, PlaceCategoryOther,
}

// Place statuses.
const (
	PlaceStatusToTry = "toTry"
	PlaceStatusTried = "tried"
)

// Place is a restaurant, bar or activity the household wants to try.
type Place struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	Name        string        `bson:"name" json:"name"`
	Category    string        `bson:"category" json:"category"`
	Address     string        `bson:"address" json:"address"`
	URL         string        `bson:"url" json:"url"`
	Note        string        `bson:"note" json:"note"`
	Status      string        `bson:"status" json:"status"`
	// Rating is 1 to 5 once tried, 0 when not rated.
	Rating            int             `bson:"rating" json:"rating"`
	InterestedUserIDs []bson.ObjectID `bson:"interestedUserIds" json:"interestedUserIds"`
	AddedBy           bson.ObjectID   `bson:"addedBy" json:"addedBy"`
	TriedAt           *time.Time      `bson:"triedAt,omitempty" json:"triedAt,omitempty"`
	CreatedAt         time.Time       `bson:"createdAt" json:"createdAt"`
	UpdatedAt         time.Time       `bson:"updatedAt" json:"updatedAt"`
}

// Payment types of a budget line (BudgetLine.Payment).
const (
	// PaymentCard is paid by card from the joint account.
	PaymentCard = "card"
	// PaymentTransfer is a direct debit or a wire transfer.
	PaymentTransfer = "transfer"
	// PaymentSavings is a bill paid every few months: the monthly part goes
	// to the savings account until then.
	PaymentSavings = "savings"
)

// Splits of a budget line between the members (BudgetLine.Split).
const (
	// SplitRatio splits by each member's percent.
	SplitRatio = "ratio"
	// SplitEqual splits in equal parts.
	SplitEqual = "equal"
)

// BudgetMonth is the household budget of one month. Amounts are in cents.
type BudgetMonth struct {
	ID          bson.ObjectID `bson:"_id" json:"-"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	// Month is "YYYY-MM".
	Month     string         `bson:"month" json:"month"`
	Members   []BudgetMember `bson:"members" json:"members"`
	Lines     []BudgetLine   `bson:"lines" json:"lines"`
	Note      string         `bson:"note" json:"note"`
	CreatedAt time.Time      `bson:"createdAt" json:"createdAt"`
	UpdatedAt time.Time      `bson:"updatedAt" json:"updatedAt"`
	UpdatedBy bson.ObjectID  `bson:"updatedBy" json:"updatedBy"`
}

// BudgetMember is one person who shares the budget.
type BudgetMember struct {
	UserID bson.ObjectID `bson:"userId" json:"userId"`
	// Percent is the member's part of the "ratio" lines (all members add up to 100).
	Percent int   `bson:"percent" json:"percent"`
	Salary  int64 `bson:"salary" json:"salary"`
	// Extra is added to the member's transfer this month.
	Extra int64 `bson:"extra" json:"extra"`
}

// BudgetLine is the budget of one type of shared expense.
type BudgetLine struct {
	ID   string `bson:"id" json:"id"`
	Name string `bson:"name" json:"name"`
	// Amount is one payment; it is paid every Every months.
	Amount  int64  `bson:"amount" json:"amount"`
	Every   int    `bson:"every" json:"every"`
	Split   string `bson:"split" json:"split"`
	Payment string `bson:"payment" json:"payment"`
}

// BudgetExpense is one real spending of a budget month (issue #20). Amounts
// are in cents. Entries are separate documents, not part of the month, so two
// people adding spending at the same time never conflict.
type BudgetExpense struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	// Month is "YYYY-MM": the month the entry belongs to.
	Month string `bson:"month" json:"month"`
	// LineID is a line of the month, or "" for "Other".
	LineID string `bson:"lineId" json:"lineId"`
	Amount int64  `bson:"amount" json:"amount"`
	// Date is "YYYY-MM-DD", a day of Month (a plain string: no time zone).
	Date      string        `bson:"date" json:"date"`
	Label     string        `bson:"label" json:"label"`
	CreatedBy bson.ObjectID `bson:"createdBy" json:"createdBy"`
	CreatedAt time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt time.Time     `bson:"updatedAt" json:"updatedAt"`
}

// Gift statuses, in order.
const (
	GiftStatusIdea   = "idea"
	GiftStatusBought = "bought"
	GiftStatusGiven  = "given"
)

// GiftStatuses lists the allowed statuses, for validation.
var GiftStatuses = []string{GiftStatusIdea, GiftStatusBought, GiftStatusGiven}

// Gift is a gift idea for a member of the household (ForUserID) or for
// someone outside it (ForName). A gift is never sent to the person it is for:
// every store query hides it from them (see visibleGifts).
type Gift struct {
	ID          bson.ObjectID  `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID  `bson:"householdId" json:"-"`
	ForUserID   *bson.ObjectID `bson:"forUserId,omitempty" json:"forUserId,omitempty"`
	ForName     string         `bson:"forName,omitempty" json:"forName,omitempty"`
	Title       string         `bson:"title" json:"title"`
	Note        string         `bson:"note" json:"note"`
	URL         string         `bson:"url" json:"url"`
	// PriceCents is the price in cents of Currency; nil when not set.
	PriceCents *int64         `bson:"priceCents,omitempty" json:"priceCents,omitempty"`
	Currency   string         `bson:"currency" json:"currency"`
	Occasion   string         `bson:"occasion" json:"occasion"`
	Status     string         `bson:"status" json:"status"`
	CreatedBy  bson.ObjectID  `bson:"createdBy" json:"createdBy"`
	BoughtBy   *bson.ObjectID `bson:"boughtBy,omitempty" json:"boughtBy,omitempty"`
	BoughtAt   *time.Time     `bson:"boughtAt,omitempty" json:"boughtAt,omitempty"`
	CreatedAt  time.Time      `bson:"createdAt" json:"createdAt"`
	UpdatedAt  time.Time      `bson:"updatedAt" json:"updatedAt"`
}

// Recipe is a dish of the household recipe book.
type Recipe struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	Name        string        `bson:"name" json:"name"`
	// Ingredients are free text lines, such as "2 onions".
	Ingredients []string      `bson:"ingredients" json:"ingredients"`
	URL         string        `bson:"url" json:"url"`
	Note        string        `bson:"note" json:"note"`
	CreatedBy   bson.ObjectID `bson:"createdBy" json:"createdBy"`
	CreatedAt   time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt   time.Time     `bson:"updatedAt" json:"updatedAt"`
}

// Meal slots of a day.
const (
	MealSlotLunch  = "lunch"
	MealSlotDinner = "dinner"
)

// Meal is what is planned for one slot of one day. There is at most one meal
// per household, date and slot.
type Meal struct {
	ID          bson.ObjectID `bson:"_id" json:"-"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	// Date is a calendar day, "YYYY-MM-DD", with no time zone.
	Date     string         `bson:"date" json:"date"`
	Slot     string         `bson:"slot" json:"slot"`
	RecipeID *bson.ObjectID `bson:"recipeId,omitempty" json:"recipeId,omitempty"`
	// Title is the free text meal, or the recipe name when RecipeID is set
	// (kept when the recipe is deleted).
	Title     string         `bson:"title" json:"title"`
	Note      string         `bson:"note" json:"note"`
	CookID    *bson.ObjectID `bson:"cookId,omitempty" json:"cookId,omitempty"`
	UpdatedBy bson.ObjectID  `bson:"updatedBy" json:"updatedBy"`
	UpdatedAt time.Time      `bson:"updatedAt" json:"updatedAt"`
	// RecipeName is filled when reading, never stored.
	RecipeName string `bson:"-" json:"recipeName,omitempty"`
}

// Units of a chore frequency.
const (
	ChoreUnitDay   = "day"
	ChoreUnitWeek  = "week"
	ChoreUnitMonth = "month"
)

// ChoreEvery is how often a chore comes back.
type ChoreEvery struct {
	Unit  string `bson:"unit" json:"unit"`
	Count int    `bson:"count" json:"count"`
	// Weekday (1 = Monday ... 7 = Sunday) is set for weeks only.
	Weekday int `bson:"weekday,omitempty" json:"weekday,omitempty"`
	// MonthDay (1-31) is set for months only. A shorter month uses its last
	// day; the wanted day stays here.
	MonthDay int `bson:"monthDay,omitempty" json:"monthDay,omitempty"`
}

// Chore is a recurring household chore whose turn rotates between members.
type Chore struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	Name        string        `bson:"name" json:"name"`
	Emoji       string        `bson:"emoji" json:"emoji"`
	Every       ChoreEvery    `bson:"every" json:"every"`
	// Rotation is the order of the turns. It is empty only when every member
	// of it left the household.
	Rotation []bson.ObjectID `bson:"rotation" json:"rotation"`
	// AssigneeID is whose turn it is (nil when the rotation is empty).
	AssigneeID *bson.ObjectID `bson:"assigneeId" json:"assigneeId"`
	// DueDate is a calendar day, "YYYY-MM-DD", in the household time zone.
	DueDate    string         `bson:"dueDate" json:"dueDate"`
	LastDoneAt *time.Time     `bson:"lastDoneAt,omitempty" json:"lastDoneAt,omitempty"`
	LastDoneBy *bson.ObjectID `bson:"lastDoneBy,omitempty" json:"lastDoneBy,omitempty"`
	// Version grows at every change. Writes are made only if it did not move,
	// and clients send it back with "done" and "skip".
	Version   int64         `bson:"version" json:"version"`
	CreatedBy bson.ObjectID `bson:"createdBy" json:"createdBy"`
	CreatedAt time.Time     `bson:"createdAt" json:"createdAt"`
	UpdatedAt time.Time     `bson:"updatedAt" json:"updatedAt"`
}

// PassTurn gives the turn to the member after the current one.
func (c *Chore) PassTurn() {
	if len(c.Rotation) == 0 {
		c.AssigneeID = nil
		return
	}
	next := 0
	if c.AssigneeID != nil {
		next = (slices.Index(c.Rotation, *c.AssigneeID) + 1) % len(c.Rotation)
	}
	id := c.Rotation[next]
	c.AssigneeID = &id
}

// SetRotation replaces the rotation and keeps a valid turn: the same person
// when still there, else the first person after them (in the old order) who
// stays, else the first of the new order.
func (c *Chore) SetRotation(rotation []bson.ObjectID) {
	old, current := c.Rotation, c.AssigneeID
	c.Rotation = rotation
	if len(rotation) == 0 {
		c.AssigneeID = nil
		return
	}
	next := rotation[0]
	if current != nil {
		if slices.Contains(rotation, *current) {
			return
		}
		position := slices.Index(old, *current)
		for step := 1; position >= 0 && step < len(old); step++ {
			if candidate := old[(position+step)%len(old)]; slices.Contains(rotation, candidate) {
				next = candidate
				break
			}
		}
	}
	c.AssigneeID = &next
}

// Trip statuses (Trip.Status).
const (
	TripStatusIdea    = "idea"
	TripStatusPlanned = "planned"
	TripStatusDone    = "done"
)

// Kinds of a trip option (TripOption.Kind).
const (
	TripOptionStay      = "stay"
	TripOptionTransport = "transport"
)

// States of a trip option (TripOption.Status). At most one option of a slot
// (a stay of one stop, or the transports of one from+to pair) is chosen or booked.
const (
	TripOptionOpen   = "option"
	TripOptionChosen = "chosen"
	TripOptionBooked = "booked"
)

var (
	TripStatuses       = []string{TripStatusIdea, TripStatusPlanned, TripStatusDone}
	TripOptionStatuses = []string{TripOptionOpen, TripOptionChosen, TripOptionBooked}
	TripModes          = []string{"plane", "train", "bus", "car", "boat", "other"}
	TripSightKinds     = []string{"sight", "museum", "nature", "food", "activity", "shop", "other"}
	TripTaskSections   = []string{"papers", "home", "luggage"}
	TripExpenseKinds   = []string{"stay", "transport", "food", "activity", "shopping", "other"}
)

// TripLink is a web page kept with a trip.
type TripLink struct {
	Label string `bson:"label" json:"label"`
	URL   string `bson:"url" json:"url"`
}

// Trip is a journey, from a vague idea to a done trip. Calendar days are
// "YYYY-MM-DD" strings, money is in cents, "" or nil means not set.
type Trip struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	Name        string        `bson:"name" json:"name"`
	Emoji       string        `bson:"emoji" json:"emoji"`
	Status      string        `bson:"status" json:"status"`
	// Duration is free text ("10 days"), for ideas.
	Duration    string     `bson:"duration" json:"duration"`
	BudgetCents *int64     `bson:"budgetCents" json:"budgetCents"`
	Travellers  int        `bson:"travellers" json:"travellers"`
	Months      []int      `bson:"months" json:"months"`
	Note        string     `bson:"note" json:"note"`
	Links       []TripLink `bson:"links" json:"links"`
	ImageURL    string     `bson:"imageUrl" json:"imageUrl"`
	HomeCity    string     `bson:"homeCity" json:"homeCity"`
	// CountryCode is an ISO 3166-1 alpha-2 code, "" when not set.
	CountryCode string `bson:"countryCode" json:"countryCode"`
	StartDate   string `bson:"startDate" json:"startDate"`
	// EndDate and Nights are computed from the stops on every read.
	EndDate          string `bson:"-" json:"endDate"`
	Nights           int    `bson:"-" json:"nights"`
	MealsPerDayCents *int64 `bson:"mealsPerDayCents" json:"mealsPerDayCents"`
	// Currency is the currency used there; ExchangeRate is the EUR value of
	// one unit of it.
	Currency          string          `bson:"currency" json:"currency"`
	ExchangeRate      float64         `bson:"exchangeRate" json:"exchangeRate"`
	InterestedUserIDs []bson.ObjectID `bson:"interestedUserIds" json:"interestedUserIds"`
	CreatedBy         bson.ObjectID   `bson:"createdBy" json:"createdBy"`
	CreatedAt         time.Time       `bson:"createdAt" json:"createdAt"`
	UpdatedAt         time.Time       `bson:"updatedAt" json:"updatedAt"`
}

// TripPart is what every document below a trip has.
type TripPart struct {
	ID          bson.ObjectID `bson:"_id" json:"id"`
	HouseholdID bson.ObjectID `bson:"householdId" json:"-"`
	TripID      bson.ObjectID `bson:"tripId" json:"-"`
	CreatedAt   time.Time     `bson:"createdAt" json:"-"`
}

// Part gives the store access to the common fields.
func (p *TripPart) Part() *TripPart { return p }

// TripStop is a place of the trip, in travel order.
type TripStop struct {
	TripPart `bson:",inline"`
	Name     string   `bson:"name" json:"name"`
	Nights   int      `bson:"nights" json:"nights"`
	Position int      `bson:"position" json:"position"`
	Note     string   `bson:"note" json:"note"`
	Lat      *float64 `bson:"lat" json:"lat"`
	Lon      *float64 `bson:"lon" json:"lon"`
	// CountryCode is an ISO 3166-1 alpha-2 code, "" when not set.
	CountryCode string `bson:"countryCode" json:"countryCode"`
	// ArriveDate and LeaveDate are computed from the trip start date.
	ArriveDate string `bson:"-" json:"arriveDate"`
	LeaveDate  string `bson:"-" json:"leaveDate"`
}

// TripOption is a way to sleep at a stop, or to travel between two stops.
// StopID, FromStopID and ToStopID are hex ids; "" as From/To means home.
type TripOption struct {
	TripPart          `bson:",inline"`
	Kind              string          `bson:"kind" json:"kind"`
	StopID            string          `bson:"stopId" json:"stopId"`
	FromStopID        string          `bson:"fromStopId" json:"fromStopId"`
	ToStopID          string          `bson:"toStopId" json:"toStopId"`
	Name              string          `bson:"name" json:"name"`
	Mode              string          `bson:"mode" json:"mode"`
	Status            string          `bson:"status" json:"status"`
	PriceCents        *int64          `bson:"priceCents" json:"priceCents"`
	DurationMinutes   *int            `bson:"durationMinutes" json:"durationMinutes"`
	DepartTime        string          `bson:"departTime" json:"departTime"`
	ArriveTime        string          `bson:"arriveTime" json:"arriveTime"`
	Area              string          `bson:"area" json:"area"`
	Breakfast         string          `bson:"breakfast" json:"breakfast"`
	Address           string          `bson:"address" json:"address"`
	Phone             string          `bson:"phone" json:"phone"`
	URL               string          `bson:"url" json:"url"`
	ImageURL          string          `bson:"imageUrl" json:"imageUrl"`
	Note              string          `bson:"note" json:"note"`
	CancelBy          string          `bson:"cancelBy" json:"cancelBy"`
	Reference         string          `bson:"reference" json:"reference"`
	Lat               *float64        `bson:"lat" json:"lat"`
	Lon               *float64        `bson:"lon" json:"lon"`
	InterestedUserIDs []bson.ObjectID `bson:"interestedUserIds" json:"interestedUserIds"`
	CreatedBy         bson.ObjectID   `bson:"createdBy" json:"createdBy"`
}

// TripSight is a thing to see or do. Date "" means not placed on a day.
type TripSight struct {
	TripPart          `bson:",inline"`
	StopID            string          `bson:"stopId" json:"stopId"`
	Name              string          `bson:"name" json:"name"`
	Category          string          `bson:"category" json:"category"`
	DurationMinutes   *int            `bson:"durationMinutes" json:"durationMinutes"`
	PriceCents        *int64          `bson:"priceCents" json:"priceCents"`
	URL               string          `bson:"url" json:"url"`
	ImageURL          string          `bson:"imageUrl" json:"imageUrl"`
	Address           string          `bson:"address" json:"address"`
	Note              string          `bson:"note" json:"note"`
	NeedsBooking      bool            `bson:"needsBooking" json:"needsBooking"`
	Booked            bool            `bson:"booked" json:"booked"`
	Reference         string          `bson:"reference" json:"reference"`
	Lat               *float64        `bson:"lat" json:"lat"`
	Lon               *float64        `bson:"lon" json:"lon"`
	Date              string          `bson:"date" json:"date"`
	Time              string          `bson:"time" json:"time"`
	Done              bool            `bson:"done" json:"done"`
	InterestedUserIDs []bson.ObjectID `bson:"interestedUserIds" json:"interestedUserIds"`
	CreatedBy         bson.ObjectID   `bson:"createdBy" json:"createdBy"`
}

// TripTask is a line of the preparation checklist.
type TripTask struct {
	TripPart `bson:",inline"`
	Section  string `bson:"section" json:"section"`
	Text     string `bson:"text" json:"text"`
	// AssigneeID is a member id, or "".
	AssigneeID string `bson:"assigneeId" json:"assigneeId"`
	Checked    bool   `bson:"checked" json:"checked"`
	Position   int    `bson:"position" json:"position"`
}

// TripExpense is money spent on the trip.
type TripExpense struct {
	TripPart    `bson:",inline"`
	Label       string `bson:"label" json:"label"`
	Category    string `bson:"category" json:"category"`
	AmountCents int64  `bson:"amountCents" json:"amountCents"`
	Currency    string `bson:"currency" json:"currency"`
	// Rate is the EUR value of one unit of Currency when the entry was saved.
	Rate float64 `bson:"rate" json:"rate"`
	// AmountEurCents is computed on every read.
	AmountEurCents int64         `bson:"-" json:"amountEurCents"`
	Date           string        `bson:"date" json:"date"`
	PaidBy         bson.ObjectID `bson:"paidBy" json:"paidBy"`
	CreatedBy      bson.ObjectID `bson:"createdBy" json:"createdBy"`
}

// TripFile is a PDF of a trip (ticket, voucher...). Its bytes are in the same
// document ("data") but are only loaded to download it.
type TripFile struct {
	TripPart `bson:",inline"`
	Name     string `bson:"name" json:"name"`
	Size     int64  `bson:"size" json:"size"`
	// OptionID or SightID is what the file is for; both "" = the whole trip.
	OptionID  string        `bson:"optionId" json:"optionId"`
	SightID   string        `bson:"sightId" json:"sightId"`
	CreatedBy bson.ObjectID `bson:"createdBy" json:"createdBy"`
}

// MarshalJSON adds the creation date, which the other trip parts do not show.
func (f TripFile) MarshalJSON() ([]byte, error) {
	type plain TripFile
	return json.Marshal(struct {
		plain
		CreatedAt time.Time `json:"createdAt"`
	}{plain(f), f.CreatedAt})
}
