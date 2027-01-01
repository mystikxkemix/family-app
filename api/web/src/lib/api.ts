// Typed client for the Family API. Authentication is an HttpOnly cookie set by
// the API: the page never sees a token. Every request carries the
// X-Requested-With header, which the API requires for cookie-authenticated
// calls (a cross-site form cannot set it, so this blocks CSRF).

import type { BulkItemsResult, HistoryEntry, JellyfinMember, ListItem, Meal, MealSlot, MediaKind, Recipe, SharedList, Suggestion, Chore, ChoreEvery, ShowEpisodes, Tonight, ChoresResponse, MediaDownload, MediaRelease, TitleDownloads, TitleLink, ExternalIds, RemovalPreview, RemovalResult, GeocodeResult, LinkPreview, TripCalendarEntry, TripDetail, TripSummary, TripWeather, TripWorld } from './types';

/** An error answered by the API, with its stable code (see err.* texts). */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  /** Seconds to wait, sent with a 429 by the login protection (absent for the generic limit). */
  readonly retryAfter?: number;

  constructor(status: number, code: string, message: string, retryAfter?: number) {
    super(message);
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
  }
}

/** Events the session listens to, sent by any failing call. */
export const sessionEvents = {
  unauthorized: 'family:unauthorized',
  passwordChangeRequired: 'family:password-change-required',
} as const;

type Query = Record<string, string | number | undefined>;

export async function request<T>(method: string, path: string, body?: unknown, query?: Query): Promise<T> {
  let url = `/api/v1/${path}`;
  if (query) {
    const params = new URLSearchParams();
    for (const [key, value] of Object.entries(query)) {
      if (value !== undefined) params.set(key, String(value));
    }
    const text = params.toString();
    if (text) url += `?${text}`;
  }

  const headers: Record<string, string> = { Accept: 'application/json', 'X-Requested-With': 'family-web' };
  if (body !== undefined) headers['Content-Type'] = 'application/json';

  const response = await send(url, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  if (response.ok) {
    if (response.status === 204) return undefined as T;
    return (await response.json()) as T;
  }
  throw await failureOf(response, path);
}

async function send(url: string, init: RequestInit): Promise<Response> {
  try {
    return await fetch(url, { ...init, credentials: 'same-origin' });
  } catch {
    throw new ApiError(0, 'network', 'network error');
  }
}

/** The error of a failed answer, after telling the session when it concerns it. */
async function failureOf(response: Response, path: string): Promise<ApiError> {
  let code = `http_${response.status}`;
  let message = response.statusText;
  let retryAfter: number | undefined;
  try {
    const failure = (await response.json()) as { error?: string; code?: string; retryAfter?: number };
    code = failure.code ?? code;
    message = failure.error ?? message;
    if (typeof failure.retryAfter === 'number') retryAfter = failure.retryAfter;
  } catch {
    // Not JSON (proxy error page...): keep the HTTP status.
    // A proxy in front of the server can refuse a large upload by itself.
    if (response.status === 413) code = 'file_too_large';
  }
  // Login answers 401 for a wrong password: that is not "session expired".
  if (response.status === 401 && path !== 'auth/login') {
    window.dispatchEvent(new Event(sessionEvents.unauthorized));
  }
  if (response.status === 403 && code === 'password_change_required') {
    window.dispatchEvent(new Event(sessionEvents.passwordChangeRequired));
  }
  return new ApiError(response.status, code, message, retryAfter);
}

/** The body is the raw PDF, not JSON. */
export async function uploadPdf<T>(path: string, file: Blob): Promise<T> {
  const headers = { Accept: 'application/json', 'X-Requested-With': 'family-web', 'Content-Type': 'application/pdf' };
  const response = await send(`/api/v1/${path}`, { method: 'POST', headers, body: file });
  if (response.ok) return (await response.json()) as T;
  throw await failureOf(response, path);
}

export const api = {
  get: <T>(path: string, query?: Query) => request<T>('GET', path, undefined, query),
  post: <T>(path: string, body?: unknown) => request<T>('POST', path, body ?? {}),
  patch: <T>(path: string, body: unknown) => request<T>('PATCH', path, body),
  put: <T>(path: string, body: unknown) => request<T>('PUT', path, body),
  delete: (path: string) => request<void>('DELETE', path),
};

// --- Tonight and episodes -----------------------------------------------------

/** Null on a 404: a server without the route. */
async function orNull<T>(answer: Promise<T>): Promise<T | null> {
  try {
    return await answer;
  } catch (failure) {
    if (failure instanceof ApiError && failure.status === 404) return null;
    throw failure;
  }
}

export const watchApi = {
  tonight: () => orNull(api.get<Tonight>('tonight')),
  /** Without a season, the server chooses the one to show. */
  episodes: (mediaId: string, season?: number) => orNull(api.get<ShowEpisodes>(`watchlist/${mediaId}/episodes`, { season })),
};

// --- Lists --------------------------------------------------------------------

/** Manual order and moves of the shared lists. No push is sent for them. */
export const listsApi = {
  /** Saves the order of the lists (ids in their new order). */
  reorderLists: (ids: string[]) => api.put<SharedList[]>('lists/order', { ids }),
  /** Saves the order of the items of a list (ids in their new order). */
  reorderItems: (listId: string, ids: string[]) => api.put<ListItem[]>(`lists/${listId}/items/order`, { ids }),
  /** Moves an item to the end of another list. */
  moveItem: (listId: string, itemId: string, targetListId: string) =>
    api.post<ListItem>(`lists/${listId}/items/${itemId}/move`, { listId: targetListId }),
};

// --- Removing a title ---------------------------------------------------------

export const removalApi = {
  preview: (mediaId: string) => api.get<RemovalPreview>(`watchlist/${mediaId}/files/removal`),
  deleteFiles: (mediaId: string, token: string, removeFromList: boolean) =>
    api.post<RemovalResult>(`watchlist/${mediaId}/files/delete`, { token, removeFromList }),
  /** One season of a show: the title stays in the list. `token` is the one of this season. */
  deleteSeason: (mediaId: string, token: string, season: number) =>
    api.post<RemovalResult>(`watchlist/${mediaId}/files/delete`, { token, season, removeFromList: false }),
  /** Removes the title from our list only. */
  removeFromList: (mediaId: string) => api.delete(`watchlist/${mediaId}`),
};

// --- Downloads ----------------------------------------------------------------

/** The season (and episode) of a show to search or grab. Empty for a movie. */
export interface EpisodeChoice {
  season?: number;
  episode?: number;
}

/** Pause before asking a running release search again, and when to give up. */
const searchRetryMs = 2_000;
const searchLimitMs = 4 * 60_000;

/**
 * The search runs on the server: it answers 202 while it runs, and the same
 * request is sent again until it gives the releases. Aborting `signal` stops
 * the asking.
 */
async function searchReleases(mediaId: string, choice: EpisodeChoice, signal: AbortSignal): Promise<MediaRelease[]> {
  const giveUpAt = Date.now() + searchLimitMs;
  for (;;) {
    const answer = await api.post<MediaRelease[] | { searching: true }>(`watchlist/${mediaId}/releases/search`, choice);
    signal.throwIfAborted();
    if (Array.isArray(answer)) return answer;
    if (Date.now() >= giveUpAt) throw new ApiError(202, 'search_timeout', 'the search takes too long');
    await new Promise((resolve) => window.setTimeout(resolve, searchRetryMs));
    signal.throwIfAborted();
  }
}

export const downloadsApi = {
  search: searchReleases,
  /** 409 when the search results are too old. */
  grab: (mediaId: string, release: MediaRelease, choice: EpisodeChoice) => {
    const { guid, indexerId, title, quality, languages, size, indexer } = release;
    return api.post<MediaDownload>(`watchlist/${mediaId}/releases/grab`, {
      guid,
      indexerId,
      ...choice,
      release: { title, quality, languages, size, indexer },
    });
  },
  ofTitle: (mediaId: string) => api.get<TitleDownloads>(`watchlist/${mediaId}/downloads`),
  all: () => api.get<MediaDownload[]>('downloads'),
  /** `null` removes the link. */
  link: (downloadId: string, mediaId: string | null) => api.put<MediaDownload>(`downloads/${downloadId}/link`, { mediaId }),
};

// --- Jellyfin links -----------------------------------------------------------

const fixRetryMs = 2_000;
const fixLimitMs = 3 * 60_000;

/**
 * Gives Jellyfin the right title: `externalIds`, or the Radarr/Sonarr one when
 * absent. A long change answers 202: the same request is sent again until it
 * gives the new state. Aborting `signal` stops the asking.
 */
async function fixLink(itemId: string, externalIds: ExternalIds | undefined, signal: AbortSignal): Promise<TitleLink> {
  const giveUpAt = Date.now() + fixLimitMs;
  const body = externalIds ? { externalIds } : {};
  for (;;) {
    const answer = await api.post<TitleLink | { working: true }>(`links/${encodeURIComponent(itemId)}/fix`, body);
    signal.throwIfAborted();
    if (!('working' in answer)) return answer;
    if (Date.now() >= giveUpAt) throw new ApiError(202, 'fix_timeout', 'the change takes too long');
    await new Promise((resolve) => window.setTimeout(resolve, fixRetryMs));
    signal.throwIfAborted();
  }
}

export const linksApi = {
  ofTitle: (mediaId: string) => api.get<TitleLink>(`watchlist/${mediaId}/link`),
  /** Titles where Jellyfin does not say the same as Radarr/Sonarr. */
  problems: () => api.get<TitleLink[]>('links/problems'),
  fix: fixLink,
};

// --- Chores -------------------------------------------------------------------

export interface ChoreBody {
  name: string;
  emoji: string;
  every: ChoreEvery;
  rotation: string[];
  dueDate: string;
}

export const choresApi = {
  list: () => api.get<ChoresResponse>('chores'),
  create: (body: ChoreBody) => api.post<Chore>('chores', body),
  update: (id: string, body: Partial<ChoreBody>) => api.patch<Chore>(`chores/${id}`, body),
  remove: (id: string) => api.delete(`chores/${id}`),
  /** `version` is the one of the chore on screen: 409 "stale_chore" when it changed. */
  done: (id: string, version: number) => api.post<Chore>(`chores/${id}/done`, { version }),
  skip: (id: string, version: number) => api.post<Chore>(`chores/${id}/skip`, { version }),
  assign: (id: string, userId: string) => api.post<Chore>(`chores/${id}/assign`, { userId }),
};

// --- Meals --------------------------------------------------------------------

/** The meal planner calls. A meal is identified by its day (YYYY-MM-DD) and slot. */
export const mealsApi = {
  recipes: () => api.get<Recipe[]>('recipes'),
  createRecipe: (body: RecipeBody) => api.post<Recipe>('recipes', body),
  updateRecipe: (id: string, body: Partial<RecipeBody>) => api.patch<Recipe>(`recipes/${id}`, body),
  deleteRecipe: (id: string) => api.delete(`recipes/${id}`),
  meals: (from: string, to: string) => api.get<Meal[]>('meals', { from, to }),
  /** Creates or replaces the slot. Send recipeId (a recipe) or title (free text). */
  setMeal: (date: string, slot: MealSlot, body: MealBody) => api.put<Meal>(`meals/${date}/${slot}`, body),
  clearMeal: (date: string, slot: MealSlot) => api.delete(`meals/${date}/${slot}`),
  /** Adds several items to a list. The API skips the ones already open. */
  addItems: (listId: string, texts: string[]) => api.post<BulkItemsResult>(`lists/${listId}/items/bulk`, { texts }),
};

export interface RecipeBody {
  name: string;
  ingredients: string[];
  url?: string;
  note?: string;
}

export interface MealBody {
  recipeId?: string;
  title?: string;
  note?: string;
}

/** Filters of GET history: a member id or "together", a kind, and days (YYYY-MM-DD). */
export interface HistoryQuery {
  member?: string;
  kind?: MediaKind;
  from?: string;
  to?: string;
}

/** Jellyfin history, suggestions and the member links (admin). */
export const jellyfinApi = {
  /** Sends the browser time zone: it decides the days and "together". */
  history: (query: HistoryQuery = {}) =>
    api.get<HistoryEntry[]>('history', { ...query, tz: Intl.DateTimeFormat().resolvedOptions().timeZone }),
  suggestions: () => api.get<Suggestion[]>('suggestions'),
  dismissSuggestion: (suggestion: Suggestion) => api.post<void>(`suggestions/${suggestion.kind}/${suggestion.tmdbId}/dismiss`),
  members: () => api.get<JellyfinMember[]>('admin/jellyfin/members'),
  /** Only the changed members: user id -> Jellyfin user id ("" removes the link). */
  setMembers: (members: Record<string, string>) => api.put<JellyfinMember[]>('admin/jellyfin/members', { members }),
};

// --- Trips --------------------------------------------------------------------

/** Every change below a trip answers the whole trip (TripDetail). */
export const tripsApi = {
  list: () => api.get<TripSummary[]>('trips'),
  get: (tripId: string) => api.get<TripDetail>(`trips/${tripId}`),
  create: (body: unknown) => api.post<TripDetail>('trips', body),
  remove: (tripId: string) => api.delete(`trips/${tripId}`),
  /** `path` is below the trip: "" (the trip itself), "stops", "options/<id>"... */
  send: (method: 'POST' | 'PATCH' | 'PUT' | 'DELETE', tripId: string, path: string, body?: unknown) => {
    const full = path ? `trips/${tripId}/${path}` : `trips/${tripId}`;
    // A Blob is a file upload: POST files?name=...
    return body instanceof Blob ? uploadPdf<TripDetail>(full, body) : request<TripDetail>(method, full, body);
  },
  /** The address of a stored PDF, opened by the browser itself (cookie auth). */
  fileUrl: (tripId: string, fileId: string) => `/api/v1/trips/${tripId}/files/${fileId}`,
  weather: (tripId: string) => api.get<TripWeather>(`trips/${tripId}/weather`),
  world: () => api.get<TripWorld>('trips/world'),
  /** Ticks or unticks "already visited" by hand. */
  setVisited: (code: string, visited: boolean) => request<TripWorld>(visited ? 'PUT' : 'DELETE', `trips/world/${code}`),
  /** Empty on a server without trips, so the Events page stays as before. */
  calendar: () => api.get<TripCalendarEntry[]>('trips/calendar').catch(() => [] as TripCalendarEntry[]),
  linkPreview: (url: string) => api.post<LinkPreview>('trips/link-preview', { url }),
  geocode: (q: string, lang: string) => api.get<GeocodeResult[]>('trips/geocode', { q, lang }),
};
