# Family app

A private app for a household to share things: grocery and to-do lists, a
watchlist of movies and shows, places to try, upcoming events and gift ideas.
Each change sends a push notification to the other members (except gifts).

- `api/`: the API, in Go, with MongoDB. Published as a Docker image.
- `ios/`: the iPhone app, in SwiftUI. English and French.

## Features

| Area | What you can do |
|---|---|
| Lists | Shared lists (groceries, to-do, other). Add items fast, tap to check, clear checked items. The order of the lists and of the open items is yours: on the iPhone tap Edit and drag the handles, on the website drag the handle on the left (or use its up and down arrow keys). New lists and items go to the end, and everyone sees the same order. "Move to…" sends an item to another list (long press on the iPhone and on a phone browser, the arrow icon or a swipe on the website); it keeps its text, note and checked state. No push for reordering or moving. |
| Projects | A project (a repair, a trip, a party) holds tasks. Each task has its people (or nobody yet) and a status: to do, done, or blocked with the reason. Blocked tasks show first. On the iPhone, Projects are in the Lists tab. |
| Watchlist | Movies and shows, with status (to watch, watching, watched) and who wants to watch. "Pick for us" chooses a title at random, titles that everyone wants first. |
| Details | Each title has a details page from TMDB: synopsis, genres, length, TMDB rating, director and cast, trailer. Titles typed by hand are linked to TMDB automatically when the match is safe; "Change match" fixes a wrong one. |
| Jellyfin | The server reads the household's Jellyfin account every 15 minutes: titles we have get an "On Jellyfin" badge, titles we played move to Watched (never back; your own status change wins), and the movies and shows we watched in Jellyfin are added to the watchlist as Watched. It only reads Jellyfin. |
| History | Each person linked to their own Jellyfin account gets a history: what we watched, when, how many times, and what we watched together. Watchlist titles show "Seen by" with names and dates. A title moves to Watched when everyone who wanted it has seen it. |
| For you | Up to 10 suggestions at the top of the watchlist: titles like the ones you watched (TMDB), and titles on Jellyfin that nobody has seen yet. Add one to the watchlist or hide it with "Not interested". |
| Media tools | With Radarr/Sonarr: search a title to fill its poster, and add it (not monitored: you start the download yourself). With Prowlarr: interactive search and manual grab. All optional. |
| Library sync | Each movie and show shows where it is: in Jellyfin, downloading (with progress), stuck, downloaded, or wanted by Radarr/Sonarr. Titles in Radarr/Sonarr are added to the watchlist as To watch. When a title you added from the app arrives in Jellyfin, everyone gets a push. The queue is checked every 5 minutes while something downloads. Radarr and Sonarr are only read (except "Add to Radarr/Sonarr" and "Search again"). |
| Places | Restaurants, bars, activities to try. Who wants to go, "tried" with a 1-5 rating, open in Maps. |
| Events | Upcoming events grouped by day, with time, place and notes. "Add to my calendar" puts one in the iPhone calendar. |
| Meals | Plan the lunches and dinners of this week and next week (weeks start on Monday). A meal is a recipe of the shared recipe book or a free text ("Leftovers", "Restaurant"), with a note. "Add to groceries" lists the ingredients of the week's recipes, marks the ones already in the list, and adds the ones you keep in one tap. On the iPhone, Meals is under **More**, with Gifts, Budget and Settings. |
| Chores | Recurring household chores, done in turns: every N days, weeks (on a weekday) or months (on a day). "Due" shows the late and today's chores with a **Done** button; "Upcoming" shows the next ones. Done passes the turn to the next person and sets the next date. A turn can be skipped or given to someone else. "Today" follows the household time zone, set in Settings (default `Europe/Paris`). No reminder or notification. On the iPhone, Chores is under **More**. |
| Budget | One page per month: salaries, split ratio, and a budget for each type of shared expense (monthly, quarterly, yearly...). The app computes each person's monthly transfer (rounded up to the next €10) and what they keep, with totals for card, transfers and savings. A new month copies the previous one. You can log real card spending and see it against each line. Only accounts allowed by an admin see it. |
| Gifts | Gift ideas for a member or for someone outside the household ("Mum"), grouped by person: title, note, link, price, occasion, and status Idea → Bought → Given. "Bought by Alex" shows who bought it, so no one buys it twice. A gift for you is never sent to your phone or browser, and gifts send no push. Gifts for a deleted account are deleted with it. |
| Household | Invite a person with a one-time code. Rename the household. |
| Push | A notification when someone else adds a list, an item, a title or an event. Ten groceries added in a row give one notification, not ten. You also get one when someone assigns you a task in a project (tap it to open the task; switch it off in Settings > Notifications, on the iPhone or the website). |

## Website

The API also serves a website on the same address (`http://<server>:8100/`):
everything the iPhone app does, in French and English, plus an **Admin**
section for admins:

- server status;
- users: make someone admin, reset a password (the person must change it at
  the next login), delete an account;
- connections: tests the database, Radarr, Sonarr, Prowlarr, TMDB, Jellyfin and the push keys at once (also in the iPhone app, Settings > Connections, for admins);
- Jellyfin: address and API key, an optional public address (for "Open in
  Jellyfin"), the Jellyfin account of the household and of each person,
  "Sync now" and the result of the last sync;
- media tools (Radarr, Sonarr, Prowlarr) and push keys: saved to
  `settings.json` and applied at once, with a "Test" button. Secrets are never
  shown again after saving.

The first account (from `ADMIN_USERNAME`) is an admin. The website logs in
with an HttpOnly cookie, never a token in JavaScript.

Development: `cd api/web && npm install && npm run dev` (proxies `/api` to an
API on port 8080). `npm run build` writes into `api/internal/webui/dist`, which
the Go binary embeds; the Docker image does it for you.

## API

### Run it

```sh
cd api/deploy && docker compose up --build   # API on http://localhost:8100, with its own MongoDB
```

Or use the image `ghcr.io/mystikxkemix/family-api`, built by CI on each push to
`master` (tags `2.<merges into master>`, +1 per merged PR, and `latest`; the commit gets the git tag `v2.<merges>`).

### Settings (environment variables)

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8080` | HTTP port. |
| `MONGODB_URI` | `mongodb://localhost:27017` | MongoDB connection string. |
| `MONGODB_DB` | `family-app` | Database name. |
| `SESSION_TTL_DAYS` | `180` | A login ends after this many days without use. |
| `CLIENT_IP_HEADER` | empty | Header with the real client IP when behind a proxy (`X-Real-IP`, `CF-Connecting-IP`, `X-Forwarded-For`). Only set it if the proxy always writes this header. |
| `SETTINGS_FILE` | `/data/settings.json` | The settings file with the secrets (see below). |
| `GEOCODER_URL` | `https://nominatim.openstreetmap.org` | Nominatim server that places a trip stop on the map. The names you search are sent to it. `off` turns the search off. |
| `WEATHER_URL` | `https://api.open-meteo.com` | Open-Meteo server of the trip weather forecast. Only coordinates rounded to 0.1 degree are sent to it, never names. `off` turns all the weather off. |
| `WEATHER_ARCHIVE_URL` | `https://archive-api.open-meteo.com` | Open-Meteo server of past weather, for the "usual weather" of days after the forecast. Same privacy rule. `off` removes only the usual weather. |

### Trip tickets (PDF)

The PDF files of the trips are stored in MongoDB (collection `trip_files`),
bytes included: a backup of the database holds them too. Limits: PDF only,
10 MB per file, 50 files per trip, 500 MB per household. Only members of the
household can download them.

Behind a reverse proxy, allow the upload size: with nginx (also Nginx Proxy
Manager), set `client_max_body_size 11m;` or more. The nginx default is 1 MB,
which refuses most tickets.

### Settings file (secrets)

Secrets and the addresses of other services are **not** environment
variables: they live in one local JSON file, `settings.json`, in the `/data`
folder of the container. Start from
[`api/deploy/settings.example.json`](api/deploy/settings.example.json).
Every part is optional: without the file, push and media tools are off.

| Part | Content |
|---|---|
| `apns` | Push keys, one per Apple team (see Push notifications). |
| `radarr` | `url`, `apiKey`, optional `qualityProfileId` and `rootFolder` (default: the first one in Radarr). |
| `sonarr` | Same as Radarr, for shows (Sonarr v4). |
| `prowlarr` | `url`, `apiKey`, for the interactive search. |
| `tmdb` | `apiKey`: a TMDB API key or read access token (free, themoviedb.org > Settings > API). Search and details pages. |
| `jellyfin` | `url` (from the container, for example `http://host.docker.internal:8096`) and `apiKey` (Jellyfin dashboard > API Keys). Optional `publicUrl`: the address phones and browsers use to open Jellyfin, if different. The household's and each person's Jellyfin account are chosen in Admin > Library sync. |

The container runs as user `65532`, and the file holds secrets:

```sh
sudo chown -R 65532 /DATA/AppData/family-api/data
sudo chmod 600 /DATA/AppData/family-api/data/settings.json
```

A wrong key name (for example `radar`) stops the API with an error, so a typo
never turns a feature off without telling you. The API reads the file at
start; the **Admin** page of the website edits it and applies the change at
once (the data folder must then be writable by user `65532`).

The API keys of Radarr, Sonarr and Prowlarr stay on the server: the app never
sees them. Any member of the household can start a download.

### First account

The first account comes from two environment variables, read only when the
database has no account yet:

| Variable | Default | Meaning |
|---|---|---|
| `ADMIN_USERNAME` | `admin` | Username of the first account. |
| `ADMIN_PASSWORD` | none, required | Its first password (at least 8 characters). |

Without `ADMIN_PASSWORD`, an empty database stops the API with an error. At the
first login the app asks for a **new password**, and nothing else works until
it is changed. So the value left in the environment is no longer a valid
password. Change it right after the first start: until then, anyone who knows
it could log in.

Add the other people with **Settings > Invite someone**: the other person
chooses **Join** and types the invite code.

### Security

The API is made to be reachable from the internet.

- **Put it behind HTTPS** (reverse proxy, Cloudflare Tunnel...). The app refuses
  plain `http://`, except for local network addresses.
- Passwords are hashed with Argon2id. Login tokens are 256-bit random values;
  the database only stores their SHA-256 hash.
- No open signup: the first account comes from `ADMIN_USERNAME` /
  `ADMIN_PASSWORD` and must change its password at first login; the next
  ones need an invite code (one use, 7 days).
- Rate limits: per IP on every request, and stricter on login and signup
  (per IP and per username).
- Login protection (stored in MongoDB, so a restart does not clear it):
  - after 4 failed logins in a row, an account is locked for 1 min, then
    5 min, 15 min, and 1 h for each new failure. A good login resets the
    count; it is also forgotten 24 h after the last failure. Unknown usernames
    are treated the same way. A wrong current password in "Change password"
    counts too.
  - 20 failed logins or signups (wrong invite code) from one IP, each less
    than 1 h apart, ban that IP from login and signup for 24 h. Private IPs
    (home network, the proxy itself) are never banned.
  - Devices already logged in keep working during a lock.
  - The website's Admin > Security lists the locked accounts and banned IPs,
    with Unlock / Unban buttons. It also shows "Your IP as seen by the
    server": behind a reverse proxy, if it shows the proxy's IP, set
    `CLIENT_IP_HEADER` (`X-Real-IP` for Nginx Proxy Manager).
- Every query is scoped to the caller's household.
- Gift ideas for a member are filtered out by the server for that member
  (they answer "not found"). Only someone who reads MongoDB directly (the
  server owner) can see every gift.
- The budget (salaries) is only visible to accounts an admin allows
  ("Can see budget" in Admin > Users). It is never sent in push notifications.
- Small request bodies only (64 KB, except the PDF upload: 10 MB, checked after
  login), strict JSON, no CORS (the app is native),
  security headers on every answer.
- The image is distroless and runs as a non-root user.
- Keep MongoDB itself **off the internet**: only the API should be public.

### Push notifications

Apple sends pushes only with a key from the Apple team that signed the app.
The app can be signed by several teams, so the API takes one key per team.

1. In each Apple developer account: **Certificates, Identifiers & Profiles >
   Keys > +**, enable **Apple Push Notifications service (APNs)**, download
   `AuthKey_<KEYID>.p8`.
2. Put the `.p8` files in the data folder, for example
   `/DATA/AppData/family-api/data/apns/`.
3. List them in the `apns` part of `settings.json`. A relative `keyFile` is
   read from the folder of `settings.json`. `topics` are the app bundle ids of
   that team.

The app tells the API its bundle id and whether it is a development build
(APNs sandbox) or a TestFlight/App Store build (production).

### Tests

```sh
cd api
docker run -d --rm -p 27099:27017 mongo:8
TEST_MONGODB_URI=mongodb://localhost:27099 go test -race ./...
```

Without `TEST_MONGODB_URI`, the API tests are skipped and only the unit tests run.

## iPhone app

Requirements: Xcode, [XcodeGen](https://github.com/yonaskolb/XcodeGen)
(`brew install xcodegen`). The Xcode project is generated from
`ios/project.yml` and is not committed.

### Signing

Team ids and bundle ids are personal, so they are not in the repository. Each
phone can use a different Apple team: see
[`ios/Config/Signing/README.md`](ios/Config/Signing/README.md).

```sh
cp ios/Config/Signing/example.xcconfig ios/Config/Signing/me.xcconfig   # then fill it in
ios/Scripts/install.sh me    # builds and installs on the connected iPhone
```

### UI tests

```sh
ios/Scripts/ui-test.sh              # default simulator: iPhone 17
ios/Scripts/ui-test.sh "iPhone Air" # or another one
```

The script starts a throwaway MongoDB and API in Docker with a random admin
password, writes the server address and the admin account to
`ios/build/ui-test/settings.json` (a local file, read by the tests), and runs
the tests in the simulator. The tests log in as the admin, go through the
forced password change, then use every screen: lists, watchlist, places, events, gifts and
settings, and check the tabs in French. A fake Jellyfin (nginx, `ios/Scripts/fake-jellyfin.conf`)
checks the Jellyfin badge and import. Screenshots go to
`ios/build/ui-test/screenshots`. Needs Docker; they do not run in CI.

### Languages

English and French, in `ios/FamilyApp/Resources/Localizable.xcstrings`. The
push texts are translated by the app too: the API sends a key (`push.*`), and
the phone shows the text in its own language.

## ZimaOS

The app store entry is in
[mystikxkemix/zimaos-appstore](https://github.com/mystikxkemix/zimaos-appstore)
(`Apps/family-api`). It uses the MongoDB of the ZimaOS host and the data folder
`/DATA/AppData/family-api/data` (for `settings.json` and the APNs keys).

## Credits

This product uses the TMDB API but is not endorsed or certified by TMDB.
