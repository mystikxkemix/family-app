// What we know about a torrent: its name, its facts and who sent it. Shared by
// the title page, the Downloads page and the release search.
import type { ReactNode } from 'react';
import { useI18n } from '../../i18n';
import { formatDate, formatNames } from '../../lib/format';
import { useMe } from '../../lib/session';
import type { MediaDownload, DownloadState } from '../../lib/types';
import { DownloadProgress, formatTimeLeft } from './Library';

const stateTone: Record<DownloadState, string> = {
  downloading: 'accent',
  imported: 'success',
  failed: 'warning',
  unknown: '',
};

const toolNames = { radarr: 'Radarr', sonarr: 'Sonarr', prowlarr: 'Prowlarr' } as const;

/** The torrent (or file) name, in monospace: it wraps anywhere. */
export function TorrentName({ name }: { name: string }) {
  return <span className="torrent-name">{name}</span>;
}

/** A label / value table. Rows without a value are left out. */
export function Facts({ rows }: { rows: [label: string, value: ReactNode][] }) {
  return (
    <dl className="facts">
      {rows
        .filter(([, value]) => Boolean(value))
        .map(([label, value]) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
    </dl>
  );
}

/** "Season 1" or "Season 1, episode 8"; nothing for a movie. */
export function useEpisodeLabel() {
  const { t } = useI18n();
  return (season?: number, episode?: number) => {
    if (season === undefined) return undefined;
    return episode === undefined ? t('downloads.seasonNumber', { season }) : t('downloads.episodeNumber', { season, episode });
  };
}

/** The display name of a member, when we know who asked. */
export function useMemberName() {
  const me = useMe();
  return (userId: string | undefined) => me.members.find((member) => member.id === userId)?.displayName;
}

/** One download: name, date, person, state, and its progress or error. */
export function DownloadDetails({ download }: { download: MediaDownload }) {
  const { t, locale } = useI18n();
  const episodeLabel = useEpisodeLabel();
  const memberName = useMemberName()(download.requestedBy);
  const who = memberName
    ? t('downloads.byPerson', { name: memberName })
    : download.source !== 'app' && t('downloads.fromTool', { tool: toolNames[download.source] });
  const downloading = download.state === 'downloading';
  const facts = [
    episodeLabel(download.season, download.episode),
    download.quality,
    download.languages && download.languages.length > 0 && formatNames(download.languages, locale),
  ].filter(Boolean);
  return (
    <div className="download-details">
      <TorrentName name={download.releaseTitle} />
      {facts.length > 0 && <span className="muted small">{facts.join(' · ')}</span>}
      <span className="muted small">{[formatDate(new Date(download.grabbedAt), locale), who].filter(Boolean).join(' · ')}</span>
      <span className={`badge ${stateTone[download.state] ?? ''}`} data-testid="download-state">
        {t(`downloads.state.${download.state}`)}
        {downloading && download.progress !== undefined && ` ${Math.round(download.progress * 100)}%`}
      </span>
      {downloading && download.progress !== undefined && <DownloadProgress progress={download.progress} />}
      {downloading && Boolean(download.timeLeft) && (
        <span className="muted small">{t('library.timeLeft', { time: formatTimeLeft(download.timeLeft!, t) })}</span>
      )}
      {download.message && (download.state === 'failed' || downloading) && <p className="warning">{download.message}</p>}
    </div>
  );
}
