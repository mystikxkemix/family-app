# Architecture

## Layout

```
api/                      Go API (module "familyapp"), Docker image ghcr.io/mystikxkemix/family-api
  cmd/family-api/main.go  start: env config, settings file, MongoDB, server
  internal/config         env (plain settings) + settings.json (secrets), atomic save
  internal/store          MongoDB: models.go (all types), accounts.go, content.go
  internal/auth           Argon2id passwords, random tokens/codes, rate limiter
  internal/push           APNs client (ES256 JWT, stdlib) + Notifier (async, batching)
  internal/arr            Radarr / Sonarr / Prowlarr clients
  internal/tmdb           TMDB client: search, details, safe automatic matching
  internal/api            HTTP: server.go (routes, middlewares), one file per area
  internal/webui          embeds the website build (dist/, only .gitkeep in git)
  web/                    website: React 19 + TypeScript + Vite, builds into internal/webui/dist
ios/                      SwiftUI app, XcodeGen (project.yml), iOS 18+, Swift 6
.github/workflows/ci.yml  API tests, website build, iOS simulator build, image publish
```

## Data model (internal/store/models.go)

Everything shared belongs to a **household** and every query filters on
`householdId` (`scoped()` helper). Collections: `households`, `users`,
`sessions`, `invites`, `devices`, `lists`, `list_items`, `media`, `places`,
`events`, `login_failures`, `budget_months`, `budget_expenses`, `gifts`, `recipes`,
`meals`, `chores`, `projects`, `tasks`, `viewings`, `library`, `dismissed_suggestions`,
`downloads`, `download_syncs`, `trips`, `trip_stops`, `trip_options`,
`trip_sights`, `trip_tasks`, `trip_expenses`, `trip_files`. IDs are Mongo ObjectIDs (hex strings in JSON). Indexes are created at
start in `store.ensureIndexes`; TTL indexes expire sessions and invites.

User flags: `mustChangePassword` (blocks everything except profile, password,
logout, push devices), `isAdmin` (admin section of the website) and
`canSeeBudget` (set by an admin; only those users see the budget).

## HTTP API (internal/api)

- Routes: `server.go` `Handler()`. Base path `/api/v1`. Errors are
  `{"error": "...", "code": "..."}` (`apiError` in httputil.go); clients test
  the `code`.
- Wrappers: `s.handle` (public), `s.authed` (logged in),
  `s.authedDuringPasswordChange`, `s.adminOnly`.
- Request bodies: pointer fields = PATCH semantics; `fields()` methods validate
  and return the `$set` document. `decodeJSON` refuses unknown fields.
- Auth: iPhone = `Authorization: Bearer <token>`. Website = HttpOnly cookie
  `family_session` **plus** header `X-Requested-With: family-web` (CSRF guard).
  Only exception: the ticket download (`downloadPattern`) takes the cookie alone,
  because it is opened by a plain link (`allowedWithoutHeader`, account.go).
  Only SHA-256 hashes of tokens are stored.
- Login protection (`loginguard.go`, issue #15): counters in `login_failures`
  (`_id` = `account:<username>` or `ip:<address>`, TTL on `expiresAt`).
  `loginGuard.check` runs before the Argon2 check; `failed` counts and locks;
  `succeeded` clears the account. A locked answer is 429 `rate_limited` with
  `retryAfter` (seconds) in the body and a `Retry-After` header. Private IPs
  get no key (never banned). `Server.now` is the lock clock (tests move it).
  Tests that need a public IP set `ClientIPHeader` and send it per client.
- First account: `ADMIN_USERNAME` / `ADMIN_PASSWORD` when the DB is empty;
  admin, must change password. Next accounts: invite codes only.
- Settings (`settings.json`): APNs keys + *arr URLs/keys. Loaded at start,
  editable live from the admin page (`adminPutSettings` → `applySettingsLocked`
  swaps the arr clients and the APNs sender).
- Push texts: the API sends `loc-key` + `loc-args`; the iPhone translates them
  from `Localizable.xcstrings` (keys `push.*`). A new push needs its key in the
  iOS catalog in EN and FR.
- Push recipients: `Notify` / `NotifyBatched` go to the household minus the
  actor. `NotifyUsers` / `NotifyUsersBatched` go to a list of users only
  (`DevicesForUsers`; an empty list sends nothing, it never falls back to the
  household). Tap route (iOS): the payload `Data` (`kind`, `projectId`,
  `taskId`) becomes a `PushRoute` in `PushRouter.shared.pending`; `MainTabView`
  selects Lists, `ListsView` the Projects page, `ProjectsView` the project,
  `ProjectDetailView` the task sheet. Only task pushes use it so far (#35 does
  the other pushes).
- Website: `website.go` serves `internal/webui` files, SPA fallback to
  index.html, its own CSP (`websiteCSP`); `/api/*` keeps the strict API CSP.

## Lists: manual order and move (issue #40)

- `lists.position` and `list_items.position` (int64, 1 = first). New lists
  go after the last one of the household, new items (single and bulk) after
  the last of their list. Reads sort by `position`, `createdAt`, `_id`
  (`store.manualOrder`).
- No migration: old documents have no `position` (read as 0 and sorted first
  by `createdAt`, so their order does not change). The first reorder writes
  clean positions 1..n for the whole set (`store.reorder`).
- `PUT /lists/order` and `PUT /lists/{id}/items/order`, body `{"ids": [...]}`.
  The ids named take the places they held, in the order given; the others
  do not move (so a client may send only the open items, and a list added
  meanwhile is not lost). 400 on a repeated, invalid or unknown id (unknown
  includes another household or another list). The answer is the full list
  of lists / items. They do not touch `updatedAt`. No push.
- `POST /lists/{id}/items/{itemId}/move`, body `{"listId": "<target>"}`: the
  item goes to the end of the target list and keeps text, note and checked
  state. 400 for the same list or a missing `listId`, 404 for an unknown
  target (also another household's). Both lists get a new `updatedAt`. No push.
- Clients reorder only the open items; the done section keeps its order
  (most recently checked first). iOS: `EditButton` + `.onMove`, `.contextMenu`
  "Move to…". Web: `lib/reorder.ts` (HTML5 drag and drop with a handle, hidden
  on phones; arrow keys on the handle; `useLongPress` opens "Move to…" on touch).
- There is no OpenAPI spec in this repo: the routes above are the contract.

## Movie details (TMDB)

- `internal/tmdb`: v3 API; the key can be an API key (`api_key` param) or a
  v4 read access token (Bearer). Language: `fr-FR` or `en-US` from `lang` /
  `Accept-Language`. TMDB also gives the IMDb and TVDB ids: no TVDB or IMDb API.
- `GET /watchlist/{id}/details` reads the `media_details` cache (one entry per
  kind + TMDB id + language, TTL 30 days) before TMDB. `404 not_matched` when
  the title has no TMDB id.
- `GET /search/media` with TMDB (`fillSearchDetails`) adds optional fields to
  tell similar titles apart (`originalTitle`, `runtimeMinutes`, `seasons`,
  `genres`, `directors`, `cast`, `rating`, `trailerUrl`). Details come from the
  same cache, 8 in parallel, 3 s in total; a title that fails or is late keeps
  its basic fields. An overview missing in French is taken from one English
  search. Without a TMDB key, the Radarr/Sonarr search fills what its lookup
  gives (`arr.addFacts`): never `directors` or `cast`; `originalTitle` and
  `trailerUrl` for movies only; `seasons` without the specials. Movie rating:
  TMDB, else IMDb. These fields are decoded tolerantly (`optional`), because
  `Add` reads the same lookup.
- Automatic matching (`details.go`, `startMatcher`): a background goroutine
  runs at start, after a title is added without a TMDB id, and after a new
  TMDB key is saved. It keeps a match only if the normalized title (French,
  English or original) is equal and the year is within ±1, and sets
  `matchCheckedAt` either way so a title is tried once. `POST /watchlist/{id}/match`
  is the manual fix ("Change match").
- Local checks without a real key: `TMDB_BASE_URL` (dev only) points the API
  to a fake TMDB server.

## Jellyfin sync

- `internal/jellyfin`: client (`Authorization: MediaBrowser Token="<key>"`). It only
  reads, except `identify.go` (see "Wrong titles in Jellyfin") and the news of
  deleted files in `removal.go` (see "Removing a title and its files").
  `Library(userID)` reads `/Items` (Movie, Series; pages of 500) and the played
  episodes: a show has no `LastPlayedDate`, its date is the one of its last
  played episode. Items without a TMDB and a TVDB id are skipped (YouTube
  downloads). A partly played show has `PlayedPercentage > 0`.
- One Jellyfin account per household: `households.jellyfinUserId`, set with
  `PUT /admin/jellyfin/household` (the admin's own household).
- `internal/api/jellyfin.go`: the Jellyfin part of the library sync (below).
  `POST /admin/jellyfin/sync` still runs the Jellyfin part alone (`409
  sync_running` if one runs); its last result is kept in memory (`GET /admin/jellyfin`).
- Match: TMDB id, then TVDB id, then normalized title + year ±1 (never when
  both have a different TMDB id). Matched titles get `media.jellyfin`
  (`itemId`, `available`, `playedAt`, `state`) and the missing TMDB/TVDB ids.
- Status: only forward (`statusRank`). `media.statusSetBy` = `user` (app,
  website) or `jellyfin`. A user's status is kept while `jellyfin.state` stays
  the same; a new played state moves it again.
- Import: fully played items not in the watchlist are added as Watched with
  `source: "jellyfin"`, no interested people, empty `addedBy`. Their poster
  comes from TMDB after the sync (`fillImportedPosters`, sets `matchCheckedAt`).
  Items with the same TMDB/TVDB id make one title only.
  Deleting a title linked to Jellyfin adds its item to
  `households.jellyfinIgnoredItems`: it is never imported again.
- Tests turn the loop off (`libraryAutoSync = false`) and call the sync
  routes; the UI tests use a fake Jellyfin in nginx (`ios/Scripts/fake-jellyfin.conf`).
- Match code is shared with the library sync: `titleIndex[T]` (generic) in
  `jellyfin.go`, built by `newJellyfinIndex` and `newArrIndex`.
- A Go binary built on this Mac may get "no route to host" to LAN addresses
  (macOS Local Network privacy), while curl works: check the real Jellyfin
  with curl, not with `go run`.

## Wrong titles in Jellyfin (internal/api/links.go)

Radarr (movies) and Sonarr (shows) are the reference: Jellyfin must say the
same. A fix only changes the identification of a Jellyfin item. Never a video
file, never Radarr/Sonarr, never a Jellyfin delete.

- Routes: `GET /watchlist/{id}/link`, `GET /links/problems`,
  `POST /links/{jellyfinItemId}/fix` (202 steps, same `jobs` helper as the
  release search). Only households linked to Jellyfin.
- Matching item to Radarr/Sonarr uses **names, never ids** (the ids are what is
  wrong, and the tools mount the disk at different paths): video file name of a
  movie, else folder name; series folder name. A name counts only when one item
  and one title have it. Paths never leave `internal/jellyfin` and `internal/arr`.
- `different` = the first id both sides have disagrees (movie: TMDB, IMDb; show:
  TVDB, TMDB, IMDb); without a common id, title + year. `unrecognized` = the
  item has no id. `GET /links/problems` leaves out an unrecognized item
  without a reference (YouTube and home videos).
- Fix: every refusal comes before the first change. It also renames the linked
  watchlist title (status and dates kept). Another title with the target ids:
  the wrong one is merged into it when nobody touched it (`madeByImport`:
  from the Jellyfin import, no note, no status by a user, nobody interested,
  not sent to Radarr/Sonarr). Played state and downloads (the only records
  with a media id) move, and the delete comes last, without ignoring anything.
  Else 409 `already_listed` (the user removes one). A chosen title that is not the
  reference adds the reference to `arrIgnoredItems`, else the next sync brings
  it back. `jellyfinMu` keeps fixes and imports apart.
- Jellyfin 12.4 behaviour (checked on a real server):
  - `POST /Items/RemoteSearch/Movie|Series` with `{ItemId, SearchInfo:{Name,
    Year, ProviderIds}}`. It also answers near matches by name, even for an id
    that does not exist: always check the ids.
  - `POST /Items/RemoteSearch/Apply/{id}?replaceAllImages=true` with one result
    as received answers 204 when the item is updated (1 to 3 s for a movie, 11 s
    for a series). An API key is enough; a non-admin user gets 403.
  - Watched state and favorite are kept, also after a scan and a restart. Video
    files are not changed.
  - An NFO file with another title loses against Apply (with the "Nfo" saver on,
    Jellyfin rewrites it). An NFO with `<lockdata>true</lockdata>` wins: the
    search returns `[]`. A `[tmdbid-N]` folder name loses against Apply.

## Jellyfin history and suggestions (issue #6)

- Each person can be linked to their own Jellyfin account:
  `users.jellyfinUserId`, set with `GET/PUT /admin/jellyfin/members` (body
  `{"members": {"<userId>": "<jellyfinUserId or empty>"}}`). Changing or
  removing a link deletes that person's viewings and resets
  `users.jellyfinHistoryAt`. The household account (#17) is kept as it is.
- `internal/api/history.go` runs inside the Jellyfin sync, after the
  household part: `jellyfin.Client.History` reads each member's played items.
  First read = all played items; next reads use `MinDateLastSavedForUser`
  (`jellyfinHistoryAt` minus 2 minutes). Played state comes from `UserData`
  (`Played`, `PlayCount`, `LastPlayedDate`). No Playback Reporting plugin.
- `viewings`: one document per household + user + Jellyfin item (show = one
  document with `episodesSeen`, first and last episode dates). `library`: all
  movies and shows of the Jellyfin library (read with the household account,
  else the first linked member), replaced at each sync.
- Watchlist items get `seen` (who, play count, last date) and
  `jellyfinItemId`, computed at read time by `decorateMedia` (match by
  TMDB/TVDB/IMDb id, never by title). Auto Watched: when every interested
  person has played a title, it moves to Watched once (`statusSetBy:
  jellyfin`, `seenByAllAt` stops it from firing again).
- `GET /history?member=<id>|together&kind=&from=&to=&tz=`: entries grouped by
  Jellyfin item with their viewers. "Together" = at least two people played it
  the same day in `tz` (IANA, default UTC; `time/tzdata` is embedded).
- `GET /suggestions` (max 10): TMDB recommendations of the 5 last watched
  titles (rating >= 6.5, >= 50 votes, cached 12 h in memory) mixed with
  library titles nobody played, ranked by the household's top 3 genres. Seen,
  watchlist and dismissed titles are left out.
  `POST /suggestions/{kind}/{tmdbId}/dismiss` stores the "Not interested" in
  `dismissed_suggestions` for the whole household.
- Optional `jellyfin.publicUrl` setting: the address phones and browsers use
  for "Open in Jellyfin" (`me.integrations.jellyfinUrl`).

## Library sync (Radarr, Sonarr, Jellyfin)

- `internal/api/library.go`, issue #17. One loop (`startLibrarySync`):
  - full sync at start, every 15 min (`librarySyncInterval`) and on
    `triggerLibrary()` (settings saved, household linked, title added from the app,
    download finished): Radarr `GET /api/v3/movie` + Sonarr `GET /api/v3/series`
    and both `GET /api/v3/queue`, then import, then the Jellyfin sync, then the
    state of every movie and show (`updateLibraryStates`);
  - every 5 min (`libraryQueueInterval`) while a queue is not empty: only the
    queues. A title that leaves a queue triggers a full sync.
- Radarr/Sonarr data is cached in memory (`libraryCache`, per tool). A tool that
  fails keeps its last data; a tool that never answered leaves the stored states
  alone. Changing the Radarr/Sonarr settings resets the cache.
- `media.library`: `state` (`inJellyfin` > `downloading` / `downloadIssue` >
  `downloaded` > `wanted` / `notMonitored` > `none`), `tool`, `monitored`,
  `episodes` (shows), `download` (all queue items of the title added up),
  `checkedAt`, hidden `arrId` and `readyNotifiedAt`. `downloadIssue` = tracked
  status warning/error or status failed/warning. A show is `downloaded` only when
  every monitored aired episode has a file.
- Import: Radarr/Sonarr titles not in the watchlist go to the households linked
  to Jellyfin, as To watch, `source: "radarr"`/`"sonarr"`. Deleting any title
  with a TMDB (movie) / TVDB (show) id adds `movie:tmdb:<id>` / `show:tvdb:<id>`
  to `households.arrIgnoredItems`. Posters come from Radarr/Sonarr, else TMDB.
- Push `push.library.ready.*` once per title, when it becomes `inJellyfin` after
  being in another state, only if it was added to Radarr/Sonarr from
  the app (`downloadRequestedAt`).
- Routes: `POST /watchlist/{id}/library/refresh` (live read of that tool, 1 per
  5 s per user, then the stored title), `POST /watchlist/{id}/search` (Radarr
  `MoviesSearch` / Sonarr `SeriesSearch`, 202; 409 `not_in_library`),
  `GET /admin/library`, `POST /admin/library/sync`.
- The syncs only read Radarr/Sonarr. Only user actions change them: the search
  command, `POST /watchlist/{id}/download`, a release grab, and the removal of a
  title with its files (admins, below).
- `POST /watchlist/{id}/download` only adds the title (`arr.Library.Add`): not
  monitored (shows: every season too, and `monitorNewItems: none`), no search,
  no download. The user starts the download by hand. The route and the fields
  `downloadRequestedAt` / `alreadyInLibrary` keep their names for installed
  iPhone apps. Radarr/Sonarr skip the automatic search for titles that are not
  monitored, so "add unmonitored + `searchForMovie`" would do nothing.
- UI: web `features/watchlist/Library.tsx` (list badge + detail block) and
  `features/admin/LibrarySyncSection.tsx` (was the Jellyfin section, test ids
  `library-sync-<tool>`); iOS `MediaDetailView` "Library" section and the
  badge in `WatchlistView`. Both refresh the title when the detail opens.
  Unknown states decode to "unknown" on iOS, so a new state never breaks the list.

## Removing a title and its files (internal/api/removal.go)

Admins only: `GET /watchlist/{id}/files/removal` (preview with a `token`) and
`POST /watchlist/{id}/files/delete` (`token`, `removeFromList`, and `season`
for one season of a show: `removal_season.go`).
`DELETE /watchlist/{id}` still only removes from the list.

- The title is found by a fresh read and a shared external id, never by name.
  `token` hashes the tool, title id, file ids and sizes. A file list with a
  file of another title is refused (`arr.DiskFiles`).
- `DELETE /movie|series/{id}?deleteFiles=true` deletes in the background and
  hides failures. So the order is: cancel the title's queue records, delete the
  files (`moviefile/{id}`, `episodefile/bulk`: synchronous), read the list
  again, only then remove the entry and its folder. A read-only folder gives a
  500 on the file delete → `files_not_deleted`, the title stays.
- Removing the folder also deletes what else is in it (extras, subtitles, videos
  the tool never imported). A title without a known file keeps its folder.
- One removal at a time, holding `jellyfinMu` (no Jellyfin sync, import or
  fix meanwhile). `libraryStateMu` keeps a sync or refresh from writing a state
  computed before. The library cache has tombstones, so a read that started
  before the removal cannot bring the title back.
- Jellyfin is never asked to delete. It gets `POST /Library/Media/Updated` with
  the item paths, and drops the item about 1 minute later (tested on 12.4). The
  items are hidden from the syncs until then (`removedItems`, 3 min max, lost
  on restart: the next sync then shows them again until Jellyfin scanned).
- Real tools: a queue bulk delete with one unknown id answers 404 and deletes
  nothing (retry); Radarr ignores test videos without an audio track.

### One season only

- Each season of the preview has its own `token` (that season's files only) and
  its running `downloads`. No token when the season is unknown.
- Order: check the token, refuse a download shared with another or an unknown
  season (`409 shared_download`: cancelling one queue record removes the whole
  download), stop monitoring the season, cancel its downloads, delete its files,
  read them again. The series, its folder and the list entry stay.
- `arr.StopMonitoringSeason` sends the series back as read, with one `monitored`
  changed. Sonarr then unmonitors the episodes itself (tested on a real Sonarr),
  so a rescan or search does not bring them back.
- A failure after the first step leaves the season unmonitored; a retry works.
- Jellyfin keeps the show item and gets `UpdateType: Modified` for its path.
  Only the season's episode items go to `removedItems` until they are gone, so
  the episodes route and "continue watching" do not show them meanwhile.
- When no file of the show is left, `jellyfin.available` is cleared. The next
  Jellyfin sync sets it again if Jellyfin still lists the empty show.

## Projects (internal/api/projects.go, issue #22)

- `projects` (name, emoji) and `tasks` (title, note, `assigneeIds`, `status`,
  `blockedReason`, `statusChangedBy/At`). Same shape as lists and list items:
  `GET/POST /projects`, `PATCH/DELETE /projects/{projectId}`, and
  `/projects/{projectId}/tasks[/{taskId}]`. Counts per status are computed on
  read (one aggregation), projects sort by `updatedAt` (every task change
  touches the project).
- Status rules live in the API (`taskStatus`): `todo` / `blocked` / `done`;
  `blocked` needs a reason (sent now or already on the task); any other status
  clears the reason, and a non-empty reason on a non-blocked task is 400.
  `statusChangedBy/At` move only when the status really changes.
- `assigneeIds` must be members of the caller's household. `DeleteUser`
  pulls the user from every task. Limits: 100 projects per household, 500
  tasks per project. Push `push.task.assigned.one|many`: only to people who are
  new on a task (not the actor, not when the task is already done), batched per
  recipient + actor + project (`task-assigned:<user>:<actor>:<project>`, 90 s).
  Per person switch: `users.taskPushOff` (inverted, so old users stay on),
  shown as `pushTaskAssigned` in the user JSON and set with `PATCH /me`.
  `store.User` has its own `MarshalJSON` for this: a struct that embeds `User`
  must define its own (see `adminUser`).
- iOS model `ProjectTask` (not `Task`: clash with Swift concurrency). Unknown
  statuses show as "to do" on both clients.
- UI: iOS `Features/Projects/`, opened from the "Lists | Projects" switch at
  the top of the Lists tab; web `features/projects/` (`/projects`,
  `/projects/<id>`). The Done section folds above 10 tasks.

## Budget (internal/api/budget.go)

One `budget_months` document per household and month (`"2026-03"`, unique
index). It holds `members` (userId, percent, salary, extra), `lines` (name,
amount, every, split, payment) and a note. Amounts are integer cents.

- Only users with `canSeeBudget` can call `/api/v1/budget/*` (403 `forbidden`
  otherwise). Salaries are private: never add the budget to push or logs.
- The server computes `results` on every read, so all clients show the same
  numbers: monthly part of a line = amount ÷ every (rounded to the cent);
  `ratio` lines split by percent, `equal` lines 50/50; leftover cents go to
  the first members; transfer = share rounded UP to the next €10 + extra;
  left = salary − transfer. Totals by payment: card, transfer, savings.
- `POST /budget/months` copies the newest month (or `copyFrom`), extras back
  to 0. The first month starts with the budget users and equal percents.
- `PUT` replaces members, lines and note. The body carries the `updatedAt` it
  was based on: a stale one gives 409 (two people editing at once).
- A member who left the household stays in old months (`former: true`).

### Spending (internal/api/budget_spending.go)

Real card spending, one `budget_expenses` document per entry (month, lineId,
amount, date, label, createdBy). Routes:
`/api/v1/budget/months/{month}/expenses` (GET, POST; `?line=<id>` or
`?line=other`) and `.../expenses/{expenseId}` (PATCH, DELETE).

- Entries are saved at once, outside the month draft and its `updatedAt`.
- Only `card` lines are tracked. Spent is compared with the monthly part of
  the line. An entry with no line, a deleted line or a non-card line counts in
  "Other".
- `results.spending` (lines, other, total, planned, count) is computed on each
  read; month summaries carry `spent`.
- The date must be inside the month. Max 2000 entries per month, label max
  100 characters. A new month copies no entries; deleting a month deletes its
  entries.

## Gifts (internal/api/gifts.go, internal/store/gifts.go)

Issue #1. A gift is for a member (`forUserId`) or for someone outside the
household (`forName`, max 40), never both. It is **never sent to the person
it is for**: every store method uses `visibleGifts` (`forUserId != caller`),
so a hidden gift answers 404 like a missing one. Add any new gift query
through it. PATCH reads the gift first, so a hidden gift answers 404 before
any validation. Status idea → bought → given: bought/given sets `boughtBy`
the first time, idea clears it. `priceCents: 0` removes the price. No push,
no admin listing. `DeleteUser` deletes the gifts for that user; the gifts
they created stay.

## Meal planner (internal/api/meals.go)

Issue #2. `recipes` (name, `ingredients` = free text lines, url, note) and
`meals` (one document per household + `date` + `slot`, unique index).

- `date` is a calendar day string `YYYY-MM-DD`, never a time: no time zone.
  `slot` is `lunch` or `dinner`. Clients compute the week (Monday first) from
  the local date, never through UTC.
- `PUT /meals/{date}/{slot}` creates or replaces the slot (upsert, last write
  wins). A meal is a recipe (`recipeId`, the title is set to the recipe name)
  or a free `title`. Reads add `recipeName`. Renaming a recipe renames its
  meals; deleting it unsets `recipeId` and keeps the title (free text meal).
  `DELETE` answers 204 on an empty slot too.
- `GET /meals?from&to`: both days included, at most 62 days.
- `POST /lists/{id}/items/bulk` (`lists.go`, generic): adds up to 100 texts,
  skips the ones already **open** in the list or repeated, compared with
  `foldText` (lower case, accents removed with `x/text`, single spaces). The
  clients fold the same way to mark "already in the list". One batched push
  (`notifyItemAdded`, shared with the single add).
- No push for meal changes in v1 (push postponed, issue #4).

## Chores (internal/api/chores.go, chore_schedule.go)

Issue #3. `chores`: name, emoji, `every` (unit day/week/month, count, weekday
1=Monday, monthDay), `rotation` (member ids), `assigneeId` (null when the
rotation is empty), `dueDate` (`YYYY-MM-DD`), `lastDoneAt/By`, `version`.

- "Today" is the day in `households.timezone` (IANA, default `Europe/Paris`,
  also for old documents). `GET /chores` answers `{today, chores}`: clients use
  that `today` for late / due, never their own clock.
- Next date on Done: `nextDue` (the rule is in its comment). Days count from the
  day it was done; weeks and months keep the rhythm of the due date (first
  date of it after today): a Sunday chore done on Monday is due next Sunday.
  `monthDay` is kept: 31 Jan, 28 Feb, 31 Mar.
- `done` and `skip` send `{"version": n}`; a stale one is 409 `stale_chore`.
  `version` is used (not date + assignee) because with a one-person rotation a
  double tap would not change the assignee. Every change goes through
  `store.ChangeChore` (read, apply, replace only if the version is the same).
- A PATCH without `dueDate` keeps the date, also when the frequency changes.
  The clients move the date in the form when the day of week or month changes.
- `DeleteUser` removes the member from the rotations (`Chore.SetRotation`
  keeps a valid turn).
- No push, no reminder, no statistics (decided for v1).

## Trips (internal/api/trip*.go, internal/store/trips.go)

- Every change below a trip goes through `changeTrip` and answers the whole
  `TripDetail`. `tripsMu` serializes all changes: one selected option per slot,
  the limits and the order rely on it.
- End date, nights, stop dates, legs, `missing` and budget are computed on read
  (`trip_plan.go`), never stored. Days are `YYYY-MM-DD` strings, not instants.
- `stopId`, `fromStopId`, `toStopId` and `assigneeId` are strings; `""` means
  home (legs) or none.
- The six part collections share `store.TripParts`. A new one must also be in
  the `DeleteTrip` cascade. `DeleteUser` removes the member from hearts and
  task assignees; expenses keep `paidBy`.
- Only a change from a start date to another shifts the sight dates. Transport
  options whose leg no longer exists are kept.
- Link preview fetches a URL typed by a user: the SSRF guard checks the dialled
  IP and port in `net.Dialer.Control`, so redirects and DNS are covered. Tests
  replace `Server.previewDialCheck` to reach `httptest`.
- Geocoder: Nominatim allows 1 request per second (global queue + cache).
  `GEOCODER_URL=off` disables it. With an empty `Options.GeocoderURL` it is off,
  so tests never reach the real service.
- Tickets (`trip_files.go`): `trip_files` holds metadata and bytes in one
  document (10 MB < the 16 MB limit). `TripFiles()` projects `data` out; only
  `TripFileData` loads it. Deleting a sight or an option (or its stop) must call
  `detachFiles` / `detachStopFiles`.
- The upload route is the only one with a large body: `handle` picks its limit
  from `r.Pattern == uploadPattern`, and the handler moves both the read and the
  write deadlines (the server `WriteTimeout` starts with the request).
- Download CSP has no `sandbox` token: browsers do not show a sandboxed PDF.
- Weather (`trip_weather.go`): Open-Meteo forecast + archive, in-memory cache
  keyed by the URL (coordinates rounded to 0.1 degree), one call per URL, 4 in
  total. A call does not depend on the request that started it. Empty
  `Options.WeatherURL` is off, so tests never reach the real service.
- World map (`trip_world.go`): computed from the trips; only the hand ticks are
  stored (`households.visitedCountries`). Static shapes: `world.json` of the
  clients, built by `scripts/build_world.py`.

## iPhone app (ios/)

- `Core/`: `APIClient` (value type, `JSONBody`/`JSONValue` for PATCH bodies),
  `AppSession` (@Observable: server URL, token in Keychain, `me`, error alert,
  `run { api in ... }` helper that handles 401 and password_change_required),
  `PushManager`, `Models.swift` (mirrors the Go models), `PasswordField.swift`.
- `Features/<Area>/`: one folder per screen (Lists, Watchlist, Places, Events,
  Gifts, Meals, Chores, Budget, Settings, More) + Auth (login, join, forced password change).
- Tabs (issue #1 decision): Lists, Watchlist, Places, Events, **More**. More
  (`Features/More/MoreView.swift`) lists Gifts, History, Meals, Chores, Budget and Settings; a new
  screen is one more case of `MoreDestination`. More owns the
  NavigationStack: the screens it opens must not add their own. A screen
  root uses `TabNavigationStack` (`App/TabNavigationStack.swift`), never
  `NavigationStack`: it adds no stack when opened from More (issue #28), so a
  screen can move between the tab bar and More. Keep 5 tabs at most: a 6th
  brings the system "More" back, with a second navigation bar. Sheets keep a
  plain `NavigationStack`.
- Typed bodies with arrays (recipes, bulk items) use `post/patch/put(_:encoding:)`.
- Budget: shown only when `me.user.canSeeBudget`. Edits stay in a local
  draft until Save (whole month via `api.put(_:encoding:)`, a typed body
  because `JSONBody` has no arrays). The summary shows the server `results`
  of the saved month. `updatedAt` is kept as the raw JSON string and sent back
  as is (a re-encoded `Date` could lose the milliseconds and give a false
  409). 409 on save: message, then reload.
- Screens reload on `.familyDataChanged` (push received, app reopened).
- Strings: SwiftUI literals are keys of `Resources/Localizable.xcstrings`
  (EN source + FR). Non-literal text: `LocalizedStringKey(...)` or
  `String(localized:)`.
- Signing: see [ios.md](ios.md).

## Website (api/web)

- React 19 + TypeScript + Vite, no UI library, plain CSS (`src/styles.css`,
  light/dark). Builds into `api/internal/webui/dist` (a Vite plugin keeps
  `.gitkeep`). Dev: `npm run dev` proxies `/api` to localhost:8080. This Mac's
  npm skips dev packages: use `npm ci --include=dev`.
- Phone look (max-width 760px, one breakpoint): `src/styles/phone.css` is
  imported after `styles.css` and only overrides inside the media query
  (iOS grays, dark colors, large titles, grouped lists). Desktop must stay
  unchanged. Phone tab bar = `.tabbar` in `App.tsx` (`phoneOrder`, 4 tabs +
  "More" when there are more than 5). Rows with actions use `SwipeRow` (CSS
  scroll-snap, in `components/ui.tsx`); the edit/delete icons are hidden on
  phone, so any action must also be in the swipe actions or the edit sheet.
  `Modal` renders a phone sheet bar (Cancel / title / Save).
- `src/lib/api.ts`: one typed `request<T>()`; always `credentials:
  "same-origin"` + header `X-Requested-With: family-web`; errors carry the API
  `code`. `src/lib/types.ts` mirrors the Go models. `src/lib/session.tsx`:
  login state, `me`, the forced password change. `src/lib/hooks.ts`: tiny
  router (`navigate`, `usePath`) and polling (on focus + every 30 s).
  `src/lib/ics.ts`: "Add to my calendar" files.
- Pages: `src/features/{auth,lists,projects,watchlist,places,events,gifts,meals,chores,budget,settings,admin}/`.
  Routes: `/lists`, `/lists/<id>`, `/projects`, `/projects/<id>`, `/watchlist`, `/places`, `/events`,
  `/gifts`, `/meals`, `/chores`, `/budget` (users with `canSeeBudget`), `/settings`, `/admin` (admins only).
  The budget page edits a local draft and previews the numbers with
  `features/budget/compute.ts` (a copy of `computeBudget` in Go: change both
  together); after a save it shows the server numbers. The API answers index.html for them.
- Strings: `src/i18n/en.ts` and `fr.ts` (same keys), `t('key', {name})`;
  language from the browser, switch in Settings (localStorage).
- To look at it: run the binary with a throwaway MongoDB and drive Chrome with
  `puppeteer-core` (installed outside the repo), log in through the form, add
  data with `fetch` in the page, screenshot each route.

## Releases and downloads ("which torrent did I download?")

- Routes (`downloads.go`): `POST /watchlist/{id}/releases/search` and `.../grab`,
  `GET /watchlist/{id}/downloads` (files on disk + past downloads),
  `GET /downloads`, `PUT /downloads/{id}/link`. Radarr/Sonarr search and grab
  (so they import and rename); Prowlarr only when the tool is not set up.
- Search in steps (`releasesearch.go`): a proxy cuts long answers and
  `WriteTimeout` is 30 s. The search runs in the background (3 min limit), one
  per household + title + season + episode. After 15 s the answer is 202
  `{"searching": true}` and the client sends the same request again. A result is
  given once (kept 2 min at most). `Server.Close` cancels and waits.
- Indexer guids are often links with keys: `publicGUID` answers `ref:<hash>` and
  the real one stays in memory for 1 h (restart = 409 `release_expired`, as
  after Radarr's 30 min). `arr.Scrub` removes links and server paths from every
  tool text that is stored, logged or returned.
- `downloads` collection (`downloadsync.go`), last part of the library sync:
  Radarr/Sonarr history (all pages the first time, then `history/since` with
  1 h overlap; watermarks in `download_syncs`), then Prowlarr history (it keeps
  30 days only). Households linked to Jellyfin get every download; others only
  news of what they sent from the app.
- Identity: tool + lower-case `downloadId`, or the Prowlarr history id. Without
  them, the normalized release title (`titleKey`): Radarr's grab answer has no
  `downloadId`, so the next sync adds it to the app's record.
  `Server.downloadsMu` covers each find + save (sync against grab).
- The sync never removes `source: app`, `requestedBy` or a link made by hand
  (`linkedByHand`, also for an unlink). Deleting a title keeps its downloads,
  unlinked.
- A download without a Radarr/Sonarr id (Prowlarr grab of a title the tools do
  not have) is linked by name, at each sync and without calls to the tools
  (`namematch.go`): movie = title + exact year, show = title (+ year) + season
  word. Accents and apostrophes are ignored; the longest title wins, two equal
  matches link nothing. The stored `titleKey` (dedupe) is not changed.
- `POST /releases/grab` (old apps) sends only the guid: the title comes from the
  cache of `GET /releases`. After a restart, Prowlarr's history gives the trace.
- Old grabs often have no import or failure event. After each Radarr/Sonarr
  history sync, a `downloading` record grabbed more than 1 h ago and not in the
  tool's queue becomes `unknown` (`checkQueued`; only with a complete queue of
  one page). It is `downloading` again if the queue shows it again.


## Tonight and episodes (tonight.go, episodes.go, nextepisodes.go)

- `GET /api/v1/tonight` (continue, next episodes, ready) and
  `GET /api/v1/watchlist/{mediaId}/episodes`. No tool is required.
- Next episode: from TMDB, not Sonarr (it ignores unmonitored shows). Stored in
  `media.tv`, refreshed by the matching goroutine: daily, every 30 days for an
  ended show. `nextEpisode` and `showStatus` are computed on read
  (`fillShowFields`): a past date (household time zone) is never returned.
  Every handler that returns a title should fill them. Shows with only a TVDB
  id have none.
- Progress is the caller's Jellyfin account, else the household's, unless that
  one is another member's (`watchAccounts`). Never show one person's progress
  as another's.
- Episodes are merged by season and number (TMDB names, Sonarr files and queue,
  Jellyfin watched). Anime numbered differently by TVDB and TMDB can be off.
- Jellyfin (checked on 12.4): Resume needs `MediaTypes=Video` (else it lists
  seasons and shows too); older servers use `/Users/{id}/Items/Resume`. NextUp
  returns the half-watched episode, and nothing for a show never started unless
  `seriesId` is given.
- Caches in memory: progress 1 minute per account, TMDB seasons 1 day.
- UI: the area has three tabs, Tonight, Library and Downloads. Web:
  `WatchlistPage` with `Tonight`, `LibraryTab`, `DownloadsPage` (own address
  `/watchlist/downloads`), `Episodes` on a show's page. iOS: same split, see
  `ios.md`. Status, interest and delete are on the title page.
