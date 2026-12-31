import Foundation

// The JSON shapes of the API (see api/internal/store/models.go).

struct User: Codable, Identifiable, Hashable, Sendable {
    let id: String
    var username: String
    var displayName: String
    /// True for the first (admin) account until it picks its own password.
    var mustChangePassword: Bool
    /// Admins manage the server from the website. Optional: older servers
    /// do not send it.
    var isAdmin: Bool?
    /// Opens the household budget (salaries are private). Optional: older
    /// servers do not send it.
    var canSeeBudget: Bool?
    /// The "assigned you a task" push is on. Optional: older servers do not
    /// send it (read as on).
    var pushTaskAssigned: Bool?
    let createdAt: Date
}

struct Household: Codable, Hashable, Sendable {
    let id: String
    var name: String
    /// IANA time zone: it decides which day "today" is for the chores.
    /// Optional: older servers do not send it.
    var timezone: String?
    let createdAt: Date
}

struct MeResponse: Codable, Sendable {
    var user: User
    var household: Household
    var members: [User]
    /// False when the server has no APNs key at all.
    var pushEnabled: Bool
    /// The media tools the server can use.
    var integrations: Integrations
}

/// Which optional media tools the server has (Radarr, Sonarr, Prowlarr, TMDB).
struct Integrations: Codable, Hashable, Sendable {
    var radarr: Bool
    var sonarr: Bool
    var prowlarr: Bool
    /// TMDB: title search and the details page.
    var tmdb: Bool
    /// Jellyfin: what we have and what we watched (the server syncs it).
    var jellyfin: Bool
    /// The address to open a title in Jellyfin. Nil when not set up.
    var jellyfinUrl: String?

    init(radarr: Bool, sonarr: Bool, prowlarr: Bool, tmdb: Bool, jellyfin: Bool = false, jellyfinUrl: String? = nil) {
        self.radarr = radarr
        self.sonarr = sonarr
        self.prowlarr = prowlarr
        self.tmdb = tmdb
        self.jellyfin = jellyfin
        self.jellyfinUrl = jellyfinUrl
    }

    /// Every flag is optional in the JSON, so an older server (without
    /// "tmdb") still decodes.
    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        radarr = try container.decodeIfPresent(Bool.self, forKey: .radarr) ?? false
        sonarr = try container.decodeIfPresent(Bool.self, forKey: .sonarr) ?? false
        prowlarr = try container.decodeIfPresent(Bool.self, forKey: .prowlarr) ?? false
        tmdb = try container.decodeIfPresent(Bool.self, forKey: .tmdb) ?? false
        jellyfin = try container.decodeIfPresent(Bool.self, forKey: .jellyfin) ?? false
        jellyfinUrl = try container.decodeIfPresent(String.self, forKey: .jellyfinUrl)
    }

    /// The Jellyfin web page of an item, when Jellyfin has an address.
    func jellyfinURL(itemId: String) -> URL? {
        guard var base = jellyfinUrl, !base.isEmpty else { return nil }
        while base.hasSuffix("/") { base.removeLast() }
        let id = itemId.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) ?? itemId
        return URL(string: "\(base)/web/#/details?id=\(id)")
    }

    /// Radarr for movies, Sonarr for shows.
    func library(for kind: MediaKind) -> Bool {
        kind == .movie ? radarr : sonarr
    }

    /// Whether the app can search titles for this kind (TMDB, else Radarr/Sonarr).
    func canSearch(_ kind: MediaKind) -> Bool {
        tmdb || library(for: kind)
    }
}

struct AuthResponse: Codable, Sendable {
    let token: String
    let user: User
}

struct InviteResponse: Codable, Sendable {
    let code: String
    let expiresAt: Date
}

struct DeviceRegistration: Codable, Sendable {
    /// False when the server has no APNs key for this app's bundle identifier.
    let supported: Bool
}

// MARK: - Lists

enum ListKind: String, Codable, CaseIterable, Identifiable, Sendable {
    case grocery, todo, other

    var id: String { rawValue }

    var title: LocalizedStringResource {
        switch self {
        case .grocery: "Groceries"
        case .todo: "To-do"
        case .other: "Other"
        }
    }

    var defaultEmoji: String {
        switch self {
        case .grocery: "🛒"
        case .todo: "✅"
        case .other: "📝"
        }
    }
}

struct SharedList: Codable, Identifiable, Hashable, Sendable {
    let id: String
    var name: String
    var kind: ListKind
    var emoji: String
    /// Manual order of the household lists (1 is first).
    var position: Int
    let createdBy: String
    let createdAt: Date
    var updatedAt: Date
    var openCount: Int
    var totalCount: Int

    var displayEmoji: String { emoji.isEmpty ? kind.defaultEmoji : emoji }
}

struct ListItem: Codable, Identifiable, Hashable, Sendable {
    let id: String
    let listId: String
    var text: String
    var note: String
    var checked: Bool
    /// Manual order inside the list (1 is first).
    var position: Int
    var checkedBy: String?
    var checkedAt: Date?
    let createdBy: String
    let createdAt: Date
    var updatedAt: Date
}

/// Body of the reorder routes (`lists/order`, `lists/{id}/items/order`).
struct OrderBody: Encodable, Sendable {
    let ids: [String]
}

extension Array where Element: Identifiable, Element.ID == String {
    /// Puts the elements named in `ids` in that order, in the places they
    /// already hold. The other elements do not move (the API does the same).
    func applyingOrder(_ ids: [String]) -> [Element] {
        let byID = Dictionary(uniqueKeysWithValues: map { ($0.id, $0) })
        let places = indices.filter { ids.contains(self[$0].id) }
        var result = self
        for (place, id) in zip(places, ids) {
            if let element = byID[id] { result[place] = element }
        }
        return result
    }
}

// MARK: - Projects

/// A family project (a repair, a trip, a party) made of tasks.
struct Project: Codable, Identifiable, Hashable, Sendable {
    let id: String
    var name: String
    var emoji: String
    let createdBy: String
    let createdAt: Date
    var updatedAt: Date
    var todoCount: Int
    var blockedCount: Int
    var doneCount: Int

    var displayEmoji: String { emoji.isEmpty ? "📋" : emoji }
}

/// Where a task stands.
enum TaskStatus: String, Codable, Hashable, Sendable {
    case todo, blocked, done
    /// A status added by a newer server: shown with the "To do" tasks.
    case unknown

    /// The statuses a user can pick (never "unknown").
    static let choices: [TaskStatus] = [.todo, .blocked, .done]

    /// An unknown status never fails the decoding of the tasks.
    init(from decoder: Decoder) throws {
        let raw = try decoder.singleValueContainer().decode(String.self)
        self = TaskStatus(rawValue: raw) ?? .unknown
    }

    var title: LocalizedStringResource {
        switch self {
        case .todo, .unknown: "To do"
        case .blocked: "Blocked"
        case .done: "Done"
        }
    }
}

/// One task of a project. Named ProjectTask to avoid a clash with Swift's `Task`.
struct ProjectTask: Codable, Identifiable, Hashable, Sendable {
    let id: String
    let projectId: String
    var title: String
    var note: String
    var assigneeIds: [String]
    var status: TaskStatus
    /// Set only while the status is "blocked".
    var blockedReason: String
    var statusChangedBy: String?
    var statusChangedAt: Date?
    let createdBy: String
    let createdAt: Date
    var updatedAt: Date

    /// The text fields and the assignees may be missing or null: they
    /// default to empty, so one odd task never fails the whole project.
    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        projectId = try container.decode(String.self, forKey: .projectId)
        title = try container.decode(String.self, forKey: .title)
        note = try container.decodeIfPresent(String.self, forKey: .note) ?? ""
        assigneeIds = try container.decodeIfPresent([String].self, forKey: .assigneeIds) ?? []
        status = try container.decode(TaskStatus.self, forKey: .status)
        blockedReason = try container.decodeIfPresent(String.self, forKey: .blockedReason) ?? ""
        statusChangedBy = try container.decodeIfPresent(String.self, forKey: .statusChangedBy)
        statusChangedAt = try container.decodeIfPresent(Date.self, forKey: .statusChangedAt)
        createdBy = try container.decode(String.self, forKey: .createdBy)
        createdAt = try container.decode(Date.self, forKey: .createdAt)
        updatedAt = try container.decode(Date.self, forKey: .updatedAt)
    }
}

// MARK: - Watchlist

enum MediaKind: String, Codable, CaseIterable, Identifiable, Sendable {
    case movie, show

    var id: String { rawValue }

    var title: LocalizedStringResource {
        switch self {
        case .movie: "Movie"
        case .show: "TV show"
        }
    }

    var symbol: String {
        switch self {
        case .movie: "film"
        case .show: "tv"
        }
    }

    /// The download tool of this kind (a product name, not translated).
    var libraryToolName: String {
        switch self {
        case .movie: "Radarr"
        case .show: "Sonarr"
        }
    }
}

enum MediaStatus: String, Codable, CaseIterable, Identifiable, Sendable {
    case toWatch, watching, watched

    var id: String { rawValue }

    var title: LocalizedStringResource {
        switch self {
        case .toWatch: "To watch"
        case .watching: "Watching"
        case .watched: "Watched"
        }
    }
}

/// The Jellyfin side of a watchlist title (the server reads Jellyfin).
struct MediaJellyfin: Codable, Hashable, Sendable {
    /// False once the title is no longer in Jellyfin.
    var available: Bool
    /// Last time it was played in Jellyfin.
    var playedAt: Date?
}

/// Where a title is across Jellyfin and Radarr/Sonarr (set by the library sync).
enum LibraryState: String, Codable, Hashable, Sendable {
    case inJellyfin, downloading, downloadIssue, downloaded, wanted, notMonitored, none
    /// A state added by a newer server: shown as nothing.
    case unknown

    /// An unknown state never fails the decoding of the watchlist.
    init(from decoder: Decoder) throws {
        let raw = try decoder.singleValueContainer().decode(String.self)
        self = LibraryState(rawValue: raw) ?? .unknown
    }

    /// True for the titles of the "Downloading" filter.
    var isDownloading: Bool { self == .downloading || self == .downloadIssue }

    /// "Search again" makes sense when the tool has no file and no good download.
    var canSearchAgain: Bool { self == .wanted || self == .downloadIssue }
}

/// Episodes of a show on disk.
struct LibraryEpisodes: Codable, Hashable, Sendable {
    var downloaded: Int
    var total: Int
}

/// A download in progress (all episodes added up for a show).
struct LibraryDownload: Codable, Hashable, Sendable {
    /// From 0 to 1.
    var progress: Double
    /// Seconds, nil when unknown.
    var timeLeft: Int?
    var size: Int64
    var quality: String?
    var status: String?
    var message: String?
    /// How many downloads (episodes of a show).
    var items: Int
}

/// The library state of a title (GET watchlist, POST watchlist/{id}/library/refresh).
struct MediaLibrary: Codable, Hashable, Sendable {
    var state: LibraryState
    /// "radarr" or "sonarr" when the title is in it.
    var tool: String?
    var monitored: Bool
    var episodes: LibraryEpisodes?
    var download: LibraryDownload?
    var checkedAt: Date?

    /// Every field but the state is optional, so a change on the server side
    /// never fails the whole watchlist.
    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        state = (try? container.decode(LibraryState.self, forKey: .state)) ?? .unknown
        tool = try? container.decodeIfPresent(String.self, forKey: .tool)
        monitored = (try? container.decodeIfPresent(Bool.self, forKey: .monitored)) ?? false
        episodes = try? container.decodeIfPresent(LibraryEpisodes.self, forKey: .episodes)
        download = try? container.decodeIfPresent(LibraryDownload.self, forKey: .download)
        checkedAt = try? container.decodeIfPresent(Date.self, forKey: .checkedAt)
    }
}

/// Answer of POST watchlist/{id}/search.
struct SearchAgainResponse: Codable, Sendable {
    let searching: Bool
}

struct ExternalIDs: Codable, Hashable, Sendable {
    var tmdb: Int?
    var tvdb: Int?
    var imdb: String?

    /// The ids for a request body (only the ones we have).
    var jsonValue: JSONValue {
        var ids: [String: JSONValue] = [:]
        if let tmdb { ids["tmdb"] = .int(tmdb) }
        if let tvdb { ids["tvdb"] = .int(tvdb) }
        if let imdb { ids["imdb"] = .string(imdb) }
        return .object(ids)
    }
}

/// One person who watched a title in Jellyfin (history sync).
struct SeenBy: Codable, Hashable, Sendable {
    let userId: String
    let playCount: Int
    var lastPlayedAt: Date?
    /// False for a show with only some episodes watched.
    let played: Bool
}

struct Media: Codable, Identifiable, Hashable, Sendable {
    let id: String
    var kind: MediaKind
    var title: String
    var year: Int?
    var posterUrl: String?
    var overview: String?
    var note: String
    var status: MediaStatus
    var interestedUserIds: [String]
    var externalIds: ExternalIDs
    let addedBy: String
    var watchedAt: Date?
    /// When someone sent it to Radarr or Sonarr.
    var downloadRequestedAt: Date?
    /// "jellyfin", "radarr" or "sonarr" for a title a sync added.
    var source: String?
    /// Set when the title is in Jellyfin (or was).
    var jellyfin: MediaJellyfin?
    /// Where the title is: in Jellyfin, downloading... (library sync).
    var library: MediaLibrary?
    /// Who changed the status last: "user" or "jellyfin".
    var statusSetBy: String?
    /// Who watched it in Jellyfin, last played first.
    var seen: [SeenBy]?
    /// The Jellyfin item of the title, when it is in our Jellyfin.
    var jellyfinItemId: String?
    /// Shows only: the next episode to air (from TMDB).
    var nextEpisode: NextEpisode?
    /// Shows only: "returning", "ended" or "unknown".
    var showStatus: String?
    let createdAt: Date
    var updatedAt: Date

    /// True for the titles of the "Downloading" filter.
    var isDownloading: Bool { library?.state.isDownloading ?? false }

    /// True when Jellyfin moved it to Watched (everyone interested saw it).
    var watchedFromJellyfin: Bool { status == .watched && statusSetBy == "jellyfin" }
}

/// The next episode of a show. `date` is a calendar day (YYYY-MM-DD).
struct NextEpisode: Codable, Hashable, Sendable {
    let date: String
    let season: Int
    let episode: Int
    var name: String?
}

/// What to watch next of one movie or show (the caller's own progress).
struct WatchNext: Codable, Identifiable, Hashable, Sendable {
    let media: Media
    var season: Int?
    var episode: Int?
    var episodeName: String?
    /// From 0 to 1, nil when not started.
    var progress: Double?
    /// The exact episode or movie to open in Jellyfin.
    let jellyfinItemId: String

    var id: String { media.id }
}

/// Answer of GET tonight.
struct Tonight: Codable, Sendable {
    var `continue`: [WatchNext]
    var nextEpisodes: [Media]
    var ready: [Media]
}

enum EpisodeState: String, Codable, Sendable {
    case ready, downloading, missing, notOut
    /// A state added by a newer server.
    case unknown

    init(from decoder: Decoder) throws {
        let raw = try decoder.singleValueContainer().decode(String.self)
        self = EpisodeState(rawValue: raw) ?? .unknown
    }
}

struct Episode: Codable, Identifiable, Sendable {
    let season: Int
    let episode: Int
    var name: String?
    /// Calendar day (YYYY-MM-DD).
    var airDate: String?
    let state: EpisodeState
    /// Of the download, from 0 to 1.
    var progress: Double?
    var watched: Bool?
    var jellyfinItemId: String?

    var id: String { "\(season).\(episode)" }
}

struct SeasonSummary: Codable, Identifiable, Sendable {
    let season: Int
    let total: Int
    let out: Int
    let ready: Int

    var id: Int { season }
}

/// Answer of GET watchlist/{id}/episodes.
struct ShowEpisodes: Codable, Sendable {
    var seasons: [SeasonSummary]
    var season: Int
    var episodes: [Episode]
    var next: WatchNext?
}

/// A movie or a show found by the title search (TMDB, Radarr or Sonarr).
struct MediaSearchResult: Codable, Hashable, Identifiable, Sendable {
    var kind: MediaKind
    var title: String
    var year: Int?
    var overview: String?
    var posterUrl: String?
    var externalIds: ExternalIDs
    var inLibrary: Bool
    // Facts to tell similar titles apart. Each one can be missing (older
    // server, or the source does not know it).
    var originalTitle: String?
    var runtimeMinutes: Int?
    var seasons: Int?
    var genres: [String]?
    /// Directors of a movie, or creators of a show.
    var directors: [String]?
    var cast: [String]?
    /// TMDB or library rating, 0 to 10.
    var rating: Double?
    var trailerUrl: String?

    var id: String { "\(kind.rawValue)-\(externalIds.tmdb ?? 0)-\(externalIds.tvdb ?? 0)-\(title)" }
}

/// How the facts of a movie or a show are written.
enum MediaFacts {
    /// "1 hr, 56 min".
    static func runtime(minutes: Int) -> String {
        Duration.seconds(minutes * 60).formatted(.units(allowed: [.hours, .minutes], width: .abbreviated))
    }

    /// "2 seasons".
    static func seasons(_ count: Int) -> String {
        String(localized: "\(count) seasons")
    }
}

/// TMDB details of a watchlist title (GET watchlist/{id}/details).
struct MediaDetails: Codable, Hashable, Sendable {
    let tmdbId: Int
    var tvdbId: Int?
    var imdbId: String?
    let kind: MediaKind
    let title: String
    let originalTitle: String
    var year: Int?
    var runtimeMinutes: Int?
    var seasons: Int?
    var episodes: Int?
    let genres: [String]
    let overview: String
    /// TMDB user rating, 0 to 10.
    let tmdbRating: Double
    let tmdbVotes: Int
    /// Directors of a movie, or creators of a show.
    let directors: [String]
    let cast: [CastMember]
    var trailerUrl: String?
    var posterUrl: String?
    var backdropUrl: String?
    let tmdbUrl: String
}

struct CastMember: Codable, Hashable, Sendable {
    let name: String
    let character: String
    var photoUrl: String?
}

/// Answer of POST watchlist/{id}/download.
struct DownloadResponse: Codable, Sendable {
    let media: Media
    let alreadyInLibrary: Bool
}

/// One result of a Prowlarr interactive search.
struct Release: Codable, Hashable, Identifiable, Sendable {
    let guid: String
    let indexerId: Int
    let indexer: String?
    let title: String
    let size: Int64
    let seeders: Int?
    let leechers: Int?
    let `protocol`: String
    let publishDate: Date

    var id: String { "\(indexerId)-\(guid)" }
}

// MARK: - Torrents and downloads

/// One result of a release search for a title (POST watchlist/{id}/releases/search).
struct MediaRelease: Codable, Hashable, Identifiable, Sendable {
    let guid: String
    let indexerId: Int
    let indexer: String?
    let title: String
    let size: Int64
    let seeders: Int?
    let leechers: Int?
    let `protocol`: String
    let publishDate: Date?
    var quality: String?
    var languages: [String]?
    var score: Int?
    /// False when Radarr/Sonarr would not take it by itself.
    let approved: Bool
    var rejections: [String]?

    var id: String { "\(indexerId)-\(guid)" }
}

/// Answer of the release search: the releases, or "still searching" (202).
enum ReleaseSearchAnswer: Decodable, Sendable {
    case found([MediaRelease])
    case searching

    private struct Progress: Decodable {
        let searching: Bool
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if (try? container.decode(Progress.self))?.searching == true {
            self = .searching
        } else {
            self = .found(try container.decode([MediaRelease].self))
        }
    }
}

/// A title as one source (Radarr/Sonarr, Jellyfin or the app) knows it.
struct LinkTitle: Codable, Hashable, Sendable {
    var title: String
    var year: Int?
    var externalIds: ExternalIDs
    var posterUrl: String?

    /// "Copper Moon (2019)".
    var displayName: String {
        if let year, year > 0 { return "\(title) (\(year))" }
        return title
    }

    /// The same film or show: by the first id both have, else by name and year.
    func isSameTitle(as other: LinkTitle) -> Bool {
        if let mine = externalIds.tmdb, let theirs = other.externalIds.tmdb { return mine == theirs }
        if let mine = externalIds.tvdb, let theirs = other.externalIds.tvdb { return mine == theirs }
        if let mine = externalIds.imdb, let theirs = other.externalIds.imdb { return mine == theirs }
        return title == other.title && year == other.year
    }
}

/// What Jellyfin says about a title, next to the reference (Radarr/Sonarr).
struct TitleLink: Codable, Hashable, Identifiable, Sendable {
    enum Status: String, Codable, Sendable {
        case same, different, unrecognized, noReference, notInJellyfin
        /// A state from a newer server: nothing to warn about.
        case unknown

        init(from decoder: Decoder) throws {
            let text = try decoder.singleValueContainer().decode(String.self)
            self = Status(rawValue: text) ?? .unknown
        }
    }

    var jellyfinItemId: String?
    var kind: MediaKind
    var mediaId: String?
    /// The name of the video file, without its folder.
    var fileName: String?
    var tool: String?
    var reference: LinkTitle?
    var jellyfin: LinkTitle?
    var app: LinkTitle?
    var status: Status

    var id: String { jellyfinItemId ?? mediaId ?? fileName ?? "" }

    /// Jellyfin has another title than the reference, or none.
    var isWrong: Bool { status == .different || status == .unrecognized }
}

/// The answer of POST links/{id}/fix: 200 with the new state, or 202 while
/// Jellyfin is still working.
enum LinkFixAnswer: Decodable, Sendable {
    case done(TitleLink)
    case working

    private struct Progress: Decodable {
        let working: Bool
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if (try? container.decode(Progress.self))?.working == true {
            self = .working
        } else {
            self = .done(try container.decode(TitleLink.self))
        }
    }
}

/// Body of POST watchlist/{id}/releases/grab.
struct ReleaseGrab: Encodable, Sendable {
    struct Info: Encodable, Sendable {
        let title: String
        let quality: String?
        let languages: [String]?
        let size: Int64
        let indexer: String?
    }

    let guid: String
    let indexerId: Int
    let season: Int?
    let episode: Int?
    let release: Info
}

enum DownloadState: String, Codable, Hashable, Sendable {
    case downloading, imported, failed
    /// Sent through Prowlarr (nobody knows the result), or a state added by
    /// a newer server.
    case unknown

    /// A new state never fails the decoding of the list.
    init(from decoder: Decoder) throws {
        let raw = try decoder.singleValueContainer().decode(String.self)
        self = DownloadState(rawValue: raw) ?? .unknown
    }
}

/// One torrent sent from the app, Radarr, Sonarr or Prowlarr.
struct MediaDownload: Codable, Hashable, Identifiable, Sendable {
    let id: String
    /// Nil when it is not linked to a title.
    var mediaId: String?
    var mediaTitle: String?
    var mediaPosterUrl: String?
    var kind: MediaKind?
    /// The torrent name.
    let releaseTitle: String
    var season: Int?
    /// Nil for a season pack.
    var episode: Int?
    var quality: String?
    var languages: [String]?
    var size: Int64?
    var indexer: String?
    /// "app", "radarr", "sonarr" or "prowlarr": who started it.
    let source: String
    /// Only when sent from the app.
    var requestedBy: String?
    let grabbedAt: Date
    var finishedAt: Date?
    var state: DownloadState
    var message: String?
    /// From 0 to 1, while it downloads.
    var progress: Double?
    /// Seconds.
    var timeLeft: Int?
}

/// A file of a title on the disk.
struct MediaFile: Codable, Hashable, Sendable {
    /// The file name, without the path.
    let name: String
    var releaseTitle: String?
    var season: Int?
    var episode: Int?
    var quality: String?
    var languages: [String]?
    let size: Int64
    var addedAt: Date?
}

/// Answer of GET watchlist/{id}/downloads.
struct MediaDownloadRecord: Codable, Hashable, Sendable {
    var files: [MediaFile]
    var downloads: [MediaDownload]
}

// MARK: - Removing a title

/// The files of one season that a removal deletes.
struct RemovalSeason: Codable, Hashable, Sendable {
    /// Nil when unknown, 0 for the specials.
    var season: Int?
    var files: Int
    var size: Int64
    /// Running downloads with episodes of this season. Nil on an older server.
    var downloads: Int?
    /// Deletes this season only. Nil when it cannot be chosen, or on an older server.
    var token: String?
}

/// What deleting the files of a title removes (GET watchlist/{id}/files/removal).
struct RemovalPreview: Codable, Hashable, Sendable {
    /// "radarr" or "sonarr".
    var tool: String
    var title: String
    var year: Int?
    var files: Int
    var size: Int64
    /// Movies: every file. Shows: empty.
    var names: [String]
    /// Shows only, in season order.
    var seasons: [RemovalSeason]
    /// Running downloads, cancelled by the removal.
    var downloads: Int
    /// The files go to the tool's recycle bin instead of being lost.
    var recycleBin: Bool
    /// Sent back to delete exactly what was shown.
    var token: String
}

/// Answer of POST watchlist/{id}/files/delete.
struct RemovalResult: Codable, Sendable {
    var removedFromList: Bool
    /// The updated title, when it stays on the list.
    var media: Media?
}

// MARK: - History and suggestions

/// One person who watched a history entry.
struct HistoryViewer: Codable, Hashable, Sendable {
    let userId: String
    let playCount: Int
    var lastPlayedAt: Date?
    /// Shows only.
    var episodesSeen: Int?
    let played: Bool
}

/// A movie or a show of the Jellyfin history (GET history), with everyone
/// who watched it.
struct HistoryEntry: Codable, Hashable, Identifiable, Sendable {
    let kind: MediaKind
    let jellyfinItemId: String
    let externalIds: ExternalIDs
    let title: String
    var year: Int?
    var posterUrl: String?
    /// The last time someone played it. Nil when Jellyfin does not know.
    var lastPlayedAt: Date?
    /// Shows: the date of the oldest episode played.
    var firstPlayedAt: Date?
    /// Shows: the most episodes one person watched.
    var episodesSeen: Int?
    let viewers: [HistoryViewer]
    /// Two people or more played it on the same day.
    let together: Bool

    var id: String { jellyfinItemId }

    /// The most times one person played it.
    var maxPlayCount: Int { viewers.map(\.playCount).max() ?? 0 }
}

/// A title suggested for the watchlist ("For you", GET suggestions).
struct Suggestion: Codable, Hashable, Identifiable, Sendable {
    let kind: MediaKind
    let tmdbId: Int
    let title: String
    var year: Int?
    var posterUrl: String?
    /// "because" (like a title someone watched) or "notSeen" (on Jellyfin,
    /// nobody watched it). A String, so a new reason never fails the decoding.
    let reason: String
    /// The watched title behind a "because" suggestion.
    var basedOn: String?
    let onJellyfin: Bool
    var jellyfinItemId: String?

    var id: String { "\(kind.rawValue)-\(tmdbId)" }
}

// MARK: - Places

enum PlaceCategory: String, Codable, CaseIterable, Identifiable, Sendable {
    case restaurant, bar, cafe, activity, shop, other

    var id: String { rawValue }

    var title: LocalizedStringResource {
        switch self {
        case .restaurant: "Restaurant"
        case .bar: "Bar"
        case .cafe: "Café"
        case .activity: "Activity"
        case .shop: "Shop"
        case .other: "Other"
        }
    }

    var symbol: String {
        switch self {
        case .restaurant: "fork.knife"
        case .bar: "wineglass"
        case .cafe: "cup.and.saucer"
        case .activity: "figure.walk"
        case .shop: "bag"
        case .other: "mappin"
        }
    }
}

enum PlaceStatus: String, Codable, CaseIterable, Identifiable, Sendable {
    case toTry, tried

    var id: String { rawValue }

    var title: LocalizedStringResource {
        switch self {
        case .toTry: "To try"
        case .tried: "Tried"
        }
    }
}

struct Place: Codable, Identifiable, Hashable, Sendable {
    let id: String
    var name: String
    var category: PlaceCategory
    var address: String
    var url: String
    var note: String
    var status: PlaceStatus
    /// 1 to 5 once tried, 0 when not rated.
    var rating: Int
    var interestedUserIds: [String]
    let addedBy: String
    var triedAt: Date?
    let createdAt: Date
    var updatedAt: Date
}

// MARK: - Events

/// A shared calendar entry. Named FamilyEvent to avoid confusion with EventKit.
struct FamilyEvent: Codable, Identifiable, Hashable, Sendable {
    let id: String
    var title: String
    var startsAt: Date
    var endsAt: Date?
    var allDay: Bool
    var location: String
    var notes: String
    let createdBy: String
    let createdAt: Date
    var updatedAt: Date
}

// MARK: - Gifts

enum GiftStatus: String, Codable, CaseIterable, Identifiable, Sendable {
    case idea, bought, given

    var id: String { rawValue }

    /// The filter title (plural).
    var title: LocalizedStringResource {
        switch self {
        case .idea: "Ideas"
        case .bought: "Bought"
        case .given: "Given"
        }
    }
}

/// A gift idea for a member (`forUserId`) or someone outside the household
/// (`forName`). The server never sends a gift to the person it is for.
struct Gift: Codable, Identifiable, Hashable, Sendable {
    let id: String
    var forUserId: String?
    var forName: String?
    var title: String
    var note: String
    var url: String
    /// Price in cents of `currency`; nil when not set.
    var priceCents: Int?
    var currency: String
    var occasion: String
    var status: GiftStatus
    let createdBy: String
    /// Who marked it bought or given (first time only).
    var boughtBy: String?
    var boughtAt: Date?
    let createdAt: Date
    var updatedAt: Date
}

// MARK: - Budget

/// How a budget line is split between the members.
enum BudgetSplit: String, Codable, CaseIterable, Identifiable, Sendable {
    /// By each member's percent.
    case ratio
    /// In equal parts.
    case equal

    var id: String { rawValue }

    var title: LocalizedStringResource {
        switch self {
        case .ratio: "By ratio"
        case .equal: "50/50"
        }
    }
}

/// How a budget line is paid.
enum BudgetPayment: String, Codable, CaseIterable, Identifiable, Sendable {
    /// By card from the joint account.
    case card
    /// Direct debit or wire transfer.
    case transfer
    /// Paid every few months: the monthly part goes to savings until then.
    case savings

    var id: String { rawValue }

    var title: LocalizedStringResource {
        switch self {
        case .card: "Card"
        case .transfer: "Transfer"
        case .savings: "Savings"
        }
    }

    var symbol: String {
        switch self {
        case .card: "creditcard"
        case .transfer: "arrow.left.arrow.right"
        case .savings: "banknote"
        }
    }
}

/// One row of GET budget/months (newest first).
struct BudgetMonthSummary: Codable, Identifiable, Hashable, Sendable {
    let month: String
    let total: Int64
    /// Sum of the month's spending entries.
    let spent: Int64?
    let members: [BudgetSummaryMember]

    var id: String { month }
}

struct BudgetSummaryMember: Codable, Hashable, Sendable {
    let userId: String
    let displayName: String
    let transfer: Int64
}

/// A member of a month's budget. Amounts are in cents.
struct BudgetMember: Codable, Identifiable, Hashable, Sendable {
    let userId: String
    /// Part of the "ratio" lines; all members add up to 100.
    var percent: Int
    var salary: Int64
    /// Added to the member's transfer this month.
    var extra: Int64
    var displayName: String
    /// True when the user is no longer in the household.
    var former: Bool?

    var id: String { userId }
}

/// One type of shared expense. `amount` (cents) is paid every `every` months.
struct BudgetLine: Codable, Identifiable, Hashable, Sendable {
    var id: String
    var name: String
    var amount: Int64
    var every: Int
    var split: BudgetSplit
    var payment: BudgetPayment
}

/// What one member pays and keeps (computed by the server).
struct BudgetMemberResult: Codable, Hashable, Sendable {
    let userId: String
    let share: Int64
    /// Share rounded up to the next 10 euros, plus the extra.
    let transfer: Int64
    /// Salary minus transfer.
    let left: Int64
    /// The member's part of each line, by line id.
    let lines: [String: Int64]
}

/// The numbers of a month, computed by the server on every read.
struct BudgetResults: Codable, Hashable, Sendable {
    let members: [BudgetMemberResult]
    /// Monthly part of each line, by line id.
    let monthly: [String: Int64]
    let total: Int64
    let card: Int64
    let transfer: Int64
    let savings: Int64
    /// Real spending of the month (issue #20). Optional: older servers do not send it.
    let spending: BudgetSpending?
}

/// What was really spent in a month. Only "card" lines track spending.
struct BudgetSpending: Codable, Hashable, Sendable {
    /// Sum spent on each tracked line, by line id (0 when nothing).
    let lines: [String: Int64]
    /// Entries that fit no tracked line (no line, a deleted line, a line not paid by card).
    let other: Int64
    /// All entries, "other" included.
    let total: Int64
    /// Sum of the monthly parts of the tracked lines.
    let planned: Int64
    let count: Int
}

/// One spending entry (GET budget/months/{month}/expenses).
struct BudgetExpense: Codable, Identifiable, Hashable, Sendable {
    let id: String
    let month: String
    /// A line of the month, or "" for "Other".
    let lineId: String
    let amount: Int64
    /// "YYYY-MM-DD".
    let date: String
    let label: String
    let createdBy: String
    /// Empty when the author left the household.
    let createdByName: String
}

/// A full month (GET budget/months/{month}).
struct BudgetMonth: Codable, Hashable, Sendable {
    let month: String
    var members: [BudgetMember]
    var lines: [BudgetLine]
    var note: String
    let results: BudgetResults
    /// Kept as the server wrote it: it is sent back as is on save (the
    /// server refuses a save based on an older version).
    let updatedAt: String
    let updatedBy: String
}

/// Body of PUT budget/months/{month}.
struct BudgetMonthUpdate: Encodable, Sendable {
    struct Member: Encodable, Sendable {
        let userId: String
        let percent: Int
        let salary: Int64
        let extra: Int64
    }

    let members: [Member]
    let lines: [BudgetLine]
    let note: String
    let updatedAt: String

    init(_ month: BudgetMonth) {
        members = month.members.map { Member(userId: $0.userId, percent: $0.percent, salary: $0.salary, extra: $0.extra) }
        lines = month.lines
        note = month.note
        updatedAt = month.updatedAt
    }
}

// MARK: - Meals

/// A recipe of the household book. Ingredients are free text lines ("2 onions").
struct Recipe: Codable, Identifiable, Hashable, Sendable {
    let id: String
    var name: String
    var ingredients: [String]
    var url: String
    var note: String
    let createdBy: String
    let createdAt: Date
    var updatedAt: Date
}

/// Body of POST recipes and PATCH recipes/{id} (a typed body: `JSONBody` has no arrays).
struct RecipeUpdate: Encodable, Sendable {
    let name: String
    let ingredients: [String]
}

/// The two meals of a day.
enum MealSlot: String, Codable, Hashable, Identifiable, Sendable {
    case lunch, dinner
    /// A slot added by a newer server: not shown.
    case unknown

    /// The slots shown in the week, in order.
    static let planned: [MealSlot] = [.lunch, .dinner]

    var id: String { rawValue }

    var title: LocalizedStringResource {
        switch self {
        case .lunch: "Lunch"
        case .dinner: "Dinner"
        case .unknown: "Other"
        }
    }

    /// An unknown slot never fails the decoding of the week.
    init(from decoder: Decoder) throws {
        let raw = try decoder.singleValueContainer().decode(String.self)
        self = MealSlot(rawValue: raw) ?? .unknown
    }
}

/// A planned meal: a recipe of the book, or a free text. A meal has no id: it
/// is found by its day and its slot.
struct Meal: Codable, Identifiable, Hashable, Sendable {
    /// A local calendar day, "YYYY-MM-DD".
    let date: String
    let slot: MealSlot
    var recipeId: String?
    /// The free text, or the recipe name when the meal is a recipe.
    var title: String
    var note: String
    var cookId: String?
    let updatedBy: String
    var updatedAt: Date
    /// The current recipe name (filled by the server when reading).
    var recipeName: String?

    var id: String { "\(date)/\(slot.rawValue)" }

    /// What to show for the meal.
    var displayTitle: String { recipeName ?? title }
}

/// Body of POST lists/{id}/items/bulk.
struct BulkItemsRequest: Encodable, Sendable {
    let texts: [String]
}

/// Answer of POST lists/{id}/items/bulk: the texts already open in the list are skipped.
struct BulkItemsResult: Codable, Sendable {
    let added: [ListItem]
    let skipped: [String]
}

// MARK: - Chores

enum ChoreUnit: String, Codable, CaseIterable, Identifiable, Sendable {
    case day, week, month

    var id: String { rawValue }

    /// The longest interval the API accepts.
    var maxCount: Int {
        switch self {
        case .day: 365
        case .week: 52
        case .month: 24
        }
    }
}

struct ChoreEvery: Codable, Hashable, Sendable {
    var unit: ChoreUnit
    var count: Int
    /// 1 = Monday ... 7 = Sunday (week only).
    var weekday: Int?
    /// 1...31 (month only). Short months use their last day.
    var monthDay: Int?
}

struct Chore: Codable, Identifiable, Hashable, Sendable {
    let id: String
    var name: String
    var emoji: String
    var every: ChoreEvery
    /// Member ids, in turn order.
    var rotation: [String]
    /// Whose turn it is. Nil when the rotation is empty.
    var assigneeId: String?
    /// A calendar day, "YYYY-MM-DD".
    var dueDate: String
    var lastDoneAt: Date?
    var lastDoneBy: String?
    /// Sent back with done and skip: a stale value is refused.
    var version: Int
}

/// The answer of GET chores. `today` is the day in the household time zone.
struct ChoresResponse: Codable, Sendable {
    var today: String
    var chores: [Chore]
}
