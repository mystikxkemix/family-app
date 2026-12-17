// Library state of a title (issue #17): where it is across Jellyfin, Radarr
// and Sonarr, as set by the server's library sync. The list shows a small
// badge, the detail page a "Library" block with one line per tool.
import { useI18n, type MessageKey } from '../../i18n';
import { formatBytes, formatDate, formatRelative } from '../../lib/format';
import type { LibraryDownload, Media, MediaLibrary } from '../../lib/types';

type Translate = ReturnType<typeof useI18n>['t'];

/** True when the title has a download in progress or a stuck one ("Downloading" filter). */
export function isDownloading(media: Media): boolean {
  const state = media.library?.state;
  return state === 'downloading' || state === 'downloadIssue';
}

/** Download progress as a whole percent (0 to 100). */
function percentOf(download: LibraryDownload): number {
  return Math.max(0, Math.min(100, Math.round(download.progress * 100)));
}

/** "12 min", "1 h 5 min" or "2 d 3 h": time left of a download. */
function formatTimeLeft(seconds: number, t: Translate): string {
  const minutes = Math.max(1, Math.round(seconds / 60));
  if (minutes < 60) return t('library.minutes', { minutes });
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return t('library.hours', { hours, minutes: minutes % 60 });
  return t('library.days', { days: Math.floor(hours / 24), hours: hours % 24 });
}

/**
 * True when the title is in our Jellyfin: the library state says so, or the
 * API gave its Jellyfin item id. Before the first library sync, the Jellyfin
 * link alone still tells "we have it".
 */
export function isInJellyfin(media: Media): boolean {
  if (media.jellyfinItemId) return true;
  return media.library ? media.library.state === 'inJellyfin' : Boolean(media.jellyfin?.available);
}

/** True when LibraryBadge shows something for this title. */
export function hasLibraryBadge(media: Media): boolean {
  if (isInJellyfin(media)) return true;
  const state = media.library?.state;
  return state === 'downloading' || state === 'downloadIssue' || state === 'downloaded';
}

/** Small badge of the watchlist list: ⬇︎ 42%, ⚠︎ or ✓. Nothing for the other states. */
export function LibraryBadge({ media }: { media: Media }) {
  const { t } = useI18n();
  const library = media.library;
  if (isInJellyfin(media)) {
    return (
      <span className="badge accent" data-testid="library-badge">
        ✓ {t('wl.onJellyfin')}
      </span>
    );
  }
  if (!library) return null;
  switch (library.state) {
    case 'downloading':
      return (
        <span className="badge accent" data-testid="library-badge">
          ⬇︎ {library.download ? `${percentOf(library.download)}%` : t('library.state.downloading')}
        </span>
      );
    case 'downloadIssue':
      return (
        <span className="badge warning" title={library.download?.message} data-testid="library-badge">
          ⚠︎ {t('library.issueShort')}
        </span>
      );
    case 'downloaded':
      return (
        <span className="badge success" data-testid="library-badge">
          ✓ {t('library.state.downloaded')}
        </span>
      );
    default:
      return null;
  }
}

/**
 * "Library" block of the detail page: a Jellyfin line and a Radarr/Sonarr
 * line, the download progress, and when the state was checked.
 */
export function LibraryBlock({
  media,
  hasTool,
  hasJellyfin,
}: {
  media: Media;
  /** Radarr (movie) or Sonarr (show) is set up on the server. */
  hasTool: boolean;
  /** Jellyfin is set up on the server. */
  hasJellyfin: boolean;
}) {
  const { t, locale } = useI18n();
  const library = media.library;
  const toolName = media.kind === 'movie' ? 'Radarr' : 'Sonarr';
  const inJellyfin = isInJellyfin(media);
  const showJellyfin = hasJellyfin || Boolean(media.jellyfin);

  if (!showJellyfin && !hasTool && !library) return null;

  return (
    <div className="library" data-testid="library-block">
      {showJellyfin && (
        <div className="library-line">
          <strong>Jellyfin</strong>
          <span className={inJellyfin ? 'library-ok' : 'muted'} data-testid="library-jellyfin">
            {inJellyfin ? t('library.inJellyfin') : media.jellyfin ? t('details.notInJellyfin') : t('library.notInJellyfinYet')}
          </span>
        </div>
      )}
      {(hasTool || library?.tool) && (
        <div className="library-line">
          <strong>{toolName}</strong>
          <ToolLine library={library} kind={media.kind} toolName={toolName} />
        </div>
      )}
      {library?.download && library.state !== 'downloadIssue' && <DownloadProgress download={library.download} />}
      {library?.state === 'downloadIssue' && (
        <p className="warning" data-testid="library-issue">
          {library.download?.message ?? t('library.issueHelp')}
        </p>
      )}
      <span className="muted small">
        {[
          media.downloadRequestedAt && t('library.requestedOn', { date: formatDate(new Date(media.downloadRequestedAt), locale) }),
          library && t('library.checked', { when: formatRelative(new Date(library.checkedAt), locale) }),
        ]
          .filter(Boolean)
          .join(' · ')}
      </span>
    </div>
  );
}

/** The Radarr/Sonarr state in words, with the episode count of a show. */
function ToolLine({ library, kind, toolName }: { library?: MediaLibrary; kind: Media['kind']; toolName: string }) {
  const { t, locale } = useI18n();
  if (!library || !library.tool) {
    return <span className="muted">{t('library.notInTool', { tool: toolName })}</span>;
  }
  const parts: string[] = [];
  const download = library.download;
  if (library.state === 'downloading' && download) {
    // "Downloading 45%, 12 min left (1080p, 4.2 GB)"
    let text = t('library.downloadingPercent', { percent: percentOf(download) });
    if (download.timeLeft) text += `, ${t('library.timeLeft', { time: formatTimeLeft(download.timeLeft, t) })}`;
    const extra = [download.quality, download.size > 0 ? formatBytes(download.size, locale) : ''].filter(Boolean);
    if (extra.length > 0) text += ` (${extra.join(', ')})`;
    parts.push(text);
  } else if (library.state === 'inJellyfin') {
    parts.push(t('library.state.downloaded'));
  } else {
    parts.push(t(`library.state.${library.state}` as MessageKey));
  }
  if (kind === 'show' && library.episodes && library.episodes.total > 0) {
    parts.push(t('library.episodes', { downloaded: library.episodes.downloaded, total: library.episodes.total }));
  }
  const ok = library.state === 'downloaded' || library.state === 'inJellyfin';
  const className = library.state === 'downloadIssue' ? 'library-warn' : ok ? 'library-ok' : '';
  return (
    <span className={className} data-testid="library-tool">
      {parts.join(' · ')}
    </span>
  );
}

function DownloadProgress({ download }: { download: LibraryDownload }) {
  const { t } = useI18n();
  const percent = percentOf(download);
  return (
    <div
      className="progress"
      role="progressbar"
      aria-label={t('library.state.downloading')}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={percent}
    >
      <span style={{ width: `${percent}%` }} />
    </div>
  );
}
