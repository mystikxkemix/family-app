// The torrents of one title: the files on the disk, then every past download.
import { useI18n } from '../../i18n';
import { formatBytes, formatDate, formatNames } from '../../lib/format';
import type { Media, MediaDownload, MediaFile, TitleDownloads } from '../../lib/types';
import { useErrorText } from '../../components/Feedback';
import { DownloadDetails, Facts, TorrentName, useEpisodeLabel, useMemberName } from './Torrent';

export function TitleFiles({
  media,
  data,
  error,
  onRetry,
}: {
  media: Media;
  data?: TitleDownloads;
  error: unknown;
  onRetry: () => void;
}) {
  const { t } = useI18n();
  const errorText = useErrorText();

  if (!data) {
    if (error === undefined) return null;
    return (
      <div className="card form-card">
        <p className="warning">{errorText(error)}</p>
        <button type="button" className="button" onClick={onRetry}>
          {t('downloads.retry')}
        </button>
      </div>
    );
  }

  const { files, downloads } = data;
  return (
    <>
      {files.length > 0 && (
        <>
          <h2 className="section-title">{t(files.length === 1 ? 'downloads.file' : 'downloads.files')}</h2>
          {media.kind === 'show' && files.length > 1 ? (
            <SeasonFiles files={files} downloads={downloads} />
          ) : (
            <FileList files={files} downloads={downloads} />
          )}
        </>
      )}
      {downloads.length > 0 && (
        <>
          <h2 className="section-title">{t('downloads.past')}</h2>
          <ul className="card torrent-list" data-testid="past-downloads">
            {downloads.map((download) => (
              <li key={download.id}>
                <DownloadDetails download={download} />
              </li>
            ))}
          </ul>
        </>
      )}
    </>
  );
}

/** The files of a show: one closed block per season. */
function SeasonFiles({ files, downloads }: { files: MediaFile[]; downloads: MediaDownload[] }) {
  const { t, tp } = useI18n();
  const seasons = new Map<number | undefined, MediaFile[]>();
  for (const file of files) {
    const group = seasons.get(file.season);
    if (group) group.push(file);
    else seasons.set(file.season, [file]);
  }
  // Season order; files without a season come last.
  const ordered = [...seasons].sort(([a], [b]) => (a ?? Infinity) - (b ?? Infinity));
  return (
    <>
      {ordered.map(([season, group]) => (
        <details key={season ?? 'other'} className="card season-files">
          <summary>
            <strong>{season === undefined ? t('downloads.otherFiles') : t('downloads.seasonNumber', { season })}</strong>
            <span className="muted small">{tp('downloads.fileCount', group.length)}</span>
          </summary>
          <FileList files={[...group].sort((a, b) => (a.episode ?? 0) - (b.episode ?? 0))} downloads={downloads} />
        </details>
      ))}
    </>
  );
}

function FileList({ files, downloads }: { files: MediaFile[]; downloads: MediaDownload[] }) {
  const { t, locale } = useI18n();
  const episodeLabel = useEpisodeLabel();
  const memberName = useMemberName();
  return (
    <ul className="card torrent-list" data-testid="title-files">
      {files.map((file) => {
        // A file does not say who asked for it: its download does.
        const download = downloads.find((other) => other.releaseTitle === file.releaseTitle && other.requestedBy);
        return (
          <li key={file.name}>
            {file.episode !== undefined && <strong className="small">{episodeLabel(file.season, file.episode)}</strong>}
            <TorrentName name={file.releaseTitle ?? file.name} />
            <Facts
              rows={[
                [t('downloads.quality'), file.quality],
                [t('downloads.languages'), file.languages && file.languages.length > 0 && formatNames(file.languages, locale)],
                [t('downloads.size'), file.size > 0 && formatBytes(file.size, locale)],
                [t('downloads.added'), file.addedAt && formatDate(new Date(file.addedAt), locale)],
                [t('downloads.by'), memberName(download?.requestedBy)],
              ]}
            />
          </li>
        );
      })}
    </ul>
  );
}
