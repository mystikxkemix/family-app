# iPhone app: build, sign, test

## Build for the simulator

```sh
cd ios && xcodegen generate
xcodebuild build -project FamilyApp.xcodeproj -scheme FamilyApp \
  -destination 'generic/platform=iOS Simulator' -derivedDataPath build/sim CODE_SIGNING_ALLOWED=NO
```

The `.xcodeproj` is generated and gitignored: change `project.yml`, never the
project in Xcode.

## Signing and install on a phone

- One gitignored profile per Apple team: `ios/Config/Signing/<name>.xcconfig`
  (`DEVELOPMENT_TEAM`, `APP_BUNDLE_ID`, `APS_ENVIRONMENT`). Each team needs its
  own bundle id. The real profiles and device ids are in `CLAUDE.local.md`.
- Install: `ios/Scripts/install.sh <profile> <device-id>` (device ids:
  `xcrun devicectl list devices`; a paired phone shows "available (paired)").
- Xcode has no Apple account signed in on this Mac, so automatic signing can
  only use the team **wildcard** profile, which has no push. Such profiles
  set `CODE_SIGN_ENTITLEMENTS = FamilyApp/Resources/FamilyApp-NoPush.entitlements`.
  An empty `CODE_SIGN_ENTITLEMENTS =` does not work (ignored).
- Push needs: the team account in Xcode > Settings > Accounts, the line above
  removed, and the team's APNs key in the server settings (topic = bundle id).
- `devicectl ... process launch` fails with "Locked" when the phone is locked:
  not an error of the app.

## Localization

`FamilyApp/Resources/Localizable.xcstrings` (EN source, FR) and
`InfoPlist.xcstrings` (app name: Family / Famille). After a build, every key
the compiler extracted is in `build/sim/**/*.stringsdata`; check that each has
a French entry (see the `check-strings` step in the `family-feature` skill).
Keys with `extractionState: manual` (the `push.*` keys) are used by APNs, not
by code: keep them.

## UI tests

`ios/Scripts/ui-test.sh` (see the `family-ui-tests` skill). Facts learned the
hard way:

- Each device type has its own dedicated simulator, "FamilyApp UI Tests -
  <device type>" (the script creates it): `ios/Scripts/ui-test.sh` (iPhone 17)
  or `ios/Scripts/ui-test.sh "iPad Pro 11-inch (M5)"`. Another tool on this Mac
  also boots "iPhone 17" simulators: a name destination is ambiguous and the
  run hangs. Run one device type at a time (fixed container names and port).
- Screenshots: `ios/build/ui-test/screenshots/<device type>/`.
- Tabs are found by label (`app.buttons["Lists"]`), which works for the
  iPhone tab bar and the iPad sidebar/top bar. On iPad the test skips the
  list "back" button (both columns are visible), long-presses the poster grid
  instead of swiping, and takes landscape screenshots (`20-`, `21-`, `22-`).
- Gifts, History, Budget and Settings are rows of the **More** tab, not tabs:
  the test opens them with `openMore` then the row (`more.gifts`,
  `more.history`, `more.settings`). Go back to the More list after a screen.
- The last step (`checkOneBarUnderMore`) gives the admin the budget right,
  then checks More → Gifts and More → Budget show one navigation bar and one
  "More" back button (issue #28). Screenshots `40-`, `41-`. Find the back
  button by identifier `BackButton`: on iPad the top tab bar and the toolbar
  overflow menu are also buttons labeled "More" in the navigation bar, and
  Budget's Save can sit in that overflow menu.
- The app runs with `-uiTesting`: AutoFill hints are removed
  (`UITextContentType.autoFill`), else the simulator's strong-password AutoFill
  swallows keys and "Save password?" sheets cover the app.
  iOS can still show the "Save password?" alert just after a login:
  `dismissSavePasswordAlert` closes it, else the next tap is lost.
- `-uiTestReset` (Debug only) starts logged out.
- Secure fields can still drop keys on a fresh simulator: the test types one
  character at a time and checks the length.
- `xcodebuild` per-test time limit is 900 s; a run longer than ~15 min is stuck.
- Jellyfin: the script starts a fake Jellyfin (`nginx:1.27-alpine` with
  `ios/Scripts/fake-jellyfin.conf`) and gives the test API a `settings.json`
  pointing to it. The test links the household and syncs through the admin API
  (`apiCall`), then presses Home and reopens the app: coming back to the
  foreground reloads the data (simpler than pull to refresh on iPhone and iPad).

## Push tap, tested on the simulator

- `xcrun simctl push <device> <bundle id> payload.apns` shows the banner with
  the real `loc-key` + `Data` (no APNs needed). The app must be allowed to show
  notifications: Settings > Turn on notifications, tap Allow (`simctl privacy`
  cannot grant it). The banner follows the device language, not the app's.
- A tap must use the completion-handler form of
  `userNotificationCenter(_:didReceive:withCompletionHandler:)`, finished on
  the main thread. The `async` form aborts the app on iOS 26 (the system calls
  its completion handler off the main thread).
- A build with `CODE_SIGNING_ALLOWED=NO` does not keep the Keychain login
  across launches: after a relaunch the app is logged out (the route stays
  pending until the login).

## iPad

- Same app (`TARGETED_DEVICE_FAMILY = 1,2`); all orientations and Split View
  on iPad (`UISupportedInterfaceOrientations~ipad`), portrait only on iPhone.
- Layouts switch on `horizontalSizeClass`, never on the device: an iPad in a
  narrow Split View gets the iPhone layout.
- `TabView` uses `.tabViewStyle(.sidebarAdaptable)`: tab bar on iPhone,
  sidebar/top bar on iPad.
- Regular width: Lists = `NavigationSplitView` (lists | items, the counts
  reload through `ListDetailView.onChange`); Watchlist > Library = poster grid
  with a long-press menu (status, interest, delete); other screens use
  `readableContentWidth()` (`Core/Layout.swift`: centered ~720 pt column via
  content margins, so list backgrounds still fill the screen).
- Keyboard: ⌘N on each "new" button, ⌘R on `WideRefreshButton` (regular width
  only).
- Install on the iPad like a phone: `ios/Scripts/install.sh <profile> <iPad id>`
  (the iPad must be registered in the team's devices).

## Watchlist screens

- `WatchlistView` holds the three tabs (Tonight, Library, Downloads) and the
  shared data; `TonightView`, `MediaLibraryView`, `DownloadsView` show them. A
  server without `/tonight` (404) gets no Tonight tab.
- Present a sheet from inside the `.searchable` view: from outside, it does not
  open while the search is active.
- An app error alert closes an open sheet, so a search that starts by itself in
  a sheet must fail silently.

## App icon and splash

Made with the Codex CLI: see `ios/Design/README.md`. Gotchas: run
`codex exec ... < /dev/null` (it waits on stdin otherwise) and use
`--image=FILE` with `=` (with a space it eats the prompt).

## Trips screens

- Days ("YYYY-MM-DD") and times ("HH:MM") stay strings (`TripDay`), never UTC.
  Every mutation answers the whole `TripDetail`: set the state from it.
- Offline: `TripsCache` (Application Support, cleared on login and logout)
  serves the list and the details read only.
- A `navigationDestination` closure can keep the `@State` values of the moment
  it was built: `QuickAddSheet` passes its steps an `@Observable` draft.
- A `Button` row in a `List` tints its whole text: use `.buttonStyle(.plain)`.
- UI test `testTrips`: `ui-test.sh` stops and restarts the API when the test
  drops `build/ui-test/api-stop` or `api-start` (offline check); the geocoder
  is off, so the test sets coordinates through the API.
- Run alone, a test that must change the admin password first can fail on
  `password.new` (no keyboard focus): run it after `testScreensAfterLogin`.
- Do not push a screen while a sheet is closing: the navigation bar can stay
  without its title. Set the route in the sheet's `onDismiss` (`TripsView.openPending`).
- A view that must keep its state across a tab switch (the trip chips) must not
  hang on a `Group` around a `switch`: its modifiers apply to each case. Use a `ZStack`.
- `.sheet` / `.confirmationDialog` on a `List` `Section` apply to every row and
  break: hang them on the `List` (`TripFileSheets`).
- In a list row, a bordered `Button` with a `Label` takes the list's label style
  and, with `fixedSize()`, becomes a tall icon-only shape: use a text label.
- World map: drawn from `world.json` in a `Canvas` (`WorldMapCanvas`), because
  MapKit cannot zoom out to the whole world on a phone. The drag gesture is only
  active when zoomed, so the list scrolls from the map at the normal size.
- In toolbars use "OK" to close a sheet: "Done" is translated "Fait" (a task done).
- UI test `testTripsExtras`: PDFs are uploaded through the API (the system file
  picker is hard to drive); the fake Open-Meteo is `Scripts/fake-weather.py`,
  served by the fake Jellyfin nginx.
