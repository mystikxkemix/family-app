// JSON shapes of the API (see api/internal/store/models.go and the admin handlers).

export interface User {
  id: string;
  username: string;
  displayName: string;
  mustChangePassword: boolean;
  isAdmin: boolean;
  /** Can open the household budget (salaries are private). Set by an admin. */
  canSeeBudget: boolean;
  /** The "assigned you a task" push is on (default). */
  pushTaskAssigned: boolean;
  createdAt: string;
}

export interface Household {
  id: string;
  name: string;
  /** IANA time zone. It decides which day "today" is for the chores. */
  timezone: string;
  createdAt: string;
}

export interface Integrations {
  radarr: boolean;
  sonarr: boolean;
  prowlarr: boolean;
  /** TMDB: title search and the details page. */
  tmdb: boolean;
  /** Jellyfin: what we have and what we watched. */
  jellyfin: boolean;
  /** Address to open a title in Jellyfin (absent when not set up). */
  jellyfinUrl?: string;
}

export interface Me {
  user: User;
  household: Household;
  members: User[];
  pushEnabled: boolean;
  integrations: Integrations;
}

export interface AuthResponse {
  token: string;
  user: User;
}

export interface Invite {
  code: string;
  expiresAt: string;
}

// --- Lists --------------------------------------------------------------------

export type ListKind = 'grocery' | 'todo' | 'other';
export const listKinds: ListKind[] = ['grocery', 'todo', 'other'];

export interface SharedList {
  id: string;
  name: string;
  kind: ListKind;
  emoji: string;
  /** Manual order of the household lists (1 is first). */
  position: number;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
  openCount: number;
  totalCount: number;
}

export interface ListItem {
  id: string;
  listId: string;
  text: string;
  note: string;
  checked: boolean;
  /** Manual order inside the list (1 is first). */
  position: number;
  checkedBy?: string;
  checkedAt?: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

// --- Projects -----------------------------------------------------------------

export type TaskStatus = 'todo' | 'blocked' | 'done';
export const taskStatuses: TaskStatus[] = ['todo', 'blocked', 'done'];

export interface Project {
  id: string;
  name: string;
  emoji: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
  todoCount: number;
  blockedCount: number;
  doneCount: number;
}

export interface ProjectTask {
  id: string;
  projectId: string;
  title: string;
  note: string;
  assigneeIds: string[];
  /** A status this website does not know yet is shown as "to do". */
  status: TaskStatus;
  /** Only set while the task is blocked. */
  blockedReason: string;
  statusChangedBy?: string;
  statusChangedAt?: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

// --- Watchlist ----------------------------------------------------------------

export type MediaKind = 'movie' | 'show';
export const mediaKinds: MediaKind[] = ['movie', 'show'];
export type MediaStatus = 'toWatch' | 'watching' | 'watched';
export const mediaStatuses: MediaStatus[] = ['toWatch', 'watching', 'watched'];

export interface ExternalIds {
  tmdb?: number;
  tvdb?: number;
  imdb?: string;
}

/** `date` is a calendar day (YYYY-MM-DD). */
export interface NextEpisode {
  date: string;
  season: number;
  episode: number;
  name?: string;
}

/** What to watch next of one title. */
export interface WatchNext {
  media: Media;
  season?: number;
  episode?: number;
  episodeName?: string;
  /** 0 to 1. */
  progress?: number;
  /** The exact episode or movie to open in Jellyfin. */
  jellyfinItemId: string;
}

/** GET tonight. */
export interface Tonight {
  continue: WatchNext[];
  nextEpisodes: Media[];
  ready: Media[];
}

/** ready: the file is on the disk. missing: out, no file. */
export type EpisodeState = 'ready' | 'downloading' | 'missing' | 'notOut';

export interface Episode {
  season: number;
  episode: number;
  name?: string;
  airDate?: string;
  state: EpisodeState;
  /** Download, 0 to 1. */
  progress?: number;
  /** By the caller. */
  watched?: boolean;
  jellyfinItemId?: string;
}

export interface SeasonSummary {
  season: number;
  total: number;
  out: number;
  ready: number;
}

/** GET watchlist/{id}/episodes. */
export interface ShowEpisodes {
  seasons: SeasonSummary[];
  season: number;
  episodes: Episode[];
  next?: WatchNext;
}

export interface Media {
  id: string;
  kind: MediaKind;
  title: string;
  year?: number;
  posterUrl?: string;
  overview?: string;
  note: string;
  status: MediaStatus;
  /** Who set the status last: the app/website or the Jellyfin sync. */
  statusSetBy?: 'user' | 'jellyfin';
  interestedUserIds: string[];
  externalIds: ExternalIds;
  addedBy: string;
  watchedAt?: string;
  downloadRequestedAt?: string;
  /** "jellyfin", "radarr" or "sonarr" for a title the library sync added. */
  source?: string;
  /** Set when the title is in Jellyfin (or was). */
  jellyfin?: MediaJellyfin;
  /** Where the title is (Jellyfin, Radarr/Sonarr). Absent until the first library sync. */
  library?: MediaLibrary;
  /** Who saw it in Jellyfin, last played first. */
  seen?: SeenBy[];
  /** The title's id in our Jellyfin, when it is there. */
  jellyfinItemId?: string;
  /** Shows only: the next episode to air (today or later), from TMDB. */
  nextEpisode?: NextEpisode;
  /** Shows only; "ended" also covers canceled ones. */
  showStatus?: 'returning' | 'ended' | 'unknown';
  createdAt: string;
  updatedAt: string;
}

/** One person who played a title in their own Jellyfin account. */
export interface SeenBy {
  userId: string;
  playCount: number;
  lastPlayedAt?: string;
  played: boolean;
}

export interface MediaJellyfin {
  /** False once the title is no longer in Jellyfin. */
  available: boolean;
  /** Last time it was played in Jellyfin. */
  playedAt?: string;
}

/** Library state of a title, from the most useful to the least. */
export type LibraryState = 'inJellyfin' | 'downloading' | 'downloadIssue' | 'downloaded' | 'wanted' | 'notMonitored' | 'none';

/** Where a title is across Jellyfin, Radarr and Sonarr (set by the library sync). */
export interface MediaLibrary {
  state: LibraryState;
  /** Set when the title is in Radarr (movie) or Sonarr (show). */
  tool?: LibraryTool;
  monitored: boolean;
  /** Episodes on disk (shows only). */
  episodes?: { downloaded: number; total: number };
  /** The current download, when there is one. */
  download?: LibraryDownload;
  checkedAt: string;
}

/** What deleting the video files of a title would do (admins only). */
export interface RemovalPreview {
  tool: LibraryTool;
  title: string;
  year?: number;
  files: number;
  /** Bytes. */
  size: number;
  /** File names (movies only). */
  names: string[];
  /** Shows only, in season order. */
  seasons: RemovalSeason[];
  /** Running downloads, cancelled with the files. */
  downloads: number;
  /** The tool keeps deleted files in its recycle bin. */
  recycleBin: boolean;
  /** Sent back to delete exactly what was shown. */
  token: string;
}

export interface RemovalSeason {
  /** Null when unknown. */
  season: number | null;
  files: number;
  /** Bytes. */
  size: number;
  /** Running downloads with episodes of this season. Absent with an older server. */
  downloads?: number;
  /** Sent back to delete this season only. Absent: the season cannot be chosen. */
  token?: string;
}

export interface RemovalResult {
  removedFromList: boolean;
  /** The updated title, when it stays in the list. */
  media?: Media;
}

/** A download in progress (all episodes added up for a show). */
export interface LibraryDownload {
  /** 0 to 1. */
  progress: number;
  /** Seconds, absent when unknown. */
  timeLeft?: number;
  /** Bytes. */
  size: number;
  quality?: string;
  status?: string;
  /** First status message of a stuck download. */
  message?: string;
  /** How many downloads (episodes of a show). */
  items: number;
}

/** One person's viewing of a history entry. */
export interface HistoryViewer {
  userId: string;
  playCount: number;
  lastPlayedAt?: string;
  /** Shows only. */
  episodesSeen?: number;
  played: boolean;
}

/** One title of the history (GET history), last played first. */
export interface HistoryEntry {
  kind: MediaKind;
  jellyfinItemId: string;
  externalIds: ExternalIds;
  title: string;
  year?: number;
  posterUrl?: string;
  lastPlayedAt?: string;
  firstPlayedAt?: string;
  /** Shows only. */
  episodesSeen?: number;
  viewers: HistoryViewer[];
  /** Watched together (same day). */
  together: boolean;
}

/** A title to watch next (GET suggestions). */
export interface Suggestion {
  kind: MediaKind;
  tmdbId: number;
  title: string;
  year?: number;
  posterUrl?: string;
  /** because: like a title we watched (basedOn); notSeen: on Jellyfin, nobody saw it. */
  reason: 'because' | 'notSeen';
  basedOn?: string;
  onJellyfin: boolean;
  jellyfinItemId?: string;
}

export interface MediaSearchResult {
  kind: MediaKind;
  title: string;
  year?: number;
  overview?: string;
  posterUrl?: string;
  externalIds: ExternalIds;
  inLibrary: boolean;
  /** The fields below help to tell similar titles apart. Any of them can be missing; Radarr and Sonarr give no directors or cast. */
  originalTitle?: string;
  runtimeMinutes?: number;
  seasons?: number;
  genres?: string[];
  directors?: string[];
  /** At most 3 names. */
  cast?: string[];
  /** Users' average, 0 to 10: TMDB, or what Radarr/Sonarr gives. */
  rating?: number;
  trailerUrl?: string;
}

export interface CastMember {
  name: string;
  character: string;
  photoUrl?: string;
}

/** Details from TMDB, in the language asked for (GET watchlist/{id}/details). */
export interface MediaDetails {
  tmdbId: number;
  tvdbId?: number;
  imdbId?: string;
  kind: MediaKind;
  title: string;
  originalTitle: string;
  year?: number;
  runtimeMinutes?: number;
  seasons?: number;
  episodes?: number;
  genres: string[];
  overview: string;
  /** TMDB users' average, 0 to 10. */
  tmdbRating: number;
  tmdbVotes: number;
  /** Directors for a movie, creators for a show. */
  directors: string[];
  cast: CastMember[];
  trailerUrl?: string;
  posterUrl?: string;
  backdropUrl?: string;
  tmdbUrl: string;
}

export interface DownloadResponse {
  media: Media;
  alreadyInLibrary: boolean;
}

/** One search result for a title (POST watchlist/{id}/releases/search). */
export interface MediaRelease {
  guid: string;
  indexerId: number;
  indexer?: string;
  title: string;
  size: number;
  seeders?: number;
  leechers?: number;
  protocol: string;
  publishDate: string;
  quality?: string;
  languages?: string[];
  score?: number;
  approved: boolean;
  /** Why Radarr/Sonarr would not take it. */
  rejections: string[];
}

export type DownloadState = 'downloading' | 'imported' | 'failed' | 'unknown';

/** One torrent sent from the app, Radarr, Sonarr or Prowlarr. */
export interface MediaDownload {
  id: string;
  /** Absent when not linked to a title. */
  mediaId?: string;
  mediaTitle?: string;
  mediaPosterUrl?: string;
  kind?: MediaKind;
  /** The torrent name. */
  releaseTitle: string;
  season?: number;
  /** Absent for a season pack. */
  episode?: number;
  quality?: string;
  languages?: string[];
  size?: number;
  indexer?: string;
  source: 'app' | 'radarr' | 'sonarr' | 'prowlarr';
  /** User id, only when sent from the app. */
  requestedBy?: string;
  grabbedAt: string;
  finishedAt?: string;
  /** unknown: Prowlarr sent it, the result is not known. */
  state: DownloadState;
  message?: string;
  /** 0 to 1, from the live queue. */
  progress?: number;
  /** Seconds. */
  timeLeft?: number;
}

/** A video file on the disk. */
export interface MediaFile {
  /** File name only. */
  name: string;
  releaseTitle?: string;
  season?: number;
  episode?: number;
  quality?: string;
  languages?: string[];
  size: number;
  addedAt?: string;
}

/** GET watchlist/{id}/downloads, newest first. */
export interface TitleDownloads {
  files: MediaFile[];
  downloads: MediaDownload[];
}

// --- Places -------------------------------------------------------------------

export type PlaceCategory = 'restaurant' | 'bar' | 'cafe' | 'activity' | 'shop' | 'other';
export const placeCategories: PlaceCategory[] = ['restaurant', 'bar', 'cafe', 'activity', 'shop', 'other'];
export type PlaceStatus = 'toTry' | 'tried';
export const placeStatuses: PlaceStatus[] = ['toTry', 'tried'];

export interface Place {
  id: string;
  name: string;
  category: PlaceCategory;
  address: string;
  url: string;
  note: string;
  status: PlaceStatus;
  rating: number;
  interestedUserIds: string[];
  addedBy: string;
  triedAt?: string;
  createdAt: string;
  updatedAt: string;
}

// --- Events -------------------------------------------------------------------

export interface FamilyEvent {
  id: string;
  title: string;
  startsAt: string;
  endsAt?: string;
  allDay: boolean;
  location: string;
  notes: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

// --- Gifts --------------------------------------------------------------------

export type GiftStatus = 'idea' | 'bought' | 'given';
export const giftStatuses: GiftStatus[] = ['idea', 'bought', 'given'];

/**
 * A gift idea for a member (forUserId) or someone outside the household
 * (forName). The API never sends a gift to the person it is for.
 */
export interface Gift {
  id: string;
  forUserId?: string;
  forName?: string;
  title: string;
  note: string;
  url: string;
  /** Price in cents of `currency`; absent when not set. */
  priceCents?: number;
  currency: string;
  /** Free text, like "Birthday 12 March". */
  occasion: string;
  status: GiftStatus;
  createdBy: string;
  /** Set the first time the gift is marked bought or given. */
  boughtBy?: string;
  boughtAt?: string;
  createdAt: string;
  updatedAt: string;
}

/** Body of POST /gifts and PATCH /gifts/{id} (all optional on PATCH). */
export interface GiftInput {
  forUserId?: string;
  forName?: string;
  title?: string;
  note?: string;
  url?: string;
  /** 0 removes the price. */
  priceCents?: number;
  currency?: string;
  occasion?: string;
  status?: GiftStatus;
}

// --- Admin --------------------------------------------------------------------

export interface AdminStatus {
  version: string;
  startedAt: string;
  users: number;
  households: number;
  pushEnabled: boolean;
  integrations: Integrations;
  settingsFile: string;
  settingsFound: boolean;
  settingsWritable: boolean;
}

export interface AdminUser {
  id: string;
  username: string;
  displayName: string;
  isAdmin: boolean;
  mustChangePassword: boolean;
  canSeeBudget: boolean;
  createdAt: string;
  householdName: string;
}

export type ArrTool = 'radarr' | 'sonarr' | 'prowlarr';
/** Tools with a connection test in the admin page. */
export type TestableTool = ArrTool | 'tmdb' | 'jellyfin';

/** One media tool as the API shows it: the key itself is never sent back. */
export interface ArrSettings {
  url: string;
  apiKeySet: boolean;
  qualityProfileId?: number;
  rootFolder?: string;
}

export interface ApnsCredential {
  teamId: string;
  keyId: string;
  topics: string[];
  keySet: boolean;
}

export interface AdminSettings {
  radarr: ArrSettings;
  sonarr: ArrSettings;
  prowlarr: ArrSettings;
  tmdb: { apiKeySet: boolean };
  jellyfin: { url: string; apiKeySet: boolean; publicUrl?: string };
  apns: { credentials: ApnsCredential[] };
}

/** What the admin sends: "" for apiKey / key keeps the saved secret. */
export interface ArrSettingsInput {
  url: string;
  apiKey: string;
  qualityProfileId?: number;
  rootFolder?: string;
}

export interface ApnsCredentialInput {
  teamId: string;
  keyId: string;
  topics: string[];
  key: string;
}

export interface AdminSettingsInput {
  radarr: ArrSettingsInput;
  sonarr: ArrSettingsInput;
  prowlarr: ArrSettingsInput;
  /** "" keeps the saved key; remove deletes it. */
  tmdb: { apiKey: string; remove?: boolean };
  /** "" for url turns Jellyfin off; "" for apiKey keeps the saved key. */
  /** publicUrl: address to open Jellyfin from a phone or a browser ("" = url). */
  jellyfin: { url: string; apiKey: string; publicUrl: string };
  apns: { credentials: ApnsCredentialInput[] };
}

/** A Jellyfin account (GET admin/jellyfin/users). */
export interface JellyfinUser {
  id: string;
  name: string;
}

/** The result of one Jellyfin sync. */
export interface JellyfinSyncResult {
  at: string;
  ok: boolean;
  message?: string;
  households: number;
  /** Jellyfin movies and shows read. */
  available: number;
  /** Watchlist titles linked to Jellyfin. */
  matched: number;
  markedWatching: number;
  markedWatched: number;
  imported: number;
  gone: number;
  durationMs: number;
  /** The history part (each person's viewings). */
  history?: JellyfinHistorySyncResult;
}

/** The history part of a Jellyfin sync. */
export interface JellyfinHistorySyncResult {
  /** People linked to a Jellyfin account. */
  members: number;
  /** Viewings read (all on the first read, then only the changed ones). */
  viewings: number;
  /** Movies and shows in Jellyfin. */
  library: number;
  /** Titles moved to Watched because every interested person saw them. */
  markedWatched: number;
}

/** A member and their Jellyfin account (GET/PUT admin/jellyfin/members). */
export interface JellyfinMember {
  userId: string;
  displayName: string;
  username: string;
  /** "" when not linked. */
  jellyfinUserId: string;
}

/** The Jellyfin card of the admin page (GET admin/jellyfin). */
export interface JellyfinState {
  configured: boolean;
  /** The Jellyfin account of the admin's household, "" when none. */
  jellyfinUserId: string;
  running: boolean;
  lastSync: JellyfinSyncResult | null;
}

export type LibraryTool = 'radarr' | 'sonarr';

/** The Radarr or Sonarr part of a library sync. */
export interface ToolSyncResult {
  ok: boolean;
  message?: string;
  titles: number;
  downloads: number;
}

/** The result of one library sync (Jellyfin, Radarr and Sonarr). */
export interface LibrarySyncResult {
  at: string;
  ok: boolean;
  radarr?: ToolSyncResult;
  sonarr?: ToolSyncResult;
  jellyfin?: JellyfinSyncResult;
  /** Radarr/Sonarr titles added to the watchlist. */
  imported: number;
  /** Watchlist titles found in Radarr/Sonarr. */
  titles: number;
  downloading: number;
  message?: string;
  durationMs: number;
}

/** What the server knows of Radarr or Sonarr right now. */
export interface LibraryToolState {
  tool: LibraryTool;
  configured: boolean;
  titles: number;
  downloads: number;
  /** Last read of the whole library. */
  titlesAt?: string;
  /** Last read of the download queue. */
  queueAt?: string;
  error?: string;
  errorAt?: string;
}

/** Admin > Library sync (GET admin/library, POST admin/library/sync). */
export interface LibraryAdminState {
  running: boolean;
  lastSync: LibrarySyncResult | null;
  tools: LibraryToolState[];
  jellyfin: JellyfinState;
}

export interface TestResult {
  ok: boolean;
  message: string;
}

/** One row of Admin > Connections (GET admin/connections). */
export interface ConnectionResult {
  service: string;
  configured: boolean;
  ok: boolean;
  /** Version on success, reason on failure. */
  message: string;
  latencyMs: number;
}

/** One account or IP with recent failed logins (Admin > Security). */
export interface SecurityEntry {
  /** The username or the IP address. */
  key: string;
  failures: number;
  /** Absent or null when there are failures but no lock right now. */
  lockedUntil?: string | null;
}

/** GET admin/security. */
export interface SecurityInfo {
  /** The client IP as the server sees it. */
  yourIp: string;
  /** Header the server reads the client IP from, "" when not set. */
  clientIpHeader: string;
  accounts: SecurityEntry[];
  ips: SecurityEntry[];
}

// --- Budget (api/internal/api/budget.go). All amounts are integer cents. ---

export const budgetSplits = ['ratio', 'equal'] as const;
export type BudgetSplit = (typeof budgetSplits)[number];
export const budgetPayments = ['card', 'transfer', 'savings'] as const;
export type BudgetPayment = (typeof budgetPayments)[number];

/** One person who shares the budget. */
export interface BudgetMember {
  userId: string;
  /** Part of the "ratio" lines; all members add up to 100. */
  percent: number;
  salary: number;
  /** Added to the member's transfer this month. */
  extra: number;
}

export interface BudgetMemberView extends BudgetMember {
  displayName: string;
  /** The user left the household (kept in old months). */
  former?: boolean;
}

/** One type of shared expense: `amount` is paid every `every` months. */
export interface BudgetLine {
  /** Empty for a new line: the server sets it. */
  id: string;
  name: string;
  amount: number;
  every: number;
  split: BudgetSplit;
  payment: BudgetPayment;
}

export interface BudgetMemberResult {
  userId: string;
  share: number;
  /** Share rounded up to the next €10, plus the extra. */
  transfer: number;
  /** Salary minus transfer. */
  left: number;
  /** The member's part of each line, by line id. */
  lines: Record<string, number>;
}

/** Numbers computed by the server on every read. */
export interface BudgetResults {
  members: BudgetMemberResult[];
  /** Monthly part of each line, by line id. */
  monthly: Record<string, number>;
  total: number;
  card: number;
  transfer: number;
  savings: number;
  /** Real spending of the month. Only in the server numbers (not in the preview of a draft). */
  spending?: BudgetSpending;
}

/** What was really spent in a month. Only "card" lines track spending. */
export interface BudgetSpending {
  /** Sum spent on each tracked line, by line id (0 when nothing). */
  lines: Record<string, number>;
  /** Entries that fit no tracked line (no line, a deleted line, a line not paid by card). */
  other: number;
  /** All entries, "other" included. */
  total: number;
  /** Sum of the monthly parts of the tracked lines. */
  planned: number;
  count: number;
}

/** One spending entry (GET budget/months/{month}/expenses). */
export interface BudgetExpense {
  id: string;
  month: string;
  /** A line of the month, or "" for "Other". */
  lineId: string;
  amount: number;
  /** "YYYY-MM-DD". */
  date: string;
  label: string;
  createdBy: string;
  /** Empty when the author left the household. */
  createdByName: string;
  createdAt: string;
  updatedAt: string;
}

/** GET/PUT budget/months/{month}. */
export interface BudgetMonth {
  /** "YYYY-MM". */
  month: string;
  members: BudgetMemberView[];
  lines: BudgetLine[];
  note: string;
  results: BudgetResults;
  createdAt: string;
  updatedAt: string;
  updatedBy: string;
}

/** One row of GET budget/months (newest first). */
export interface BudgetSummary {
  month: string;
  total: number;
  /** Sum of the month's spending entries. */
  spent: number;
  members: { userId: string; displayName: string; transfer: number }[];
}

// --- Meals --------------------------------------------------------------------

export type MealSlot = 'lunch' | 'dinner';
export const mealSlots: MealSlot[] = ['lunch', 'dinner'];

export interface Recipe {
  id: string;
  name: string;
  ingredients: string[];
  url: string;
  note: string;
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

/** A planned meal. It has no id: it is identified by its date and slot. */
export interface Meal {
  /** Local calendar day, YYYY-MM-DD. */
  date: string;
  slot: MealSlot;
  recipeId?: string;
  title: string;
  note: string;
  cookId?: string;
  updatedBy: string;
  updatedAt: string;
  recipeName?: string;
}

/** Answer of POST lists/{id}/items/bulk. */
export interface BulkItemsResult {
  added: ListItem[];
  /** Texts not added: already open in the list, or repeated. */
  skipped: string[];
}

export type ChoreUnit = 'day' | 'week' | 'month';
export const choreUnits: ChoreUnit[] = ['day', 'week', 'month'];

export interface ChoreEvery {
  unit: ChoreUnit;
  count: number;
  /** 1 = Monday ... 7 = Sunday (week only). */
  weekday?: number;
  /** 1..31 (month only). Short months use their last day. */
  monthDay?: number;
}

export interface Chore {
  id: string;
  name: string;
  emoji: string;
  every: ChoreEvery;
  /** Member ids, in turn order. */
  rotation: string[];
  /** Whose turn it is. Null when the rotation is empty. */
  assigneeId: string | null;
  /** Calendar day, YYYY-MM-DD. */
  dueDate: string;
  lastDoneAt?: string;
  lastDoneBy?: string;
  /** Sent back with done and skip: a stale value is refused with 409. */
  version: number;
}

/** Answer of GET chores. `today` is the day in the household time zone. */
export interface ChoresResponse {
  today: string;
  chores: Chore[];
}

// --- Wrong title in Jellyfin --------------------------------------------------

/** A title as one of the sources describes it. */
export interface LinkTitle {
  title: string;
  year?: number;
  externalIds: ExternalIds;
  posterUrl?: string;
}

/** `unrecognized`: the Jellyfin item has no id. `noReference`: not in Radarr/Sonarr. */
export type LinkStatus = 'same' | 'different' | 'unrecognized' | 'noReference' | 'notInJellyfin';

/** What the file, Radarr/Sonarr (the reference), Jellyfin and the app say about one title. */
export interface TitleLink {
  jellyfinItemId?: string;
  kind: MediaKind;
  mediaId?: string;
  /** Name only, never a full path. */
  fileName?: string;
  tool?: 'radarr' | 'sonarr';
  /** Absent when Radarr/Sonarr does not have the title. */
  reference?: LinkTitle;
  jellyfin?: LinkTitle;
  /** Absent when the title is not on the watchlist. */
  app?: LinkTitle;
  status: LinkStatus;
}

// --- Trips ----------------------------------------------------------------------
// Days are "YYYY-MM-DD" and times "HH:MM": local calendar values, never instants.
// "Not set" is "" for strings and ids, null for numbers. Money is integer cents.

export const tripStatuses = ['idea', 'planned', 'done'] as const;
export type TripStatus = (typeof tripStatuses)[number];

export interface TripLink {
  label: string;
  url: string;
}

export interface Trip {
  id: string;
  name: string;
  emoji: string;
  /** ISO 3166-1 alpha-2, "" when not set. */
  countryCode: string;
  status: TripStatus;
  duration: string;
  budgetCents: number | null;
  travellers: number;
  months: number[];
  note: string;
  links: TripLink[];
  imageUrl: string;
  homeCity: string;
  startDate: string;
  endDate: string;
  nights: number;
  mealsPerDayCents: number | null;
  currency: string;
  exchangeRate: number;
  interestedUserIds: string[];
  createdBy: string;
  createdAt: string;
  updatedAt: string;
}

export interface TripSummary extends Trip {
  stopCount: number;
  missingCount: number;
  stopNames: string[];
}

export interface TripStop {
  id: string;
  name: string;
  /** ISO 3166-1 alpha-2, "" when not set. */
  countryCode: string;
  nights: number;
  position: number;
  note: string;
  lat: number | null;
  lon: number | null;
  arriveDate: string;
  leaveDate: string;
}

export interface TripLeg {
  key: string;
  /** "" is home. */
  fromStopId: string;
  toStopId: string;
  fromName: string;
  toName: string;
  date: string;
  selectedOptionId: string | null;
  optionCount: number;
}

export const transportModes = ['plane', 'train', 'bus', 'car', 'boat', 'other'] as const;
export type TransportMode = (typeof transportModes)[number];
export type OptionKind = 'stay' | 'transport';
export type OptionStatus = 'option' | 'chosen' | 'booked';

export interface TripOption {
  id: string;
  kind: OptionKind;
  stopId: string;
  fromStopId: string;
  toStopId: string;
  name: string;
  mode: TransportMode | '';
  status: OptionStatus;
  priceCents: number | null;
  durationMinutes: number | null;
  departTime: string;
  arriveTime: string;
  area: string;
  breakfast: string;
  address: string;
  phone: string;
  url: string;
  imageUrl: string;
  note: string;
  cancelBy: string;
  reference: string;
  lat: number | null;
  lon: number | null;
  interestedUserIds: string[];
  createdBy: string;
}

export const sightCategories = ['sight', 'museum', 'nature', 'food', 'activity', 'shop', 'other'] as const;
export type SightCategory = (typeof sightCategories)[number];

export interface TripSight {
  id: string;
  /** "" when it is not tied to a stop. */
  stopId: string;
  name: string;
  category: SightCategory;
  durationMinutes: number | null;
  priceCents: number | null;
  url: string;
  imageUrl: string;
  address: string;
  note: string;
  needsBooking: boolean;
  booked: boolean;
  reference: string;
  lat: number | null;
  lon: number | null;
  /** "" while it is "to place". */
  date: string;
  time: string;
  done: boolean;
  interestedUserIds: string[];
  createdBy: string;
}

export const taskSections = ['papers', 'home', 'luggage'] as const;
export type TaskSection = (typeof taskSections)[number];

export interface TripTask {
  id: string;
  section: TaskSection;
  text: string;
  assigneeId: string;
  checked: boolean;
  position: number;
}

export const expenseCategories = ['stay', 'transport', 'food', 'activity', 'shopping', 'other'] as const;
export type ExpenseCategory = (typeof expenseCategories)[number];

export interface TripExpense {
  id: string;
  label: string;
  category: ExpenseCategory;
  amountCents: number;
  currency: string;
  rate: number;
  amountEurCents: number;
  date: string;
  paidBy: string;
  createdBy: string;
}

export interface TripMissing {
  kind: 'stay' | 'transport' | 'booking' | 'sightDate';
  stopId: string;
  legKey: string;
  sightId: string;
  name: string;
  optionCount: number;
}

export type BudgetState = 'booked' | 'chosen' | 'estimated';

export interface TripBudgetLine {
  kind: 'transport' | 'stay' | 'sights' | 'meals';
  refId: string;
  name: string;
  state: BudgetState;
  amountCents: number;
}

export interface TripBudget {
  lines: TripBudgetLine[];
  bookedCents: number;
  chosenCents: number;
  estimatedCents: number;
  totalCents: number;
  limitCents: number | null;
  spentCents: number;
  spentByUser: { userId: string; cents: number }[];
  settlement: { fromUserId: string; toUserId: string; cents: number }[];
}

export interface TripDetail {
  trip: Trip;
  stops: TripStop[];
  legs: TripLeg[];
  options: TripOption[];
  sights: TripSight[];
  tasks: TripTask[];
  expenses: TripExpense[];
  missing: TripMissing[];
  budget: TripBudget;
  /** PDF tickets and documents, oldest first. */
  files: TripFile[];
}

/** At most one of optionId and sightId is set; none: the whole trip. */
export interface TripFile {
  id: string;
  name: string;
  size: number;
  optionId: string;
  sightId: string;
  createdBy: string;
  createdAt: string;
}

export interface WeatherDay {
  date: string;
  /** "usual" is the average of past years, for days with no forecast yet. */
  kind: 'forecast' | 'usual';
  /** WMO weather code, null for "usual". */
  code: number | null;
  minC: number | null;
  maxC: number | null;
  rainPercent: number | null;
}

export interface TripWeather {
  stops: { stopId: string; days: WeatherDay[] }[];
}

export type CountryStatus = 'visited' | 'planned' | 'dream';

export interface WorldCountry {
  code: string;
  status: CountryStatus;
  /** Ticked "already visited" by hand. */
  manual: boolean;
  tripIds: string[];
}

export interface TripWorld {
  countries: WorldCountry[];
  places: { tripId: string; stopId: string; name: string; lat: number; lon: number; countryCode: string; status: CountryStatus }[];
  withoutCountry: string[];
}

/** A read-only entry of the Events page. */
export interface TripCalendarEntry {
  tripId: string;
  kind: 'trip' | 'cancelBy';
  title: string;
  startDate: string;
  endDate: string;
}

export interface LinkPreview {
  url: string;
  title: string;
  siteName: string;
  description: string;
  imageUrl: string;
  priceCents: number | null;
  currency: string;
}

export interface GeocodeResult {
  /** "" when unknown. */
  countryCode: string;
  name: string;
  label: string;
  lat: number;
  lon: number;
}
